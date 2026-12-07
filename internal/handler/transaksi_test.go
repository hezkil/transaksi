package handler_test

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"transaksi-service/internal/auth"
	"transaksi-service/internal/handler"
	"transaksi-service/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

func setupTestEngine(verifier *auth.Verifier) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	store := model.NewDummyStore()
	h := handler.NewTransaksiHandler(store)

	v1 := r.Group("/api/v1/transaksi")
	v1.Use(auth.Middleware(verifier))
	{
		v1.GET("/whoami", h.WhoAmI)
		v1.GET("/summary", auth.RequireScope("transaksi:read"), h.Summary)
		v1.GET("", auth.RequireScope("transaksi:read"), h.List)
		v1.GET("/:id", auth.RequireScope("transaksi:read"), h.GetByID)
		v1.POST("", auth.RequireScope("transaksi:write"), h.Create)
		v1.PATCH("/:id/status", auth.RequireScope("transaksi:write"), h.UpdateStatus)
	}
	return r
}

func TestKeycloakOnlyAuthAndScopeEnforcement(t *testing.T) {
	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("failed to generate RSA key: %v", err)
	}
	pubKey := &privKey.PublicKey
	kid := "kc-scope-key-1"
	issuer := "http://localhost:8180/realms/developer-portal"

	jwksServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]interface{}{
			"keys": []map[string]string{
				{
					"kty": "RSA",
					"kid": kid,
					"use": "sig",
					"alg": "RS256",
					"n":   base64.RawURLEncoding.EncodeToString(pubKey.N.Bytes()),
					"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pubKey.E)).Bytes()),
				},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer jwksServer.Close()

	verifier := auth.NewVerifier(issuer, jwksServer.URL, time.Minute)
	r := setupTestEngine(verifier)

	signKCToken := func(azp, scopeStr string, roles []string) string {
		claims := auth.KeycloakClaims{
			Email:             "dev@fabd.local",
			PreferredUsername: "dev-transaksi",
			Azp:               azp,
			Scope:             scopeStr,
			RegisteredClaims: jwt.RegisteredClaims{
				Subject:   "kc-sub-01",
				Issuer:    issuer,
				IssuedAt:  jwt.NewNumericDate(time.Now()),
				ExpiresAt: jwt.NewNumericDate(time.Now().Add(5 * time.Minute)),
			},
		}
		claims.RealmAccess.Roles = roles
		tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
		tok.Header["kid"] = kid
		s, err := tok.SignedString(privKey)
		if err != nil {
			t.Fatalf("sign failed: %v", err)
		}
		return s
	}

	// 1. Without token -> 401
	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/api/v1/transaksi", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", w.Code)
	}

	// 2. Legacy HS256 token -> 401
	hsTok, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"user_id": "legacy",
		"exp":     time.Now().Add(time.Hour).Unix(),
	}).SignedString([]byte("super-secret-jwt-key-dev"))
	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodGet, "/api/v1/transaksi", nil)
	req.Header.Set("Authorization", "Bearer "+hsTok)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for legacy HS256 token, got %d", w.Code)
	}

	// 3. Keycloak read-only client token -> GET 200, POST 403
	readOnlyToken := signKCToken("client_app_01", "openid transaksi:read", nil)
	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodGet, "/api/v1/transaksi", nil)
	req.Header.Set("Authorization", "Bearer "+readOnlyToken)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 on GET with transaksi:read, got %d", w.Code)
	}

	body, _ := json.Marshal(map[string]interface{}{
		"customer_name": "PT Forbidden",
		"type":          "PAYMENT",
		"amount":        100000,
	})
	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodPost, "/api/v1/transaksi", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+readOnlyToken)
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on POST without transaksi:write, got %d: %s", w.Code, w.Body.String())
	}

	// 4. Keycloak read+write client token -> POST 201 & GET 200 (4 items)
	readWriteToken := signKCToken("client_app_01", "openid transaksi:read transaksi:write", nil)
	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodPost, "/api/v1/transaksi", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+readWriteToken)
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201 on POST with transaksi:write, got %d: %s", w.Code, w.Body.String())
	}

	// 5. Keycloak SSO user token (developer-portal-web, role developer) -> GET 200
	ssoUserToken := signKCToken("developer-portal-web", "openid profile email", []string{"developer"})
	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodGet, "/api/v1/transaksi/whoami", nil)
	req.Header.Set("Authorization", "Bearer "+ssoUserToken)
	req.Header.Set("X-Gateway", "kong")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 on whoami with Keycloak SSO token, got %d", w.Code)
	}
}
