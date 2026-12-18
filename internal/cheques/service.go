// Package cheques — مدیریت چک و سفته (دریافتی و پرداختی)
package cheques

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/d3l4var/baaravar/internal/accounting"
	"github.com/d3l4var/baaravar/internal/audit"
	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/core/events"
	"github.com/d3l4var/baaravar/internal/core/idempotency"
	"github.com/d3l4var/baaravar/internal/core/ids"
	"github.com/d3l4var/baaravar/internal/fiscal"
)

// Service سرویس چک
type Service struct {
	db  *sql.DB
	acc *accounting.Engine
}

// New ساخت سرویس
func New(db *sql.DB) *Service {
	return &Service{db: db, acc: accounting.New(db)}
}

// Cheque یک چک
type Cheque struct {
	ID            string `json:"id"`
	Direction     string `json:"direction"` // received | paid
	ContactID     string `json:"contactId"`
	ContactName   string `json:"contactName"`
	Amount        int64  `json:"amount"`
	DueDate       string `json:"dueDate"`
	ChequeNo      string `json:"chequeNo,omitempty"`
	BankName      string `json:"bankName,omitempty"`
	Status        string `json:"status"` // in_hand | collected | bounced | settled
	FinancialDate string `json:"financialDate"`
	Notes         string `json:"notes,omitempty"`
	CreatedAt     int64  `json:"createdAt"`
}

// CreateRequest درخواست ثبت چک
type CreateRequest struct {
	IdempotencyKey string
	Direction      string // received | paid
	ContactID      string
	Amount         int64
	DueDate        string
	ChequeNo       string
	BankName       string
	FinancialDate  string
	Notes          string
}

// Create چک را ثبت می‌کند. چک تا وصول/تسویه نقد نیست و فقط سند تعهد می‌خورد.
func (s *Service) Create(ctx context.Context, req CreateRequest) (Cheque, error) {
	if req.Direction != "received" && req.Direction != "paid" {
		return Cheque{}, domainerrors.New(domainerrors.CodeValidationFailed, "نوع چک نامعتبر است")
	}
	if req.Amount <= 0 {
		return Cheque{}, domainerrors.New(domainerrors.CodeValidationFailed, "مبلغ چک باید مثبت باشد")
	}
	if req.DueDate == "" {
		return Cheque{}, domainerrors.New(domainerrors.CodeValidationFailed, "سررسید چک الزامی است")
	}
	if req.FinancialDate == "" {
		req.FinancialDate = req.DueDate
	}
	if req.ContactID == "" {
		return Cheque{}, domainerrors.New(domainerrors.CodeValidationFailed, "طرف حساب الزامی است")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Cheque{}, fmt.Errorf("cannot begin transaction: %w", err)
	}
	defer tx.Rollback()

	opKey := ""
	contentHash := ""
	if req.IdempotencyKey != "" {
		opKey = idempotency.Key("cheque.create", req.IdempotencyKey)
		contentHash, err = idempotency.Hash(req)
		if err != nil {
			return Cheque{}, err
		}
		var replay Cheque
		if found, err := idempotency.Replay(ctx, tx, opKey, contentHash, &replay); err != nil {
			return Cheque{}, err
		} else if found {
			return replay, nil
		}
	}

	period, err := fiscal.RequireOpen(ctx, tx, req.FinancialDate)
	if err != nil {
		return Cheque{}, err
	}

	id := ids.New("chq")
	eventKey := "cheque:" + id
	eventHash := events.HashContent(id, req.Direction, fmt.Sprint(req.Amount))
	if opKey != "" {
		eventKey = opKey
		eventHash = contentHash
	}
	eventType := events.EventTypeChequeReceived
	if req.Direction == "paid" {
		eventType = events.EventTypeChequePaid
	}
	ev, err := events.Record(ctx, tx, events.BusinessEvent{
		EventType:        eventType,
		SourceDocumentID: id,
		SourceDocType:    "cheque",
		OccurredAt:       time.Now().UTC(),
		FinancialDate:    req.FinancialDate,
		FiscalPeriodID:   period.ID,
		IdempotencyKey:   eventKey,
		ContentHash:      eventHash,
	})
	if err != nil {
		return Cheque{}, err
	}

	if _, err := s.acc.Post(ctx, tx, accounting.PostRequest{
		EventID:            ev.EventID,
		EventType:          string(eventType),
		FinancialDate:      req.FinancialDate,
		PeriodID:           period.ID,
		Description:        "ثبت چک " + req.ChequeNo,
		Amounts:            accounting.Amounts{Amount: req.Amount, Total: req.Amount},
		Dimensions:         map[string]string{"contact": req.ContactID},
		SourceDocumentID:   id,
		SourceDocumentType: "cheque",
	}); err != nil {
		return Cheque{}, err
	}

	now := time.Now().UTC().UnixMilli()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO cheques
		 (id, direction, contact_id, amount, due_date, cheque_no, bank_name, status,
		  financial_date, fiscal_period_id, business_event_id, notes, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, 'in_hand', ?, ?, ?, ?, ?, ?)`,
		id, req.Direction, req.ContactID, req.Amount, req.DueDate, req.ChequeNo,
		req.BankName, req.FinancialDate, period.ID, ev.EventID, nullString(req.Notes), now, now); err != nil {
		return Cheque{}, fmt.Errorf("cannot insert cheque: %w", err)
	}

	if err := audit.Record(ctx, tx, audit.Entry{
		Action: "create", EntityType: "cheque", EntityID: id,
		Reason: "چک " + req.Direction,
	}); err != nil {
		return Cheque{}, err
	}
	created, err := getTx(ctx, tx, id)
	if err != nil {
		return Cheque{}, err
	}
	if err := idempotency.Complete(ctx, tx, opKey, created); err != nil {
		return Cheque{}, err
	}
	if err := tx.Commit(); err != nil {
		return Cheque{}, fmt.Errorf("cannot commit cheque: %w", err)
	}
	return created, nil
}

// transition وضعیت چک را با سند حسابداری متناظر تغییر می‌دهد.
func (s *Service) transition(ctx context.Context, id, action, idempotencyKey string) (Cheque, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Cheque{}, fmt.Errorf("cannot begin transaction: %w", err)
	}
	defer tx.Rollback()

	// بررسی تکرار پیش از کنترل وضعیت انجام می‌شود تا ارسال مجدد یک درخواست
	// موفق، پاسخ قبلی را برگرداند و به خطای «قبلاً تعیین تکلیف شده» نخورد.
	opKey := ""
	contentHash := ""
	if idempotencyKey != "" {
		opKey = idempotency.Key("cheque."+action, idempotencyKey)
		contentHash, err = idempotency.Hash(struct {
			ChequeID string `json:"chequeId"`
			Action   string `json:"action"`
		}{ChequeID: id, Action: action})
		if err != nil {
			return Cheque{}, err
		}
		var replay Cheque
		if found, err := idempotency.Replay(ctx, tx, opKey, contentHash, &replay); err != nil {
			return Cheque{}, err
		} else if found {
			return replay, nil
		}
	}

	var direction, status, dueDate string
	var amount int64
	var contactID string
	if err := tx.QueryRowContext(ctx,
		`SELECT direction, status, due_date, amount, contact_id FROM cheques WHERE id = ?`, id).
		Scan(&direction, &status, &dueDate, &amount, &contactID); err != nil {
		if err == sql.ErrNoRows {
			return Cheque{}, domainerrors.NewWithDetail(domainerrors.CodeDocumentNotFound, "چک یافت نشد", id)
		}
		return Cheque{}, fmt.Errorf("cannot load cheque: %w", err)
	}
	if status != "in_hand" {
		return Cheque{}, domainerrors.NewWithDetail(domainerrors.CodeConflict,
			"این چک قبلاً تعیین تکلیف شده است", status)
	}

	var eventType events.EventType
	var newStatus string
	switch {
	case direction == "received" && action == "collect":
		eventType, newStatus = events.EventTypeChequeCollected, "collected"
	case direction == "received" && action == "bounce":
		eventType, newStatus = events.EventTypeChequeBounced, "bounced"
	case direction == "paid" && action == "settle":
		eventType, newStatus = events.EventTypeChequeSettled, "settled"
	default:
		return Cheque{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"این عملیات برای این نوع چک مجاز نیست", direction+"/"+action)
	}

	now := time.Now().UTC().UnixMilli()
	date := time.Now().Format("2006-01-02")
	period, err := fiscal.RequireOpen(ctx, tx, date)
	if err != nil {
		return Cheque{}, err
	}
	eventKey := string(eventType) + ":" + id
	eventHash := events.HashContent(id, string(eventType), fmt.Sprint(amount))
	if opKey != "" {
		eventKey = opKey
		eventHash = contentHash
	}
	ev, err := events.Record(ctx, tx, events.BusinessEvent{
		EventType:        eventType,
		SourceDocumentID: id,
		SourceDocType:    "cheque",
		OccurredAt:       time.Now().UTC(),
		FinancialDate:    date,
		FiscalPeriodID:   period.ID,
		IdempotencyKey:   eventKey,
		ContentHash:      eventHash,
	})
	if err != nil {
		return Cheque{}, err
	}
	if _, err := s.acc.Post(ctx, tx, accounting.PostRequest{
		EventID:            ev.EventID,
		EventType:          string(eventType),
		FinancialDate:      date,
		PeriodID:           period.ID,
		Description:        "تعیین تکلیف چک",
		Amounts:            accounting.Amounts{Amount: amount, Total: amount},
		Dimensions:         map[string]string{"contact": contactID},
		SourceDocumentID:   id,
		SourceDocumentType: "cheque",
	}); err != nil {
		return Cheque{}, err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE cheques SET status = ?, updated_at = ? WHERE id = ?`, newStatus, now, id); err != nil {
		return Cheque{}, fmt.Errorf("cannot update cheque: %w", err)
	}
	if err := audit.Record(ctx, tx, audit.Entry{
		Action: "update", EntityType: "cheque", EntityID: id, Reason: newStatus,
	}); err != nil {
		return Cheque{}, err
	}
	updated, err := getTx(ctx, tx, id)
	if err != nil {
		return Cheque{}, err
	}
	if err := idempotency.Complete(ctx, tx, opKey, updated); err != nil {
		return Cheque{}, err
	}
	if err := tx.Commit(); err != nil {
		return Cheque{}, fmt.Errorf("cannot commit cheque: %w", err)
	}
	return updated, nil
}

// Collect وصول چک دریافتی
func (s *Service) Collect(ctx context.Context, id, idempotencyKey string) (Cheque, error) {
	return s.transition(ctx, id, "collect", idempotencyKey)
}

// Bounce برگشت چک دریافتی
func (s *Service) Bounce(ctx context.Context, id, idempotencyKey string) (Cheque, error) {
	return s.transition(ctx, id, "bounce", idempotencyKey)
}

// Settle تسویه چک پرداختی
func (s *Service) Settle(ctx context.Context, id, idempotencyKey string) (Cheque, error) {
	return s.transition(ctx, id, "settle", idempotencyKey)
}

// Get یک چک
func (s *Service) Get(ctx context.Context, id string) (Cheque, error) {
	return getTx(ctx, s.db, id)
}

// getTx چک را درون یک تراکنش یا اتصال می‌خواند تا پاسخ اتمیک با commit ذخیره شود.
func getTx(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, id string) (Cheque, error) {
	var c Cheque
	var chequeNo, bankName, notes sql.NullString
	if err := q.QueryRowContext(ctx,
		`SELECT c.id, c.direction, c.contact_id, COALESCE(ct.name, ''), c.amount, c.due_date,
		        c.cheque_no, c.bank_name, c.status, c.financial_date, c.notes, c.created_at
		   FROM cheques c LEFT JOIN contacts ct ON ct.id = c.contact_id
		  WHERE c.id = ?`, id).
		Scan(&c.ID, &c.Direction, &c.ContactID, &c.ContactName, &c.Amount, &c.DueDate,
			&chequeNo, &bankName, &c.Status, &c.FinancialDate, &notes, &c.CreatedAt); err != nil {
		if err == sql.ErrNoRows {
			return Cheque{}, domainerrors.NewWithDetail(domainerrors.CodeDocumentNotFound, "چک یافت نشد", id)
		}
		return Cheque{}, fmt.Errorf("cannot load cheque: %w", err)
	}
	c.ChequeNo, c.BankName, c.Notes = chequeNo.String, bankName.String, notes.String
	return c, nil
}

// List فهرست چک‌ها با فیلتر وضعیت/جهت
func (s *Service) List(ctx context.Context, direction, status string) ([]Cheque, error) {
	q := `SELECT c.id, c.direction, c.contact_id, COALESCE(ct.name, ''), c.amount, c.due_date,
	             c.cheque_no, c.bank_name, c.status, c.financial_date, c.notes, c.created_at
	        FROM cheques c LEFT JOIN contacts ct ON ct.id = c.contact_id
	       WHERE 1=1`
	args := []any{}
	if direction != "" {
		q += " AND c.direction = ?"
		args = append(args, direction)
	}
	if status != "" {
		q += " AND c.status = ?"
		args = append(args, status)
	}
	q += " ORDER BY c.due_date, c.created_at DESC"
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("cannot list cheques: %w", err)
	}
	defer rows.Close()
	out := []Cheque{}
	for rows.Next() {
		var c Cheque
		var chequeNo, bankName, notes sql.NullString
		if err := rows.Scan(&c.ID, &c.Direction, &c.ContactID, &c.ContactName, &c.Amount,
			&c.DueDate, &chequeNo, &bankName, &c.Status, &c.FinancialDate, &notes, &c.CreatedAt); err != nil {
			return nil, fmt.Errorf("cannot scan cheque: %w", err)
		}
		c.ChequeNo, c.BankName, c.Notes = chequeNo.String, bankName.String, notes.String
		out = append(out, c)
	}
	return out, rows.Err()
}

// Upcoming چک‌های در جریان با سررسید تا n روز آینده (شامل گذشته‌های معوق)
func (s *Service) Upcoming(ctx context.Context, days int) ([]Cheque, error) {
	if days <= 0 {
		days = 7
	}
	limit := time.Now().AddDate(0, 0, days).Format("2006-01-02")
	rows, err := s.db.QueryContext(ctx,
		`SELECT c.id, c.direction, c.contact_id, COALESCE(ct.name, ''), c.amount, c.due_date,
		        c.cheque_no, c.bank_name, c.status, c.financial_date, c.notes, c.created_at
		   FROM cheques c LEFT JOIN contacts ct ON ct.id = c.contact_id
		  WHERE c.status = 'in_hand' AND c.due_date <= ?
		  ORDER BY c.due_date`, limit)
	if err != nil {
		return nil, fmt.Errorf("cannot list upcoming cheques: %w", err)
	}
	defer rows.Close()
	out := []Cheque{}
	for rows.Next() {
		var c Cheque
		var chequeNo, bankName, notes sql.NullString
		if err := rows.Scan(&c.ID, &c.Direction, &c.ContactID, &c.ContactName, &c.Amount,
			&c.DueDate, &chequeNo, &bankName, &c.Status, &c.FinancialDate, &notes, &c.CreatedAt); err != nil {
			return nil, fmt.Errorf("cannot scan cheque: %w", err)
		}
		c.ChequeNo, c.BankName, c.Notes = chequeNo.String, bankName.String, notes.String
		out = append(out, c)
	}
	return out, rows.Err()
}

func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}
