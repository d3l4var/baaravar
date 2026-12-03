// Package purchasing — ثبت خرید و اثرات اتمیک آن
//
// چرخه خرید: سند خرید (با Snapshot) → ورود انبار → لایه بهای تمام‌شده
// (و تسویه کسری‌های قبلی) → سند دفتر کل → پرداختنی/پرداخت.
package purchasing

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
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/fiscal"
	"github.com/d3l4var/baaravar/internal/inventory"
)

// Item قلم فاکتور خرید
type Item struct {
	ProductID    string
	Quantity     int64
	UnitPrice    int64
	LineDiscount int64
}

// PurchaseRequest درخواست ثبت خرید
type PurchaseRequest struct {
	SupplierID     string
	FinancialDate  string
	Items          []Item
	PaidTotal      int64
	Notes          string
	IdempotencyKey string
}

// Result نتیجه ثبت خرید
type Result struct {
	PurchaseID     string
	DocumentNo     string
	EventID        string
	Subtotal       int64
	Discount       int64
	Total          int64
	Paid           int64
	Due            int64
	CostAdjustment int64 // تعدیل بهای تمام‌شده ناشی از تسویه کسری
}

// Service سرویس خرید
type Service struct {
	db   *sql.DB
	inv  *inventory.Service
	cost *costing.Engine
	acc  *accounting.Engine
}

// New ایجاد سرویس خرید
func New(db *sql.DB) *Service {
	return &Service{db: db, inv: inventory.New(), cost: costing.New(db), acc: accounting.New(db)}
}

// Post خرید را ثبت و قطعی می‌کند (فاکتور و دریافت کالا هم‌زمان).
func (s *Service) Post(ctx context.Context, req PurchaseRequest) (Result, error) {
	if len(req.Items) == 0 {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed, "فاکتور خرید بدون قلم مجاز نیست")
	}
	if req.SupplierID == "" {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed, "تأمین‌کننده الزامی است")
	}
	if req.FinancialDate == "" {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed, "تاریخ مالی الزامی است")
	}
	var subtotal, discount int64
	for i, it := range req.Items {
		if it.ProductID == "" || it.Quantity <= 0 {
			return Result{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"کالا و مقدار مثبت در هر قلم الزامی است", fmt.Sprintf("قلم %d", i+1))
		}
		if it.UnitPrice < 0 || it.LineDiscount < 0 {
			return Result{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"قیمت و تخفیف نمی‌توانند منفی باشند", fmt.Sprintf("قلم %d", i+1))
		}
		if it.Quantity*it.UnitPrice-it.LineDiscount < 0 {
			return Result{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"تخفیف سطر از مبلغ سطر بیشتر است", fmt.Sprintf("قلم %d", i+1))
		}
		subtotal += it.Quantity * it.UnitPrice
		discount += it.LineDiscount
	}
	total := subtotal - discount
	if req.PaidTotal < 0 || req.PaidTotal > total {
		return Result{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"مبلغ پرداختی نامعتبر است", fmt.Sprintf("پرداخت: %d، مبلغ فاکتور: %d", req.PaidTotal, total))
	}
	due := total - req.PaidTotal

	purchaseID := ids.New("pur")
	key := req.IdempotencyKey
	if key == "" {
		key = "purchase.posted:" + purchaseID
	}

	var result Result
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		period, err := fiscal.RequireOpen(ctx, tx, req.FinancialDate)
		if err != nil {
			return err
		}
		docNo, err := audit.NextDocumentNo(ctx, tx, "purchase", period.ID, "P-"+yearOf(req.FinancialDate), 6)
		if err != nil {
			return err
		}
		ev, err := events.Record(ctx, tx, events.BusinessEvent{
			EventType:        events.EventTypePurchasePosted,
			SourceDocumentID: purchaseID,
			SourceDocType:    "purchase",
			OccurredAt:       time.Now().UTC(),
			FinancialDate:    req.FinancialDate,
			FiscalPeriodID:   period.ID,
			IdempotencyKey:   key,
			ContentHash:      events.HashContent(purchaseID, fmt.Sprint(total), fmt.Sprint(len(req.Items))),
		})
		if err != nil {
			return err
		}
		if ev.Replayed {
			return domainerrors.NewWithDetail(domainerrors.CodeConflict,
				"این خرید قبلاً ثبت شده است", purchaseID)
		}

		paymentStatus := "unpaid"
		switch {
		case due == 0:
			paymentStatus = "paid"
		case req.PaidTotal > 0:
			paymentStatus = "partial"
		}

		now := time.Now().UTC().UnixMilli()
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO purchases
			 (id, document_no, business_event_id, supplier_id, financial_date, receipt_date,
			  fiscal_period_id, subtotal, discount_total, tax_deductible, tax_nondeductible,
			  landed_cost_total, total, paid_total, due_total, invoice_status, receipt_status,
			  payment_status, notes, created_at, updated_at, posted_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 0, 0, ?, ?, ?, 'posted', 'received', ?, ?, ?, ?, ?)`,
			purchaseID, docNo, ev.EventID, req.SupplierID, req.FinancialDate, req.FinancialDate,
			period.ID, subtotal, discount, total, req.PaidTotal, due, paymentStatus,
			nullString(req.Notes), now, now, now,
		); err != nil {
			return fmt.Errorf("cannot insert purchase: %w", err)
		}

		stockLines := make([]inventory.Line, 0, len(req.Items))
		var costAdjustment int64
		for i, it := range req.Items {
			name, sku, unitID, unitName, err := s.productSnapshot(ctx, tx, it.ProductID)
			if err != nil {
				return err
			}
			lineTotal := it.Quantity*it.UnitPrice - it.LineDiscount
			itemID := ids.New("pi")
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO purchase_items
				 (id, purchase_id, line_order, product_id, product_unit_id, product_name_snapshot,
				  product_sku_snapshot, unit_name_snapshot, quantity, quantity_base, unit_price,
				  line_discount, line_tax, line_total, landed_cost_allocated, received_quantity,
				  returned_quantity, created_at)
				 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, 0, ?, 0, ?)`,
				itemID, purchaseID, i+1, it.ProductID, unitID, name, sku, unitName,
				it.Quantity, it.Quantity, it.UnitPrice, it.LineDiscount, lineTotal,
				it.Quantity, now,
			); err != nil {
				return fmt.Errorf("cannot insert purchase item: %w", err)
			}

			// بهای واحد پس از تخفیف سطر — همان مبنای لایه ارزش‌گذاری
			unitCost := it.UnitPrice
			if it.LineDiscount > 0 {
				unitCost = lineTotal / it.Quantity
			}
			settlement, err := s.cost.Receive(ctx, tx, costing.Receipt{
				EventID:            ev.EventID,
				ProductID:          it.ProductID,
				FinancialDate:      req.FinancialDate,
				Quantity:           it.Quantity,
				UnitCost:           unitCost,
				SourceDocumentID:   purchaseID,
				SourceDocumentType: "purchase",
				PurchaseItemID:     itemID,
			})
			if err != nil {
				return err
			}
			costAdjustment += settlement.Adjustment

			stockLines = append(stockLines, inventory.Line{
				ProductID:     it.ProductID,
				LocationID:    mainLocation,
				QuantityDelta: it.Quantity,
			})
		}

		if _, err := s.inv.PostDocument(ctx, tx, inventory.Document{
			EventID:            ev.EventID,
			DocumentType:       "purchase_receipt",
			FinancialDate:      req.FinancialDate,
			SourceDocumentID:   purchaseID,
			SourceDocumentType: "purchase",
		}, stockLines); err != nil {
			return err
		}

		if _, err := s.acc.Post(ctx, tx, accounting.PostRequest{
			EventID:            ev.EventID,
			EventType:          "purchase.posted",
			FinancialDate:      req.FinancialDate,
			PeriodID:           period.ID,
			Description:        "خرید " + docNo,
			Amounts:            accounting.Amounts{Subtotal: subtotal, Discount: discount, Total: total, Amount: total},
			SourceDocumentID:   purchaseID,
			SourceDocumentType: "purchase",
		}); err != nil {
			return err
		}
		if req.PaidTotal > 0 {
			if _, err := s.acc.Post(ctx, tx, accounting.PostRequest{
				EventID:            ev.EventID,
				EventType:          "purchase.cash_paid",
				FinancialDate:      req.FinancialDate,
				PeriodID:           period.ID,
				Description:        "پرداخت هم‌زمان با خرید " + docNo,
				Amounts:            accounting.Amounts{Amount: req.PaidTotal},
				SourceDocumentID:   purchaseID,
				SourceDocumentType: "purchase",
			}); err != nil {
				return err
			}
		}
		if costAdjustment != 0 {
			if _, err := s.acc.Post(ctx, tx, accounting.PostRequest{
				EventID:            ev.EventID,
				EventType:          "inventory.revalued",
				FinancialDate:      req.FinancialDate,
				PeriodID:           period.ID,
				Description:        "تعدیل بهای تمام‌شده کسری موجودی " + docNo,
				Amounts:            accounting.Amounts{Amount: costAdjustment},
				SourceDocumentID:   purchaseID,
				SourceDocumentType: "purchase",
			}); err != nil {
				return err
			}
		}

		if due > 0 {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO payables
				 (id, contact_id, source_document_id, source_document_type, business_event_id,
				  original_amount, allocated_amount, balance, status, created_at)
				 VALUES (?, ?, ?, 'purchase', ?, ?, ?, ?, ?, ?)`,
				ids.New("pay"), req.SupplierID, purchaseID, ev.EventID,
				total, req.PaidTotal, due, payableStatus(due, req.PaidTotal), now,
			); err != nil {
				return fmt.Errorf("cannot insert payable: %w", err)
			}
		}

		result = Result{
			PurchaseID: purchaseID, DocumentNo: docNo, EventID: ev.EventID,
			Subtotal: subtotal, Discount: discount, Total: total,
			Paid: req.PaidTotal, Due: due, CostAdjustment: costAdjustment,
		}
		return nil
	})
	if err != nil {
		return Result{}, err
	}
	return result, nil
}

func (s *Service) productSnapshot(ctx context.Context, tx *sql.Tx, productID string) (name, sku, unitID, unitName string, err error) {
	err = tx.QueryRowContext(ctx,
		`SELECT p.name, p.sku, pu.id, u.name
		   FROM products p
		   JOIN product_units pu ON pu.product_id = p.id AND pu.is_base = 1
		   JOIN units u ON u.id = pu.unit_id
		  WHERE p.id = ?`, productID).Scan(&name, &sku, &unitID, &unitName)
	if err == sql.ErrNoRows {
		return "", "", "", "", domainerrors.NewWithDetail(domainerrors.CodeProductNotFound,
			"کالا یا واحد پایه آن یافت نشد", productID)
	}
	if err != nil {
		return "", "", "", "", fmt.Errorf("cannot load product snapshot: %w", err)
	}
	return name, sku, unitID, unitName, nil
}

func (s *Service) withTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("cannot begin transaction: %w", err)
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

const mainLocation = "loc-main"

func payableStatus(due, paid int64) string {
	if due <= 0 {
		return "settled"
	}
	if paid > 0 {
		return "partial"
	}
	return "open"
}

func yearOf(date string) string {
	if len(date) >= 4 {
		return date[:4]
	}
	return date
}

func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}
