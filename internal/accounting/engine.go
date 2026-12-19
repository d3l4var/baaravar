// Package accounting — موتور ثبت دوطرفه دفتر کل
//
// اصل بنیادین: هیچ سند قطعی بدون ثبت متوازن پذیرفته نمی‌شود.
// قواعد ثبت از ماتریس نسخه‌گذاری‌شده (posting_rules) خوانده می‌شوند؛
// تغییر قواعد در آینده اسناد گذشته را بازنویسی نمی‌کند (MODULE_CONTRACTS §7).
package accounting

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
	"github.com/d3l4var/baaravar/internal/fiscal"
)

// Amounts مبالغ ورودی یک رویداد حسابداری (همه به ریال)
type Amounts struct {
	Subtotal int64 // جمع خالص اقلام پیش از تخفیف و مالیات
	Discount int64 // تخفیف تجاری
	Tax      int64 // مالیات و عوارض
	Cost     int64 // بهای تمام‌شده (برای ثبت بهای کالای فروش‌رفته)
	Amount   int64 // مبلغ عمومی رویداد (دریافت/پرداخت/تعدیل)
	Total    int64 // مبلغ نهایی سند (Subtotal - Discount + Tax)
}

// PostLinesRequest درخواست ثبت سند با خطوط صریح
type PostLinesRequest struct {
	EventID            string
	EventType          string
	FinancialDate      string
	PeriodID           string
	DocumentNo         string
	Description        string
	Lines              []LineSpec
	SourceDocumentID   string
	SourceDocumentType string
}

// PostRequest درخواست ثبت سند دفتر کل
type PostRequest struct {
	EventID            string
	EventType          string // کد نوع رویداد حسابداری، مثلاً sale.posted
	FinancialDate      string // ISO-8601 میلادی
	PeriodID           string // اختیاری؛ در صورت خالی بودن از تاریخ استخراج می‌شود
	DocumentNo         string // اختیاری؛ در صورت خالی بودن از شماره‌گذاری گرفته می‌شود
	Description        string
	Amounts            Amounts
	SourceDocumentID   string
	SourceDocumentType string
	Dimensions         map[string]string // dimension_type → dimension_ref_id
	// Override نگاشت کد حساب قاعده به کد حساب واقعی است؛ برای حساب‌های
	// چندگانه (صندوق/کارت‌خوان/بانک) که یک قاعده ثابت دارند استفاده می‌شود.
	Override map[string]string
}

// Engine موتور ثبت حسابداری
type Engine struct {
	db *sql.DB
}

// New ایجاد موتور ثبت
func New(db *sql.DB) *Engine { return &Engine{db: db} }

type ruleLine struct {
	Order         int
	AccountCode   string
	EntryType     string
	AmountSource  string
	AmountFactor  int64
	DimensionType string
}

type postingRule struct {
	ID      string
	Version int64
	Lines   []ruleLine
}

// Post سند دفتر کل را از روی ماتریس ثبت ایجاد و قطعی می‌کند.
// تمام عملیات داخل تراکنش فراخوان انجام می‌شود تا با انبار و فروش اتمیک باشد.
func (e *Engine) Post(ctx context.Context, tx *sql.Tx, req PostRequest) (string, error) {
	if req.EventID == "" {
		return "", domainerrors.New(domainerrors.CodeValidationFailed, "شناسه رویداد الزامی است")
	}
	if req.FinancialDate == "" {
		return "", domainerrors.New(domainerrors.CodeValidationFailed, "تاریخ مالی الزامی است")
	}

	period, err := e.resolvePeriod(ctx, tx, req)
	if err != nil {
		return "", err
	}

	rule, err := e.loadRule(ctx, tx, req.EventType, req.FinancialDate)
	if err != nil {
		return "", err
	}

	lines, err := e.buildLines(ctx, tx, rule, req)
	if err != nil {
		return "", err
	}
	if len(lines) == 0 {
		return "", domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"هیچ خط ثبتی برای این رویداد تولید نشد", req.EventType)
	}

	var debitTotal, creditTotal int64
	for _, l := range lines {
		debitTotal, err = money.AddInt64(debitTotal, l.debit)
		if err != nil {
			return "", fmt.Errorf("journal debit total overflow: %w", err)
		}
		creditTotal, err = money.AddInt64(creditTotal, l.credit)
		if err != nil {
			return "", fmt.Errorf("journal credit total overflow: %w", err)
		}
	}
	if debitTotal != creditTotal {
		return "", domainerrors.ErrUnbalancedJournal(debitTotal, creditTotal)
	}

	docNo := req.DocumentNo
	if docNo == "" {
		year := req.FinancialDate
		if len(year) >= 4 {
			year = year[:4]
		}
		docNo, err = audit.NextDocumentNo(ctx, tx, "journal", period.ID, "J-"+year, 6)
		if err != nil {
			return "", err
		}
	}

	return e.insertEntry(ctx, tx, entryMeta{
		EventID:            req.EventID,
		EventType:          req.EventType,
		FinancialDate:      req.FinancialDate,
		PeriodID:           period.ID,
		DocumentNo:         docNo,
		Description:        req.Description,
		RuleVersion:        rule.Version,
		SourceDocumentID:   req.SourceDocumentID,
		SourceDocumentType: req.SourceDocumentType,
	}, lines)
}

// entryMeta فراداده مشترک سند دفتر کل
type entryMeta struct {
	EventID            string
	EventType          string
	FinancialDate      string
	PeriodID           string
	DocumentNo         string
	Description        string
	RuleVersion        int64
	SourceDocumentID   string
	SourceDocumentType string
}

// insertEntry سند و خطوط آن را درج و قطعی می‌کند (پس از کنترل توازن توسط فراخوان).
func (e *Engine) insertEntry(ctx context.Context, tx *sql.Tx, meta entryMeta, lines []builtLine) (string, error) {
	var debitTotal, creditTotal int64
	for _, l := range lines {
		var err error
		debitTotal, err = money.AddInt64(debitTotal, l.debit)
		if err != nil {
			return "", fmt.Errorf("journal debit total overflow: %w", err)
		}
		creditTotal, err = money.AddInt64(creditTotal, l.credit)
		if err != nil {
			return "", fmt.Errorf("journal credit total overflow: %w", err)
		}
	}
	if debitTotal != creditTotal {
		return "", domainerrors.ErrUnbalancedJournal(debitTotal, creditTotal)
	}

	entryID := ids.New("je")
	now := time.Now().UTC().UnixMilli()
	desc := nullString(meta.Description)
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO journal_entries
		 (id, business_event_id, document_no, fiscal_period_id, financial_date, description,
		  total_debit, total_credit, status, source_event_type, posting_rule_version, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'draft', ?, ?, ?)`,
		entryID, meta.EventID, meta.DocumentNo, meta.PeriodID, meta.FinancialDate, desc,
		debitTotal, creditTotal, meta.EventType, meta.RuleVersion, now,
	); err != nil {
		return "", fmt.Errorf("cannot insert journal entry: %w", err)
	}

	for _, l := range lines {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO journal_lines
			 (id, journal_entry_id, line_order, account_id, account_code, debit, credit,
			  description, dimension_type, dimension_ref_id, source_document_id, source_document_type,
			  created_at, financial_date, source_event_type)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			ids.New("jl"), entryID, l.order, l.accountID, l.accountCode, l.debit, l.credit,
			desc, nullString(l.dimensionType), nullString(l.dimensionRefID),
			nullString(meta.SourceDocumentID), nullString(meta.SourceDocumentType), now,
			meta.FinancialDate, meta.EventType,
		); err != nil {
			return "", fmt.Errorf("cannot insert journal line: %w", err)
		}
	}

	// قطعی‌سازی: Trigger توازن سند در همین نقطه خط آخر دفاعی است.
	if _, err := tx.ExecContext(ctx,
		`UPDATE journal_entries SET status = 'posted', posted_at = ? WHERE id = ?`,
		now, entryID,
	); err != nil {
		return "", fmt.Errorf("cannot post journal entry: %w", err)
	}
	return entryID, nil
}

// LineSpec یک خط صریح سند (برای اسناد محاسباتی مانند سند اختتامیه)
type LineSpec struct {
	AccountCode    string
	Debit          int64
	Credit         int64
	DimensionType  string
	DimensionRefID string
}

// PostLines سندی با خطوط صریح ثبت می‌کند. برای اسناد اختتامیه و اصلاحی
// استفاده می‌شود که از ماتریس ثبت قاعده‌محور پیروی نمی‌کنند.
func (e *Engine) PostLines(ctx context.Context, tx *sql.Tx, req PostLinesRequest) (string, error) {
	if req.EventID == "" {
		return "", domainerrors.New(domainerrors.CodeValidationFailed, "شناسه رویداد الزامی است")
	}
	if req.FinancialDate == "" {
		return "", domainerrors.New(domainerrors.CodeValidationFailed, "تاریخ مالی الزامی است")
	}
	period, err := e.resolvePeriod(ctx, tx, PostRequest{
		PeriodID: req.PeriodID, FinancialDate: req.FinancialDate,
	})
	if err != nil {
		return "", err
	}

	var lines []builtLine
	for i, spec := range req.Lines {
		if spec.Debit < 0 || spec.Credit < 0 {
			return "", domainerrors.New(domainerrors.CodeValidationFailed,
				"مبلغ خط سند نمی‌تواند منفی باشد")
		}
		if (spec.Debit > 0) == (spec.Credit > 0) {
			return "", domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"هر خط سند باید دقیقاً یکی از بدهکار یا بستانکار باشد", spec.AccountCode)
		}
		var accountID string
		var isActive int
		err := tx.QueryRowContext(ctx,
			`SELECT id, is_active FROM accounts WHERE code = ?`, spec.AccountCode).Scan(&accountID, &isActive)
		if err == sql.ErrNoRows {
			return "", domainerrors.NewWithDetail(domainerrors.CodeAccountNotFound,
				"حساب کدینگ یافت نشد", spec.AccountCode)
		}
		if err != nil {
			return "", fmt.Errorf("cannot load account: %w", err)
		}
		if isActive == 0 {
			return "", domainerrors.NewWithDetail(domainerrors.CodeAccountNotFound,
				"حساب غیرفعال است", spec.AccountCode)
		}
		lines = append(lines, builtLine{
			order: i + 1, accountID: accountID, accountCode: spec.AccountCode,
			debit: spec.Debit, credit: spec.Credit,
			dimensionType: spec.DimensionType, dimensionRefID: spec.DimensionRefID,
		})
	}

	docNo := req.DocumentNo
	if docNo == "" {
		year := req.FinancialDate
		if len(year) >= 4 {
			year = year[:4]
		}
		docNo, err = audit.NextDocumentNo(ctx, tx, "journal", period.ID, "J-"+year, 6)
		if err != nil {
			return "", err
		}
	}
	return e.insertEntry(ctx, tx, entryMeta{
		EventID:            req.EventID,
		EventType:          req.EventType,
		FinancialDate:      req.FinancialDate,
		PeriodID:           period.ID,
		DocumentNo:         docNo,
		Description:        req.Description,
		RuleVersion:        0,
		SourceDocumentID:   req.SourceDocumentID,
		SourceDocumentType: req.SourceDocumentType,
	}, lines)
}

func (e *Engine) resolvePeriod(ctx context.Context, tx *sql.Tx, req PostRequest) (fiscal.Period, error) {
	if req.PeriodID == "" {
		return fiscal.RequireOpen(ctx, tx, req.FinancialDate)
	}
	var p fiscal.Period
	err := tx.QueryRowContext(ctx,
		`SELECT id, name, start_date, end_date, status FROM fiscal_periods WHERE id = ?`,
		req.PeriodID).Scan(&p.ID, &p.Name, &p.StartDate, &p.EndDate, &p.Status)
	if err == sql.ErrNoRows {
		return fiscal.Period{}, domainerrors.NewWithDetail(domainerrors.CodeNotFound,
			"دوره مالی یافت نشد", req.PeriodID)
	}
	if err != nil {
		return fiscal.Period{}, fmt.Errorf("cannot load fiscal period: %w", err)
	}
	if !p.IsOpen() {
		return fiscal.Period{}, domainerrors.ErrPeriodClosed(p.ID)
	}
	if req.FinancialDate < p.StartDate || req.FinancialDate > p.EndDate {
		return fiscal.Period{}, domainerrors.NewWithDetail(domainerrors.CodePeriodClosed,
			"تاریخ مالی خارج از دوره انتخاب‌شده است", req.FinancialDate)
	}
	return p, nil
}

// loadRule آخرین نسخه معتبر ماتریس ثبت برای نوع رویداد و تاریخ مالی را می‌خواند.
func (e *Engine) loadRule(ctx context.Context, tx *sql.Tx, eventType, date string) (postingRule, error) {
	var r postingRule
	err := tx.QueryRowContext(ctx,
		`SELECT id, version FROM posting_rules
		  WHERE event_type_code = ?
		    AND is_active = 1
		    AND effective_from <= ?
		    AND (effective_until IS NULL OR effective_until > ?)
		  ORDER BY version DESC
		  LIMIT 1`, eventType, date, date).Scan(&r.ID, &r.Version)
	if err == sql.ErrNoRows {
		return postingRule{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"برای این رویداد قاعده ثبت فعالی تعریف نشده است", eventType)
	}
	if err != nil {
		return postingRule{}, fmt.Errorf("cannot load posting rule: %w", err)
	}

	rows, err := tx.QueryContext(ctx,
		`SELECT line_order, account_code, entry_type, amount_source, amount_factor, COALESCE(dimension_type, '')
		   FROM posting_rule_lines WHERE posting_rule_id = ? ORDER BY line_order`, r.ID)
	if err != nil {
		return postingRule{}, fmt.Errorf("cannot load posting rule lines: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var l ruleLine
		if err := rows.Scan(&l.Order, &l.AccountCode, &l.EntryType, &l.AmountSource, &l.AmountFactor, &l.DimensionType); err != nil {
			return postingRule{}, fmt.Errorf("cannot scan posting rule line: %w", err)
		}
		r.Lines = append(r.Lines, l)
	}
	if err := rows.Err(); err != nil {
		return postingRule{}, err
	}
	return r, nil
}

type builtLine struct {
	order          int
	accountID      string
	accountCode    string
	debit          int64
	credit         int64
	dimensionType  string
	dimensionRefID string
}

func (e *Engine) buildLines(ctx context.Context, tx *sql.Tx, rule postingRule, req PostRequest) ([]builtLine, error) {
	var out []builtLine
	for _, rl := range rule.Lines {
		base, err := amountFor(rl.AmountSource, rl.AmountFactor, req.Amounts)
		if err != nil {
			return nil, err
		}
		if base == 0 {
			continue // خطوط صفر ثبت نمی‌شوند (مثلاً مالیات صفر)
		}
		code := rl.AccountCode
		if override, ok := req.Override[rl.AccountCode]; ok && override != "" {
			code = override
		}
		var accountID string
		var isActive int
		err = tx.QueryRowContext(ctx,
			`SELECT id, is_active FROM accounts WHERE code = ?`, code).Scan(&accountID, &isActive)
		if err == sql.ErrNoRows {
			return nil, domainerrors.NewWithDetail(domainerrors.CodeAccountNotFound,
				"حساب کدینگ یافت نشد", code)
		}
		if err != nil {
			return nil, fmt.Errorf("cannot load account: %w", err)
		}
		if isActive == 0 {
			return nil, domainerrors.NewWithDetail(domainerrors.CodeAccountNotFound,
				"حساب غیرفعال است", code)
		}

		l := builtLine{order: rl.Order, accountID: accountID, accountCode: code}
		if rl.EntryType == "debit" {
			l.debit = base
		} else {
			l.credit = base
		}
		if rl.DimensionType != "" {
			l.dimensionType = rl.DimensionType
			l.dimensionRefID = req.Dimensions[rl.DimensionType]
		} else if len(req.Dimensions) > 0 {
			// قاعده بُعد ندارد ولی سند بُعد دارد (مثل «contact» برای
			// پیش‌دریافت/بستانکاری)؛ همان بُعد روی خط ثبت می‌شود تا دفتر
			// معین طرف حساب قابل استخراج باشد.
			for t, ref := range req.Dimensions {
				l.dimensionType, l.dimensionRefID = t, ref
				break
			}
		}
		out = append(out, l)
	}

	// مبالغ منفی با جابه‌جایی بدهکار/بستانکار ثبت می‌شوند. مقدار مطلق
	// باید checked باشد؛ -MinInt64 در int64 قابل نمایش نیست.
	for i := range out {
		if out[i].debit < 0 {
			abs, err := money.Money(out[i].debit).AbsChecked()
			if err != nil {
				return nil, fmt.Errorf("negative debit amount overflow: %w", err)
			}
			out[i].debit = 0
			out[i].credit = int64(abs)
		}
		if out[i].credit < 0 {
			abs, err := money.Money(out[i].credit).AbsChecked()
			if err != nil {
				return nil, fmt.Errorf("negative credit amount overflow: %w", err)
			}
			out[i].credit = 0
			out[i].debit = int64(abs)
		}
	}
	return out, nil
}

// amountFor مقدار یک خط را بر اساس منبع مبلغ محاسبه می‌کند.
// amount_factor درصد است (۱۰۰ = صددرصد).
func amountFor(source string, factor int64, a Amounts) (int64, error) {
	if factor == 0 {
		factor = 100
	}
	var base int64
	switch source {
	case "fixed":
		// مقدار ثابت به ریال؛ factor به‌عنوان مبلغ تفسیر می‌شود.
		return factor, nil
	case "event_amount":
		base = a.Amount
		if base == 0 {
			base = a.Total
		}
	case "subtotal":
		base = a.Subtotal
	case "tax":
		base = a.Tax
	case "discount":
		base = a.Discount
	case "cost":
		base = a.Cost
	case "total":
		base = a.Total
		if base == 0 {
			net, err := money.Money(a.Subtotal).Sub(money.Money(a.Discount))
			if err != nil {
				return 0, fmt.Errorf("journal total base underflow: %w", err)
			}
			total, err := money.AddInt64(int64(net), a.Tax)
			if err != nil {
				return 0, fmt.Errorf("journal total base overflow: %w", err)
			}
			base = total
		}
	case "remainder":
		return 0, domainerrors.New(domainerrors.CodeValidationFailed,
			"منبع مبلغ remainder هنوز پشتیبانی نمی‌شود")
	default:
		return 0, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"منبع مبلغ نامعتبر است", source)
	}
	return money.MulDiv(base, factor, 100)
}

// Balance مانده یک حساب را تا تاریخ مشخص برمی‌گرداند (بدهکار − بستانکار).
func (e *Engine) Balance(ctx context.Context, accountCode, asOf string) (int64, error) {
	var bal int64
	err := e.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(jl.debit) - SUM(jl.credit), 0)
		   FROM journal_lines jl
		  WHERE jl.account_code = ? AND jl.financial_date <= ?`,
		accountCode, asOf).Scan(&bal)
	if err != nil {
		return 0, fmt.Errorf("cannot compute account balance: %w", err)
	}
	return bal, nil
}

// TrialBalance جمع بدهکار و بستانکار کل دفتر را برمی‌گرداند.
func (e *Engine) TrialBalance(ctx context.Context, asOf string) (debit, credit int64, err error) {
	err = e.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(jl.debit), 0), COALESCE(SUM(jl.credit), 0)
		   FROM journal_lines jl
		  WHERE jl.financial_date <= ?`, asOf).Scan(&debit, &credit)
	if err != nil {
		return 0, 0, fmt.Errorf("cannot compute trial balance: %w", err)
	}
	return debit, credit, nil
}

func nullString(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}
