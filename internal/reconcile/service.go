// پورت P0 → شاخهٔ remediation: internal/reconcile (مغایرت‌گیری صورت‌حساب بانکی)
// کد از شاخهٔ P0 (fix/p0-financial-integrity) عیناً منتقل شده است.
//
// Package reconcile — مغایرت‌گیری صورت‌حساب بانکی با دفتر صندوق/بانک
//
// صورت‌حساب خارجی (ردیف‌های تاریخ/مبلغ/شرح) با تراکنش‌های ثبت‌شدهٔ همان حساب
// مقایسه می‌شود. تطبیق فقط‌خواندنی است و هیچ سندی نمی‌سازد؛ کاربر پس از دیدن
// اقلام تطبیق‌نخورده می‌تواند دریافت/پرداخت یا تعدیل مانده ثبت کند.
package reconcile

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"time"

	"github.com/d3l4var/baaravar/internal/accounting"
	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/core/money"
)

// StatementLine یک ردیف صورت‌حساب بانک. مبلغ علامت‌دار است: واریز مثبت، برداشت منفی.
type StatementLine struct {
	Date        string `json:"date"`
	Amount      int64  `json:"amount"`
	Description string `json:"description,omitempty"`
	Reference   string `json:"reference,omitempty"`
}

// BookLine یک تراکنش ثبت‌شده در دفتر صندوق/بانک (مبلغ علامت‌دار).
type BookLine struct {
	TransactionID string `json:"transactionId"`
	Date          string `json:"date"`
	Amount        int64  `json:"amount"`
	Type          string `json:"type"`
	Description   string `json:"description,omitempty"`
}

// Match جفت تطبیق‌خوردهٔ ردیف صورت‌حساب با تراکنش دفتر.
type Match struct {
	StatementLine
	TransactionID   string `json:"transactionId"`
	BookDate        string `json:"bookDate"`
	BookAmount      int64  `json:"bookAmount"`
	BookDescription string `json:"bookDescription,omitempty"`
}

// Request درخواست مغایرت‌گیری.
type Request struct {
	StatementDate  string          `json:"statementDate"`
	ClosingBalance *int64          `json:"closingBalance,omitempty"`
	Lines          []StatementLine `json:"lines"`
}

// Result نتیجهٔ مغایرت‌گیری.
type Result struct {
	AccountID               string          `json:"accountId"`
	AccountName             string          `json:"accountName"`
	StatementDate           string          `json:"statementDate"`
	BookBalance             int64           `json:"bookBalance"`
	HasClosingBalance       bool            `json:"hasClosingBalance"`
	StatementClosingBalance int64           `json:"statementClosingBalance"`
	Difference              int64           `json:"difference"`
	StatementTotal          int64           `json:"statementTotal"`
	BookTotal               int64           `json:"bookTotal"`
	Matched                 []Match         `json:"matched"`
	StatementOnly           []StatementLine `json:"statementOnly"`
	BookOnly                []BookLine      `json:"bookOnly"`
}

// Service سرویس مغایرت‌گیری.
type Service struct {
	db *sql.DB
}

// New ایجاد سرویس.
func New(db *sql.DB) *Service { return &Service{db: db} }

// Reconcile صورت‌حساب را با تراکنش‌های حساب تا تاریخ صورت‌حساب مقایسه می‌کند.
func (s *Service) Reconcile(ctx context.Context, accountID string, req Request) (Result, error) {
	if accountID == "" {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed, "حساب صندوق/بانک الزامی است")
	}
	if req.StatementDate == "" {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed, "تاریخ صورت‌حساب الزامی است")
	}
	if _, err := time.Parse("2006-01-02", req.StatementDate); err != nil {
		return Result{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"تاریخ صورت‌حساب نامعتبر است", req.StatementDate)
	}
	if len(req.Lines) == 0 {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed, "حداقل یک ردیف صورت‌حساب لازم است")
	}
	for i, l := range req.Lines {
		if _, err := time.Parse("2006-01-02", l.Date); err != nil {
			return Result{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				fmt.Sprintf("تاریخ ردیف %d صورت‌حساب نامعتبر است", i+1), l.Date)
		}
		if l.Amount == 0 {
			return Result{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				fmt.Sprintf("مبلغ ردیف %d صورت‌حساب نمی‌تواند صفر باشد", i+1), l.Date)
		}
	}

	var accountName, accountCode string
	err := s.db.QueryRowContext(ctx,
		`SELECT name, account_code FROM cash_accounts WHERE id = ?`, accountID).
		Scan(&accountName, &accountCode)
	if err == sql.ErrNoRows {
		return Result{}, domainerrors.NewWithDetail(domainerrors.CodeDocumentNotFound,
			"حساب صندوق/بانک یافت نشد", accountID)
	}
	if err != nil {
		return Result{}, fmt.Errorf("cannot load cash account: %w", err)
	}
	// ماندهٔ دفتری «تا تاریخ صورت‌حساب» از دفتر کل خوانده می‌شود، نه ماندهٔ
	// لحظهٔ جاری؛ وگرنه تراکنش‌های بعد از تاریخ صورت‌حساب در اختلاف اثر می‌گذارند.
	bookBalance, err := accounting.New(s.db).Balance(ctx, accountCode, req.StatementDate)
	if err != nil {
		return Result{}, fmt.Errorf("cannot compute book balance as of statement date: %w", err)
	}

	book, err := s.bookLines(ctx, accountID, req.StatementDate)
	if err != nil {
		return Result{}, err
	}

	res := Result{
		AccountID:     accountID,
		AccountName:   accountName,
		StatementDate: req.StatementDate,
		BookBalance:   bookBalance,
		Matched:       []Match{},
		StatementOnly: []StatementLine{},
		BookOnly:      []BookLine{},
	}
	if req.ClosingBalance != nil {
		res.HasClosingBalance = true
		res.StatementClosingBalance = *req.ClosingBalance
		res.Difference = *req.ClosingBalance - bookBalance
	}

	usedBook := make([]bool, len(book))
	statementMatched := make([]bool, len(req.Lines))

	// مرحلهٔ ۱: تطبیق دقیق تاریخ و مبلغ
	for i, sl := range req.Lines {
		for j, bl := range book {
			if usedBook[j] || bl.Amount != sl.Amount || bl.Date != sl.Date {
				continue
			}
			usedBook[j] = true
			statementMatched[i] = true
			res.Matched = append(res.Matched, matchOf(sl, bl))
			break
		}
	}

	// مرحلهٔ ۲: تطبیق بر اساس مبلغ با نزدیک‌ترین تاریخ (مثلاً واریز با تأخیر بانکی)
	for i, sl := range req.Lines {
		if statementMatched[i] {
			continue
		}
		best := -1
		var bestDiff int
		for j, bl := range book {
			if usedBook[j] || bl.Amount != sl.Amount {
				continue
			}
			diff := daysBetween(sl.Date, bl.Date)
			if diff < 0 {
				diff = -diff
			}
			if best == -1 || diff < bestDiff {
				best = j
				bestDiff = diff
			}
		}
		if best >= 0 {
			usedBook[best] = true
			statementMatched[i] = true
			res.Matched = append(res.Matched, matchOf(sl, book[best]))
		}
	}

	for i, sl := range req.Lines {
		if !statementMatched[i] {
			res.StatementOnly = append(res.StatementOnly, sl)
		}
	}
	for j, bl := range book {
		if !usedBook[j] {
			res.BookOnly = append(res.BookOnly, bl)
		}
	}

	var stmtTotal int64
	for _, sl := range req.Lines {
		stmtTotal, err = money.AddInt64(stmtTotal, sl.Amount)
		if err != nil {
			return Result{}, domainerrors.New(domainerrors.CodeValidationFailed, "جمع صورت‌حساب از محدوده مجاز بیشتر است")
		}
	}
	res.StatementTotal = stmtTotal

	var bookTotal int64
	for _, bl := range book {
		bookTotal, err = money.AddInt64(bookTotal, bl.Amount)
		if err != nil {
			return Result{}, domainerrors.New(domainerrors.CodeValidationFailed, "جمع دفتر از محدوده مجاز بیشتر است")
		}
	}
	res.BookTotal = bookTotal
	return res, nil
}

func matchOf(sl StatementLine, bl BookLine) Match {
	return Match{
		StatementLine:   sl,
		TransactionID:   bl.TransactionID,
		BookDate:        bl.Date,
		BookAmount:      bl.Amount,
		BookDescription: bl.Description,
	}
}

func daysBetween(a, b string) int {
	ta, errA := time.Parse("2006-01-02", a)
	tb, errB := time.Parse("2006-01-02", b)
	if errA != nil || errB != nil {
		return 0
	}
	return int(ta.Sub(tb).Hours() / 24)
}

// bookLines تراکنش‌های قطعی حساب تا تاریخ صورت‌حساب را با مبلغ علامت‌دار برمی‌گرداند.
func (s *Service) bookLines(ctx context.Context, accountID, asOf string) ([]BookLine, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT t.id, t.transaction_date, t.transaction_type, t.amount,
		        COALESCE(t.description, ''), COALESCE(e.event_type, '')
		   FROM cash_transactions t
		   LEFT JOIN business_events e ON e.id = t.business_event_id
		  WHERE t.cash_account_id = ? AND t.status = 'posted' AND t.transaction_date <= ?
		  ORDER BY t.transaction_date, t.id`, accountID, asOf)
	if err != nil {
		return nil, fmt.Errorf("cannot load cash transactions: %w", err)
	}
	defer rows.Close()
	out := []BookLine{}
	for rows.Next() {
		var bl BookLine
		var eventType string
		if err := rows.Scan(&bl.TransactionID, &bl.Date, &bl.Type, &bl.Amount, &bl.Description, &eventType); err != nil {
			return nil, fmt.Errorf("cannot scan cash transaction: %w", err)
		}
		bl.Amount = signedAmount(bl.Type, eventType, bl.Amount)
		out = append(out, bl)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Date != out[j].Date {
			return out[i].Date < out[j].Date
		}
		return out[i].TransactionID < out[j].TransactionID
	})
	return out, nil
}

func signedAmount(txType, eventType string, amount int64) int64 {
	switch txType {
	case "payment", "transfer_out":
		return -amount
	case "adjustment":
		if eventType == "cash.adjustment_decrease" {
			return -amount
		}
		return amount
	default: // receipt, transfer_in, pos_settlement
		return amount
	}
}
