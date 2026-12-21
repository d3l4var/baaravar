// Package journal — سند اصلاحی دستی (سند حسابداری با خطوط صریح)
//
// برای اصلاحات و ثبت‌های دستی که از ماتریس ثبت قاعده‌محور پیروی نمی‌کنند.
// سند باید متوازن باشد، در دورهٔ باز ثبت شود، حساب‌های فعال داشته باشد و
// پس از ثبت تغییرناپذیر است (Triggerهای دفتر کل). ثبت با ایدمپوتنسی، رویداد
// کسب‌وکار و ثبت در audit_logs انجام می‌شود.
package journal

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

// Line یک خط سند اصلاحی: دقیقاً یکی از بدهکار یا بستانکار باید مثبت باشد.
type Line struct {
	AccountCode string `json:"accountCode"`
	Debit       int64  `json:"debit"`
	Credit      int64  `json:"credit"`
}

// Request درخواست ثبت سند اصلاحی.
type Request struct {
	IdempotencyKey string `json:"idempotencyKey"`
	FinancialDate  string `json:"financialDate"`
	Description    string `json:"description"`
	Lines          []Line `json:"lines"`
}

// Result نتیجهٔ ثبت سند.
type Result struct {
	EntryID     string `json:"entryId"`
	DocumentNo  string `json:"documentNo"`
	TotalDebit  int64  `json:"totalDebit"`
	TotalCredit int64  `json:"totalCredit"`
}

// Service سرویس سند اصلاحی.
type Service struct {
	db  *sql.DB
	acc *accounting.Engine
}

// New ایجاد سرویس.
func New(db *sql.DB) *Service { return &Service{db: db, acc: accounting.New(db)} }

// restrictedAccounts حساب‌هایی که زیردفتر یا projection دارند و نباید از سند
// دستی تغییر کنند.
var restrictedAccounts = map[string]bool{
	"1301": true, // موجودی کالا (موتور بهای تمام‌شده)
	"1201": true, // مطالبات (زیردفتر receivables)
	"2101": true, // بدهی‌ها (زیردفتر payables)
	"1202": true, // چک‌های دریافتنی (زیردفتر cheques)
	"2102": true, // چک‌های پرداختنی (زیردفتر cheques)
	"1401": true, // پیش‌پرداخت تأمین‌کنندگان (بُعد contact)
	"2300": true, // بستانکاری مشتریان (بُعد contact)
}

func isRestrictedAccount(ctx context.Context, tx *sql.Tx, code string) (bool, error) {
	if restrictedAccounts[code] {
		return true, nil
	}
	var n int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM cash_accounts WHERE account_code = ?`, code).Scan(&n); err != nil {
		return false, fmt.Errorf("cannot check cash account code: %w", err)
	}
	return n > 0, nil
}

// Create سند اصلاحی را ثبت و قطعی می‌کند.
func (s *Service) Create(ctx context.Context, req Request) (Result, error) {
	if strings.TrimSpace(req.IdempotencyKey) == "" {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed, "کلید ایدمپوتنسی الزامی است")
	}
	if req.FinancialDate == "" {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed, "تاریخ مالی الزامی است")
	}
	if _, err := time.Parse("2006-01-02", req.FinancialDate); err != nil {
		return Result{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"تاریخ مالی نامعتبر است", req.FinancialDate)
	}
	desc := strings.TrimSpace(req.Description)
	if desc == "" {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed, "شرح سند الزامی است")
	}
	if len(req.Lines) < 2 {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"سند اصلاحی باید حداقل دو خط داشته باشد")
	}

	var totalDebit, totalCredit int64
	specs := make([]accounting.LineSpec, 0, len(req.Lines))
	for i, l := range req.Lines {
		code := strings.TrimSpace(l.AccountCode)
		if code == "" {
			return Result{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				fmt.Sprintf("کد حساب خط %d الزامی است", i+1), "")
		}
		if l.Debit < 0 || l.Credit < 0 {
			return Result{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				fmt.Sprintf("مبلغ خط %d نمی‌تواند منفی باشد", i+1), code)
		}
		if (l.Debit > 0) == (l.Credit > 0) {
			return Result{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				fmt.Sprintf("خط %d باید دقیقاً یکی از بدهکار یا بستانکار داشته باشد", i+1), code)
		}
		var err error
		totalDebit, err = money.AddInt64(totalDebit, l.Debit)
		if err != nil {
			return Result{}, domainerrors.New(domainerrors.CodeValidationFailed, "جمع بدهکار از محدوده مجاز بیشتر است")
		}
		totalCredit, err = money.AddInt64(totalCredit, l.Credit)
		if err != nil {
			return Result{}, domainerrors.New(domainerrors.CodeValidationFailed, "جمع بستانکار از محدوده مجاز بیشتر است")
		}
		specs = append(specs, accounting.LineSpec{AccountCode: code, Debit: l.Debit, Credit: l.Credit})
	}
	if totalDebit != totalCredit {
		return Result{}, domainerrors.ErrUnbalancedJournal(totalDebit, totalCredit)
	}
	if totalDebit == 0 {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed, "مبلغ سند باید بزرگ‌تر از صفر باشد")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Result{}, fmt.Errorf("cannot begin transaction: %w", err)
	}
	defer tx.Rollback()

	opKey := idempotency.Key("journal.adjustment", req.IdempotencyKey)
	contentHash, err := idempotency.Hash(req)
	if err != nil {
		return Result{}, err
	}
	var replay Result
	if found, err := idempotency.Replay(ctx, tx, opKey, contentHash, &replay); err != nil {
		return Result{}, err
	} else if found {
		return replay, nil
	}

	period, err := fiscal.RequireOpen(ctx, tx, req.FinancialDate)
	if err != nil {
		return Result{}, err
	}

	// حساب‌های دارای زیردفتر (صندوق/بانک، انبار، مطالبات/بدهی‌ها، چک،
	// پیش‌دریافت/بستانکاری) نباید از سند دستی تغییر کنند؛ وگرنه projection
	// صندوق، ارزش انبار یا زیردفتر طرف حساب‌ها با دفتر کل واگرا می‌شود.
	for _, l := range req.Lines {
		restricted, err := isRestrictedAccount(ctx, tx, strings.TrimSpace(l.AccountCode))
		if err != nil {
			return Result{}, err
		}
		if restricted {
			return Result{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"این حساب زیردفتر دارد و در سند اصلاحی دستی قابل استفاده نیست؛ از ماژول مربوطه استفاده کنید",
				l.AccountCode)
		}
	}

	docID := ids.New("jv")
	ev, err := events.Record(ctx, tx, events.BusinessEvent{
		EventType:        events.EventTypeJournalAdjustment,
		SourceDocumentID: docID,
		SourceDocType:    "journal_entry",
		OccurredAt:       time.Now().UTC(),
		FinancialDate:    req.FinancialDate,
		FiscalPeriodID:   period.ID,
		IdempotencyKey:   opKey,
		ContentHash:      contentHash,
	})
	if err != nil {
		return Result{}, err
	}

	entryID, err := s.acc.PostLines(ctx, tx, accounting.PostLinesRequest{
		EventID:            ev.EventID,
		EventType:          string(events.EventTypeJournalAdjustment),
		FinancialDate:      req.FinancialDate,
		PeriodID:           period.ID,
		Description:        desc,
		Lines:              specs,
		SourceDocumentID:   docID,
		SourceDocumentType: "journal_entry",
	})
	if err != nil {
		return Result{}, err
	}

	var docNo string
	if err := tx.QueryRowContext(ctx,
		`SELECT document_no FROM journal_entries WHERE id = ?`, entryID).Scan(&docNo); err != nil {
		return Result{}, fmt.Errorf("cannot read journal document number: %w", err)
	}

	if err := audit.Record(ctx, tx, audit.Entry{
		Action: "create", EntityType: "journal_entry", EntityID: entryID,
		Reason: "سند اصلاحی " + docNo + ": " + desc,
	}); err != nil {
		return Result{}, err
	}

	result := Result{EntryID: entryID, DocumentNo: docNo, TotalDebit: totalDebit, TotalCredit: totalCredit}
	if err := idempotency.Complete(ctx, tx, opKey, result); err != nil {
		return Result{}, err
	}
	if err := tx.Commit(); err != nil {
		return Result{}, fmt.Errorf("cannot commit journal adjustment: %w", err)
	}
	return result, nil
}
