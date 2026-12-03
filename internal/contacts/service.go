// Package contacts — طرف حساب‌ها (مشتری/تأمین‌کننده)
//
// موجودیت اشخاص و نقش‌هایشان؛ مانده مالی از دفترهای فرعی (مطالبات/بدهی‌ها)
// خوانده می‌شود که خودشان Projection از دفتر کل هستند.
package contacts

import (
	"context"
	"database/sql"
	"fmt"

	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
)

// Contact شخص طرف حساب
type Contact struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Type   string   `json:"type"`
	Phone  string   `json:"phone,omitempty"`
	Mobile string   `json:"mobile,omitempty"`
	Roles  []string `json:"roles"`
}

// Balance مانده مالی شخص
type Balance struct {
	ContactID    string `json:"contactId"`
	Receivable   int64  `json:"receivable"`   // مانده مطالبات (طلب فروشگاه)
	Payable      int64  `json:"payable"`      // مانده بدهی‌ها (بدهی فروشگاه)
	Net          int64  `json:"net"`          // دریافتنی − پرداختنی
	HasFinancial bool   `json:"hasFinancial"` // آیا سابقه مالی دارد
}

// Service سرویس طرف حساب‌ها
type Service struct {
	db *sql.DB
}

// New ایجاد سرویس
func New(db *sql.DB) *Service { return &Service{db: db} }

// List اشخاص را با فیلتر نقش برمی‌گرداند (نقش خالی = همه).
func (s *Service) List(ctx context.Context, role string) ([]Contact, error) {
	query := `SELECT c.id, c.name, c.contact_type, COALESCE(c.phone, ''), COALESCE(c.mobile, '')
	            FROM contacts c
	            WHERE c.is_active = 1`
	args := []any{}
	if role != "" {
		query += ` AND EXISTS (SELECT 1 FROM contact_roles r WHERE r.contact_id = c.id AND r.role_type = ?)`
		args = append(args, role)
	}
	query += ` ORDER BY c.name`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("cannot list contacts: %w", err)
	}
	defer rows.Close()

	var out []Contact
	for rows.Next() {
		var c Contact
		if err := rows.Scan(&c.ID, &c.Name, &c.Type, &c.Phone, &c.Mobile); err != nil {
			return nil, fmt.Errorf("cannot scan contact: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()

	// نقش‌ها در یک کوئری جداگانه خوانده می‌شوند (بدون کوئری داخل حلقه)
	roleRows, err := s.db.QueryContext(ctx,
		`SELECT contact_id, role_type FROM contact_roles ORDER BY role_type`)
	if err != nil {
		return nil, fmt.Errorf("cannot list contact roles: %w", err)
	}
	defer roleRows.Close()
	roles := map[string][]string{}
	for roleRows.Next() {
		var id, roleType string
		if err := roleRows.Scan(&id, &roleType); err != nil {
			return nil, fmt.Errorf("cannot scan contact role: %w", err)
		}
		roles[id] = append(roles[id], roleType)
	}
	if err := roleRows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Roles = roles[out[i].ID]
		if out[i].Roles == nil {
			out[i].Roles = []string{}
		}
	}
	return out, nil
}

// GetBalance مانده مطالبات و بدهی‌های شخص را برمی‌گرداند.
func (s *Service) GetBalance(ctx context.Context, contactID string) (Balance, error) {
	var exists int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM contacts WHERE id = ?`, contactID).Scan(&exists); err != nil {
		return Balance{}, fmt.Errorf("cannot check contact: %w", err)
	}
	if exists == 0 {
		return Balance{}, domainerrors.NewWithDetail(domainerrors.CodeNotFound, "طرف حساب یافت نشد", contactID)
	}

	var receivable, payable int64
	if err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(balance), 0) FROM receivables
		  WHERE contact_id = ? AND status IN ('open', 'partial')`, contactID).Scan(&receivable); err != nil {
		return Balance{}, fmt.Errorf("cannot sum receivables: %w", err)
	}
	if err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(balance), 0) FROM payables
		  WHERE contact_id = ? AND status IN ('open', 'partial')`, contactID).Scan(&payable); err != nil {
		return Balance{}, fmt.Errorf("cannot sum payables: %w", err)
	}
	return Balance{
		ContactID:    contactID,
		Receivable:   receivable,
		Payable:      payable,
		Net:          receivable - payable,
		HasFinancial: receivable != 0 || payable != 0,
	}, nil
}
