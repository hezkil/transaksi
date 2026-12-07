package model

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

type Transaction struct {
	ID            string    `json:"id"`
	ReferenceCode string    `json:"reference_code"`
	CustomerName  string    `json:"customer_name"`
	Type          string    `json:"type"`   // PAYMENT, TRANSFER, TOPUP, REFUND
	Amount        int64     `json:"amount"` // in IDR
	Currency      string    `json:"currency"`
	Status        string    `json:"status"` // PENDING, SUCCESS, FAILED, CANCELLED
	Description   string    `json:"description"`
	CreatedBy     string    `json:"created_by"`
	AuthSource    string    `json:"auth_source"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type CreateTransactionRequest struct {
	CustomerName string `json:"customer_name" binding:"required"`
	Type         string `json:"type" binding:"required"`
	Amount       int64  `json:"amount" binding:"required,gt=0"`
	Currency     string `json:"currency"`
	Description  string `json:"description"`
}

type UpdateStatusRequest struct {
	Status string `json:"status" binding:"required"`
}

type TransactionSummary struct {
	TotalCount   int            `json:"total_count"`
	TotalAmount  int64          `json:"total_amount"`
	Currency     string         `json:"currency"`
	StatusCounts map[string]int `json:"status_counts"`
	TypeCounts   map[string]int `json:"type_counts"`
}

// TransactionStore abstracts persistence (PostgreSQL in runtime, in-memory in tests).
type TransactionStore interface {
	List(ctx context.Context, statusFilter, typeFilter string) ([]Transaction, error)
	GetByID(ctx context.Context, id string) (*Transaction, bool, error)
	Create(ctx context.Context, req CreateTransactionRequest, createdBy, authSource string) (*Transaction, error)
	UpdateStatus(ctx context.Context, id, status string) (*Transaction, error)
	Summary(ctx context.Context) (*TransactionSummary, error)
}

type Store struct {
	mu           sync.RWMutex
	transactions []*Transaction
	seq          int
}

func NewDummyStore() *Store {
	now := time.Now().UTC()
	return &Store{
		seq: 3,
		transactions: []*Transaction{
			{
				ID:            "trx-001",
				ReferenceCode: "INV-2026-0001",
				CustomerName:  "PT Telkom Digital",
				Type:          "PAYMENT",
				Amount:        1500000,
				Currency:      "IDR",
				Status:        "SUCCESS",
				Description:   "Pembayaran tagihan layanan bulanan",
				CreatedBy:     "system-seed",
				AuthSource:    "seed",
				CreatedAt:     now.Add(-48 * time.Hour),
				UpdatedAt:     now.Add(-47 * time.Hour),
			},
			{
				ID:            "trx-002",
				ReferenceCode: "TRF-2026-0002",
				CustomerName:  "CV Karya Nusantara",
				Type:          "TRANSFER",
				Amount:        750000,
				Currency:      "IDR",
				Status:        "PENDING",
				Description:   "Transfer settlement merchant",
				CreatedBy:     "system-seed",
				AuthSource:    "seed",
				CreatedAt:     now.Add(-12 * time.Hour),
				UpdatedAt:     now.Add(-12 * time.Hour),
			},
			{
				ID:            "trx-003",
				ReferenceCode: "TOP-2026-0003",
				CustomerName:  "Budi Santoso",
				Type:          "TOPUP",
				Amount:        250000,
				Currency:      "IDR",
				Status:        "SUCCESS",
				Description:   "Top up saldo dompet digital",
				CreatedBy:     "system-seed",
				AuthSource:    "seed",
				CreatedAt:     now.Add(-2 * time.Hour),
				UpdatedAt:     now.Add(-2 * time.Hour),
			},
		},
	}
}

func (s *Store) List(_ context.Context, statusFilter, typeFilter string) ([]Transaction, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	statusFilter = strings.ToUpper(strings.TrimSpace(statusFilter))
	typeFilter = strings.ToUpper(strings.TrimSpace(typeFilter))

	result := make([]Transaction, 0, len(s.transactions))
	for _, t := range s.transactions {
		if statusFilter != "" && strings.ToUpper(t.Status) != statusFilter {
			continue
		}
		if typeFilter != "" && strings.ToUpper(t.Type) != typeFilter {
			continue
		}
		result = append(result, *t)
	}
	return result, nil
}

func (s *Store) GetByID(_ context.Context, id string) (*Transaction, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, t := range s.transactions {
		if t.ID == id {
			cp := *t
			return &cp, true, nil
		}
	}
	return nil, false, nil
}

func (s *Store) Create(_ context.Context, req CreateTransactionRequest, createdBy, authSource string) (*Transaction, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.seq++
	now := time.Now().UTC()
	currency := strings.ToUpper(strings.TrimSpace(req.Currency))
	if currency == "" {
		currency = "IDR"
	}
	trxType := strings.ToUpper(strings.TrimSpace(req.Type))

	trx := &Transaction{
		ID:            fmt.Sprintf("trx-%03d", s.seq),
		ReferenceCode: fmt.Sprintf("TRX-%d-%04d", now.Year(), s.seq),
		CustomerName:  strings.TrimSpace(req.CustomerName),
		Type:          trxType,
		Amount:        req.Amount,
		Currency:      currency,
		Status:        "PENDING",
		Description:   strings.TrimSpace(req.Description),
		CreatedBy:     createdBy,
		AuthSource:    authSource,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	s.transactions = append(s.transactions, trx)
	cp := *trx
	return &cp, nil
}

func (s *Store) UpdateStatus(_ context.Context, id, status string) (*Transaction, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	normalized, err := ValidateStatus(status)
	if err != nil {
		return nil, err
	}

	for _, t := range s.transactions {
		if t.ID == id {
			t.Status = normalized
			t.UpdatedAt = time.Now().UTC()
			cp := *t
			return &cp, nil
		}
	}
	return nil, fmt.Errorf("transaction %q not found", id)
}

func (s *Store) Summary(_ context.Context) (*TransactionSummary, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	summary := &TransactionSummary{
		Currency:     "IDR",
		StatusCounts: make(map[string]int),
		TypeCounts:   make(map[string]int),
	}

	for _, t := range s.transactions {
		summary.TotalCount++
		summary.TotalAmount += t.Amount
		summary.StatusCounts[t.Status]++
		summary.TypeCounts[t.Type]++
	}
	return summary, nil
}

func ValidateStatus(status string) (string, error) {
	normalized := strings.ToUpper(strings.TrimSpace(status))
	switch normalized {
	case "PENDING", "SUCCESS", "FAILED", "CANCELLED":
		return normalized, nil
	default:
		return "", fmt.Errorf("invalid status %q: must be one of PENDING, SUCCESS, FAILED, CANCELLED", status)
	}
}
