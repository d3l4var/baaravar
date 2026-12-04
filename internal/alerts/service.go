// Package alerts — اعلان‌های کمبود موجودی
//
// جدول low_stock_alerts تاریخچه اعلان‌ها را نگه می‌دارد: هر کالایی که زیر
// حداقل موجودی برود یک اعلان فعال می‌گیرد، و وقتی موجودی به حداقل برگردد
// همان اعلان «حل‌شده» می‌شود. پیشنهاد تأمین‌کننده هم در همان ردیف ذخیره
// می‌شود تا تاریخچه قابل ردیابی باشد.
package alerts

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/d3l4var/baaravar/internal/core/ids"
	"github.com/d3l4var/baaravar/internal/reporting"
)

// Alert اعلان فعال
type Alert struct {
	ID            string `json:"id"`
	ProductID     string `json:"productId"`
	SKU           string `json:"sku"`
	ProductName   string `json:"productName"`
	CurrentStock  int64  `json:"currentStock"`
	MinStock      int64  `json:"minStock"`
	SupplierName  string `json:"supplierName,omitempty"`
	SupplierPhone string `json:"supplierPhone,omitempty"`
	CreatedAt     int64  `json:"createdAt"`
}

// SyncResult نتیجه همگام‌سازی
type SyncResult struct {
	Created   int `json:"created"`
	Updated   int `json:"updated"`
	Resolved  int `json:"resolved"`
	ActiveNow int `json:"activeNow"`
}

// Service سرویس اعلان‌ها
type Service struct {
	db  *sql.DB
	rep *reporting.Service
}

// New ایجاد سرویس
func New(db *sql.DB) *Service {
	return &Service{db: db, rep: reporting.New(db)}
}

// Sync وضعیت اعلان‌ها را با موجودی فعلی همگام می‌کند.
func (s *Service) Sync(ctx context.Context) (SyncResult, error) {
	low, err := s.rep.LowStock(ctx)
	if err != nil {
		return SyncResult{}, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return SyncResult{}, fmt.Errorf("cannot begin alerts sync: %w", err)
	}
	defer tx.Rollback()

	now := time.Now().UTC().UnixMilli()
	result := SyncResult{}

	lowIDs := make(map[string]bool, len(low))
	for _, row := range low {
		lowIDs[row.ProductID] = true

		var alertID string
		err := tx.QueryRowContext(ctx,
			`SELECT id FROM low_stock_alerts WHERE product_id = ? AND status = 'active'`,
			row.ProductID).Scan(&alertID)
		switch {
		case err == sql.ErrNoRows:
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO low_stock_alerts
				 (id, product_id, current_stock, min_stock, suggested_supplier_id,
				  suggested_marketer_phone, status, created_at)
				 VALUES (?, ?, ?, ?, ?, ?, 'active', ?)`,
				ids.New("lsa"), row.ProductID, row.Quantity, row.MinStock,
				nullString(row.SupplierID), nullString(row.SupplierPhone), now); err != nil {
				return SyncResult{}, fmt.Errorf("cannot insert alert: %w", err)
			}
			result.Created++
		case err != nil:
			return SyncResult{}, fmt.Errorf("cannot load alert: %w", err)
		default:
			if _, err := tx.ExecContext(ctx,
				`UPDATE low_stock_alerts
				    SET current_stock = ?, min_stock = ?, suggested_supplier_id = ?,
				        suggested_marketer_phone = ?
				  WHERE id = ?`,
				row.Quantity, row.MinStock, nullString(row.SupplierID),
				nullString(row.SupplierPhone), alertID); err != nil {
				return SyncResult{}, fmt.Errorf("cannot update alert: %w", err)
			}
			result.Updated++
		}
	}

	// اعلان‌های فعالی که کالایشان دیگر زیر حداقل نیست → حل‌شده
	rows, err := tx.QueryContext(ctx,
		`SELECT id, product_id FROM low_stock_alerts WHERE status = 'active'`)
	if err != nil {
		return SyncResult{}, fmt.Errorf("cannot list active alerts: %w", err)
	}
	var toResolve []string
	for rows.Next() {
		var id, productID string
		if err := rows.Scan(&id, &productID); err != nil {
			rows.Close()
			return SyncResult{}, fmt.Errorf("cannot scan alert: %w", err)
		}
		if !lowIDs[productID] {
			toResolve = append(toResolve, id)
		}
	}
	rows.Close()

	for _, id := range toResolve {
		if _, err := tx.ExecContext(ctx,
			`UPDATE low_stock_alerts SET status = 'resolved', resolved_at = ? WHERE id = ?`,
			now, id); err != nil {
			return SyncResult{}, fmt.Errorf("cannot resolve alert: %w", err)
		}
		result.Resolved++
	}

	if err := tx.Commit(); err != nil {
		return SyncResult{}, fmt.Errorf("cannot commit alerts sync: %w", err)
	}
	result.ActiveNow = len(lowIDs)
	return result, nil
}

// Active اعلان‌های فعال را برمی‌گرداند.
func (s *Service) Active(ctx context.Context) ([]Alert, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT a.id, a.product_id, p.sku, p.name, a.current_stock, a.min_stock,
		        COALESCE(c.name, ''), COALESCE(NULLIF(c.phone, ''), NULLIF(c.mobile, ''), ''),
		        a.created_at
		   FROM low_stock_alerts a
		   JOIN products p ON p.id = a.product_id
		   LEFT JOIN contacts c ON c.id = a.suggested_supplier_id
		  WHERE a.status = 'active'
		  ORDER BY a.created_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("cannot list alerts: %w", err)
	}
	defer rows.Close()

	out := []Alert{}
	for rows.Next() {
		var a Alert
		if err := rows.Scan(&a.ID, &a.ProductID, &a.SKU, &a.ProductName,
			&a.CurrentStock, &a.MinStock, &a.SupplierName, &a.SupplierPhone, &a.CreatedAt); err != nil {
			return nil, fmt.Errorf("cannot scan alert: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// Dismiss اعلان را کنار می‌گذارد (تا زمانی که موجودی دوباره تغییر نکند).
func (s *Service) Dismiss(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE low_stock_alerts SET status = 'dismissed', resolved_at = ?
		  WHERE id = ? AND status = 'active'`,
		time.Now().UTC().UnixMilli(), id)
	if err != nil {
		return fmt.Errorf("cannot dismiss alert: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("alert %s is not active", id)
	}
	return nil
}

func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}
