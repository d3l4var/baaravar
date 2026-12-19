// Package cheques — مدیریت چک و سفته (دریافتی و پرداختی)
package cheques

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/d3l4var/baaravar/internal/accounting"
	"github.com/d3l4var/baaravar/internal/audit"
	"github.com/d3l4var/baaravar/internal/cash"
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

	// چک دریافتی مطالبه باز مشتری (۱۲۰۱) را کاهش می‌دهد و مازاد آن بستانکاری
	// مشتری (۲۳۰۰) می‌شود؛ چک پرداختی بدهی تأمین‌کننده (۲۱۰۱) را کاهش می‌دهد و
	// مازاد آن پیش‌پرداخت نزد تأمین‌کننده (۱۴۰۱) می‌شود. زیردفتر مطالبات/بدهی‌ها
	// هم به همان اندازه کاهش می‌یابد تا مانده طرف حساب با دفتر کل هم‌خوان بماند.
	subledger := "receivables"
	openAccount := "1201"
	excessAccount := "2300"
	liabilityAccount := "1202"
	if req.Direction == "paid" {
		subledger = "payables"
		openAccount = "2101"
		excessAccount = "1401"
		liabilityAccount = "2102"
	}
	allocated, err := allocateOpenItems(ctx, tx, subledger, req.ContactID, req.Amount)
	if err != nil {
		return Cheque{}, err
	}
	remainder := req.Amount - allocated
	lines := make([]accounting.LineSpec, 0, 3)
	if req.Direction == "received" {
		lines = append(lines, accounting.LineSpec{AccountCode: liabilityAccount, Debit: req.Amount})
		if allocated > 0 {
			lines = append(lines, accounting.LineSpec{AccountCode: openAccount, Credit: allocated})
		}
		if remainder > 0 {
			lines = append(lines, accounting.LineSpec{
				AccountCode: excessAccount, Credit: remainder,
				DimensionType: "contact", DimensionRefID: req.ContactID,
			})
		}
	} else {
		if allocated > 0 {
			lines = append(lines, accounting.LineSpec{AccountCode: openAccount, Debit: allocated})
		}
		if remainder > 0 {
			lines = append(lines, accounting.LineSpec{
				AccountCode: excessAccount, Debit: remainder,
				DimensionType: "contact", DimensionRefID: req.ContactID,
			})
		}
		lines = append(lines, accounting.LineSpec{AccountCode: liabilityAccount, Credit: req.Amount})
	}
	if _, err := s.acc.PostLines(ctx, tx, accounting.PostLinesRequest{
		EventID:            ev.EventID,
		EventType:          string(eventType),
		FinancialDate:      req.FinancialDate,
		PeriodID:           period.ID,
		Description:        "ثبت چک " + req.ChequeNo,
		Lines:              lines,
		SourceDocumentID:   id,
		SourceDocumentType: "cheque",
	}); err != nil {
		return Cheque{}, err
	}

	now := time.Now().UTC().UnixMilli()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO cheques
		 (id, direction, contact_id, amount, due_date, cheque_no, bank_name, status,
		  financial_date, fiscal_period_id, business_event_id, notes, allocated_amount, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, 'in_hand', ?, ?, ?, ?, ?, ?, ?)`,
		id, req.Direction, req.ContactID, req.Amount, req.DueDate, req.ChequeNo,
		req.BankName, req.FinancialDate, period.ID, ev.EventID, nullString(req.Notes), allocated, now, now); err != nil {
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
func (s *Service) transition(ctx context.Context, id, action, financialDate, idempotencyKey string) (Cheque, error) {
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
			ChequeID      string `json:"chequeId"`
			Action        string `json:"action"`
			FinancialDate string `json:"financialDate"`
		}{ChequeID: id, Action: action, FinancialDate: financialDate})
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
	// تاریخ مالی عملیات (وصول/برگشت/تسویه) مستقل از تاریخ سررسید چک است؛ اگر
	// کاربر تاریخی تعیین نکند، تاریخ امروز استفاده می‌شود.
	date := strings.TrimSpace(financialDate)
	if date == "" {
		date = time.Now().Format("2006-01-02")
	}
	if _, err := time.Parse("2006-01-02", date); err != nil {
		return Cheque{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"تاریخ مالی عملیات چک نامعتبر است", date)
	}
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
	if direction == "received" && action == "bounce" {
		// برگشت چک دریافتی مطالبه مشتری را برمی‌گرداند: بخشی که هنگام ثبت چک
		// به زیردفتر تخصیص یافته بود دوباره به‌صورت مطالبه باز ثبت می‌شود و
		// مازاد آن بستانکاری مشتری (۲۳۰۰) را کاهش می‌دهد.
		var allocated int64
		if err := tx.QueryRowContext(ctx,
			`SELECT COALESCE(allocated_amount, 0) FROM cheques WHERE id = ?`, id).Scan(&allocated); err != nil {
			return Cheque{}, fmt.Errorf("cannot read cheque allocation: %w", err)
		}
		if allocated > amount {
			allocated = amount
		}
		remainder := amount - allocated
		lines := make([]accounting.LineSpec, 0, 3)
		if allocated > 0 {
			lines = append(lines, accounting.LineSpec{AccountCode: "1201", Debit: allocated})
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO receivables
				 (id, contact_id, source_document_id, source_document_type, business_event_id,
				  original_amount, allocated_amount, balance, status, created_at)
				 VALUES (?, ?, ?, 'cheque', ?, ?, 0, ?, 'open', ?)`,
				ids.New("recv"), contactID, id, ev.EventID, allocated, allocated, now); err != nil {
				return Cheque{}, fmt.Errorf("cannot reopen receivable for bounced cheque: %w", err)
			}
		}
		if remainder > 0 {
			lines = append(lines, accounting.LineSpec{
				AccountCode: "2300", Debit: remainder,
				DimensionType: "contact", DimensionRefID: contactID,
			})
		}
		lines = append(lines, accounting.LineSpec{AccountCode: "1202", Credit: amount})
		if _, err := s.acc.PostLines(ctx, tx, accounting.PostLinesRequest{
			EventID:            ev.EventID,
			EventType:          string(eventType),
			FinancialDate:      date,
			PeriodID:           period.ID,
			Description:        "برگشت چک دریافتی",
			Lines:              lines,
			SourceDocumentID:   id,
			SourceDocumentType: "cheque",
		}); err != nil {
			return Cheque{}, err
		}
	} else if _, err := s.acc.Post(ctx, tx, accounting.PostRequest{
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
	// وصول چک دریافتی و تسویه چک پرداختی، وجه را واقعاً به/از صندوق منتقل
	// می‌کنند و در دفتر کل روی حساب ۱۱۰۱ ثبت می‌شوند؛ بنابراین باید در دفتر
	// صندوق (cash_transactions و ماندهٔ نمایشی) هم ثبت شوند تا ماندهٔ صندوق
	// نمایش‌داده‌شده با دفتر کل هم‌خوان بماند.
	switch {
	case direction == "received" && action == "collect":
		if err := cash.RecordCashMovement(ctx, tx, cash.CashMovement{
			EventID: ev.EventID, AccountCode: "1101", IsReceipt: true, Amount: amount,
			FinancialDate: date, PeriodID: period.ID, ContactID: contactID, Description: "وصول چک",
		}); err != nil {
			return Cheque{}, err
		}
	case direction == "paid" && action == "settle":
		if err := cash.RecordCashMovement(ctx, tx, cash.CashMovement{
			EventID: ev.EventID, AccountCode: "1101", IsReceipt: false, Amount: amount,
			FinancialDate: date, PeriodID: period.ID, ContactID: contactID, Description: "تسویه چک",
		}); err != nil {
			return Cheque{}, err
		}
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
	return s.transition(ctx, id, "collect", "", idempotencyKey)
}

// CollectOn وصول چک دریافتی با تاریخ مالی مستقل از تاریخ سررسید.
func (s *Service) CollectOn(ctx context.Context, id, financialDate, idempotencyKey string) (Cheque, error) {
	return s.transition(ctx, id, "collect", financialDate, idempotencyKey)
}

// Bounce برگشت چک دریافتی
func (s *Service) Bounce(ctx context.Context, id, idempotencyKey string) (Cheque, error) {
	return s.transition(ctx, id, "bounce", "", idempotencyKey)
}

// BounceOn برگشت چک دریافتی با تاریخ مالی مستقل.
func (s *Service) BounceOn(ctx context.Context, id, financialDate, idempotencyKey string) (Cheque, error) {
	return s.transition(ctx, id, "bounce", financialDate, idempotencyKey)
}

// Settle تسویه چک پرداختی
func (s *Service) Settle(ctx context.Context, id, idempotencyKey string) (Cheque, error) {
	return s.transition(ctx, id, "settle", "", idempotencyKey)
}

// SettleOn تسویه چک پرداختی با تاریخ مالی مستقل.
func (s *Service) SettleOn(ctx context.Context, id, financialDate, idempotencyKey string) (Cheque, error) {
	return s.transition(ctx, id, "settle", financialDate, idempotencyKey)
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

// allocateOpenItems مانده‌های باز طرف حساب را به ترتیب قدیمی‌ترین تخصیص می‌دهد
// و مقدار تخصیص‌یافته را برمی‌گرداند. table فقط receivables یا payables است.
func allocateOpenItems(ctx context.Context, tx *sql.Tx, table, contactID string, amount int64) (int64, error) {
	if table != "receivables" && table != "payables" {
		return 0, domainerrors.New(domainerrors.CodeValidationFailed, "جدول زیردفتر نامعتبر است")
	}
	rows, err := tx.QueryContext(ctx,
		`SELECT id, balance FROM `+table+`
		  WHERE contact_id = ? AND status IN ('open', 'partial')
		  ORDER BY created_at, id`, contactID)
	if err != nil {
		return 0, fmt.Errorf("cannot read open %s: %w", table, err)
	}
	type item struct {
		id      string
		balance int64
	}
	var items []item
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.id, &it.balance); err != nil {
			rows.Close()
			return 0, fmt.Errorf("cannot scan %s: %w", table, err)
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()

	var applied, left int64 = 0, amount
	for _, it := range items {
		if left == 0 {
			break
		}
		take := left
		if take > it.balance {
			take = it.balance
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE `+table+`
			    SET allocated_amount = allocated_amount + ?,
			        balance = balance - ?,
			        status = CASE WHEN balance - ? = 0 THEN 'settled' ELSE 'partial' END
			  WHERE id = ?`, take, take, take, it.id); err != nil {
			return 0, fmt.Errorf("cannot allocate %s: %w", table, err)
		}
		applied += take
		left -= take
	}
	return applied, nil
}

func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}
