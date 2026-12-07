package handler

import (
	"net/http"
	"strings"

	"transaksi-service/internal/auth"
	"transaksi-service/internal/model"

	"github.com/gin-gonic/gin"
)

type TransaksiHandler struct {
	store model.TransactionStore
}

func NewTransaksiHandler(store model.TransactionStore) *TransaksiHandler {
	return &TransaksiHandler{store: store}
}

// WhoAmI returns the decoded token identity so clients can verify token recognition.
func (h *TransaksiHandler) WhoAmI(c *gin.Context) {
	identity, _ := auth.GetIdentity(c)

	gatewayHeaders := map[string]string{}
	for _, key := range []string{"X-Gateway", "X-Consumer-Username", "X-Consumer-ID", "X-Credential-Identifier"} {
		if val := c.GetHeader(key); val != "" {
			gatewayHeaders[key] = val
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"status":  true,
		"message": "Token berhasil dikenali oleh Service Transaksi",
		"data": gin.H{
			"identity":        identity,
			"via_kong":        strings.EqualFold(c.GetHeader("X-Gateway"), "kong") || c.GetHeader("X-Consumer-Username") != "",
			"gateway_headers": gatewayHeaders,
		},
	})
}

func (h *TransaksiHandler) List(c *gin.Context) {
	identity, _ := auth.GetIdentity(c)
	statusFilter := c.Query("status")
	typeFilter := c.Query("type")

	items, err := h.store.List(c.Request.Context(), statusFilter, typeFilter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"status":  false,
			"message": "Gagal mengambil daftar transaksi: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status":      true,
		"message":     "Daftar transaksi berhasil diambil",
		"auth_source": identity.AuthSource,
		"total":       len(items),
		"data":        items,
	})
}

func (h *TransaksiHandler) GetByID(c *gin.Context) {
	id := c.Param("id")
	trx, found, err := h.store.GetByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"status":  false,
			"message": "Gagal mengambil detail transaksi: " + err.Error(),
		})
		return
	}
	if !found {
		c.JSON(http.StatusNotFound, gin.H{
			"status":  false,
			"message": "Transaksi tidak ditemukan",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status": true,
		"data":   trx,
	})
}

func (h *TransaksiHandler) Create(c *gin.Context) {
	var req model.CreateTransactionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"status":  false,
			"message": "Payload tidak valid: " + err.Error(),
		})
		return
	}

	identity, _ := auth.GetIdentity(c)
	createdBy := identity.Subject
	if identity.Email != "" {
		createdBy = identity.Email
	} else if identity.Username != "" {
		createdBy = identity.Username
	} else if identity.ClientID != "" {
		createdBy = identity.ClientID
	}

	trx, err := h.store.Create(c.Request.Context(), req, createdBy, identity.AuthSource)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"status":  false,
			"message": "Gagal menyimpan transaksi: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"status":  true,
		"message": "Transaksi berhasil dibuat",
		"data":    trx,
	})
}

func (h *TransaksiHandler) UpdateStatus(c *gin.Context) {
	id := c.Param("id")
	var req model.UpdateStatusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"status":  false,
			"message": "Payload tidak valid: " + err.Error(),
		})
		return
	}

	trx, err := h.store.UpdateStatus(c.Request.Context(), id, req.Status)
	if err != nil {
		statusCode := http.StatusInternalServerError
		if strings.Contains(err.Error(), "not found") {
			statusCode = http.StatusNotFound
		} else if strings.Contains(err.Error(), "invalid status") {
			statusCode = http.StatusBadRequest
		}
		c.JSON(statusCode, gin.H{
			"status":  false,
			"message": err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status":  true,
		"message": "Status transaksi berhasil diperbarui",
		"data":    trx,
	})
}

func (h *TransaksiHandler) Summary(c *gin.Context) {
	identity, _ := auth.GetIdentity(c)
	summary, err := h.store.Summary(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"status":  false,
			"message": "Gagal mengambil ringkasan transaksi: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status":      true,
		"auth_source": identity.AuthSource,
		"data":        summary,
	})
}
