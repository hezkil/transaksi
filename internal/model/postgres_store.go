package model

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresStore struct {
	db *pgxpool.Pool
}

func NewPostgresStore(db *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{db: db}
}

func (s *PostgresStore) EnsureSchema(ctx context.Context) error {
	schemaSQL := `
		CREATE SEQUENCE IF NOT EXISTS transactions_seq START 1;

		CREATE TABLE IF NOT EXISTS transactions (
			id VARCHAR(50) PRIMARY KEY,
			reference_code VARCHAR(100) NOT NULL UNIQUE,
			customer_name VARCHAR(150) NOT NULL,
			type VARCHAR(30) NOT NULL,
			amount BIGINT NOT NULL CHECK (amount > 0),
			currency VARCHAR(10) NOT NULL DEFAULT 'IDR',
			status VARCHAR(30) NOT NULL DEFAULT 'PENDING',
			description TEXT NOT NULL DEFAULT '',
			created_by VARCHAR(150) NOT NULL DEFAULT '',
			auth_source VARCHAR(50) NOT NULL DEFAULT '',
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);

		CREATE INDEX IF NOT EXISTS idx_transactions_status ON transactions(status);
		CREATE INDEX IF NOT EXISTS idx_transactions_type ON transactions(type);
		CREATE INDEX IF NOT EXISTS idx_transactions_created_at ON transactions(created_at DESC);
	`

	if _, err := s.db.Exec(ctx, schemaSQL); err != nil {
		return fmt.Errorf("failed to create transactions schema: %w", err)
	}

	// Seed 3 initial dummy transactions only if table is empty
	var count int
	if err := s.db.QueryRow(ctx, `SELECT COUNT(*) FROM transactions`).Scan(&count); err != nil {
		return fmt.Errorf("failed to count transactions: %w", err)
	}

	if count == 0 {
		seedSQL := `
			INSERT INTO transactions (id, reference_code, customer_name, type, amount, currency, status, description, created_by, auth_source, created_at, updated_at)
			VALUES
				('trx-001', 'INV-2026-0001', 'PT Telkom Digital', 'PAYMENT', 1500000, 'IDR', 'SUCCESS', 'Pembayaran tagihan layanan bulanan', 'system-seed', 'seed', NOW() - INTERVAL '48 hours', NOW() - INTERVAL '47 hours'),
				('trx-002', 'TRF-2026-0002', 'CV Karya Nusantara', 'TRANSFER', 750000, 'IDR', 'PENDING', 'Transfer settlement merchant', 'system-seed', 'seed', NOW() - INTERVAL '12 hours', NOW() - INTERVAL '12 hours'),
				('trx-003', 'TOP-2026-0003', 'Budi Santoso', 'TOPUP', 250000, 'IDR', 'SUCCESS', 'Top up saldo dompet digital', 'system-seed', 'seed', NOW() - INTERVAL '2 hours', NOW() - INTERVAL '2 hours')
			ON CONFLICT (id) DO NOTHING;

			SELECT setval('transactions_seq', GREATEST(3, (SELECT COUNT(*) FROM transactions)));
		`
		if _, err := s.db.Exec(ctx, seedSQL); err != nil {
			return fmt.Errorf("failed to seed initial transactions: %w", err)
		}
	}

	return nil
}

func (s *PostgresStore) List(ctx context.Context, statusFilter, typeFilter string) ([]Transaction, error) {
	statusFilter = strings.ToUpper(strings.TrimSpace(statusFilter))
	typeFilter = strings.ToUpper(strings.TrimSpace(typeFilter))

	query := `
		SELECT id, reference_code, customer_name, type, amount, currency, status, description, created_by, auth_source, created_at, updated_at
		FROM transactions
		WHERE ($1 = '' OR UPPER(status) = $1)
		  AND ($2 = '' OR UPPER(type) = $2)
		ORDER BY created_at DESC
	`

	rows, err := s.db.Query(ctx, query, statusFilter, typeFilter)
	if err != nil {
		return nil, fmt.Errorf("failed to list transactions: %w", err)
	}
	defer rows.Close()

	result := make([]Transaction, 0)
	for rows.Next() {
		var t Transaction
		if err := rows.Scan(
			&t.ID,
			&t.ReferenceCode,
			&t.CustomerName,
			&t.Type,
			&t.Amount,
			&t.Currency,
			&t.Status,
			&t.Description,
			&t.CreatedBy,
			&t.AuthSource,
			&t.CreatedAt,
			&t.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("failed to scan transaction: %w", err)
		}
		result = append(result, t)
	}

	return result, rows.Err()
}

func (s *PostgresStore) GetByID(ctx context.Context, id string) (*Transaction, bool, error) {
	query := `
		SELECT id, reference_code, customer_name, type, amount, currency, status, description, created_by, auth_source, created_at, updated_at
		FROM transactions
		WHERE id = $1
	`

	var t Transaction
	err := s.db.QueryRow(ctx, query, id).Scan(
		&t.ID,
		&t.ReferenceCode,
		&t.CustomerName,
		&t.Type,
		&t.Amount,
		&t.Currency,
		&t.Status,
		&t.Description,
		&t.CreatedBy,
		&t.AuthSource,
		&t.CreatedAt,
		&t.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("failed to fetch transaction %q: %w", id, err)
	}
	return &t, true, nil
}

func (s *PostgresStore) Create(ctx context.Context, req CreateTransactionRequest, createdBy, authSource string) (*Transaction, error) {
	var seq int64
	if err := s.db.QueryRow(ctx, `SELECT nextval('transactions_seq')`).Scan(&seq); err != nil {
		return nil, fmt.Errorf("failed to generate transaction sequence: %w", err)
	}

	now := time.Now().UTC()
	currency := strings.ToUpper(strings.TrimSpace(req.Currency))
	if currency == "" {
		currency = "IDR"
	}
	trxType := strings.ToUpper(strings.TrimSpace(req.Type))

	trx := &Transaction{
		ID:            fmt.Sprintf("trx-%03d", seq),
		ReferenceCode: fmt.Sprintf("TRX-%d-%04d", now.Year(), seq),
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

	insertSQL := `
		INSERT INTO transactions (id, reference_code, customer_name, type, amount, currency, status, description, created_by, auth_source, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
	`

	_, err := s.db.Exec(ctx, insertSQL,
		trx.ID,
		trx.ReferenceCode,
		trx.CustomerName,
		trx.Type,
		trx.Amount,
		trx.Currency,
		trx.Status,
		trx.Description,
		trx.CreatedBy,
		trx.AuthSource,
		trx.CreatedAt,
		trx.UpdatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to insert transaction: %w", err)
	}

	return trx, nil
}

func (s *PostgresStore) UpdateStatus(ctx context.Context, id, status string) (*Transaction, error) {
	normalized, err := ValidateStatus(status)
	if err != nil {
		return nil, err
	}

	query := `
		UPDATE transactions
		SET status = $1, updated_at = NOW()
		WHERE id = $2
		RETURNING id, reference_code, customer_name, type, amount, currency, status, description, created_by, auth_source, created_at, updated_at
	`

	var t Transaction
	err = s.db.QueryRow(ctx, query, normalized, id).Scan(
		&t.ID,
		&t.ReferenceCode,
		&t.CustomerName,
		&t.Type,
		&t.Amount,
		&t.Currency,
		&t.Status,
		&t.Description,
		&t.CreatedBy,
		&t.AuthSource,
		&t.CreatedAt,
		&t.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("transaction %q not found", id)
		}
		return nil, fmt.Errorf("failed to update transaction status: %w", err)
	}
	return &t, nil
}

func (s *PostgresStore) Summary(ctx context.Context) (*TransactionSummary, error) {
	summary := &TransactionSummary{
		Currency:     "IDR",
		StatusCounts: make(map[string]int),
		TypeCounts:   make(map[string]int),
	}

	if err := s.db.QueryRow(ctx, `SELECT COUNT(*), COALESCE(SUM(amount), 0) FROM transactions`).Scan(
		&summary.TotalCount,
		&summary.TotalAmount,
	); err != nil {
		return nil, fmt.Errorf("failed to query transaction summary totals: %w", err)
	}

	statusRows, err := s.db.Query(ctx, `SELECT status, COUNT(*) FROM transactions GROUP BY status`)
	if err != nil {
		return nil, fmt.Errorf("failed to query status counts: %w", err)
	}
	defer statusRows.Close()
	for statusRows.Next() {
		var status string
		var cnt int
		if err := statusRows.Scan(&status, &cnt); err != nil {
			return nil, err
		}
		summary.StatusCounts[status] = cnt
	}

	typeRows, err := s.db.Query(ctx, `SELECT type, COUNT(*) FROM transactions GROUP BY type`)
	if err != nil {
		return nil, fmt.Errorf("failed to query type counts: %w", err)
	}
	defer typeRows.Close()
	for typeRows.Next() {
		var trxType string
		var cnt int
		if err := typeRows.Scan(&trxType, &cnt); err != nil {
			return nil, err
		}
		summary.TypeCounts[trxType] = cnt
	}

	return summary, nil
}
