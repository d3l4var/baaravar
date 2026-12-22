// Package stockadj — موجودی اولیه و تعدیل دستی انبار
//
// چهار نوع سند پشتیبانی می‌شود:
//
//	opening  → موجودی اولیه (بدهکار ۱۳۰۱ / بستانکار ۳۰۰۱ سرمایه؛ آورده مالک، نه درآمد)
//	in       → اضافه‌شمارش (بدهکار ۱۳۰۱ / بستانکار ۵۴۰۱)
//	out      → کسری شمارش (بدهکار ۵۴۰۱ / بستانکار ۱۳۰۱)
//	damage   → ضایعات (بدهکار ۵۴۰۱ / بستانکار ۱۳۰۱)
//
// ارزش‌گذاری: ورودی با بهای واحد اعلامی کاربر؛ خروجی با موتور بهای تمام‌شده
// تا «ارزش انبار == مانده ۱۳۰۱» حفظ شود.
package stockadj

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/d3l4var/baaravar/internal/accounting"
	"github.com/d3l4var/baaravar/internal/audit"
	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/core/events"
	"github.com/d3l4var/baaravar/internal/core/idempotency"
	"github.com/d3l4var/baaravar/internal/core/ids"
	"github.com/d3l4var/baaravar/internal/core/money"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/fiscal"
	"github.com/d3l4var/baaravar/internal/inventory"
)

// Kind نوع تعدیل
type Kind string

const (
	KindOpening Kind = "opening"
	KindIn      Kind = "in"
	KindOut     Kind = "out"
	KindDamage  Kind = "damage"
)

// Request درخواست تعدیل
type Request struct {
	IdempotencyKey string
	Kind           Kind
	ProductID      string
	Quantity       int64 // همیشه مثبت
	UnitCost       int64 // برای opening و in الزامی
	FinancialDate  string
	Reason         string
	LocationID     string // پیش‌فرض loc-main
}

// Result نتیجه
type Result struct {
	StockDocumentID string `json:"stockDocumentId"`
	Kind            string `json:"kind"`
	Quantity        int64  `json:"quantity"`
	Value           int64  `json:"value"`
}

// Item ردیف فهرست تعدیل‌ها
type Item struct {
	StockDocumentID string `json:"stockDocumentId"`
	Kind            string `json:"kind"`
	FinancialDate   string `json:"financialDate"`
	SKU             string `json:"sku"`
	ProductName     string `json:"productName"`
	Quantity        int64  `json:"quantity"`
	Reason          string `json:"reason,omitempty"`
}

// Service سرویس تعدیل موجودی
type Service struct {
	db   *sql.DB
	inv  *inventory.Service
	cost *costing.Engine
	acc  *accounting.Engine
}

// New ایجاد سرویس
func New(db *sql.DB) *Service {
	return &Service{db: db, inv: inventory.New(), cost: costing.New(db), acc: accounting.New(db)}
}

func docType(k Kind) (string, error) {
	switch k {
	case KindOpening:
		return "opening_balance", nil
	case KindIn:
		return "adjustment_in", nil
	case KindOut:
		return "adjustment_out", nil
	case KindDamage:
		return "damage", nil
	}
	return "", domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
		"نوع تعدیل نامعتبر است", string(k))
}

// Create تعدیل را ثبت می‌کند: سند انبار + ارزش‌گذاری + سند حسابداری، اتمیک.
func (s *Service) Create(ctx context.Context, req Request) (Result, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Result{}, fmt.Errorf("cannot begin transaction: %w", err)
	}
	defer tx.Rollback()

	opKey, contentHash, err := adjustmentIdentity(req)
	if err != nil {
		return Result{}, err
	}
	if opKey != "" {
		var replay Result
		if found, err := idempotency.Replay(ctx, tx, opKey, contentHash, &replay); err != nil {
			return Result{}, err
		} else if found {
			return replay, nil
		}
	}

	res, err := s.CreateTx(ctx, tx, req)
	if err != nil {
		return Result{}, err
	}
	if err := idempotency.Complete(ctx, tx, opKey, res); err != nil {
		return Result{}, err
	}
	if err := tx.Commit(); err != nil {
		return Result{}, fmt.Errorf("cannot commit adjustment: %w", err)
	}
	return res, nil
}

// adjustmentIdentity کلید و هش محتوای درخواست تعدیل را می‌سازد.
// برای فراخوانی‌های داخلی (انبارگردانی) که کلید درخواست ندارند، هر دو خالی است.
func adjustmentIdentity(req Request) (opKey, contentHash string, err error) {
	if req.IdempotencyKey == "" {
		return "", "", nil
	}
	opKey = idempotency.Key("stock.adjustment", req.IdempotencyKey)
	contentHash, err = idempotency.Hash(req)
	if err != nil {
		return "", "", err
	}
	return opKey, contentHash, nil
}

// CreateTx نسخهٔ تراکنشی Create برای اسناد مرکب (مثل انبارگردانی) که باید
// چند تعدیل را در یک تراکنش ثبت کنند.
func (s *Service) CreateTx(ctx context.Context, tx *sql.Tx, req Request) (Result, error) {
	stockType, err := docType(req.Kind)
	if err != nil {
		return Result{}, err
	}
	if req.Quantity <= 0 {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"مقدار باید بزرگ‌تر از صفر باشد")
	}
	if req.FinancialDate == "" {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"تاریخ مالی الزامی است")
	}
	inbound := req.Kind == KindOpening || req.Kind == KindIn
	if inbound && req.UnitCost <= 0 {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"بهای واحد برای ورود موجودی الزامی است")
	}
	location := req.LocationID
	if location == "" {
		location = "loc-main"
	}

	period, err := fiscal.RequireOpen(ctx, tx, req.FinancialDate)
	if err != nil {
		return Result{}, err
	}

	stockDocID := ids.New("stk")
	eventKey := "stock.adjusted:" + stockDocID
	eventHash := events.HashContent(stockDocID, string(req.Kind),
		req.ProductID, fmt.Sprint(req.Quantity))
	if opKey, contentHash, idErr := adjustmentIdentity(req); idErr != nil {
		return Result{}, idErr
	} else if opKey != "" {
		eventKey, eventHash = opKey, contentHash
	}
	ev, err := events.Record(ctx, tx, events.BusinessEvent{
		EventType:        events.EventTypeStockAdjusted,
		SourceDocumentID: stockDocID,
		SourceDocType:    "stock_document",
		OccurredAt:       time.Now().UTC(),
		FinancialDate:    req.FinancialDate,
		FiscalPeriodID:   period.ID,
		IdempotencyKey:   eventKey,
		ContentHash:      eventHash,
	})
	if err != nil {
		return Result{}, err
	}

	delta := req.Quantity
	if !inbound {
		delta = -req.Quantity
	}
	if _, err := s.inv.PostDocument(ctx, tx, inventory.Document{
		EventID:            ev.EventID,
		DocumentType:       stockType,
		FinancialDate:      req.FinancialDate,
		SourceDocumentID:   stockDocID,
		SourceDocumentType: "stock_document",
		Reason:             req.Reason,
	}, []inventory.Line{{
		ProductID:     req.ProductID,
		LocationID:    location,
		QuantityDelta: delta,
	}}); err != nil {
		return Result{}, err
	}

	var value, costAdjustment int64
	if inbound {
		// حاصل‌ضرب باید checked باشد؛ ضرب خام می‌تواند به مقدار مثبت نادرست
		// سرریز کند و ارزش موجودی و سند حسابداری را هم‌زمان خراب کند.
		v, err := money.MulInt64(req.Quantity, req.UnitCost)
		if err != nil {
			return Result{}, domainerrors.New(domainerrors.CodeValidationFailed,
				"حاصل‌ضرب مقدار و بهای واحد از محدوده مجاز بیشتر است")
		}
		value = v
		settlement, err := s.cost.Receive(ctx, tx, costing.Receipt{
			EventID:            ev.EventID,
			ProductID:          req.ProductID,
			FinancialDate:      req.FinancialDate,
			Quantity:           req.Quantity,
			UnitCost:           req.UnitCost,
			TotalValue:         value,
			SourceDocumentID:   stockDocID,
			SourceDocumentType: "stock_document",
		})
		if err != nil {
			return Result{}, err
		}
		costAdjustment = settlement.Adjustment
	} else {
		issue, err := s.cost.Issue(ctx, tx, costing.IssueRequest{
			EventID:            ev.EventID,
			ProductID:          req.ProductID,
			FinancialDate:      req.FinancialDate,
			Quantity:           req.Quantity,
			SourceDocumentID:   stockDocID,
			SourceDocumentType: "stock_document",
		})
		if err != nil {
			return Result{}, err
		}
		value = issue.Amount
	}

	if value > 0 {
		override := map[string]string{}
		switch {
		case req.Kind == KindOpening:
			// موجودی اولیه، آورده مالک است نه درآمد: بدهکار ۱۳۰۱ / بستانکار ۳۰۰۱
			override = map[string]string{"5401": "3001"}
		case !inbound:
			// کاهش موجودی: جهت سند برعکس می‌شود (بدهکار ۵۴۰۱ / بستانکار ۱۳۰۱)
			override = map[string]string{"1301": "5401", "5401": "1301"}
		}
		if _, err := s.acc.Post(ctx, tx, accounting.PostRequest{
			EventID:            ev.EventID,
			EventType:          "stock.adjusted",
			FinancialDate:      req.FinancialDate,
			PeriodID:           period.ID,
			Description:        "تعدیل موجودی انبار",
			Amounts:            accounting.Amounts{Amount: value},
			Override:           override,
			SourceDocumentID:   stockDocID,
			SourceDocumentType: "stock_document",
		}); err != nil {
			return Result{}, err
		}
	}
	// اگر تعدیل ورودی کسری موجودی را تسویه کرده باشد، اختلاف بهای واقعی و
	// موقت باید مثل خرید در حساب‌های ۵۰۰۱/۱۳۰۱ ثبت شود؛ وگرنه ۱۳۰۱ با ارزش
	// موجودی موتور بهای تمام‌شده واگرا می‌شود.
	if costAdjustment != 0 {
		if _, err := s.acc.Post(ctx, tx, accounting.PostRequest{
			EventID:            ev.EventID,
			EventType:          "inventory.revalued",
			FinancialDate:      req.FinancialDate,
			PeriodID:           period.ID,
			Description:        "تعدیل بهای تمام‌شده کسری موجودی — تعدیل انبار",
			Amounts:            accounting.Amounts{Amount: costAdjustment},
			SourceDocumentID:   stockDocID,
			SourceDocumentType: "stock_document",
		}); err != nil {
			return Result{}, err
		}
	}

	if err := audit.Record(ctx, tx, audit.Entry{
		Action: "create", EntityType: "stock_document", EntityID: stockDocID,
		Reason: "سند " + stockType,
	}); err != nil {
		return Result{}, err
	}

	return Result{
		StockDocumentID: stockDocID,
		Kind:            string(req.Kind),
		Quantity:        req.Quantity,
		Value:           value,
	}, nil
}

// List تعدیل‌های انبار را فهرست می‌کند.
func (s *Service) List(ctx context.Context, productID, from, to string) ([]Item, error) {
	if from == "" {
		from = "0000-01-01"
	}
	if to == "" {
		to = "9999-12-31"
	}
	query := `SELECT sd.id, sd.document_type, sd.financial_date, p.sku, p.name,
	                 sm.quantity_delta, COALESCE(sd.reason, '')
	            FROM stock_documents sd
	            JOIN stock_movements sm ON sm.stock_document_id = sd.id
	            JOIN products p ON p.id = sm.product_id
	           WHERE sd.document_type IN ('opening_balance','adjustment_in','adjustment_out','damage')
	             AND sd.document_status = 'posted'
	             AND sd.financial_date >= ? AND sd.financial_date <= ?`
	args := []any{from, to}
	if productID != "" {
		query += " AND sm.product_id = ?"
		args = append(args, productID)
	}
	query += " ORDER BY sd.financial_date DESC, sd.created_at DESC"

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("cannot list adjustments: %w", err)
	}
	defer rows.Close()

	out := []Item{}
	for rows.Next() {
		var it Item
		var docType string
		if err := rows.Scan(&it.StockDocumentID, &docType, &it.FinancialDate,
			&it.SKU, &it.ProductName, &it.Quantity, &it.Reason); err != nil {
			return nil, fmt.Errorf("cannot scan adjustment: %w", err)
		}
		it.Kind = kindOf(docType)
		out = append(out, it)
	}
	return out, rows.Err()
}

func kindOf(docType string) string {
	switch docType {
	case "opening_balance":
		return string(KindOpening)
	case "adjustment_in":
		return string(KindIn)
	case "adjustment_out":
		return string(KindOut)
	case "damage":
		return string(KindDamage)
	}
	return docType
}
