// Package closing — بستن و بازگشایی دوره مالی و سند اختتامیه
//
// این بسته در لایه کاربرد قرار دارد تا وابستگی دوطرفه بین accounting و fiscal
// ایجاد نشود: fiscal فقط انواع دوره را نگه می‌دارد و accounting موتور ثبت است.
//
// قاعده: بستن دوره تا تعیین تکلیف ارزش‌گذاری‌های معلق و اسناد نامتوازن مجاز نیست
// (ACCOUNTING_RULES §10.2). بازگشایی فقط با ثبت دلیل و ردپای ممیزی انجام می‌شود.
package closing

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/d3l4var/baaravar/internal/accounting"
	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/core/events"
	"github.com/d3l4var/baaravar/internal/core/idempotency"
	"github.com/d3l4var/baaravar/internal/core/ids"
	"github.com/d3l4var/baaravar/internal/core/money"
	"github.com/d3l4var/baaravar/internal/fiscal"
)

// حساب مقصد سند اختتامیه
const retainedEarningsCode = "3002"

// Service سرویس دوره مالی
type Service struct {
	db  *sql.DB
	acc *accounting.Engine
}

// New ایجاد سرویس
func New(db *sql.DB) *Service { return &Service{db: db, acc: accounting.New(db)} }

// CloseResult نتیجه بستن دوره
type CloseResult struct {
	PeriodID       string `json:"periodId"`
	EntryID        string `json:"entryId"`
	NetProfit      int64  `json:"netProfit"` // مثبت = سود، منفی = زیان
	ClosedAccounts int    `json:"closedAccounts"`
}

// Close دوره را می‌بندد: کنترل‌های پیش‌نیاز، سند اختتامیه و تغییر وضعیت.
func (s *Service) Close(ctx context.Context, periodID, reason, user string) (CloseResult, error) {
	return s.CloseWithKey(ctx, periodID, reason, user, "")
}

// CloseWithKey بستن دوره با قرارداد Idempotency: ارسال مجدد همان کلید، نتیجهٔ
// قبلی را بازپخش می‌کند و سند اختتامیهٔ دوم نمی‌سازد.
func (s *Service) CloseWithKey(ctx context.Context, periodID, reason, user, idempotencyKey string) (CloseResult, error) {
	if user == "" {
		// نرم‌افزار تک‌کاربره محلی است؛ نبود نام کاربر نباید ردپا را بی‌نام کند.
		user = "local"
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return CloseResult{}, fmt.Errorf("cannot begin transaction: %w", err)
	}
	defer tx.Rollback()

	opKey := ""
	contentHash := ""
	if strings.TrimSpace(idempotencyKey) != "" {
		opKey = idempotency.Key("period.close", strings.TrimSpace(idempotencyKey))
		contentHash, err = idempotency.Hash(struct {
			PeriodID string `json:"periodId"`
			Reason   string `json:"reason"`
			User     string `json:"user"`
		}{PeriodID: periodID, Reason: reason, User: user})
		if err != nil {
			return CloseResult{}, err
		}
		var replay CloseResult
		if found, replayErr := idempotency.Replay(ctx, tx, opKey, contentHash, &replay); replayErr != nil {
			return CloseResult{}, replayErr
		} else if found {
			return replay, nil
		}
	}

	var p fiscal.Period
	err = tx.QueryRowContext(ctx,
		`SELECT id, name, start_date, end_date, status FROM fiscal_periods WHERE id = ?`, periodID).
		Scan(&p.ID, &p.Name, &p.StartDate, &p.EndDate, &p.Status)
	if err == sql.ErrNoRows {
		return CloseResult{}, domainerrors.NewWithDetail(domainerrors.CodeNotFound,
			"دوره مالی یافت نشد", periodID)
	}
	if err != nil {
		return CloseResult{}, fmt.Errorf("cannot load period: %w", err)
	}
	if !p.IsOpen() {
		return CloseResult{}, domainerrors.NewWithDetail(domainerrors.CodeConflict,
			"این دوره قبلاً بسته شده است", p.Status)
	}

	// کنترل ۱: ارزش‌گذاری‌های معلق
	var pendingShortfalls, pendingValuations int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM negative_stock_shortfalls WHERE status IN ('pending', 'partial')`).
		Scan(&pendingShortfalls); err != nil {
		return CloseResult{}, fmt.Errorf("cannot count pending shortfalls: %w", err)
	}
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM pending_valuations WHERE status = 'pending'`).
		Scan(&pendingValuations); err != nil {
		return CloseResult{}, fmt.Errorf("cannot count pending valuations: %w", err)
	}
	if pendingShortfalls > 0 || pendingValuations > 0 {
		return CloseResult{}, domainerrors.NewWithDetail(domainerrors.CodeValuationPending,
			"بستن دوره تا تعیین تکلیف ارزش‌گذاری‌های معلق مجاز نیست",
			fmt.Sprintf("کسری معلق: %d، ارزش‌گذاری معلق: %d", pendingShortfalls, pendingValuations))
	}

	// کنترل ۲: سند نامتوازن
	var unbalanced int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM journal_entries je
		  WHERE je.status = 'posted'
		    AND (SELECT COALESCE(SUM(debit), 0) FROM journal_lines WHERE journal_entry_id = je.id)
		      <> (SELECT COALESCE(SUM(credit), 0) FROM journal_lines WHERE journal_entry_id = je.id)`).
		Scan(&unbalanced); err != nil {
		return CloseResult{}, fmt.Errorf("cannot check journal balance: %w", err)
	}
	if unbalanced > 0 {
		return CloseResult{}, domainerrors.NewWithDetail(domainerrors.CodeUnbalancedJournal,
			"سند نامتوازن در دفتر کل وجود دارد", fmt.Sprintf("تعداد: %d", unbalanced))
	}

	// محاسبه مانده حساب‌های سود و زیان در بازه دوره
	rows, err := tx.QueryContext(ctx,
		`SELECT jl.account_code, COALESCE(SUM(jl.debit), 0) - COALESCE(SUM(jl.credit), 0)
		   FROM journal_lines jl
		   JOIN accounts a ON a.code = jl.account_code
		  WHERE jl.financial_date >= ? AND jl.financial_date <= ?
		    AND a.account_type IN ('revenue', 'contra_revenue', 'cost', 'expense')
		    AND jl.account_code <> ?
		  GROUP BY jl.account_code
		 HAVING COALESCE(SUM(jl.debit), 0) - COALESCE(SUM(jl.credit), 0) <> 0
		  ORDER BY jl.account_code`, p.StartDate, p.EndDate, retainedEarningsCode)
	if err != nil {
		return CloseResult{}, fmt.Errorf("cannot compute period result: %w", err)
	}
	type accountNet struct {
		code string
		net  int64
	}
	var nets []accountNet
	for rows.Next() {
		var a accountNet
		if err := rows.Scan(&a.code, &a.net); err != nil {
			rows.Close()
			return CloseResult{}, fmt.Errorf("cannot scan account net: %w", err)
		}
		nets = append(nets, a)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return CloseResult{}, err
	}
	rows.Close()

	if len(nets) == 0 {
		return CloseResult{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"هیچ مانده سود و زیانی برای بستن وجود ندارد")
	}

	// ساخت خطوط اختتامیه: هر حساب با مانده مخالف بسته می‌شود
	var lines []accounting.LineSpec
	var debitTotal, creditTotal int64
	for _, a := range nets {
		if a.net > 0 {
			lines = append(lines, accounting.LineSpec{AccountCode: a.code, Credit: a.net})
			creditTotal, err = money.AddInt64(creditTotal, a.net)
			if err != nil {
				return CloseResult{}, domainerrors.New(domainerrors.CodeValidationFailed,
					"جمع بستانکار سند اختتامیه از محدوده مجاز بیشتر است")
			}
		} else {
			absNet, absErr := money.Money(a.net).AbsChecked()
			if absErr != nil {
				return CloseResult{}, domainerrors.New(domainerrors.CodeValidationFailed,
					"مانده یکی از حساب‌های سود و زیان از محدوده مجاز بیشتر است")
			}
			lines = append(lines, accounting.LineSpec{AccountCode: a.code, Debit: int64(absNet)})
			debitTotal, err = money.AddInt64(debitTotal, int64(absNet))
			if err != nil {
				return CloseResult{}, domainerrors.New(domainerrors.CodeValidationFailed,
					"جمع بدهکار سند اختتامیه از محدوده مجاز بیشتر است")
			}
		}
	}
	// خالص نتیجه به حساب سود و زیان انباشته
	netValue, err := money.Money(debitTotal).Sub(money.Money(creditTotal))
	if err != nil {
		return CloseResult{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"خالص سود و زیان دوره از محدوده مجاز بیشتر است")
	}
	netProfit := int64(netValue)
	if netProfit > 0 {
		lines = append(lines, accounting.LineSpec{AccountCode: retainedEarningsCode, Credit: netProfit})
	} else if netProfit < 0 {
		loss, absErr := money.Money(netProfit).AbsChecked()
		if absErr != nil {
			return CloseResult{}, domainerrors.New(domainerrors.CodeValidationFailed,
				"زیان دوره از محدوده مجاز بیشتر است")
		}
		lines = append(lines, accounting.LineSpec{AccountCode: retainedEarningsCode, Debit: int64(loss)})
	}

	// هر چرخه بستن (بستن، بازگشایی، بستن دوباره) سند اختتامیه مستقل دارد؛
	// کلید ایدمپوتنسی باید شماره چرخه را در خود داشته باشد تا بستن دوباره
	// با تعارض محتوا رد نشود.
	var cycle int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM journal_entries
		  WHERE fiscal_period_id = ? AND source_event_type = 'fiscal_period.closed'`, p.ID).
		Scan(&cycle); err != nil {
		return CloseResult{}, fmt.Errorf("cannot count closing entries: %w", err)
	}
	cycle++

	ev, err := events.Record(ctx, tx, events.BusinessEvent{
		EventType:        events.EventTypeFiscalPeriodClosed,
		SourceDocumentID: p.ID,
		SourceDocType:    "fiscal_period",
		OccurredAt:       time.Now().UTC(),
		FinancialDate:    p.EndDate,
		FiscalPeriodID:   p.ID,
		IdempotencyKey:   fmt.Sprintf("fiscal_period.closed:%s:%d", p.ID, cycle),
		ContentHash:      events.HashContent(p.ID, fmt.Sprint(netProfit), fmt.Sprint(cycle)),
	})
	if err != nil {
		return CloseResult{}, err
	}

	entryID, err := s.acc.PostLines(ctx, tx, accounting.PostLinesRequest{
		EventID:            ev.EventID,
		EventType:          "fiscal_period.closed",
		FinancialDate:      p.EndDate,
		PeriodID:           p.ID,
		Description:        "سند اختتامیه دوره " + p.Name,
		Lines:              lines,
		SourceDocumentID:   p.ID,
		SourceDocumentType: "fiscal_period",
	})
	if err != nil {
		return CloseResult{}, err
	}

	now := time.Now().UTC().UnixMilli()
	if _, err := tx.ExecContext(ctx,
		`UPDATE fiscal_periods
		    SET status = 'closed', closed_at = ?, closed_by = ?, close_reason = ?, is_current = 0
		  WHERE id = ?`, now, nullString(user), nullString(reason), p.ID); err != nil {
		return CloseResult{}, fmt.Errorf("cannot close period: %w", err)
	}
	if err := insertAudit(ctx, tx, "post", "fiscal_period", p.ID, reason, user, now); err != nil {
		return CloseResult{}, err
	}

	result := CloseResult{PeriodID: p.ID, EntryID: entryID, NetProfit: netProfit, ClosedAccounts: len(nets)}
	if opKey != "" {
		if err := idempotency.Begin(ctx, tx, opKey, contentHash); err != nil {
			return CloseResult{}, err
		}
		if err := idempotency.Complete(ctx, tx, opKey, result); err != nil {
			return CloseResult{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return CloseResult{}, fmt.Errorf("cannot commit period close: %w", err)
	}
	return result, nil
}

// Reopen دوره بسته را با ثبت دلیل و ردپا باز می‌کند.
func (s *Service) Reopen(ctx context.Context, periodID, reason, user string) error {
	return s.ReopenWithKey(ctx, periodID, reason, user, "")
}

// ReopenWithKey بازگشایی دوره با قرارداد Idempotency.
func (s *Service) ReopenWithKey(ctx context.Context, periodID, reason, user, idempotencyKey string) error {
	if user == "" {
		user = "local"
	}
	if reason == "" {
		return domainerrors.New(domainerrors.CodeValidationFailed, "دلیل بازگشایی الزامی است")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("cannot begin transaction: %w", err)
	}
	defer tx.Rollback()

	opKey := ""
	contentHash := ""
	if strings.TrimSpace(idempotencyKey) != "" {
		opKey = idempotency.Key("period.reopen", strings.TrimSpace(idempotencyKey))
		contentHash, err = idempotency.Hash(struct {
			PeriodID string `json:"periodId"`
			Reason   string `json:"reason"`
			User     string `json:"user"`
		}{PeriodID: periodID, Reason: reason, User: user})
		if err != nil {
			return err
		}
		var replay struct {
			PeriodID string `json:"periodId"`
		}
		if found, replayErr := idempotency.Replay(ctx, tx, opKey, contentHash, &replay); replayErr != nil {
			return replayErr
		} else if found {
			return nil
		}
	}

	var status string
	err = tx.QueryRowContext(ctx, `SELECT status FROM fiscal_periods WHERE id = ?`, periodID).Scan(&status)
	if err == sql.ErrNoRows {
		return domainerrors.NewWithDetail(domainerrors.CodeNotFound, "دوره مالی یافت نشد", periodID)
	}
	if err != nil {
		return fmt.Errorf("cannot load period: %w", err)
	}
	if status != "closed" {
		return domainerrors.NewWithDetail(domainerrors.CodeConflict,
			"فقط دوره بسته قابل بازگشایی است", status)
	}

	now := time.Now().UTC().UnixMilli()
	// فقط یک دوره می‌تواند جاری باشد؛ بازگشایی یک دورهٔ قدیمی نباید دورهٔ جاری
	// دیگری را هم‌زمان جاری نگه دارد.
	if _, err := tx.ExecContext(ctx,
		`UPDATE fiscal_periods SET is_current = CASE WHEN id = ? THEN 1 ELSE 0 END`, periodID); err != nil {
		return fmt.Errorf("cannot mark reopened period current: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE fiscal_periods SET status = 'reopened', closed_at = NULL, closed_by = NULL
		  WHERE id = ?`, periodID); err != nil {
		return fmt.Errorf("cannot reopen period: %w", err)
	}
	if err := insertAudit(ctx, tx, "reopen", "fiscal_period", periodID, reason, user, now); err != nil {
		return err
	}
	if opKey != "" {
		if err := idempotency.Begin(ctx, tx, opKey, contentHash); err != nil {
			return err
		}
		if err := idempotency.Complete(ctx, tx, opKey, struct {
			PeriodID string `json:"periodId"`
		}{PeriodID: periodID}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func insertAudit(ctx context.Context, tx *sql.Tx, action, entityType, entityID, reason, user string, now int64) error {
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO audit_logs (id, timestamp, user_name, action, entity_type, entity_id, reason, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		ids.New("aud"), now, nullString(user), action, entityType, entityID, nullString(reason), now,
	); err != nil {
		return fmt.Errorf("cannot insert audit log: %w", err)
	}
	return nil
}

func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}
