package auth

import (
	"context"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type VerifiedIdentity struct {
	AuthSource string    `json:"auth_source"` // always "keycloak"
	Subject    string    `json:"subject"`
	UserID     string    `json:"user_id,omitempty"`
	Email      string    `json:"email,omitempty"`
	Username   string    `json:"username,omitempty"`
	ClientID   string    `json:"client_id,omitempty"`
	Role       string    `json:"role,omitempty"`
	Roles      []string  `json:"roles,omitempty"`
	Scopes     []string  `json:"scopes,omitempty"`
	Issuer     string    `json:"issuer,omitempty"`
	ExpiresAt  time.Time `json:"expires_at,omitempty"`
}

// KeycloakClaims represents standard OIDC/Keycloak JWT claims.
type KeycloakClaims struct {
	Email             string `json:"email"`
	PreferredUsername string `json:"preferred_username"`
	Azp               string `json:"azp"`
	Scope             string `json:"scope"`
	ClientID          string `json:"clientId"`
	RealmAccess       struct {
		Roles []string `json:"roles"`
	} `json:"realm_access"`
	jwt.RegisteredClaims
}

type jwksResponse struct {
	Keys []jwkKey `json:"keys"`
}

type jwkKey struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	Use string `json:"use"`
	Alg string `json:"alg"`
	N   string `json:"n"`
	E   string `json:"e"`
}

type Verifier struct {
	keycloakIssuer  string
	keycloakJWKSURL string
	cacheTTL        time.Duration
	httpClient      *http.Client

	mu        sync.RWMutex
	keys      map[string]*rsa.PublicKey
	fetchedAt time.Time
}

func NewVerifier(keycloakIssuer, keycloakJWKSURL string, cacheTTL time.Duration) *Verifier {
	if cacheTTL <= 0 {
		cacheTTL = 5 * time.Minute
	}
	return &Verifier{
		keycloakIssuer:  strings.TrimRight(strings.TrimSpace(keycloakIssuer), "/"),
		keycloakJWKSURL: strings.TrimSpace(keycloakJWKSURL),
		cacheTTL:        cacheTTL,
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
		},
		keys: make(map[string]*rsa.PublicKey),
	}
}

// VerifyToken strictly validates Keycloak RS256/RS384/RS512 tokens via JWKS.
func (v *Verifier) VerifyToken(ctx context.Context, tokenString string) (*VerifiedIdentity, error) {
	tokenString = strings.TrimSpace(tokenString)
	if tokenString == "" {
		return nil, errors.New("empty bearer token")
	}

	alg, err := extractTokenAlg(tokenString)
	if err != nil {
		return nil, fmt.Errorf("malformed JWT header: %w", err)
	}

	switch alg {
	case "RS256", "RS384", "RS512":
		return v.verifyKeycloakToken(ctx, tokenString)
	default:
		return nil, fmt.Errorf("unsupported JWT signing algorithm %q: only Keycloak RSA tokens (RS256/RS384/RS512) are accepted", alg)
	}
}

func (v *Verifier) verifyKeycloakToken(ctx context.Context, tokenString string) (*VerifiedIdentity, error) {
	if v.keycloakJWKSURL == "" {
		return nil, errors.New("keycloak JWKS URL is not configured")
	}

	claims := &KeycloakClaims{}
	parsed, err := jwt.ParseWithClaims(tokenString, claims, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodRSA); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		kid, _ := t.Header["kid"].(string)
		return v.getRSAPublicKey(ctx, kid)
	})
	if err != nil || !parsed.Valid {
		return nil, fmt.Errorf("invalid keycloak token: %w", err)
	}

	if v.keycloakIssuer != "" {
		tokenIss := strings.TrimRight(strings.TrimSpace(claims.Issuer), "/")
		if tokenIss != v.keycloakIssuer {
			return nil, fmt.Errorf("token issuer mismatch: got %q, expected %q", tokenIss, v.keycloakIssuer)
		}
	}

	clientID := claims.Azp
	if clientID == "" {
		clientID = claims.ClientID
	}

	var scopes []string
	for _, s := range strings.Fields(claims.Scope) {
		if s != "" {
			scopes = append(scopes, s)
		}
	}

	identity := &VerifiedIdentity{
		AuthSource: "keycloak",
		Subject:    claims.Subject,
		UserID:     claims.Subject,
		Email:      claims.Email,
		Username:   claims.PreferredUsername,
		ClientID:   clientID,
		Roles:      claims.RealmAccess.Roles,
		Scopes:     scopes,
		Issuer:     claims.Issuer,
	}
	if len(claims.RealmAccess.Roles) > 0 {
		identity.Role = claims.RealmAccess.Roles[0]
	}
	if claims.ExpiresAt != nil {
		identity.ExpiresAt = claims.ExpiresAt.Time
	}
	return identity, nil
}

func (v *Verifier) getRSAPublicKey(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	v.mu.RLock()
	cacheValid := time.Since(v.fetchedAt) < v.cacheTTL && len(v.keys) > 0
	var key *rsa.PublicKey
	if cacheValid {
		if kid != "" {
			key = v.keys[kid]
		} else {
			for _, k := range v.keys {
				key = k
				break
			}
		}
	}
	v.mu.RUnlock()

	if key != nil {
		return key, nil
	}

	if err := v.refreshJWKS(ctx); err != nil {
		return nil, err
	}

	v.mu.RLock()
	defer v.mu.RUnlock()

	if kid != "" {
		if k, ok := v.keys[kid]; ok {
			return k, nil
		}
		return nil, fmt.Errorf("no matching RSA key found in JWKS for kid %q", kid)
	}
	for _, k := range v.keys {
		return k, nil
	}
	return nil, errors.New("no RSA keys available in Keycloak JWKS")
}

func (v *Verifier) refreshJWKS(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.keycloakJWKSURL, nil)
	if err != nil {
		return fmt.Errorf("failed to build JWKS request: %w", err)
	}

	resp, err := v.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to fetch Keycloak JWKS (%s): %w", v.keycloakJWKSURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("keycloak JWKS endpoint returned HTTP %d", resp.StatusCode)
	}

	var jwks jwksResponse
	if err := json.NewDecoder(resp.Body).Decode(&jwks); err != nil {
		return fmt.Errorf("failed to decode JWKS response: %w", err)
	}

	newKeys := make(map[string]*rsa.PublicKey)
	for _, k := range jwks.Keys {
		if k.Kty != "RSA" || k.N == "" || k.E == "" {
			continue
		}
		pub, err := parseRSAPublicKey(k.N, k.E)
		if err != nil {
			continue
		}
		keyID := k.Kid
		if keyID == "" {
			keyID = "default"
		}
		newKeys[keyID] = pub
	}

	if len(newKeys) == 0 {
		return errors.New("keycloak JWKS contained no valid RSA public keys")
	}

	v.mu.Lock()
	v.keys = newKeys
	v.fetchedAt = time.Now()
	v.mu.Unlock()
	return nil
}

func parseRSAPublicKey(nStr, eStr string) (*rsa.PublicKey, error) {
	nBytes, err := base64.RawURLEncoding.DecodeString(nStr)
	if err != nil {
		return nil, err
	}
	eBytes, err := base64.RawURLEncoding.DecodeString(eStr)
	if err != nil {
		return nil, err
	}

	n := new(big.Int).SetBytes(nBytes)
	e := 0
	for _, b := range eBytes {
		e = e<<8 + int(b)
	}
	if e == 0 {
		return nil, errors.New("invalid RSA exponent")
	}

	return &rsa.PublicKey{N: n, E: e}, nil
}

func extractTokenAlg(tokenString string) (string, error) {
	parts := strings.Split(tokenString, ".")
	if len(parts) != 3 {
		return "", errors.New("token does not have 3 segments")
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", err
	}
	var header struct {
		Alg string `json:"alg"`
	}
	if err := json.Unmarshal(headerBytes, &header); err != nil {
		return "", err
	}
	if header.Alg == "" {
		return "", errors.New("missing alg in JWT header")
	}
	return header.Alg, nil
}
