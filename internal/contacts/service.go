// Package contacts — طرف حساب‌ها (مشتری/تأمین‌کننده)
//
// موجودیت اشخاص و نقش‌هایشان؛ مانده مالی از دفترهای فرعی (مطالبات/بدهی‌ها)
// خوانده می‌شود که خودشان Projection از دفتر کل هستند.
package contacts

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/d3l4var/baaravar/internal/audit"
	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/core/ids"
	"github.com/d3l4var/baaravar/internal/core/money"
)

// Contact شخص طرف حساب
type Contact struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Type       string   `json:"type"`
	Phone      string   `json:"phone,omitempty"`
	Mobile     string   `json:"mobile,omitempty"`
	NationalID string   `json:"nationalId,omitempty"`
	Address    string   `json:"address,omitempty"`
	Notes      string   `json:"notes,omitempty"`
	Roles      []string `json:"roles"`
}

// CreateRequest درخواست ایجاد شخص
type CreateRequest struct {
	Name       string
	Type       string // individual | organization
	Roles      []string
	Phone      string
	Mobile     string
	NationalID string
	Address    string
	Notes      string
}

// Balance مانده مالی شخص
type Balance struct {
	ContactID    string `json:"contactId"`
	Receivable   int64  `json:"receivable"`   // مانده مطالبات (طلب فروشگاه)
	Payable      int64  `json:"payable"`      // مانده بدهی‌ها (بدهی فروشگاه)
	Credit       int64  `json:"credit"`       // بستانکاری مشتری (پیش‌دریافت/برگشت نسیه)
	Prepaid      int64  `json:"prepaid"`      // پیش‌پرداخت به تأمین‌کننده
	Net          int64  `json:"net"`          // دریافتنی + بستانکاری − پرداختنی − پیش‌پرداخت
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
	query := `SELECT c.id, c.name, c.contact_type, COALESCE(c.phone, ''), COALESCE(c.mobile, ''),
	                 COALESCE(c.national_id, ''), COALESCE(c.address, ''), COALESCE(c.notes, '')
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

	out := []Contact{}
	for rows.Next() {
		var c Contact
		if err := rows.Scan(&c.ID, &c.Name, &c.Type, &c.Phone, &c.Mobile,
			&c.NationalID, &c.Address, &c.Notes); err != nil {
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

// Create شخص جدید را با نقش‌هایش در یک تراکنش ایجاد می‌کند.
func (s *Service) Create(ctx context.Context, req CreateRequest) (Contact, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return Contact{}, domainerrors.New(domainerrors.CodeValidationFailed, "نام طرف حساب الزامی است")
	}
	if req.Type == "" {
		req.Type = "individual"
	}
	if req.Type != "individual" && req.Type != "organization" {
		return Contact{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"نوع شخص نامعتبر است", req.Type)
	}
	if len(req.Roles) == 0 {
		return Contact{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"حداقل یک نقش برای طرف حساب لازم است")
	}
	valid := map[string]bool{"customer": true, "supplier": true, "employee": true, "other": true}
	seen := map[string]bool{}
	for _, role := range req.Roles {
		if !valid[role] {
			return Contact{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"نقش نامعتبر است", role)
		}
		if seen[role] {
			return Contact{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"نقش تکراری است", role)
		}
		seen[role] = true
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Contact{}, fmt.Errorf("cannot begin transaction: %w", err)
	}
	defer tx.Rollback()

	now := time.Now().UTC().UnixMilli()
	id := ids.New("cnt")
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO contacts (id, name, contact_type, national_id, phone, mobile, address, notes,
		                       is_active, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?)`,
		id, name, req.Type, nullIfEmpty(req.NationalID), nullIfEmpty(req.Phone),
		nullIfEmpty(req.Mobile), nullIfEmpty(req.Address), nullIfEmpty(req.Notes), now, now); err != nil {
		return Contact{}, fmt.Errorf("cannot insert contact: %w", err)
	}
	for i, role := range req.Roles {
		primary := 0
		if i == 0 {
			primary = 1
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO contact_roles (id, contact_id, role_type, is_primary, assigned_at)
			 VALUES (?, ?, ?, ?, ?)`, ids.New("cr"), id, role, primary, now); err != nil {
			return Contact{}, fmt.Errorf("cannot insert contact role: %w", err)
		}
	}
	if err := audit.Record(ctx, tx, audit.Entry{
		Action: "create", EntityType: "contact", EntityID: id, Reason: name,
	}); err != nil {
		return Contact{}, err
	}
	if err := tx.Commit(); err != nil {
		return Contact{}, fmt.Errorf("cannot commit contact: %w", err)
	}
	return Contact{ID: id, Name: name, Type: req.Type, Phone: req.Phone, Mobile: req.Mobile, Roles: req.Roles}, nil
}

// UpdateRequest فیلدهای قابل ویرایش طرف حساب (nil = بدون تغییر)
type UpdateRequest struct {
	Name       *string
	Type       *string
	Phone      *string
	Mobile     *string
	NationalID *string
	Address    *string
	Notes      *string
	Roles      []string
}

// Update اطلاعات طرف حساب را ویرایش می‌کند. اگر نقش‌ها ارسال شوند، جایگزین
// نقش‌های قبلی می‌شوند (حداقل یکی لازم است).
func (s *Service) Update(ctx context.Context, id string, req UpdateRequest) (Contact, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Contact{}, fmt.Errorf("cannot begin transaction: %w", err)
	}
	defer tx.Rollback()

	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM contacts WHERE id = ? AND is_active = 1`, id).
		Scan(&exists); err != nil {
		return Contact{}, fmt.Errorf("cannot check contact: %w", err)
	}
	if exists == 0 {
		return Contact{}, domainerrors.NewWithDetail(domainerrors.CodeNotFound, "طرف حساب یافت نشد", id)
	}

	sets := []string{}
	args := []any{}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			return Contact{}, domainerrors.New(domainerrors.CodeValidationFailed, "نام طرف حساب الزامی است")
		}
		sets = append(sets, "name = ?")
		args = append(args, name)
	}
	if req.Type != nil {
		if *req.Type != "individual" && *req.Type != "organization" {
			return Contact{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"نوع شخص نامعتبر است", *req.Type)
		}
		sets = append(sets, "contact_type = ?")
		args = append(args, *req.Type)
	}
	for _, f := range []struct {
		col string
		val *string
	}{
		{"phone", req.Phone}, {"mobile", req.Mobile},
		{"national_id", req.NationalID}, {"address", req.Address}, {"notes", req.Notes},
	} {
		if f.val != nil {
			sets = append(sets, f.col+" = ?")
			args = append(args, nullIfEmpty(*f.val))
		}
	}
	now := time.Now().UTC().UnixMilli()
	if len(sets) > 0 {
		sets = append(sets, "updated_at = ?")
		args = append(args, now, id)
		if _, err := tx.ExecContext(ctx,
			"UPDATE contacts SET "+strings.Join(sets, ", ")+" WHERE id = ?", args...); err != nil {
			return Contact{}, fmt.Errorf("cannot update contact: %w", err)
		}
	}

	if req.Roles != nil {
		if len(req.Roles) == 0 {
			return Contact{}, domainerrors.New(domainerrors.CodeValidationFailed,
				"حداقل یک نقش برای طرف حساب لازم است")
		}
		valid := map[string]bool{"customer": true, "supplier": true, "employee": true, "other": true}
		seen := map[string]bool{}
		for _, role := range req.Roles {
			if !valid[role] {
				return Contact{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
					"نقش نامعتبر است", role)
			}
			if seen[role] {
				return Contact{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
					"نقش تکراری است", role)
			}
			seen[role] = true
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM contact_roles WHERE contact_id = ?`, id); err != nil {
			return Contact{}, fmt.Errorf("cannot clear contact roles: %w", err)
		}
		for i, role := range req.Roles {
			primary := 0
			if i == 0 {
				primary = 1
			}
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO contact_roles (id, contact_id, role_type, is_primary, assigned_at)
				 VALUES (?, ?, ?, ?, ?)`, ids.New("cr"), id, role, primary, now); err != nil {
				return Contact{}, fmt.Errorf("cannot insert contact role: %w", err)
			}
		}
	}

	if err := audit.Record(ctx, tx, audit.Entry{
		Action: "update", EntityType: "contact", EntityID: id,
	}); err != nil {
		return Contact{}, err
	}
	if err := tx.Commit(); err != nil {
		return Contact{}, fmt.Errorf("cannot commit contact update: %w", err)
	}
	return s.Get(ctx, id)
}

// Delete طرف حساب را غیرفعال می‌کند. اسناد مالی گذشته دست‌نخورده می‌مانند.
func (s *Service) Delete(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE contacts SET is_active = 0, updated_at = ? WHERE id = ? AND is_active = 1`,
		time.Now().UTC().UnixMilli(), id)
	if err != nil {
		return fmt.Errorf("cannot delete contact: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domainerrors.NewWithDetail(domainerrors.CodeNotFound, "طرف حساب یافت نشد", id)
	}
	return nil
}

// Get یک طرف حساب را با نقش‌هایش برمی‌گرداند.
func (s *Service) Get(ctx context.Context, id string) (Contact, error) {
	var c Contact
	var phone, mobile, nationalID, address, notes sql.NullString
	if err := s.db.QueryRowContext(ctx,
		`SELECT id, name, contact_type, phone, mobile, national_id, address, notes
		   FROM contacts WHERE id = ? AND is_active = 1`, id).
		Scan(&c.ID, &c.Name, &c.Type, &phone, &mobile, &nationalID, &address, &notes); err != nil {
		if err == sql.ErrNoRows {
			return Contact{}, domainerrors.NewWithDetail(domainerrors.CodeNotFound, "طرف حساب یافت نشد", id)
		}
		return Contact{}, fmt.Errorf("cannot load contact: %w", err)
	}
	c.Phone, c.Mobile, c.NationalID, c.Address = phone.String, mobile.String, nationalID.String, address.String
	c.Notes = notes.String
	rows, err := s.db.QueryContext(ctx,
		`SELECT role_type FROM contact_roles WHERE contact_id = ? ORDER BY is_primary DESC, assigned_at`, id)
	if err != nil {
		return Contact{}, fmt.Errorf("cannot load contact roles: %w", err)
	}
	defer rows.Close()
	c.Roles = []string{}
	for rows.Next() {
		var r string
		if err := rows.Scan(&r); err != nil {
			return Contact{}, fmt.Errorf("cannot scan contact role: %w", err)
		}
		c.Roles = append(c.Roles, r)
	}
	return c, rows.Err()
}

func nullIfEmpty(v string) any {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	return strings.TrimSpace(v)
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
	// بستانکاری مشتری (۲۳۰۰) و پیش‌پرداخت تأمین‌کننده (۱۴۰۱) از بُعد «contact»
	// روی خطوط دفتر کل خوانده می‌شوند؛ بدون این دو، مانده طرف حساب ناقص است.
	var credit, prepaid int64
	if err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(jl.credit), 0) - COALESCE(SUM(jl.debit), 0)
		   FROM journal_lines jl
		  WHERE jl.account_code = '2300'
		    AND jl.dimension_type = 'contact' AND jl.dimension_ref_id = ?`,
		contactID).Scan(&credit); err != nil {
		return Balance{}, fmt.Errorf("cannot sum customer credit: %w", err)
	}
	if err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(jl.debit), 0) - COALESCE(SUM(jl.credit), 0)
		   FROM journal_lines jl
		  WHERE jl.account_code = '1401'
		    AND jl.dimension_type = 'contact' AND jl.dimension_ref_id = ?`,
		contactID).Scan(&prepaid); err != nil {
		return Balance{}, fmt.Errorf("cannot sum supplier prepaid: %w", err)
	}

	net, err := money.AddInt64(receivable, credit)
	if err == nil {
		var netMoney money.Money
		netMoney, err = money.Money(net).Sub(money.Money(payable))
		net = int64(netMoney)
	}
	if err == nil {
		var netMoney money.Money
		netMoney, err = money.Money(net).Sub(money.Money(prepaid))
		net = int64(netMoney)
	}
	if err != nil {
		return Balance{}, fmt.Errorf("contact net balance overflow: %w", err)
	}

	return Balance{
		ContactID:    contactID,
		Receivable:   receivable,
		Payable:      payable,
		Credit:       credit,
		Prepaid:      prepaid,
		Net:          net,
		HasFinancial: receivable != 0 || payable != 0 || credit != 0 || prepaid != 0,
	}, nil
}
