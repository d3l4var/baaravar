// Package cash — صندوق، کارت‌خوان و تسویه مطالبات/بدهی‌ها
//
// قواعد کلیدی (ACCOUNTING_RULES §7.6 و §7.7):
//   - دریافت/پرداخت بدون فاکتور نباید درآمد یا هزینه تلقی شود
//     (پیش‌دریافت مشتری / پیش‌پرداخت تأمین‌کننده).
//   - مجموع تخصیص‌ها نباید از مبلغ تراکنش یا مانده سند بیشتر شود.
//   - هر تراکنش نقدی یک رویداد کسب‌وکار با اثر حسابداری یکتا دارد.
package cash

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/d3l4var/baaravar/internal/accounting"
	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/core/events"
	"github.com/d3l4var/baaravar/internal/core/ids"
	"github.com/d3l4var/baaravar/internal/fiscal"
)

// Allocation تخصیص مبلغ به یک مطالبه یا بدهی
type Allocation struct {
	ReceivableID string // برای دریافت
	PayableID    string // برای پرداخت
	Amount       int64
}

// Request درخواست دریافت یا پرداخت
type Request struct {
	CashAccountID string // cash-main | pos-main | ...
	ContactID     string
	Amount        int64
	FinancialDate string
	Description   string
	Allocations   []Allocation
}

// Result نتیجه تراکنش نقدی
type Result struct {
	TransactionID string
	EventID       string
	Allocated     int64
	Unallocated   int64
	PrepaymentID  string
}

// Service سرویس صندوق
type Service struct {
	db  *sql.DB
	acc *accounting.Engine
}

// New ایجاد سرویس
func New(db *sql.DB) *Service { return &Service{db: db, acc: accounting.New(db)} }

type cashAccount struct {
	ID          string
	AccountType string
	AccountCode string
	IsActive    int
}

// Receive دریافت وجه از مشتری (با تخصیص به مطالبات).
func (s *Service) Receive(ctx context.Context, req Request) (Result, error) {
	return s.post(ctx, req, true)
}

// Pay پرداخت وجه به تأمین‌کننده (با تخصیص به بدهی‌ها).
func (s *Service) Pay(ctx context.Context, req Request) (Result, error) {
	return s.post(ctx, req, false)
}

func (s *Service) post(ctx context.Context, req Request, isReceipt bool) (Result, error) {
	if req.Amount <= 0 {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed, "مبلغ تراکنش باید مثبت باشد")
	}
	if req.FinancialDate == "" {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed, "تاریخ مالی الزامی است")
	}
	if req.CashAccountID == "" {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed, "حساب صندوق الزامی است")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Result{}, fmt.Errorf("cannot begin transaction: %w", err)
	}
	defer tx.Rollback()

	acct, err := loadCashAccount(ctx, tx, req.CashAccountID)
	if err != nil {
		return Result{}, err
	}
	if acct.IsActive == 0 {
		return Result{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"حساب صندوق غیرفعال است", req.CashAccountID)
	}

	period, err := fiscal.RequireOpen(ctx, tx, req.FinancialDate)
	if err != nil {
		return Result{}, err
	}

	var allocatedTotal int64
	for _, a := range req.Allocations {
		if a.Amount <= 0 {
			return Result{}, domainerrors.New(domainerrors.CodeValidationFailed,
				"مبلغ تخصیص باید مثبت باشد")
		}
		allocatedTotal += a.Amount
	}
	if allocatedTotal > req.Amount {
		return Result{}, domainerrors.ErrAllocationExceeds("", allocatedTotal, req.Amount)
	}

	txID := ids.New("ct")
	eventType := events.EventTypeCashReceived
	docType := "cash_transaction"
	if !isReceipt {
		eventType = events.EventTypeCashPaid
	}
	ev, err := events.Record(ctx, tx, events.BusinessEvent{
		EventType:        eventType,
		SourceDocumentID: txID,
		SourceDocType:    docType,
		OccurredAt:       time.Now().UTC(),
		FinancialDate:    req.FinancialDate,
		FiscalPeriodID:   period.ID,
		IdempotencyKey:   string(eventType) + ":" + txID,
		ContentHash:      events.HashContent(txID, fmt.Sprint(req.Amount)),
	})
	if err != nil {
		return Result{}, err
	}

	now := time.Now().UTC().UnixMilli()
	txType := "receipt"
	if !isReceipt {
		txType = "payment"
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO cash_transactions
		 (id, business_event_id, cash_account_id, transaction_type, amount, transaction_date,
		  fiscal_period_id, counterparty_contact_id, description, status, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'posted', ?)`,
		txID, ev.EventID, req.CashAccountID, txType, req.Amount, req.FinancialDate,
		period.ID, nullString(req.ContactID), nullString(req.Description), now,
	); err != nil {
		return Result{}, fmt.Errorf("cannot insert cash transaction: %w", err)
	}

	override := map[string]string{"1101": acct.AccountCode}
	var result Result
	result.TransactionID = txID
	result.EventID = ev.EventID

	for i, a := range req.Allocations {
		if isReceipt {
			if err := s.allocateReceivable(ctx, tx, txID, ev.EventID, req, a, acct, override, period.ID, now, i+1); err != nil {
				return Result{}, err
			}
		} else {
			if err := s.allocatePayable(ctx, tx, txID, ev.EventID, req, a, acct, override, period.ID, now, i+1); err != nil {
				return Result{}, err
			}
		}
	}
	result.Allocated = allocatedTotal

	// بخش تخصیص‌نیافته: پیش‌دریافت/پیش‌پرداخت (نه درآمد و نه هزینه)
	if remainder := req.Amount - allocatedTotal; remainder > 0 {
		if req.ContactID == "" {
			return Result{}, domainerrors.New(domainerrors.CodeValidationFailed,
				"دریافت/پرداخت بدون تخصیص نیازمند طرف حساب است")
		}
		prepayEvent := "customer.prepayment"
		if !isReceipt {
			prepayEvent = "supplier.prepayment"
		}
		if _, err := s.acc.Post(ctx, tx, accounting.PostRequest{
			EventID:            ev.EventID,
			EventType:          prepayEvent,
			FinancialDate:      req.FinancialDate,
			PeriodID:           period.ID,
			Description:        "پیش‌دریافت/پیش‌پرداخت " + txID,
			Amounts:            accounting.Amounts{Amount: remainder},
			Override:           override,
			SourceDocumentID:   txID,
			SourceDocumentType: docType,
		}); err != nil {
			return Result{}, err
		}
		result.Unallocated = remainder
		result.PrepaymentID = txID
	}

	// به‌روزرسانی مانده نمایشی صندوق
	delta := req.Amount
	if !isReceipt {
		delta = -req.Amount
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE cash_accounts SET current_balance = current_balance + ?, updated_at = ? WHERE id = ?`,
		delta, now, req.CashAccountID); err != nil {
		return Result{}, fmt.Errorf("cannot update cash account balance: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return Result{}, fmt.Errorf("cannot commit cash transaction: %w", err)
	}
	return result, nil
}

func (s *Service) allocateReceivable(ctx context.Context, tx *sql.Tx, txID, eventID string, req Request,
	a Allocation, acct cashAccount, override map[string]string, periodID string, now int64, line int) error {
	if a.ReceivableID == "" {
		return domainerrors.New(domainerrors.CodeValidationFailed, "شناسه مطالبه در تخصیص الزامی است")
	}
	var balance, original int64
	var status, contactID, sourceDocID string
	err := tx.QueryRowContext(ctx,
		`SELECT balance, original_amount, status, contact_id, source_document_id
		   FROM receivables WHERE id = ?`, a.ReceivableID).
		Scan(&balance, &original, &status, &contactID, &sourceDocID)
	if err == sql.ErrNoRows {
		return domainerrors.NewWithDetail(domainerrors.CodeNotFound, "مطالبه یافت نشد", a.ReceivableID)
	}
	if err != nil {
		return fmt.Errorf("cannot load receivable: %w", err)
	}
	if status == "settled" || status == "written_off" {
		return domainerrors.NewWithDetail(domainerrors.CodeConflict,
			"این مطالبه قبلاً تسویه شده است", a.ReceivableID)
	}
	if a.Amount > balance {
		return domainerrors.ErrAllocationExceeds(a.ReceivableID, a.Amount, balance)
	}
	if req.ContactID != "" && req.ContactID != contactID {
		return domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"طرف حساب تخصیص با تراکنش هم‌خوانی ندارد", a.ReceivableID)
	}

	newAllocated := original - balance + a.Amount
	newBalance := balance - a.Amount
	newStatus := "partial"
	if newBalance == 0 {
		newStatus = "settled"
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE receivables SET allocated_amount = ?, balance = ?, status = ? WHERE id = ?`,
		newAllocated, newBalance, newStatus, a.ReceivableID); err != nil {
		return fmt.Errorf("cannot update receivable: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO receivable_allocations (id, cash_transaction_id, receivable_id, allocated_amount, allocation_date, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		ids.New("ra"), txID, a.ReceivableID, a.Amount, req.FinancialDate, now); err != nil {
		return fmt.Errorf("cannot insert receivable allocation: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO cash_transaction_allocations (id, cash_transaction_id, target_document_id, target_document_type, allocated_amount, created_at)
		 VALUES (?, ?, ?, 'receivable', ?, ?)`,
		ids.New("cta"), txID, sourceDocID, a.Amount, now); err != nil {
		return fmt.Errorf("cannot insert cash allocation: %w", err)
	}

	if _, err := s.acc.Post(ctx, tx, accounting.PostRequest{
		EventID:            eventID,
		EventType:          "cash.received",
		FinancialDate:      req.FinancialDate,
		PeriodID:           periodID,
		Description:        "دریافت از مشتری",
		Amounts:            accounting.Amounts{Amount: a.Amount},
		Override:           override,
		SourceDocumentID:   txID,
		SourceDocumentType: "cash_transaction",
	}); err != nil {
		return err
	}
	return nil
}

func (s *Service) allocatePayable(ctx context.Context, tx *sql.Tx, txID, eventID string, req Request,
	a Allocation, acct cashAccount, override map[string]string, periodID string, now int64, line int) error {
	if a.PayableID == "" {
		return domainerrors.New(domainerrors.CodeValidationFailed, "شناسه بدهی در تخصیص الزامی است")
	}
	var balance, original int64
	var status, contactID, sourceDocID string
	err := tx.QueryRowContext(ctx,
		`SELECT balance, original_amount, status, contact_id, source_document_id
		   FROM payables WHERE id = ?`, a.PayableID).
		Scan(&balance, &original, &status, &contactID, &sourceDocID)
	if err == sql.ErrNoRows {
		return domainerrors.NewWithDetail(domainerrors.CodeNotFound, "بدهی یافت نشد", a.PayableID)
	}
	if err != nil {
		return fmt.Errorf("cannot load payable: %w", err)
	}
	if status == "settled" || status == "written_off" {
		return domainerrors.NewWithDetail(domainerrors.CodeConflict,
			"این بدهی قبلاً تسویه شده است", a.PayableID)
	}
	if a.Amount > balance {
		return domainerrors.ErrAllocationExceeds(a.PayableID, a.Amount, balance)
	}
	if req.ContactID != "" && req.ContactID != contactID {
		return domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"طرف حساب تخصیص با تراکنش هم‌خوانی ندارد", a.PayableID)
	}

	newAllocated := original - balance + a.Amount
	newBalance := balance - a.Amount
	newStatus := "partial"
	if newBalance == 0 {
		newStatus = "settled"
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE payables SET allocated_amount = ?, balance = ?, status = ? WHERE id = ?`,
		newAllocated, newBalance, newStatus, a.PayableID); err != nil {
		return fmt.Errorf("cannot update payable: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO payable_allocations (id, cash_transaction_id, payable_id, allocated_amount, allocation_date, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		ids.New("pa"), txID, a.PayableID, a.Amount, req.FinancialDate, now); err != nil {
		return fmt.Errorf("cannot insert payable allocation: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO cash_transaction_allocations (id, cash_transaction_id, target_document_id, target_document_type, allocated_amount, created_at)
		 VALUES (?, ?, ?, 'payable', ?, ?)`,
		ids.New("cta"), txID, sourceDocID, a.Amount, now); err != nil {
		return fmt.Errorf("cannot insert cash allocation: %w", err)
	}

	if _, err := s.acc.Post(ctx, tx, accounting.PostRequest{
		EventID:            eventID,
		EventType:          "cash.paid",
		FinancialDate:      req.FinancialDate,
		PeriodID:           periodID,
		Description:        "پرداخت به تأمین‌کننده",
		Amounts:            accounting.Amounts{Amount: a.Amount},
		Override:           override,
		SourceDocumentID:   txID,
		SourceDocumentType: "cash_transaction",
	}); err != nil {
		return err
	}
	return nil
}

// RebuildBalances مانده نمایشی صندوق‌ها را از تراکنش‌های ثبت‌شده بازسازی می‌کند
// و تعداد حساب‌های مغایرت‌دار پیش از بازسازی را برمی‌گرداند.
func (s *Service) RebuildBalances(ctx context.Context, tx *sql.Tx) (int, error) {
	const computed = `COALESCE((SELECT SUM(CASE
	        WHEN t.transaction_type IN ('receipt', 'transfer_in', 'pos_settlement') THEN t.amount
	        ELSE -t.amount END)
	      FROM cash_transactions t
	     WHERE t.cash_account_id = cash_accounts.id AND t.status = 'posted'), 0)`

	var mismatches int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM cash_accounts WHERE current_balance <> `+computed).Scan(&mismatches); err != nil {
		return 0, fmt.Errorf("cannot verify cash balances: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE cash_accounts SET current_balance = `+computed+`, updated_at = ?`,
		time.Now().UTC().UnixMilli()); err != nil {
		return 0, fmt.Errorf("cannot rebuild cash balances: %w", err)
	}
	return mismatches, nil
}

func loadCashAccount(ctx context.Context, tx *sql.Tx, id string) (cashAccount, error) {
	var a cashAccount
	err := tx.QueryRowContext(ctx,
		`SELECT id, account_type, account_code, is_active FROM cash_accounts WHERE id = ?`, id).
		Scan(&a.ID, &a.AccountType, &a.AccountCode, &a.IsActive)
	if err == sql.ErrNoRows {
		return cashAccount{}, domainerrors.NewWithDetail(domainerrors.CodeCashAccountNotFound,
			"حساب صندوق یافت نشد", id)
	}
	if err != nil {
		return cashAccount{}, fmt.Errorf("cannot load cash account: %w", err)
	}
	return a, nil
}

func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}
