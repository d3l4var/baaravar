// Package inventory — موتور موجودی و گردش انبار
//
// اصل Inventory Traceability: stock_movements مرجع اصلی است و
// stock_balances فقط یک Projection قابل بازسازی از گردش‌هاست (ERD §5.3).
package inventory

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/core/ids"
)

// Document سربرگ سند انبار
type Document struct {
	EventID            string
	DocumentType       string // purchase_receipt | sale_issue | adjustment_in | adjustment_out | ...
	FinancialDate      string
	OccurredAt         int64 // UTC ms؛ صفر = اکنون
	SourceDocumentID   string
	SourceDocumentType string
	Reason             string
}

// Line یک قلم گردش موجودی (quantity_delta منفی = خروج)
type Line struct {
	ProductID     string
	LocationID    string
	QuantityDelta int64
}

// Result نتیجه اثر انبار روی یک کالا
type Result struct {
	ProductID     string
	QuantityAfter int64
	IsNegative    bool
}

// Service سرویس موجودی
type Service struct{}

// New ایجاد سرویس موجودی
func New() *Service { return &Service{} }

// PostDocument سند انبار و گردش‌های آن را در همان تراکنش ثبت می‌کند
// و Projection مانده را به‌روزرسانی می‌کند. موجودی منفی مجاز است
// (ADR-004) اما با علامت‌گذاری صریح در نتیجه برگردانده می‌شود.
func (s *Service) PostDocument(ctx context.Context, tx *sql.Tx, doc Document, lines []Line) ([]Result, error) {
	if doc.EventID == "" {
		return nil, domainerrors.New(domainerrors.CodeValidationFailed, "شناسه رویداد سند انبار الزامی است")
	}
	if doc.FinancialDate == "" {
		return nil, domainerrors.New(domainerrors.CodeValidationFailed, "تاریخ مالی سند انبار الزامی است")
	}
	if len(lines) == 0 {
		return nil, domainerrors.New(domainerrors.CodeValidationFailed, "سند انبار بدون قلم مجاز نیست")
	}

	now := doc.OccurredAt
	if now == 0 {
		now = time.Now().UTC().UnixMilli()
	}
	docID := ids.New("sd")
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO stock_documents
		 (id, business_event_id, document_type, document_status, source_document_id,
		  source_document_type, financial_date, occurred_at, reason, created_at)
		 VALUES (?, ?, ?, 'posted', ?, ?, ?, ?, ?, ?)`,
		docID, doc.EventID, doc.DocumentType, nullString(doc.SourceDocumentID),
		nullString(doc.SourceDocumentType), doc.FinancialDate, now, nullString(doc.Reason),
		time.Now().UTC().UnixMilli(),
	); err != nil {
		return nil, fmt.Errorf("cannot insert stock document: %w", err)
	}

	results := make([]Result, 0, len(lines))
	for i, l := range lines {
		if l.QuantityDelta == 0 {
			return nil, domainerrors.New(domainerrors.CodeValidationFailed,
				"مقدار گردش موجودی نمی‌تواند صفر باشد")
		}
		seq, err := s.nextSequence(ctx, tx, doc.EventID, l.ProductID)
		if err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO stock_movements
			 (id, stock_document_id, business_event_id, product_id, stock_location_id,
			  quantity_delta, occurred_at, sequence_no, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			ids.New("sm"), docID, doc.EventID, l.ProductID, l.LocationID,
			l.QuantityDelta, now, seq, time.Now().UTC().UnixMilli(),
		); err != nil {
			return nil, fmt.Errorf("cannot insert stock movement (line %d): %w", i+1, err)
		}

		after, err := s.applyToBalance(ctx, tx, l.ProductID, l.LocationID, l.QuantityDelta)
		if err != nil {
			return nil, err
		}
		results = append(results, Result{
			ProductID:     l.ProductID,
			QuantityAfter: after,
			IsNegative:    after < 0,
		})
	}
	return results, nil
}

func (s *Service) nextSequence(ctx context.Context, tx *sql.Tx, eventID, productID string) (int64, error) {
	var seq int64
	err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(sequence_no), 0) + 1 FROM stock_movements
		  WHERE business_event_id = ? AND product_id = ?`, eventID, productID).Scan(&seq)
	if err != nil {
		return 0, fmt.Errorf("cannot compute movement sequence: %w", err)
	}
	return seq, nil
}

func (s *Service) applyToBalance(ctx context.Context, tx *sql.Tx, productID, locationID string, delta int64) (int64, error) {
	now := time.Now().UTC().UnixMilli()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO stock_balances (product_id, stock_location_id, quantity_balance, updated_at)
		 VALUES (?, ?, ?, ?)
		 ON CONFLICT(product_id, stock_location_id)
		 DO UPDATE SET quantity_balance = quantity_balance + excluded.quantity_balance,
		               updated_at = excluded.updated_at`,
		productID, locationID, delta, now,
	); err != nil {
		return 0, fmt.Errorf("cannot update stock balance: %w", err)
	}
	var bal int64
	if err := tx.QueryRowContext(ctx,
		`SELECT quantity_balance FROM stock_balances WHERE product_id = ? AND stock_location_id = ?`,
		productID, locationID).Scan(&bal); err != nil {
		return 0, fmt.Errorf("cannot read stock balance: %w", err)
	}
	return bal, nil
}

// Balance مانده فعلی یک کالا در یک محل را برمی‌گرداند.
func (s *Service) Balance(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, productID, locationID string) (int64, error) {
	var bal int64
	err := q.QueryRowContext(ctx,
		`SELECT COALESCE(quantity_balance, 0) FROM stock_balances
		  WHERE product_id = ? AND stock_location_id = ?`, productID, locationID).Scan(&bal)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("cannot read stock balance: %w", err)
	}
	return bal, nil
}

// RebuildBalances Projection مانده‌ها را از گردش‌ها بازسازی می‌کند
// و تعداد ردیف‌های مغایرت را برمی‌گرداند (۰ = سالم).
func (s *Service) RebuildBalances(ctx context.Context, tx *sql.Tx) (int, error) {
	// ردیف مانده‌ای که به هر دلیل ساخته نشده باشد نیز بازسازی می‌شود.
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO stock_balances (product_id, stock_location_id, quantity_balance, updated_at)
		 SELECT DISTINCT m.product_id, m.stock_location_id, 0, ?
		   FROM stock_movements m
		  WHERE NOT EXISTS (
		        SELECT 1 FROM stock_balances b
		         WHERE b.product_id = m.product_id AND b.stock_location_id = m.stock_location_id)`,
		time.Now().UTC().UnixMilli()); err != nil {
		return 0, fmt.Errorf("cannot create missing stock balances: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE stock_balances SET quantity_balance = (
			SELECT COALESCE(SUM(m.quantity_delta), 0) FROM stock_movements m
			 WHERE m.product_id = stock_balances.product_id
			   AND m.stock_location_id = stock_balances.stock_location_id
		 )`); err != nil {
		return 0, fmt.Errorf("cannot rebuild stock balances: %w", err)
	}
	var mismatches int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM (
			SELECT b.product_id, b.stock_location_id, b.quantity_balance,
			       COALESCE((SELECT SUM(m.quantity_delta) FROM stock_movements m
			                  WHERE m.product_id = b.product_id
			                    AND m.stock_location_id = b.stock_location_id), 0) AS from_movements
			  FROM stock_balances b
		 ) WHERE quantity_balance <> from_movements`).Scan(&mismatches); err != nil {
		return 0, fmt.Errorf("cannot verify stock balances: %w", err)
	}
	return mismatches, nil
}

func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}
