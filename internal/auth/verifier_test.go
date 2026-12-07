package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestRejectHS256Token(t *testing.T) {
	verifier := NewVerifier("http://localhost:8180/realms/developer-portal", "http://localhost:8180/realms/developer-portal/protocol/openid-connect/certs", time.Minute)

	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": "legacy-user",
		"exp": time.Now().Add(time.Hour).Unix(),
	})
	signed, err := tok.SignedString([]byte("some-secret"))
	if err != nil {
		t.Fatalf("failed to sign HS256 token: %v", err)
	}

	if _, err := verifier.VerifyToken(context.Background(), signed); err == nil {
		t.Fatal("expected HS256 token to be rejected when using 100% Keycloak RS256 auth, got nil error")
	}
}

func TestVerifyKeycloakRS256Token(t *testing.T) {
	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("failed to generate RSA key: %v", err)
	}
	pubKey := &privKey.PublicKey

	kid := "kc-test-key-1"
	issuer := "http://localhost:8180/realms/developer-portal"

	jwksServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := jwksResponse{
			Keys: []jwkKey{
				{
					Kty: "RSA",
					Kid: kid,
					Use: "sig",
					Alg: "RS256",
					N:   base64.RawURLEncoding.EncodeToString(pubKey.N.Bytes()),
					E:   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pubKey.E)).Bytes()),
				},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer jwksServer.Close()

	verifier := NewVerifier(issuer, jwksServer.URL, time.Minute)

	claims := KeycloakClaims{
		Email:             "service-account@fabd.local",
		PreferredUsername: "service-account-client_app_01",
		Azp:               "client_app_01",
		Scope:             "openid transaksi:read transaksi:write",
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   "kc-sub-999",
			Issuer:    issuer,
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(5 * time.Minute)),
		},
	}
	claims.RealmAccess.Roles = []string{"transaksi-user"}

	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	tok.Header["kid"] = kid
	signed, err := tok.SignedString(privKey)
	if err != nil {
		t.Fatalf("failed to sign RS256 token: %v", err)
	}

	identity, err := verifier.VerifyToken(context.Background(), signed)
	if err != nil {
		t.Fatalf("expected valid Keycloak token, got error: %v", err)
	}
	if identity.AuthSource != "keycloak" {
		t.Fatalf("expected auth_source keycloak, got %s", identity.AuthSource)
	}
	if identity.ClientID != "client_app_01" {
		t.Fatalf("expected client_id client_app_01, got %s", identity.ClientID)
	}
	if len(identity.Scopes) != 3 {
		t.Fatalf("expected 3 scopes, got %v", identity.Scopes)
	}
}
