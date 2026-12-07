package auth

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

const ContextIdentityKey = "verified_identity"

func Middleware(verifier *Verifier) gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := strings.TrimSpace(c.GetHeader("Authorization"))
		if authHeader == "" {
			c.JSON(http.StatusUnauthorized, gin.H{
				"status":  false,
				"code":    "UNAUTHORIZED",
				"message": "Authorization header is required (Keycloak Bearer token)",
			})
			c.Abort()
			return
		}

		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || strings.TrimSpace(parts[1]) == "" {
			c.JSON(http.StatusUnauthorized, gin.H{
				"status":  false,
				"code":    "INVALID_AUTH_HEADER",
				"message": "Authorization header must be in the format: Bearer <token>",
			})
			c.Abort()
			return
		}

		identity, err := verifier.VerifyToken(c.Request.Context(), parts[1])
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{
				"status":  false,
				"code":    "INVALID_TOKEN",
				"message": "Token Keycloak tidak valid atau expired",
				"detail":  err.Error(),
			})
			c.Abort()
			return
		}

		c.Set(ContextIdentityKey, identity)
		c.Next()
	}
}

// RequireScope enforces OAuth2 scope authorization per endpoint.
// - OAuth2 client_credentials tokens must explicitly include the required scope (transaksi:read / transaksi:write).
// - Keycloak SSO user tokens (azp: developer-portal-web) are evaluated via their realm roles if explicit scopes are absent.
func RequireScope(requiredScope string) gin.HandlerFunc {
	requiredScope = strings.TrimSpace(requiredScope)
	return func(c *gin.Context) {
		identity, ok := GetIdentity(c)
		if !ok || identity == nil {
			c.JSON(http.StatusUnauthorized, gin.H{
				"status":  false,
				"code":    "UNAUTHORIZED",
				"message": "Identitas token tidak ditemukan",
			})
			c.Abort()
			return
		}

		if hasScope(identity, requiredScope) {
			c.Next()
			return
		}

		c.JSON(http.StatusForbidden, gin.H{
			"status":         false,
			"code":           "ERR_INSUFFICIENT_SCOPE",
			"message":        "Token tidak memiliki izin scope yang dibutuhkan: " + requiredScope,
			"required_scope": requiredScope,
			"token_scopes":   identity.Scopes,
			"client_id":      identity.ClientID,
		})
		c.Abort()
	}
}

func hasScope(identity *VerifiedIdentity, requiredScope string) bool {
	if requiredScope == "" {
		return true
	}

	for _, sc := range identity.Scopes {
		if strings.EqualFold(strings.TrimSpace(sc), requiredScope) {
			return true
		}
	}

	// Allow interactive Keycloak SSO portal users (developer-portal-web) based on realm roles
	if strings.EqualFold(identity.ClientID, "developer-portal-web") {
		for _, r := range identity.Roles {
			role := strings.ToLower(strings.TrimSpace(r))
			if requiredScope == "transaksi:read" && (role == "admin" || role == "developer" || role == "transaksi-user") {
				return true
			}
			if requiredScope == "transaksi:write" && (role == "admin" || role == "developer") {
				return true
			}
		}
	}

	return false
}

func GetIdentity(c *gin.Context) (*VerifiedIdentity, bool) {
	val, exists := c.Get(ContextIdentityKey)
	if !exists {
		return nil, false
	}
	identity, ok := val.(*VerifiedIdentity)
	return identity, ok
}
