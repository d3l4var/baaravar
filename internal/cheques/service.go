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
	ID                string `json:"id"`
	Direction         string `json:"direction"` // received | paid
	ContactID         string `json:"contactId"`
	ContactName       string `json:"contactName"`
	Amount            int64  `json:"amount"`
	AllocatedAmount   int64  `json:"allocatedAmount"`
	UnallocatedAmount int64  `json:"unallocatedAmount"`
	AllocationState   string `json:"allocationState"`
	DueDate           string `json:"dueDate"`
	ChequeNo          string `json:"chequeNo,omitempty"`
	BankName          string `json:"bankName,omitempty"`
	Status            string `json:"status"` // in_hand | collected | bounced | settled
	FinancialDate     string `json:"financialDate"`
	Notes             string `json:"notes,omitempty"`
	CreatedAt         int64  `json:"createdAt"`
}

// CreateRequest درخواست ثبت چک
type CreateRequest struct {
	Direction     string // received | paid
	ContactID     string
	Amount        int64
	DueDate       string
	ChequeNo      string
	BankName      string
	FinancialDate string
	Notes         string
	// IdempotencyKey کلید ایدمپوتنسی درخواست (API الزامی می‌کند).
	IdempotencyKey string
}

// chequeCreateHash محتوای پایدار درخواست ثبت چک برای هش ایدمپوتنسی.
type chequeCreateHash struct {
	Direction     string `json:"direction"`
	ContactID     string `json:"contactId"`
	Amount        int64  `json:"amount"`
	DueDate       string `json:"dueDate"`
	ChequeNo      string `json:"chequeNo"`
	BankName      string `json:"bankName"`
	FinancialDate string `json:"financialDate"`
	Notes         string `json:"notes"`
}

// Create چک را ثبت می‌کند. چک تا وصول/تسویه نقد نیست و فقط سند تعهد می‌خورد.

func allocateChequeOpenItemsTx(ctx context.Context, tx *sql.Tx, chequeID, direction, contactID string, amount, now int64) (int64, int64, error) {
	type openItem struct {
		id      string
		balance int64
	}
	table := "receivables"
	if direction == "paid" {
		table = "payables"
	}
	rows, err := tx.QueryContext(ctx,
		"SELECT id, balance FROM "+table+" WHERE contact_id = ? AND balance > 0 AND status IN ('open', 'partial') ORDER BY CASE WHEN due_date IS NULL THEN 1 ELSE 0 END, due_date, created_at, id",
		contactID)
	if err != nil {
		return 0, 0, fmt.Errorf("cannot load open items for cheque allocation: %w", err)
	}
	items := make([]openItem, 0)
	for rows.Next() {
		var item openItem
		if err := rows.Scan(&item.id, &item.balance); err != nil {
			rows.Close()
			return 0, 0, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, 0, err
	}
	rows.Close()

	remaining := amount
	allocated := int64(0)
	for _, item := range items {
		if remaining <= 0 {
			break
		}
		take := item.balance
		if take > remaining {
			take = remaining
		}
		if direction == "received" {
			if _, err := tx.ExecContext(ctx,
				`UPDATE receivables
				    SET allocated_amount = allocated_amount + ?, balance = balance - ?,
				        status = CASE WHEN balance - ? = 0 THEN 'settled' ELSE 'partial' END
				  WHERE id = ? AND balance >= ?`, take, take, take, item.id, take); err != nil {
				return 0, 0, fmt.Errorf("cannot allocate received cheque to receivable: %w", err)
			}
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO cheque_allocations
					 (id, cheque_id, allocation_type, receivable_id, amount, status, created_at)
				 VALUES (?, ?, 'receivable', ?, ?, 'active', ?)`,
				ids.New("cha"), chequeID, item.id, take, now); err != nil {
				return 0, 0, fmt.Errorf("cannot record cheque receivable allocation: %w", err)
			}
		} else {
			if _, err := tx.ExecContext(ctx,
				`UPDATE payables
				    SET allocated_amount = allocated_amount + ?, balance = balance - ?,
				        status = CASE WHEN balance - ? = 0 THEN 'settled' ELSE 'partial' END
				  WHERE id = ? AND balance >= ?`, take, take, take, item.id, take); err != nil {
				return 0, 0, fmt.Errorf("cannot allocate paid cheque to payable: %w", err)
			}
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO cheque_allocations
					 (id, cheque_id, allocation_type, payable_id, amount, status, created_at)
				 VALUES (?, ?, 'payable', ?, ?, 'active', ?)`,
				ids.New("cha"), chequeID, item.id, take, now); err != nil {
				return 0, 0, fmt.Errorf("cannot record cheque payable allocation: %w", err)
			}
		}
		allocated += take
		remaining -= take
	}
	if remaining > 0 {
		prepaymentType := "customer_prepayment"
		if direction == "paid" {
			prepaymentType = "supplier_prepayment"
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO cheque_allocations
				 (id, cheque_id, allocation_type, amount, status, created_at)
			 VALUES (?, ?, ?, ?, 'active', ?)`,
			ids.New("cha"), chequeID, prepaymentType, remaining, now); err != nil {
			return 0, 0, fmt.Errorf("cannot record cheque prepayment allocation: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx,
		"UPDATE cheques SET allocated_amount = ?, unallocated_amount = ?, allocation_state = 'allocated' WHERE id = ?",
		allocated, remaining, chequeID); err != nil {
		return 0, 0, fmt.Errorf("cannot store cheque allocation totals: %w", err)
	}
	return allocated, remaining, nil
}

func (s *Service) postChequePrepaymentTx(ctx context.Context, tx *sql.Tx, chequeID, direction, contactID string, amount int64, date, periodID string, reversal bool) error {
	if amount <= 0 {
		return nil
	}
	eventType := events.EventTypeCustomerChequePrepayment
	if direction == "paid" {
		eventType = events.EventTypeSupplierChequePrepayment
	}
	if reversal {
		if direction != "received" {
			return fmt.Errorf("only received cheque prepayments can be reversed by bounce")
		}
		eventType = events.EventTypeCustomerChequePrepaymentReversal
	}
	key := "cheque-prepayment:" + chequeID
	if reversal {
		key += ":reversal"
	}
	ev, err := events.Record(ctx, tx, events.BusinessEvent{
		EventType: eventType, SourceDocumentID: chequeID, SourceDocType: "cheque",
		OccurredAt: time.Now().UTC(), FinancialDate: date, FiscalPeriodID: periodID,
		IdempotencyKey: key,
		ContentHash:    events.HashContent(chequeID, string(eventType), fmt.Sprint(amount)),
	})
	if err != nil {
		return err
	}
	_, err = s.acc.Post(ctx, tx, accounting.PostRequest{
		EventID: ev.EventID, EventType: string(eventType), FinancialDate: date, PeriodID: periodID,
		Description:      "تخصیص مازاد چک " + chequeID,
		Amounts:          accounting.Amounts{Amount: amount, Total: amount},
		Dimensions:       map[string]string{"contact": contactID},
		SourceDocumentID: chequeID, SourceDocumentType: "cheque",
	})
	return err
}

func reverseChequeAllocationsTx(ctx context.Context, tx *sql.Tx, chequeID string) error {
	rows, err := tx.QueryContext(ctx,
		`SELECT id, allocation_type, receivable_id, payable_id, amount
		   FROM cheque_allocations WHERE cheque_id = ? AND status = 'active'`, chequeID)
	if err != nil {
		return fmt.Errorf("cannot load cheque allocations for reversal: %w", err)
	}
	type allocation struct {
		id, allocationType      string
		receivableID, payableID sql.NullString
		amount                  int64
	}
	allocations := make([]allocation, 0)
	for rows.Next() {
		var item allocation
		if err := rows.Scan(&item.id, &item.allocationType, &item.receivableID, &item.payableID, &item.amount); err != nil {
			rows.Close()
			return err
		}
		allocations = append(allocations, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, item := range allocations {
		switch item.allocationType {
		case "receivable":
			res, err := tx.ExecContext(ctx,
				`UPDATE receivables
				    SET allocated_amount = allocated_amount - ?, balance = balance + ?,
				        status = CASE WHEN allocated_amount - ? = 0 THEN 'open' ELSE 'partial' END
				  WHERE id = ? AND allocated_amount >= ?`,
				item.amount, item.amount, item.amount, item.receivableID.String, item.amount)
			if err != nil {
				return fmt.Errorf("cannot reverse cheque receivable allocation: %w", err)
			}
			n, err := res.RowsAffected()
			if err != nil {
				return fmt.Errorf("cannot verify cheque receivable allocation reversal: %w", err)
			}
			if n != 1 {
				return domainerrors.NewWithDetail(domainerrors.CodeConflict,
					"مانده تخصیص دریافتنی با سابقه چک تطبیق ندارد", item.receivableID.String)
			}
		case "payable":
			res, err := tx.ExecContext(ctx,
				`UPDATE payables
				    SET allocated_amount = allocated_amount - ?, balance = balance + ?,
				        status = CASE WHEN allocated_amount - ? = 0 THEN 'open' ELSE 'partial' END
				  WHERE id = ? AND allocated_amount >= ?`,
				item.amount, item.amount, item.amount, item.payableID.String, item.amount)
			if err != nil {
				return fmt.Errorf("cannot reverse cheque payable allocation: %w", err)
			}
			n, err := res.RowsAffected()
			if err != nil {
				return fmt.Errorf("cannot verify cheque payable allocation reversal: %w", err)
			}
			if n != 1 {
				return domainerrors.NewWithDetail(domainerrors.CodeConflict,
					"مانده تخصیص پرداختنی با سابقه چک تطبیق ندارد", item.payableID.String)
			}
		case "customer_prepayment", "supplier_prepayment":
			// مازاد پیش‌دریافت زیرحساب دریافتنی/پرداختنی ندارد؛ برگشت سند دفتر
			// کل آن در postChequePrepaymentTx(reversal=true) انجام می‌شود و اینجا
			// فقط ردیف تخصیص باید reversed شود.
		default:
			return domainerrors.NewWithDetail(domainerrors.CodeConflict,
				"نوع تخصیص چک برای برگشت ناشناخته است", item.allocationType)
		}
		res, err := tx.ExecContext(ctx,
			"UPDATE cheque_allocations SET status = 'reversed' WHERE id = ? AND status = 'active'", item.id)
		if err != nil {
			return fmt.Errorf("cannot mark cheque allocation reversed: %w", err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("cannot verify cheque allocation reversal: %w", err)
		}
		if n != 1 {
			return domainerrors.NewWithDetail(domainerrors.CodeConflict,
				"وضعیت تخصیص چک پیش از برگشت تغییر کرده است", item.id)
		}
	}
	return nil
}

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

	var opKey, hash string
	if strings.TrimSpace(req.IdempotencyKey) != "" {
		hash, err = idempotency.Hash(chequeCreateHash{
			Direction: req.Direction, ContactID: req.ContactID, Amount: req.Amount,
			DueDate: req.DueDate, ChequeNo: req.ChequeNo, BankName: req.BankName,
			FinancialDate: req.FinancialDate, Notes: req.Notes,
		})
		if err != nil {
			return Cheque{}, err
		}
		opKey = idempotency.Key("cheque.create", req.IdempotencyKey)
		var replay Cheque
		found, err := idempotency.Replay(ctx, tx, opKey, hash, &replay)
		if err != nil {
			return Cheque{}, err
		}
		if found {
			return replay, nil
		}
		if err := idempotency.Begin(ctx, tx, opKey, hash); err != nil {
			return Cheque{}, err
		}
	}

	period, err := fiscal.RequireOpen(ctx, tx, req.FinancialDate)
	if err != nil {
		return Cheque{}, err
	}

	id := ids.New("chq")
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
		IdempotencyKey:   "cheque:" + id,
		ContentHash:      events.HashContent(id, req.Direction, fmt.Sprint(req.Amount)),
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

	_, unallocated, err := allocateChequeOpenItemsTx(ctx, tx, id, req.Direction, req.ContactID, req.Amount, now)
	if err != nil {
		return Cheque{}, err
	}
	if unallocated > 0 {
		if err := s.postChequePrepaymentTx(ctx, tx, id, req.Direction, req.ContactID,
			unallocated, req.FinancialDate, period.ID, false); err != nil {
			return Cheque{}, err
		}
	}

	if err := audit.Record(ctx, tx, audit.Entry{
		Action: "create", EntityType: "cheque", EntityID: id,
		Reason: "چک " + req.Direction,
	}); err != nil {
		return Cheque{}, err
	}
	created, err := getChequeTx(ctx, tx, id)
	if err != nil {
		return Cheque{}, err
	}
	if opKey != "" {
		if err := idempotency.Complete(ctx, tx, opKey, created); err != nil {
			return Cheque{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Cheque{}, fmt.Errorf("cannot commit cheque: %w", err)
	}
	return created, nil
}

// transition وضعیت چک را با سند حسابداری متناظر تغییر می‌دهد.
func (s *Service) transition(ctx context.Context, id, action, cashAccountID string) (Cheque, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Cheque{}, fmt.Errorf("cannot begin transaction: %w", err)
	}
	defer tx.Rollback()

	var direction, status, dueDate, allocationState string
	var amount, unallocatedAmount int64
	var contactID string
	if err := tx.QueryRowContext(ctx,
		`SELECT direction, status, due_date, amount, contact_id, unallocated_amount, allocation_state
		   FROM cheques WHERE id = ?`, id).
		Scan(&direction, &status, &dueDate, &amount, &contactID, &unallocatedAmount, &allocationState); err != nil {
		if err == sql.ErrNoRows {
			return Cheque{}, domainerrors.NewWithDetail(domainerrors.CodeDocumentNotFound, "چک یافت نشد", id)
		}
		return Cheque{}, fmt.Errorf("cannot load cheque: %w", err)
	}
	if status != "in_hand" {
		return Cheque{}, domainerrors.NewWithDetail(domainerrors.CodeConflict,
			"این چک قبلاً تعیین تکلیف شده است", status)
	}
	if allocationState == "legacy_unreconciled" {
		return Cheque{}, domainerrors.NewWithDetail(domainerrors.CodeConflict,
			"تخصیص این چک قدیمی باید پیش از تعیین تکلیف تطبیق داده شود", id)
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
	ev, err := events.Record(ctx, tx, events.BusinessEvent{
		EventType:        eventType,
		SourceDocumentID: id,
		SourceDocType:    "cheque",
		OccurredAt:       time.Now().UTC(),
		FinancialDate:    date,
		FiscalPeriodID:   period.ID,
		IdempotencyKey:   string(eventType) + ":" + id,
		ContentHash:      events.HashContent(id, string(eventType), fmt.Sprint(amount)),
	})
	if err != nil {
		return Cheque{}, err
	}
	override := map[string]string{}
	if action == "collect" || action == "settle" {
		if cashAccountID == "" {
			if err := tx.QueryRowContext(ctx,
				`SELECT id FROM cash_accounts WHERE account_type = 'bank' AND is_active = 1 ORDER BY id LIMIT 1`,
			).Scan(&cashAccountID); err != nil {
				if err == sql.ErrNoRows {
					return Cheque{}, domainerrors.New(domainerrors.CodeValidationFailed,
						"برای وصول یا تسویه چک، ابتدا یک حساب بانکی فعال تعریف کنید")
				}
				return Cheque{}, fmt.Errorf("cannot select default bank account: %w", err)
			}
		}
		movement, err := cash.New(s.db).RecordDocumentMovementTx(ctx, tx, cash.DocumentMovementRequest{
			CashAccountID: cashAccountID, EventID: ev.EventID, ContactID: contactID,
			Amount: amount, FinancialDate: date, PeriodID: period.ID,
			Description: "تعیین تکلیف چک " + id, IsReceipt: action == "collect",
		})
		if err != nil {
			return Cheque{}, err
		}
		override["1101"] = movement.AccountCode
		override["1104"] = movement.AccountCode
	}
	if action == "bounce" {
		if err := reverseChequeAllocationsTx(ctx, tx, id); err != nil {
			return Cheque{}, err
		}
		if unallocatedAmount > 0 {
			if err := s.postChequePrepaymentTx(ctx, tx, id, direction, contactID,
				unallocatedAmount, date, period.ID, true); err != nil {
				return Cheque{}, err
			}
		}
	}
	if _, err := s.acc.Post(ctx, tx, accounting.PostRequest{
		EventID:            ev.EventID,
		EventType:          string(eventType),
		FinancialDate:      date,
		PeriodID:           period.ID,
		Description:        "تعیین تکلیف چک",
		Amounts:            accounting.Amounts{Amount: amount, Total: amount},
		Override:           override,
		Dimensions:         map[string]string{"contact": contactID},
		SourceDocumentID:   id,
		SourceDocumentType: "cheque",
	}); err != nil {
		return Cheque{}, err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE cheques
		    SET status = ?,
		        allocated_amount = CASE WHEN ? = 'bounced' THEN 0 ELSE allocated_amount END,
		        unallocated_amount = CASE WHEN ? = 'bounced' THEN 0 ELSE unallocated_amount END,
		        allocation_state = CASE WHEN ? = 'bounced' THEN 'reversed' ELSE allocation_state END,
		        updated_at = ?
		  WHERE id = ?`, newStatus, newStatus, newStatus, newStatus, now, id); err != nil {
		return Cheque{}, fmt.Errorf("cannot update cheque: %w", err)
	}
	if err := audit.Record(ctx, tx, audit.Entry{
		Action: "update", EntityType: "cheque", EntityID: id, Reason: newStatus,
	}); err != nil {
		return Cheque{}, err
	}
	if err := tx.Commit(); err != nil {
		return Cheque{}, fmt.Errorf("cannot commit cheque: %w", err)
	}
	return s.Get(ctx, id)
}

// Collect وصول چک دریافتی
func (s *Service) Collect(ctx context.Context, id string, accountID ...string) (Cheque, error) {
	selected := ""
	if len(accountID) > 0 {
		selected = accountID[0]
	}
	return s.transition(ctx, id, "collect", selected)
}

// Bounce برگشت چک دریافتی
func (s *Service) Bounce(ctx context.Context, id string) (Cheque, error) {
	return s.transition(ctx, id, "bounce", "")
}

// Settle تسویه چک پرداختی
func (s *Service) Settle(ctx context.Context, id string, accountID ...string) (Cheque, error) {
	selected := ""
	if len(accountID) > 0 {
		selected = accountID[0]
	}
	return s.transition(ctx, id, "settle", selected)
}

// getChequeTx چک را داخل تراکنش جاری می‌خواند (برای ذخیرهٔ نتیجهٔ ایدمپوتنسی
// پیش از Commit).
func getChequeTx(ctx context.Context, tx *sql.Tx, id string) (Cheque, error) {
	var c Cheque
	var chequeNo, bankName, notes sql.NullString
	if err := tx.QueryRowContext(ctx,
		`SELECT c.id, c.direction, c.contact_id, COALESCE(ct.name, ''), c.amount,
		        c.allocated_amount, c.unallocated_amount, c.allocation_state, c.due_date,
		        c.cheque_no, c.bank_name, c.status, c.financial_date, c.notes, c.created_at
		   FROM cheques c LEFT JOIN contacts ct ON ct.id = c.contact_id
		  WHERE c.id = ?`, id).
		Scan(&c.ID, &c.Direction, &c.ContactID, &c.ContactName, &c.Amount,
			&c.AllocatedAmount, &c.UnallocatedAmount, &c.AllocationState, &c.DueDate,
			&chequeNo, &bankName, &c.Status, &c.FinancialDate, &notes, &c.CreatedAt); err != nil {
		if err == sql.ErrNoRows {
			return Cheque{}, domainerrors.NewWithDetail(domainerrors.CodeDocumentNotFound, "چک یافت نشد", id)
		}
		return Cheque{}, fmt.Errorf("cannot load cheque: %w", err)
	}
	c.ChequeNo, c.BankName, c.Notes = chequeNo.String, bankName.String, notes.String
	return c, nil
}

// Get یک چک
func (s *Service) Get(ctx context.Context, id string) (Cheque, error) {
	var c Cheque
	var chequeNo, bankName, notes sql.NullString
	if err := s.db.QueryRowContext(ctx,
		`SELECT c.id, c.direction, c.contact_id, COALESCE(ct.name, ''), c.amount,
		        c.allocated_amount, c.unallocated_amount, c.allocation_state, c.due_date,
		        c.cheque_no, c.bank_name, c.status, c.financial_date, c.notes, c.created_at
		   FROM cheques c LEFT JOIN contacts ct ON ct.id = c.contact_id
		  WHERE c.id = ?`, id).
		Scan(&c.ID, &c.Direction, &c.ContactID, &c.ContactName, &c.Amount,
			&c.AllocatedAmount, &c.UnallocatedAmount, &c.AllocationState, &c.DueDate,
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
	q := `SELECT c.id, c.direction, c.contact_id, COALESCE(ct.name, ''), c.amount,
	             c.allocated_amount, c.unallocated_amount, c.allocation_state, c.due_date,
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
			&c.AllocatedAmount, &c.UnallocatedAmount, &c.AllocationState, &c.DueDate,
			&chequeNo, &bankName, &c.Status, &c.FinancialDate, &notes, &c.CreatedAt); err != nil {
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
		`SELECT c.id, c.direction, c.contact_id, COALESCE(ct.name, ''), c.amount, c.allocated_amount, c.unallocated_amount, c.allocation_state, c.due_date,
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
		if err := rows.Scan(&c.ID, &c.Direction, &c.ContactID, &c.ContactName, &c.Amount, &c.AllocatedAmount, &c.UnallocatedAmount, &c.AllocationState,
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
