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
	"github.com/d3l4var/baaravar/internal/audit"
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

// TransferRequest درخواست انتقال بین دو حساب نقدی (صندوق، بانک، کارت‌خوان)
type TransferRequest struct {
	FromAccountID string
	ToAccountID   string
	Amount        int64
	FinancialDate string
	Description   string
}

// POSSettlementRequest درخواست تسویه کارت‌خوان به بانک
type POSSettlementRequest struct {
	POSAccountID  string
	BankAccountID string
	Amount        int64 // مبلغ واریزشده به بانک
	Fee           int64 // کارمزد بانکی
	FinancialDate string
	Description   string
}

// Transfer مبلغی را بین دو حساب نقدی جابه‌جا می‌کند (بدون اثر درآمد/هزینه).
func (s *Service) Transfer(ctx context.Context, req TransferRequest) (Result, error) {
	if req.FromAccountID == req.ToAccountID {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"حساب مبدأ و مقصد باید متفاوت باشند")
	}
	return s.move(ctx, moveRequest{
		fromID:        req.FromAccountID,
		toID:          req.ToAccountID,
		moveAmount:    req.Amount,
		creditAmount:  req.Amount,
		eventAmount:   req.Amount,
		eventType:     "cash.transfer",
		overrideCodes: map[string]string{"1101": "to", "1102": "from"},
		financialDate: req.FinancialDate,
		description:   req.Description,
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
	return s.move(ctx, moveRequest{
		fromID:        req.POSAccountID,
		toID:          req.BankAccountID,
		fromType:      "pos",
		toType:        "bank",
		moveAmount:    req.Amount + req.Fee,
		creditAmount:  req.Amount,
		eventAmount:   req.Amount,
		fee:           req.Fee,
		eventType:     "pos.settlement",
		overrideCodes: map[string]string{"1103": "from", "1104": "to"},
		financialDate: req.FinancialDate,
		description:   req.Description,
	})
}

type moveRequest struct {
	fromID        string
	toID          string
	fromType      string
	toType        string
	moveAmount    int64 // کاهش از حساب مبدأ (شامل کارمزد)
	creditAmount  int64 // افزایش در حساب مقصد
	eventAmount   int64
	fee           int64
	eventType     string
	overrideCodes map[string]string // کد قاعده → "from" | "to"
	financialDate string
	description   string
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
	ev, err := events.Record(ctx, tx, events.BusinessEvent{
		EventType:        events.EventType(req.eventType),
		SourceDocumentID: moveID,
		SourceDocType:    "cash_transaction",
		OccurredAt:       time.Now().UTC(),
		FinancialDate:    req.financialDate,
		FiscalPeriodID:   period.ID,
		IdempotencyKey:   req.eventType + ":" + moveID,
		ContentHash:      events.HashContent(moveID, fmt.Sprint(req.moveAmount), fmt.Sprint(req.creditAmount)),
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

	if err := tx.Commit(); err != nil {
		return Result{}, fmt.Errorf("cannot commit transfer: %w", err)
	}
	return Result{TransactionID: moveID, EventID: ev.EventID, Allocated: req.creditAmount}, nil
}

// Account صندوق یا حساب بانکی با مانده جاری
type Account struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Type     string `json:"type"` // cash | pos | bank
	Code     string `json:"accountCode"`
	Balance  int64  `json:"balance"`
	IsActive bool   `json:"isActive"`
}

// Accounts فهرست صندوق‌ها و حساب‌های بانکی را با مانده برمی‌گرداند.
func (s *Service) Accounts(ctx context.Context) ([]Account, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, account_type, account_code, current_balance, is_active
		   FROM cash_accounts ORDER BY account_type, name`)
	if err != nil {
		return nil, fmt.Errorf("cannot list cash accounts: %w", err)
	}
	defer rows.Close()

	out := []Account{}
	for rows.Next() {
		var a Account
		var active int
		if err := rows.Scan(&a.ID, &a.Name, &a.Type, &a.Code, &a.Balance, &active); err != nil {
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
