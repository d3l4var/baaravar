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
	"strings"
	"time"

	"github.com/d3l4var/baaravar/internal/accounting"
	"github.com/d3l4var/baaravar/internal/audit"
	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/core/events"
	"github.com/d3l4var/baaravar/internal/core/idempotency"
	"github.com/d3l4var/baaravar/internal/core/ids"
	"github.com/d3l4var/baaravar/internal/core/money"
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
	IdempotencyKey string
	CashAccountID  string // cash-main | pos-main | ...
	ContactID      string
	Amount         int64
	FinancialDate  string
	Description    string
	Allocations    []Allocation
}

// Result نتیجه تراکنش نقدی
type Result struct {
	TransactionID string `json:"transactionId"`
	EventID       string `json:"eventId"`
	Allocated     int64  `json:"allocated"`
	Unallocated   int64  `json:"unallocated"`
	PrepaymentID  string `json:"prepaymentId"`
}

// Service سرویس صندوق
type Service struct {
	db  *sql.DB
	acc *accounting.Engine
}

// New ایجاد سرویس
func New(db *sql.DB) *Service { return &Service{db: db, acc: accounting.New(db)} }

type cashAccount struct {
	ID             string
	AccountType    string
	AccountCode    string
	IsActive       int
	CurrentBalance int64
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
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Result{}, fmt.Errorf("cannot begin transaction: %w", err)
	}
	defer tx.Rollback()

	result, err := s.postTx(ctx, tx, req, isReceipt)
	if err != nil {
		return Result{}, err
	}
	if err := tx.Commit(); err != nil {
		return Result{}, fmt.Errorf("cannot commit cash transaction: %w", err)
	}
	return result, nil
}

// ReceiveTx دریافت وجه داخل تراکنش موجود. برای تسویهٔ هم‌زمان با فروش
// (دریافت بیش از مبلغ فاکتور برای تسویهٔ بدهی‌های قبلی) استفاده می‌شود تا
// فروش و دریافت در یک تراکنش اتمیک باشند.
func (s *Service) ReceiveTx(ctx context.Context, tx *sql.Tx, req Request) (Result, error) {
	return s.postTx(ctx, tx, req, true)
}

func (s *Service) postTx(ctx context.Context, tx *sql.Tx, req Request, isReceipt bool) (Result, error) {
	opKey := ""
	contentHash := ""
	if req.IdempotencyKey != "" {
		scope := "cash.receipt"
		if !isReceipt {
			scope = "cash.payment"
		}
		opKey = idempotency.Key(scope, req.IdempotencyKey)
		var err error
		contentHash, err = idempotency.Hash(req)
		if err != nil {
			return Result{}, err
		}
		var replay Result
		if found, err := idempotency.Replay(ctx, tx, opKey, contentHash, &replay); err != nil {
			return Result{}, err
		} else if found {
			return replay, nil
		}
	}
	if req.Amount <= 0 {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed, "مبلغ تراکنش باید مثبت باشد")
	}
	if req.FinancialDate == "" {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed, "تاریخ مالی الزامی است")
	}
	if req.CashAccountID == "" {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed, "حساب صندوق الزامی است")
	}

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
		var addErr error
		allocatedTotal, addErr = money.AddInt64(allocatedTotal, a.Amount)
		if addErr != nil {
			return Result{}, domainerrors.New(domainerrors.CodeValidationFailed,
				"مجموع تخصیص‌ها از محدوده مجاز بیشتر است")
		}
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
	eventKey := string(eventType) + ":" + txID
	if opKey != "" {
		eventKey = opKey
	}
	eventHash := events.HashContent(txID, fmt.Sprint(req.Amount))
	if contentHash != "" {
		eventHash = contentHash
	}
	ev, err := events.Record(ctx, tx, events.BusinessEvent{
		EventType:        eventType,
		SourceDocumentID: txID,
		SourceDocType:    docType,
		OccurredAt:       time.Now().UTC(),
		FinancialDate:    req.FinancialDate,
		FiscalPeriodID:   period.ID,
		IdempotencyKey:   eventKey,
		ContentHash:      eventHash,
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
	if err := audit.Record(ctx, tx, audit.Entry{
		Action: "create", EntityType: "cash_transaction", EntityID: txID,
		Reason: req.Description,
	}); err != nil {
		return Result{}, err
	}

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
			Dimensions:         map[string]string{"contact": req.ContactID},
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
	if err := idempotency.Complete(ctx, tx, opKey, result); err != nil {
		return Result{}, err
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

// TransferRequest درخواست انتقال بین دو حساب نقدی (صندوق، بانک، کارت‌خوان)
type TransferRequest struct {
	IdempotencyKey string
	FromAccountID  string
	ToAccountID    string
	Amount         int64
	FinancialDate  string
	Description    string
}

// POSSettlementRequest درخواست تسویه کارت‌خوان به بانک
type POSSettlementRequest struct {
	IdempotencyKey string
	POSAccountID   string
	BankAccountID  string
	Amount         int64 // مبلغ واریزشده به بانک
	Fee            int64 // کارمزد بانکی
	FinancialDate  string
	Description    string
}

// Transfer مبلغی را بین دو حساب نقدی جابه‌جا می‌کند (بدون اثر درآمد/هزینه).
func (s *Service) Transfer(ctx context.Context, req TransferRequest) (Result, error) {
	if req.FromAccountID == req.ToAccountID {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"حساب مبدأ و مقصد باید متفاوت باشند")
	}
	return s.move(ctx, moveRequest{
		scope:          "cash.transfer",
		idempotencyKey: req.IdempotencyKey,
		fromID:         req.FromAccountID,
		toID:           req.ToAccountID,
		moveAmount:     req.Amount,
		creditAmount:   req.Amount,
		eventAmount:    req.Amount,
		eventType:      "cash.transfer",
		overrideCodes:  map[string]string{"1101": "to", "1102": "from"},
		financialDate:  req.FinancialDate,
		description:    req.Description,
	})
}

// SettlePOS واریز کارت‌خوان به بانک را با کسر کارمزد ثبت می‌کند.
// کارمزد هزینه مالی است و «وجوه در راه کارت‌خوان» به‌طور کامل تسویه می‌شود.
func (s *Service) SettlePOS(ctx context.Context, req POSSettlementRequest) (Result, error) {
	if req.Amount <= 0 {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed, "مبلغ واریز باید مثبت باشد")
	}
	if req.Fee < 0 {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed, "کارمزد نمی‌تواند منفی باشد")
	}
	moveAmount, err := money.AddInt64(req.Amount, req.Fee)
	if err != nil {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed, "مجموع مبلغ تسویه و کارمزد از محدوده مجاز بیشتر است")
	}
	return s.move(ctx, moveRequest{
		scope:          "pos.settlement",
		idempotencyKey: req.IdempotencyKey,
		fromID:         req.POSAccountID,
		toID:           req.BankAccountID,
		fromType:       "pos",
		toType:         "bank",
		moveAmount:     moveAmount,
		creditAmount:   req.Amount,
		eventAmount:    req.Amount,
		fee:            req.Fee,
		eventType:      "pos.settlement",
		overrideCodes:  map[string]string{"1103": "from", "1104": "to"},
		financialDate:  req.FinancialDate,
		description:    req.Description,
	})
}

type moveRequest struct {
	scope          string
	idempotencyKey string
	fromID         string
	toID           string
	fromType       string
	toType         string
	moveAmount     int64 // کاهش از حساب مبدأ (شامل کارمزد)
	creditAmount   int64 // افزایش در حساب مقصد
	eventAmount    int64
	fee            int64
	eventType      string
	overrideCodes  map[string]string // کد قاعده → "from" | "to"
	financialDate  string
	description    string
}

func (s *Service) move(ctx context.Context, req moveRequest) (Result, error) {
	if req.moveAmount <= 0 || req.creditAmount <= 0 {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed, "مبلغ انتقال باید مثبت باشد")
	}
	if req.financialDate == "" {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed, "تاریخ مالی الزامی است")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Result{}, fmt.Errorf("cannot begin transaction: %w", err)
	}
	defer tx.Rollback()

	opKey := ""
	contentHash := ""
	if req.idempotencyKey != "" {
		opKey = idempotency.Key(req.scope, req.idempotencyKey)
		// moveRequest فیلدهای صادرشده ندارد؛ برای هش پایدار باید یک ساختار
		// صریح با فیلدهای صادرشده هش شود، وگرنه همهٔ انتقال‌ها هش یکسان «{}»
		// می‌گیرند و تشخیص تغییر محتوای درخواست از کار می‌افتد.
		contentHash, err = idempotency.Hash(struct {
			Scope         string `json:"scope"`
			FromID        string `json:"fromId"`
			ToID          string `json:"toId"`
			MoveAmount    int64  `json:"moveAmount"`
			CreditAmount  int64  `json:"creditAmount"`
			EventAmount   int64  `json:"eventAmount"`
			Fee           int64  `json:"fee"`
			EventType     string `json:"eventType"`
			FinancialDate string `json:"financialDate"`
			Description   string `json:"description"`
		}{
			Scope: req.scope, FromID: req.fromID, ToID: req.toID,
			MoveAmount: req.moveAmount, CreditAmount: req.creditAmount,
			EventAmount: req.eventAmount, Fee: req.fee, EventType: req.eventType,
			FinancialDate: req.financialDate, Description: req.description,
		})
		if err != nil {
			return Result{}, err
		}
		var replay Result
		if found, err := idempotency.Replay(ctx, tx, opKey, contentHash, &replay); err != nil {
			return Result{}, err
		} else if found {
			return replay, nil
		}
	}

	from, err := loadCashAccount(ctx, tx, req.fromID)
	if err != nil {
		return Result{}, err
	}
	to, err := loadCashAccount(ctx, tx, req.toID)
	if err != nil {
		return Result{}, err
	}
	if from.IsActive == 0 || to.IsActive == 0 {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed, "یکی از حساب‌ها غیرفعال است")
	}
	// صندوق نقدی و کارت‌خوان نمی‌توانند منفی شوند؛ حساب بانکی می‌تواند
	// (اضافه‌برداشت) و در گزارش بانک دیده می‌شود.
	if from.AccountType != "bank" && from.CurrentBalance < req.moveAmount {
		return Result{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"موجودی حساب مبدأ برای این عملیات کافی نیست",
			fmt.Sprintf("موجودی: %d، مبلغ: %d", from.CurrentBalance, req.moveAmount))
	}
	if req.fromType != "" && from.AccountType != req.fromType {
		return Result{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"نوع حساب مبدأ با این عملیات هم‌خوانی ندارد", from.AccountType)
	}
	if req.toType != "" && to.AccountType != req.toType {
		return Result{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"نوع حساب مقصد با این عملیات هم‌خوانی ندارد", to.AccountType)
	}

	period, err := fiscal.RequireOpen(ctx, tx, req.financialDate)
	if err != nil {
		return Result{}, err
	}

	override := make(map[string]string, len(req.overrideCodes))
	for code, side := range req.overrideCodes {
		if side == "from" {
			override[code] = from.AccountCode
		} else {
			override[code] = to.AccountCode
		}
	}

	moveID := ids.New("ct")
	// نوع رویداد باید با نوع عملیات هم‌خوان باشد (انتقال/تسویه کارت‌خوان)،
	// نه همیشه cash.received؛ در غیر این صورت business_events با
	// journal_entries.source_event_type ناسازگار می‌شود.
	eventKey := req.eventType + ":" + moveID
	if opKey != "" {
		eventKey = opKey
	}
	eventHash := events.HashContent(moveID, fmt.Sprint(req.moveAmount), fmt.Sprint(req.creditAmount))
	if contentHash != "" {
		eventHash = contentHash
	}
	ev, err := events.Record(ctx, tx, events.BusinessEvent{
		EventType:        events.EventType(req.eventType),
		SourceDocumentID: moveID,
		SourceDocType:    "cash_transaction",
		OccurredAt:       time.Now().UTC(),
		FinancialDate:    req.financialDate,
		FiscalPeriodID:   period.ID,
		IdempotencyKey:   eventKey,
		ContentHash:      eventHash,
	})
	if err != nil {
		return Result{}, err
	}

	now := time.Now().UTC().UnixMilli()
	insertTx := func(accountID, txType string, amount int64) error {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO cash_transactions
			 (id, business_event_id, cash_account_id, transaction_type, amount, transaction_date,
			  fiscal_period_id, description, status, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'posted', ?)`,
			ids.New("ct"), ev.EventID, accountID, txType, amount, req.financialDate,
			period.ID, nullString(req.description), now); err != nil {
			return fmt.Errorf("cannot insert cash transaction: %w", err)
		}
		return nil
	}
	if err := insertTx(from.ID, "transfer_out", req.moveAmount); err != nil {
		return Result{}, err
	}
	if err := insertTx(to.ID, "transfer_in", req.creditAmount); err != nil {
		return Result{}, err
	}

	if _, err := s.acc.Post(ctx, tx, accounting.PostRequest{
		EventID:            ev.EventID,
		EventType:          req.eventType,
		FinancialDate:      req.financialDate,
		PeriodID:           period.ID,
		Description:        req.description,
		Amounts:            accounting.Amounts{Amount: req.eventAmount, Cost: req.fee, Subtotal: req.moveAmount},
		Override:           override,
		SourceDocumentID:   moveID,
		SourceDocumentType: "cash_transaction",
	}); err != nil {
		return Result{}, err
	}

	if _, err := tx.ExecContext(ctx,
		`UPDATE cash_accounts SET current_balance = current_balance - ?, updated_at = ? WHERE id = ?`,
		req.moveAmount, now, from.ID); err != nil {
		return Result{}, fmt.Errorf("cannot update source cash account: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE cash_accounts SET current_balance = current_balance + ?, updated_at = ? WHERE id = ?`,
		req.creditAmount, now, to.ID); err != nil {
		return Result{}, fmt.Errorf("cannot update destination cash account: %w", err)
	}

	result := Result{TransactionID: moveID, EventID: ev.EventID, Allocated: req.creditAmount}
	if err := idempotency.Complete(ctx, tx, opKey, result); err != nil {
		return Result{}, err
	}
	if err := tx.Commit(); err != nil {
		return Result{}, fmt.Errorf("cannot commit transfer: %w", err)
	}
	return result, nil
}

// Account صندوق یا حساب بانکی با مانده جاری
type Account struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Type      string `json:"type"` // cash | pos | bank
	Code      string `json:"accountCode"`
	Balance   int64  `json:"balance"`
	IsActive  bool   `json:"isActive"`
	AccountNo string `json:"accountNo,omitempty"`
	BankName  string `json:"bankName,omitempty"`
	Branch    string `json:"branch,omitempty"`
	IBAN      string `json:"iban,omitempty"`
	CardNo    string `json:"cardNo,omitempty"`
	Notes     string `json:"notes,omitempty"`
}

// Accounts فهرست صندوق‌ها و حساب‌های بانکی را با مانده برمی‌گرداند.
func (s *Service) Accounts(ctx context.Context) ([]Account, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, account_type, account_code, current_balance, is_active,
		        COALESCE(account_no,''), COALESCE(bank_name,''), COALESCE(branch,''),
		        COALESCE(iban,''), COALESCE(card_no,''), COALESCE(notes,'')
		   FROM cash_accounts ORDER BY account_type, name`)
	if err != nil {
		return nil, fmt.Errorf("cannot list cash accounts: %w", err)
	}
	defer rows.Close()

	out := []Account{}
	for rows.Next() {
		var a Account
		var active int
		if err := rows.Scan(&a.ID, &a.Name, &a.Type, &a.Code, &a.Balance, &active,
			&a.AccountNo, &a.BankName, &a.Branch, &a.IBAN, &a.CardNo, &a.Notes); err != nil {
			return nil, fmt.Errorf("cannot scan cash account: %w", err)
		}
		a.IsActive = active == 1
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// RebuildBalances مانده نمایشی صندوق‌ها را از تراکنش‌های ثبت‌شده بازسازی می‌کند
// و تعداد حساب‌های مغایرت‌دار پیش از بازسازی را برمی‌گرداند.
func (s *Service) RebuildBalances(ctx context.Context, tx *sql.Tx) (int, error) {
	const computed = `COALESCE((SELECT SUM(CASE
	        WHEN t.transaction_type IN ('receipt', 'transfer_in', 'pos_settlement') THEN t.amount
	        WHEN t.transaction_type = 'adjustment'
	             AND e.event_type = 'cash.adjustment_increase' THEN t.amount
	        ELSE -t.amount END)
	      FROM cash_transactions t
	      LEFT JOIN business_events e ON e.id = t.business_event_id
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
		`SELECT id, account_type, account_code, is_active, current_balance
		   FROM cash_accounts WHERE id = ?`, id).
		Scan(&a.ID, &a.AccountType, &a.AccountCode, &a.IsActive, &a.CurrentBalance)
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

// AccountRequest درخواست ایجاد/ویرایش حساب صندوق یا بانک
type AccountRequest struct {
	Name        string
	AccountType string // cash | pos | bank
	IsActive    *bool
	AccountNo   string
	BankName    string
	Branch      string
	IBAN        string
	CardNo      string
	Notes       string
}

// ledgerCodeFor نوع حساب را به کد حساب دفتر کل نگاشت می‌کند. گزارش‌ها
// (جریان نقدی، ترازنامه) روی همین سه کد محاسبه می‌شوند، پس حساب جدید
// نباید کد تازه بسازد.
func ledgerCodeFor(t string) (string, error) {
	switch t {
	case "cash":
		return "1101", nil
	case "pos":
		return "1103", nil
	case "bank":
		return "1104", nil
	}
	return "", domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
		"نوع حساب نامعتبر است", t)
}

// CreateAccount حساب صندوق/بانک جدید می‌سازد. هر حساب صندوق یک حساب دفتر کل
// اختصاصی زیر «نقد و بانک» (1100) می‌گیرد تا کد حساب یکتا بماند و مانده‌ها
// با هم قاطی نشوند؛ گزارش‌ها کدها را از همین جدول می‌خوانند.
func (s *Service) CreateAccount(ctx context.Context, req AccountRequest) (Account, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return Account{}, domainerrors.New(domainerrors.CodeValidationFailed, "نام حساب الزامی است")
	}
	if _, err := ledgerCodeFor(req.AccountType); err != nil {
		return Account{}, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Account{}, fmt.Errorf("cannot begin transaction: %w", err)
	}
	defer tx.Rollback()

	// کد بعدی زیر 1100: بزرگ‌ترین کد چهاررقمی 11xx + ۱
	var nextCode string
	if err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(CAST(code AS INTEGER)), 1104) + 1
		   FROM accounts WHERE code GLOB '11[0-9][0-9]'`).Scan(&nextCode); err != nil {
		return Account{}, fmt.Errorf("cannot compute ledger code: %w", err)
	}
	var parentID string
	if err := tx.QueryRowContext(ctx, `SELECT id FROM accounts WHERE code = '1100'`).Scan(&parentID); err != nil {
		return Account{}, fmt.Errorf("cannot resolve parent account 1100: %w", err)
	}

	ledgerID := ids.New("acc")
	now := time.Now().UTC().UnixMilli()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO accounts
		 (id, code, name, parent_id, level, nature, account_type, is_control, is_system,
		  requires_contact, requires_product, is_active, effective_from, version, created_at, updated_at)
		 VALUES (?, ?, ?, ?, 3, 'debit', 'asset', 0, 0, 0, 0, 1, '2026-01-01', 1, ?, ?)`,
		ledgerID, nextCode, name, parentID, now, now); err != nil {
		return Account{}, fmt.Errorf("cannot insert ledger account: %w", err)
	}

	id := ids.New("cash")
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO cash_accounts
		 (id, name, account_type, linked_account_id, account_code, is_active, current_balance,
		  account_no, bank_name, branch, iban, card_no, notes, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, 1, 0, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, name, req.AccountType, ledgerID, nextCode,
		nullString(req.AccountNo), nullString(req.BankName), nullString(req.Branch),
		nullString(req.IBAN), nullString(req.CardNo), nullString(req.Notes), now, now); err != nil {
		return Account{}, fmt.Errorf("cannot insert cash account: %w", err)
	}
	if err := audit.Record(ctx, tx, audit.Entry{
		Action: "create", EntityType: "cash_account", EntityID: id, Reason: name,
	}); err != nil {
		return Account{}, err
	}
	if err := tx.Commit(); err != nil {
		return Account{}, fmt.Errorf("cannot commit cash account: %w", err)
	}
	return s.accountByID(ctx, id)
}

// UpdateAccount نام/نوع/فعال‌بودن حساب را تغییر می‌دهد. نوع حساب برچسب است و
// کد دفتر کل را عوض نمی‌کند (هر حساب کد یکتای خودش را دارد).
func (s *Service) UpdateAccount(ctx context.Context, id string, req AccountRequest) (Account, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Account{}, fmt.Errorf("cannot begin transaction: %w", err)
	}
	defer tx.Rollback()

	var exists int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM cash_accounts WHERE id = ?`, id).Scan(&exists); err != nil {
		return Account{}, fmt.Errorf("cannot load cash account: %w", err)
	}
	if exists == 0 {
		return Account{}, domainerrors.NewWithDetail(domainerrors.CodeNotFound, "حساب یافت نشد", id)
	}

	sets := []string{}
	args := []any{}
	if name := strings.TrimSpace(req.Name); name != "" {
		sets = append(sets, "name = ?")
		args = append(args, name)
	}
	if req.AccountType != "" {
		if _, err := ledgerCodeFor(req.AccountType); err != nil {
			return Account{}, err
		}
		sets = append(sets, "account_type = ?")
		args = append(args, req.AccountType)
	}
	for _, f := range []struct {
		col string
		val string
	}{
		{"account_no", req.AccountNo}, {"bank_name", req.BankName}, {"branch", req.Branch},
		{"iban", req.IBAN}, {"card_no", req.CardNo}, {"notes", req.Notes},
	} {
		if f.val != "" {
			sets = append(sets, f.col+" = ?")
			args = append(args, nullString(f.val))
		}
	}
	if req.IsActive != nil {
		active := 0
		if *req.IsActive {
			active = 1
		}
		sets = append(sets, "is_active = ?")
		args = append(args, active)
	}
	if len(sets) == 0 {
		return s.accountByID(ctx, id)
	}
	sets = append(sets, "updated_at = ?")
	args = append(args, time.Now().UTC().UnixMilli(), id)
	if _, err := tx.ExecContext(ctx,
		"UPDATE cash_accounts SET "+strings.Join(sets, ", ")+" WHERE id = ?", args...); err != nil {
		return Account{}, fmt.Errorf("cannot update cash account: %w", err)
	}
	if err := audit.Record(ctx, tx, audit.Entry{
		Action: "update", EntityType: "cash_account", EntityID: id,
	}); err != nil {
		return Account{}, err
	}
	if err := tx.Commit(); err != nil {
		return Account{}, fmt.Errorf("cannot commit cash account: %w", err)
	}
	return s.accountByID(ctx, id)
}

// AdjustRequest درخواست تعدیل دستی مانده حساب
type AdjustRequest struct {
	IdempotencyKey string
	ActualBalance  int64
	Reason         string
	FinancialDate  string
}

// AdjustBalance مانده واقعی حساب را ثبت می‌کند: اختلاف با مانده دفتری به‌صورت
// سند تعدیل (افزایش → سایر درآمدها، کاهش → سایر هزینه‌ها) در همان تراکنش
// ثبت می‌شود و مانده نمایشی به عدد واقعی می‌رسد. تغییر مستقیم عدد ممنوع است
// تا دفتر کل و مانده هم‌خوان بمانند.
func (s *Service) AdjustBalance(ctx context.Context, id string, req AdjustRequest) (Account, error) {
	if strings.TrimSpace(req.IdempotencyKey) == "" {
		return Account{}, domainerrors.New(domainerrors.CodeValidationFailed, "کلید Idempotency-Key برای تعدیل صندوق الزامی است")
	}
	if req.FinancialDate == "" {
		return Account{}, domainerrors.New(domainerrors.CodeValidationFailed, "تاریخ تعدیل الزامی است")
	}
	if req.ActualBalance < 0 {
		return Account{}, domainerrors.New(domainerrors.CodeValidationFailed, "مانده واقعی نمی‌تواند منفی باشد")
	}
	opKey := idempotency.Key("cash.adjust", strings.TrimSpace(req.IdempotencyKey))
	contentHash, err := idempotency.Hash(struct {
		AccountID string
		Request   AdjustRequest
	}{id, req})
	if err != nil {
		return Account{}, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Account{}, fmt.Errorf("cannot begin transaction: %w", err)
	}
	defer tx.Rollback()

	var replay Account
	if found, err := idempotency.Replay(ctx, tx, opKey, contentHash, &replay); err != nil {
		return Account{}, err
	} else if found {
		return replay, nil
	}

	var current int64
	var code string
	if err := tx.QueryRowContext(ctx,
		`SELECT current_balance, account_code FROM cash_accounts WHERE id = ?`, id).
		Scan(&current, &code); err != nil {
		if err == sql.ErrNoRows {
			return Account{}, domainerrors.NewWithDetail(domainerrors.CodeNotFound, "حساب یافت نشد", id)
		}
		return Account{}, fmt.Errorf("cannot load cash account: %w", err)
	}
	diffValue, err := money.Money(req.ActualBalance).Sub(money.Money(current))
	if err != nil {
		return Account{}, fmt.Errorf("cash adjustment difference overflow: %w", err)
	}
	diff, err := diffValue.AbsChecked()
	if err != nil {
		return Account{}, fmt.Errorf("cash adjustment amount overflow: %w", err)
	}
	now := time.Now().UTC().UnixMilli()
	if diffValue != 0 {
		period, err := fiscal.RequireOpen(ctx, tx, req.FinancialDate)
		if err != nil {
			return Account{}, err
		}
		eventType := events.EventTypeCashAdjustIncrease
		if diffValue < 0 {
			eventType = events.EventTypeCashAdjustDecrease
		}
		amount := int64(diff)

		txID := ids.New("ct")
		ev, err := events.Record(ctx, tx, events.BusinessEvent{
			EventType:        eventType,
			SourceDocumentID: txID,
			SourceDocType:    "cash_transaction",
			OccurredAt:       time.Now().UTC(),
			FinancialDate:    req.FinancialDate,
			FiscalPeriodID:   period.ID,
			IdempotencyKey:   opKey,
			ContentHash:      contentHash,
		})
		if err != nil {
			return Account{}, err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO cash_transactions
			 (id, business_event_id, cash_account_id, transaction_type, amount, transaction_date,
			  fiscal_period_id, description, status, created_at)
			 VALUES (?, ?, ?, 'adjustment', ?, ?, ?, ?, 'posted', ?)`,
			txID, ev.EventID, id, amount, req.FinancialDate, period.ID,
			nullString("تعدیل مانده: "+req.Reason), now); err != nil {
			return Account{}, fmt.Errorf("cannot insert adjustment: %w", err)
		}
		if _, err := s.acc.Post(ctx, tx, accounting.PostRequest{
			EventID:            ev.EventID,
			EventType:          string(eventType),
			FinancialDate:      req.FinancialDate,
			PeriodID:           period.ID,
			Description:        "تعدیل مانده حساب",
			Amounts:            accounting.Amounts{Amount: amount},
			Override:           map[string]string{"1101": code},
			SourceDocumentID:   txID,
			SourceDocumentType: "cash_transaction",
		}); err != nil {
			return Account{}, err
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE cash_accounts SET current_balance = ?, updated_at = ? WHERE id = ?`,
			req.ActualBalance, now, id); err != nil {
			return Account{}, fmt.Errorf("cannot update balance: %w", err)
		}
		if err := audit.Record(ctx, tx, audit.Entry{
			Action: "update", EntityType: "cash_account", EntityID: id, Reason: req.Reason,
		}); err != nil {
			return Account{}, err
		}
	}

	account, err := accountByIDTx(ctx, tx, id)
	if err != nil {
		return Account{}, err
	}
	if diffValue == 0 {
		if err := idempotency.Begin(ctx, tx, opKey, contentHash); err != nil {
			return Account{}, err
		}
	}
	if err := idempotency.Complete(ctx, tx, opKey, account); err != nil {
		return Account{}, err
	}
	if err := tx.Commit(); err != nil {
		return Account{}, fmt.Errorf("cannot commit adjustment: %w", err)
	}
	return account, nil
}

// DeactivateAccount حساب را غیرفعال می‌کند؛ همیشه مجاز است (اسناد گذشته
// دست‌نخورده می‌مانند) و حساب را می‌توان دوباره فعال کرد.
func (s *Service) DeactivateAccount(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE cash_accounts SET is_active = 0, updated_at = ? WHERE id = ? AND is_active = 1`,
		time.Now().UTC().UnixMilli(), id)
	if err != nil {
		return fmt.Errorf("cannot deactivate cash account: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domainerrors.NewWithDetail(domainerrors.CodeNotFound, "حساب یافت نشد", id)
	}
	return nil
}

// DeleteAccount حساب را برای همیشه حذف می‌کند؛ فقط حساب بدون مانده و بدون
// تراکنش مجاز است تا اسناد گذشته بی‌مرجع نشوند.
func (s *Service) DeleteAccount(ctx context.Context, id string) error {
	var balance int64
	if err := s.db.QueryRowContext(ctx,
		`SELECT current_balance FROM cash_accounts WHERE id = ?`, id).Scan(&balance); err != nil {
		if err == sql.ErrNoRows {
			return domainerrors.NewWithDetail(domainerrors.CodeNotFound, "حساب یافت نشد", id)
		}
		return fmt.Errorf("cannot load cash account: %w", err)
	}
	if balance != 0 {
		return domainerrors.New(domainerrors.CodeConflict,
			"حساب دارای مانده است؛ ابتدا مانده را به حساب دیگری منتقل کنید")
	}
	var txCount int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM cash_transactions WHERE cash_account_id = ?`, id).Scan(&txCount); err != nil {
		return fmt.Errorf("cannot count cash transactions: %w", err)
	}
	if txCount > 0 {
		return domainerrors.New(domainerrors.CodeConflict,
			"این حساب سابقه تراکنش دارد و فقط می‌تواند غیرفعال شود")
	}
	var ledgerID sql.NullString
	if err := s.db.QueryRowContext(ctx,
		`SELECT linked_account_id FROM cash_accounts WHERE id = ?`, id).Scan(&ledgerID); err != nil {
		if err == sql.ErrNoRows {
			return domainerrors.NewWithDetail(domainerrors.CodeNotFound, "حساب یافت نشد", id)
		}
		return fmt.Errorf("cannot load cash account: %w", err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("cannot begin transaction: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM cash_accounts WHERE id = ?`, id); err != nil {
		return fmt.Errorf("cannot delete cash account: %w", err)
	}
	// حساب دفتر کلِ اختصاصی هم پاک می‌شود (اگر سندی به آن ارجاع نداشته باشد)
	if ledgerID.Valid && ledgerID.String != "" {
		if _, err := tx.ExecContext(ctx, `DELETE FROM accounts WHERE id = ?`, ledgerID.String); err != nil {
			return fmt.Errorf("cannot delete ledger account: %w", err)
		}
	}
	if err := audit.Record(ctx, tx, audit.Entry{
		Action: "delete", EntityType: "cash_account", EntityID: id,
	}); err != nil {
		return err
	}
	return tx.Commit()
}

func accountByIDTx(ctx context.Context, tx *sql.Tx, id string) (Account, error) {
	var a Account
	var active int
	if err := tx.QueryRowContext(ctx,
		`SELECT id, name, account_code, account_type, is_active, current_balance,
		        COALESCE(account_no,''), COALESCE(bank_name,''), COALESCE(branch,''),
		        COALESCE(iban,''), COALESCE(card_no,''), COALESCE(notes,'')
		   FROM cash_accounts WHERE id = ?`, id).
		Scan(&a.ID, &a.Name, &a.Code, &a.Type, &active, &a.Balance,
			&a.AccountNo, &a.BankName, &a.Branch, &a.IBAN, &a.CardNo, &a.Notes); err != nil {
		if err == sql.ErrNoRows {
			return Account{}, domainerrors.NewWithDetail(domainerrors.CodeNotFound, "حساب یافت نشد", id)
		}
		return Account{}, fmt.Errorf("cannot load cash account: %w", err)
	}
	a.IsActive = active == 1
	return a, nil
}

func (s *Service) accountByID(ctx context.Context, id string) (Account, error) {
	var a Account
	var active int
	if err := s.db.QueryRowContext(ctx,
		`SELECT id, name, account_code, account_type, is_active, current_balance,
		        COALESCE(account_no,''), COALESCE(bank_name,''), COALESCE(branch,''),
		        COALESCE(iban,''), COALESCE(card_no,''), COALESCE(notes,'')
		   FROM cash_accounts WHERE id = ?`, id).
		Scan(&a.ID, &a.Name, &a.Code, &a.Type, &active, &a.Balance,
			&a.AccountNo, &a.BankName, &a.Branch, &a.IBAN, &a.CardNo, &a.Notes); err != nil {
		if err == sql.ErrNoRows {
			return Account{}, domainerrors.NewWithDetail(domainerrors.CodeNotFound, "حساب یافت نشد", id)
		}
		return Account{}, fmt.Errorf("cannot load cash account: %w", err)
	}
	a.IsActive = active == 1
	return a, nil
}

// CashMovement اثر نقدی یک عملیات خارج از ماژول صندوق (فروش نقدی/دریافت هم‌زمان،
// برگشت وجه، پرداخت خرید، وصول یا تسویه چک) را توصیف می‌کند.
type CashMovement struct {
	EventID       string
	AccountCode   string // کد حساب دفتر کل که وجه به آن خورده است (مثلاً 1101)
	IsReceipt     bool
	Amount        int64
	FinancialDate string
	PeriodID      string
	ContactID     string
	Description   string
}

// RecordCashMovement اثر نقدی را در دفتر صندوق (cash_transactions) و ماندهٔ نمایشی
// حساب صندوق ثبت می‌کند تا ماندهٔ نمایش‌داده‌شده با دفتر کل هم‌خوان بماند.
// باید در همان تراکنش عملیات مالی فراخوانی شود. اگر حسابی با کد داده‌شده وجود
// نداشته باشد، بدون خطا نادیده گرفته می‌شود (دفتر کل همچنان ثبت شده است).
func RecordCashMovement(ctx context.Context, tx *sql.Tx, m CashMovement) error {
	if m.Amount <= 0 {
		return nil
	}
	var accountID string
	err := tx.QueryRowContext(ctx,
		`SELECT id FROM cash_accounts WHERE account_code = ? AND is_active = 1
		  ORDER BY CASE WHEN id = 'cash-main' THEN 0 ELSE 1 END, id LIMIT 1`,
		m.AccountCode).Scan(&accountID)
	if err == sql.ErrNoRows {
		return domainerrors.NewWithDetail(domainerrors.CodeCashAccountNotFound,
			"حساب صندوق فعال برای ثبت گردش یافت نشد", m.AccountCode)
	}
	if err != nil {
		return fmt.Errorf("cannot load cash account for movement: %w", err)
	}
	txType := "receipt"
	delta := m.Amount
	if !m.IsReceipt {
		txType = "payment"
		delta = -m.Amount
	}
	now := time.Now().UTC().UnixMilli()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO cash_transactions
		 (id, business_event_id, cash_account_id, transaction_type, amount, transaction_date,
		  fiscal_period_id, counterparty_contact_id, description, status, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'posted', ?)`,
		ids.New("ct"), m.EventID, accountID, txType, m.Amount, m.FinancialDate, m.PeriodID,
		nullString(m.ContactID), nullString(m.Description), now); err != nil {
		return fmt.Errorf("cannot insert cash transaction: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE cash_accounts SET current_balance = current_balance + ?, updated_at = ? WHERE id = ?`,
		delta, now, accountID); err != nil {
		return fmt.Errorf("cannot update cash account balance: %w", err)
	}
	return nil
}
