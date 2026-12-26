// Package expenses — هزینه‌های جاری فروشگاه
//
// هر هزینه در یک تراکنش: سند حسابداری (بدهکار حساب هزینه / بستانکار صندوق)،
// تراکنش صندوق، کاهش مانده صندوق و ثبت ردیف هزینه.
package expenses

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
	"github.com/d3l4var/baaravar/internal/fiscal"
)

// Request درخواست ثبت هزینه
type Request struct {
	ExpenseAccountCode string // مثلاً 5101
	CashAccountID      string // صندوق یا بانک پرداخت‌کننده
	Amount             int64
	FinancialDate      string
	ContactID          string
	Description        string
	// IdempotencyKey کلید ایدمپوتنسی درخواست (API الزامی می‌کند).
	IdempotencyKey string
}

// expenseHash محتوای پایدار درخواست برای هش ایدمپوتنسی.
type expenseHash struct {
	ExpenseAccountCode string `json:"expenseAccountCode"`
	CashAccountID      string `json:"cashAccountId"`
	Amount             int64  `json:"amount"`
	FinancialDate      string `json:"financialDate"`
	ContactID          string `json:"contactId"`
	Description        string `json:"description"`
}

// Result نتیجه ثبت هزینه
type Result struct {
	ExpenseID  string `json:"expenseId"`
	DocumentNo string `json:"documentNo"`
	Amount     int64  `json:"amount"`
}

// Item ردیف فهرست هزینه‌ها
type Item struct {
	ExpenseID     string `json:"expenseId"`
	DocumentNo    string `json:"documentNo"`
	FinancialDate string `json:"financialDate"`
	AccountCode   string `json:"accountCode"`
	AccountName   string `json:"accountName"`
	CashAccount   string `json:"cashAccount"`
	Amount        int64  `json:"amount"`
	Description   string `json:"description,omitempty"`
}

// Service سرویس هزینه‌ها
type Service struct {
	db  *sql.DB
	acc *accounting.Engine
}

// New ایجاد سرویس
func New(db *sql.DB) *Service { return &Service{db: db, acc: accounting.New(db)} }

// Create هزینه را ثبت می‌کند.
func (s *Service) Create(ctx context.Context, req Request) (Result, error) {
	if req.Amount <= 0 {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"مبلغ هزینه باید بزرگ‌تر از صفر باشد")
	}
	if req.FinancialDate == "" {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"تاریخ مالی الزامی است")
	}
	if req.ExpenseAccountCode == "" {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"حساب هزینه الزامی است")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Result{}, fmt.Errorf("cannot begin transaction: %w", err)
	}
	defer tx.Rollback()

	var opKey, hash string
	if strings.TrimSpace(req.IdempotencyKey) != "" {
		hash, err = idempotency.Hash(expenseHash{
			ExpenseAccountCode: req.ExpenseAccountCode, CashAccountID: req.CashAccountID,
			Amount: req.Amount, FinancialDate: req.FinancialDate,
			ContactID: req.ContactID, Description: req.Description,
		})
		if err != nil {
			return Result{}, err
		}
		opKey = idempotency.Key("expense.recorded", req.IdempotencyKey)
		var replay Result
		found, err := idempotency.Replay(ctx, tx, opKey, hash, &replay)
		if err != nil {
			return Result{}, err
		}
		if found {
			return replay, nil
		}
		if err := idempotency.Begin(ctx, tx, opKey, hash); err != nil {
			return Result{}, err
		}
	}

	// حساب هزینه باید از نوع expense و غیرکنترلی باشد
	var accountType string
	var isControl int
	if err := tx.QueryRowContext(ctx,
		`SELECT account_type, is_control FROM accounts WHERE code = ? AND is_active = 1`,
		req.ExpenseAccountCode).Scan(&accountType, &isControl); err != nil {
		if err == sql.ErrNoRows {
			return Result{}, domainerrors.NewWithDetail(domainerrors.CodeNotFound,
				"حساب هزینه یافت نشد", req.ExpenseAccountCode)
		}
		return Result{}, fmt.Errorf("cannot load expense account: %w", err)
	}
	if accountType != "expense" || isControl == 1 {
		return Result{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"حساب انتخابی یک حساب هزینه قابل استفاده نیست", req.ExpenseAccountCode)
	}

	// صندوق/بانک پرداخت‌کننده
	var cashCode, cashType string
	var cashBalance int64
	var cashActive int
	if err := tx.QueryRowContext(ctx,
		`SELECT account_code, account_type, current_balance, is_active
		   FROM cash_accounts WHERE id = ?`, req.CashAccountID).
		Scan(&cashCode, &cashType, &cashBalance, &cashActive); err != nil {
		if err == sql.ErrNoRows {
			return Result{}, domainerrors.NewWithDetail(domainerrors.CodeCashAccountNotFound,
				"حساب صندوق یافت نشد", req.CashAccountID)
		}
		return Result{}, fmt.Errorf("cannot load cash account: %w", err)
	}
	if cashActive == 0 {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed, "حساب صندوق غیرفعال است")
	}
	// صندوق نقدی و کارت‌خوان نمی‌توانند منفی شوند؛ بانک می‌تواند (اضافه‌برداشت)
	if cashType != "bank" && cashBalance < req.Amount {
		return Result{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"موجودی صندوق برای این هزینه کافی نیست",
			fmt.Sprintf("موجودی: %d، مبلغ: %d", cashBalance, req.Amount))
	}

	period, err := fiscal.RequireOpen(ctx, tx, req.FinancialDate)
	if err != nil {
		return Result{}, err
	}

	expenseID := ids.New("exp")
	docNo, err := nextDocumentNo(ctx, tx, period.ID, req.FinancialDate)
	if err != nil {
		return Result{}, err
	}

	ev, err := events.Record(ctx, tx, events.BusinessEvent{
		EventType:        events.EventTypeExpenseRecorded,
		SourceDocumentID: expenseID,
		SourceDocType:    "expense",
		OccurredAt:       time.Now().UTC(),
		FinancialDate:    req.FinancialDate,
		FiscalPeriodID:   period.ID,
		IdempotencyKey:   "expense.recorded:" + expenseID,
		ContentHash:      events.HashContent(expenseID, req.ExpenseAccountCode, fmt.Sprint(req.Amount)),
	})
	if err != nil {
		return Result{}, err
	}

	now := time.Now().UTC().UnixMilli()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO expenses
		 (id, business_event_id, document_no, financial_date, fiscal_period_id,
		  expense_account_code, cash_account_id, amount, contact_id, description, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		expenseID, ev.EventID, docNo, req.FinancialDate, period.ID,
		req.ExpenseAccountCode, req.CashAccountID, req.Amount,
		nullString(req.ContactID), nullString(req.Description), now); err != nil {
		return Result{}, fmt.Errorf("cannot insert expense: %w", err)
	}

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO cash_transactions
		 (id, business_event_id, cash_account_id, transaction_type, amount, transaction_date,
		  fiscal_period_id, description, status, created_at)
		 VALUES (?, ?, ?, 'payment', ?, ?, ?, ?, 'posted', ?)`,
		ids.New("ct"), ev.EventID, req.CashAccountID, req.Amount, req.FinancialDate,
		period.ID, nullString(req.Description), now); err != nil {
		return Result{}, fmt.Errorf("cannot insert cash transaction: %w", err)
	}

	if _, err := s.acc.Post(ctx, tx, accounting.PostRequest{
		EventID:            ev.EventID,
		EventType:          "expense.recorded",
		FinancialDate:      req.FinancialDate,
		PeriodID:           period.ID,
		Description:        "هزینه " + docNo,
		Amounts:            accounting.Amounts{Amount: req.Amount},
		Override:           map[string]string{"5100": req.ExpenseAccountCode, "1101": cashCode},
		SourceDocumentID:   expenseID,
		SourceDocumentType: "expense",
	}); err != nil {
		return Result{}, err
	}

	if _, err := tx.ExecContext(ctx,
		`UPDATE cash_accounts SET current_balance = current_balance - ?, updated_at = ? WHERE id = ?`,
		req.Amount, now, req.CashAccountID); err != nil {
		return Result{}, fmt.Errorf("cannot update cash balance: %w", err)
	}

	if err := audit.Record(ctx, tx, audit.Entry{
		Action: "create", EntityType: "expense", EntityID: expenseID,
		Reason: "هزینه " + docNo,
	}); err != nil {
		return Result{}, err
	}
	result := Result{ExpenseID: expenseID, DocumentNo: docNo, Amount: req.Amount}
	if opKey != "" {
		if err := idempotency.Complete(ctx, tx, opKey, result); err != nil {
			return Result{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Result{}, fmt.Errorf("cannot commit expense: %w", err)
	}
	return result, nil
}

// List هزینه‌ها را در بازه برمی‌گرداند.
func (s *Service) List(ctx context.Context, from, to string) ([]Item, error) {
	if from == "" {
		from = "0000-01-01"
	}
	if to == "" {
		to = "9999-12-31"
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT e.id, e.document_no, e.financial_date, e.expense_account_code,
		        COALESCE(a.name, ''), COALESCE(ca.name, ''), e.amount, COALESCE(e.description, '')
		   FROM expenses e
		   LEFT JOIN accounts a ON a.code = e.expense_account_code
		   LEFT JOIN cash_accounts ca ON ca.id = e.cash_account_id
		  WHERE e.financial_date >= ? AND e.financial_date <= ?
		  ORDER BY e.financial_date DESC, e.document_no DESC`, from, to)
	if err != nil {
		return nil, fmt.Errorf("cannot list expenses: %w", err)
	}
	defer rows.Close()

	out := []Item{}
	for rows.Next() {
		var it Item
		if err := rows.Scan(&it.ExpenseID, &it.DocumentNo, &it.FinancialDate, &it.AccountCode,
			&it.AccountName, &it.CashAccount, &it.Amount, &it.Description); err != nil {
			return nil, fmt.Errorf("cannot scan expense: %w", err)
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// Accounts حساب‌های هزینه قابل استفاده را برمی‌گرداند.
type Account struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// ExpenseAccounts حساب‌های هزینه غیرکنترلی را فهرست می‌کند.
func (s *Service) ExpenseAccounts(ctx context.Context) ([]Account, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT code, name FROM accounts
		  WHERE account_type = 'expense' AND is_control = 0 AND is_active = 1
		  ORDER BY code`)
	if err != nil {
		return nil, fmt.Errorf("cannot list expense accounts: %w", err)
	}
	defer rows.Close()
	out := []Account{}
	for rows.Next() {
		var a Account
		if err := rows.Scan(&a.Code, &a.Name); err != nil {
			return nil, fmt.Errorf("cannot scan account: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// nextDocumentNo شماره سند هزینه را از دنباله «expense» می‌گیرد.
func nextDocumentNo(ctx context.Context, tx *sql.Tx, periodID, financialDate string) (string, error) {
	year := financialDate
	if len(year) >= 4 {
		year = year[:4]
	}
	// شماره‌گذاری از جدول اتمیک document_sequences (به‌جای MAX+1 که در ثبت
	// هم‌زمان شماره تکراری می‌ساخت).
	return audit.NextDocumentNo(ctx, tx, "expense", periodID, "EX-"+year, 6)
}

func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}
