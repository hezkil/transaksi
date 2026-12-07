package main

import (
	"context"
	"log"
	"net/http"

	"transaksi-service/internal/auth"
	"transaksi-service/internal/config"
	"transaksi-service/internal/database"
	"transaksi-service/internal/handler"
	"transaksi-service/internal/model"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
)

func SetupRouter(verifier *auth.Verifier, store model.TransactionStore) *gin.Engine {
	r := gin.Default()

	r.Use(cors.New(cors.Config{
		AllowOrigins: []string{
			"http://localhost:5173",
			"http://localhost:5174",
			"http://localhost:5175",
			"http://localhost:8000",
			"http://localhost:8080",
		},
		AllowMethods: []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowHeaders: []string{"Origin", "Content-Type", "Accept", "Authorization", "X-Gateway", "X-Consumer-Username"},
	}))

	h := handler.NewTransaksiHandler(store)

	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"status":  "ok",
			"service": "transaksi-service",
			"storage": "postgresql",
			"auth":    "keycloak-rs256",
		})
	})

	// Protected Transaksi API v1 (100% Keycloak RS256 + OAuth2 scope enforcement)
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

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}

	dbPool, err := database.NewPostgresPool(cfg)
	if err != nil {
		log.Fatal(err)
	}
	defer dbPool.Close()

	pgStore := model.NewPostgresStore(dbPool)
	if err := pgStore.EnsureSchema(context.Background()); err != nil {
		log.Fatalf("failed to initialize transactions schema: %v", err)
	}

	verifier := auth.NewVerifier(
		cfg.KeycloakIssuerURL,
		cfg.KeycloakJWKSURL,
		cfg.KeycloakJWKSCacheTTL,
	)

	r := SetupRouter(verifier, pgStore)

	addr := cfg.AppHost + ":" + cfg.AppPort
	log.Printf("Transaksi Service running on %s (Auth: 100%% Keycloak RS256, DB: %s:%s/%s)", addr, cfg.DBHost, cfg.DBPort, cfg.DBName)
	log.Printf("Keycloak Issuer: %s", cfg.KeycloakIssuerURL)
	log.Printf("Keycloak JWKS:   %s", cfg.KeycloakJWKSURL)

	if err := r.Run(addr); err != nil {
		log.Fatal(err)
	}
}
