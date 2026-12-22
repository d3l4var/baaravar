// Package purchasing — ثبت خرید، پیش‌نویس سند و اثرات اتمیک آن
//
// چرخه خرید: پیش‌نویس سند (با Snapshot) → قطعی‌سازی: ورود انبار → لایه بهای
// تمام‌شده (و تسویه کسری‌های قبلی) → سند دفتر کل → پرداختنی/پرداخت.
package purchasing

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/d3l4var/baaravar/internal/accounting"
	"github.com/d3l4var/baaravar/internal/audit"
	"github.com/d3l4var/baaravar/internal/cash"
	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/core/events"
	"github.com/d3l4var/baaravar/internal/core/idempotency"
	"github.com/d3l4var/baaravar/internal/core/ids"
	"github.com/d3l4var/baaravar/internal/core/money"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/fiscal"
	"github.com/d3l4var/baaravar/internal/inventory"
	"github.com/d3l4var/baaravar/internal/tax"
)

// Item قلم فاکتور خرید
type Item struct {
	ProductID string
	// ProductUnitID واحد انتخابی سطر؛ خالی = واحد پایه
	ProductUnitID string
	Quantity      int64 // مقدار در واحد انتخابی
	UnitPrice     int64 // قیمت یک واحد انتخابی
	LineDiscount  int64
	// Tax مالیات سطر (ریال). صفر = محاسبه خودکار از نرخ تنظیمات.
	Tax int64
}

// PurchaseRequest درخواست ثبت یا پیش‌نویس خرید
type PurchaseRequest struct {
	InvoiceDiscountTotal int64 // تخفیف کل فاکتور، پیش از مالیات و هزینه جانبی
	SupplierID           string
	FinancialDate        string
	Items                []Item
	// LandedCost هزینه‌های جانبی خرید (حمل، بیمه، عوارض) که به بهای تمام‌شده
	// اقلام سرشکن می‌شود.
	LandedCost     int64
	PaidTotal      int64
	Notes          string
	IdempotencyKey string
}

// Result نتیجه ثبت خرید
type Result struct {
	PurchaseID     string `json:"purchaseId"`
	DocumentNo     string `json:"documentNo"`
	EventID        string `json:"eventId"`
	Subtotal       int64  `json:"subtotal"`
	Discount       int64  `json:"discount"`
	Total          int64  `json:"total"`
	Paid           int64  `json:"paid"`
	Due            int64  `json:"due"`
	CostAdjustment int64  `json:"costAdjustment"` // تعدیل بهای تمام‌شده ناشی از تسویه کسری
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

type purchaseTotals struct {
	subtotal int64
	discount int64
	total    int64
	due      int64
}

type purchaseItemRow struct {
	id                       string
	product                  string
	quantity                 int64
	quantityBase             int64
	unitCost                 int64
	totalValue               int64
	invoiceDiscountAllocated int64
}

func (r PurchaseRequest) validate() (purchaseTotals, error) {
	if r.LandedCost < 0 {
		return purchaseTotals{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"هزینه جانبی خرید نمی‌تواند منفی باشد")
	}
	if r.InvoiceDiscountTotal < 0 {
		return purchaseTotals{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"تخفیف کل فاکتور نمی‌تواند منفی باشد")
	}
	if len(r.Items) == 0 {
		return purchaseTotals{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"فاکتور خرید بدون قلم مجاز نیست")
	}
	if r.SupplierID == "" {
		return purchaseTotals{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"تأمین‌کننده الزامی است")
	}
	if r.FinancialDate == "" {
		return purchaseTotals{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"تاریخ مالی الزامی است")
	}

	var t purchaseTotals
	weights := make([]int64, 0, len(r.Items))
	for i, it := range r.Items {
		if it.ProductID == "" || it.Quantity <= 0 || it.UnitPrice <= 0 ||
			it.LineDiscount < 0 || it.Tax < 0 {
			return purchaseTotals{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"کالا، مقدار، قیمت و تخفیف قلم نامعتبر است", fmt.Sprintf("قلم %d", i+1))
		}
		lineAmount, err := money.MulInt64(it.Quantity, it.UnitPrice)
		if err != nil {
			return purchaseTotals{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"مبلغ سطر از محدوده مجاز بیشتر است", fmt.Sprintf("قلم %d", i+1))
		}
		if lineAmount < it.LineDiscount {
			return purchaseTotals{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"تخفیف سطر از مبلغ سطر بیشتر است", fmt.Sprintf("قلم %d", i+1))
		}
		t.subtotal, err = money.AddInt64(t.subtotal, lineAmount)
		if err != nil {
			return purchaseTotals{}, domainerrors.New(domainerrors.CodeValidationFailed,
				"جمع مبلغ فاکتور از محدوده مجاز بیشتر است")
		}
		t.discount, err = money.AddInt64(t.discount, it.LineDiscount)
		if err != nil {
			return purchaseTotals{}, domainerrors.New(domainerrors.CodeValidationFailed,
				"جمع تخفیف فاکتور از محدوده مجاز بیشتر است")
		}
		weights = append(weights, lineAmount-it.LineDiscount)
	}

	var weightSum int64
	for _, weight := range weights {
		var err error
		weightSum, err = money.AddInt64(weightSum, weight)
		if err != nil {
			return purchaseTotals{}, domainerrors.New(domainerrors.CodeValidationFailed,
				"جمع خالص اقلام از محدوده مجاز بیشتر است")
		}
	}
	if r.InvoiceDiscountTotal > weightSum || (weightSum == 0 && r.InvoiceDiscountTotal != 0) {
		return purchaseTotals{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"تخفیف کل فاکتور نمی‌تواند از جمع خالص اقلام پس از تخفیف سطری بیشتر باشد")
	}
	var err error
	t.discount, err = money.AddInt64(t.discount, r.InvoiceDiscountTotal)
	if err != nil {
		return purchaseTotals{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"جمع تخفیف فاکتور از محدوده مجاز بیشتر است")
	}
	net, err := money.Money(t.subtotal).Sub(money.Money(t.discount))
	if err != nil {
		return purchaseTotals{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"مبلغ خالص فاکتور از محدوده مجاز خارج است")
	}
	withLanded, err := net.Add(money.Money(r.LandedCost))
	if err != nil {
		return purchaseTotals{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"مبلغ نهایی فاکتور از محدوده مجاز بیشتر است")
	}
	t.total = int64(withLanded)
	if r.PaidTotal < 0 {
		return purchaseTotals{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"مبلغ پرداختی نامعتبر است", fmt.Sprintf("پرداخت: %d", r.PaidTotal))
	}
	t.due = t.total - r.PaidTotal
	return t, nil
}

// ReturnItem قلم برگشت خرید
type ReturnItem struct {
	PurchaseItemID string
	Quantity       int64
}

// ReturnRequest درخواست برگشت به تأمین‌کننده
type ReturnRequest struct {
	IdempotencyKey string
	PurchaseID     string
	FinancialDate  string
	Items          []ReturnItem
	Notes          string
}

// ReturnResult نتیجه برگشت خرید
type ReturnResult struct {
	ReturnID     string `json:"returnId"`
	DocumentNo   string `json:"documentNo"`
	ReturnTotal  int64  `json:"returnTotal"`
	RemovedValue int64  `json:"removedValue"`
}

// Return برگشت کالا به تأمین‌کننده را ثبت می‌کند.
//
// ارزش خروج انبار از موتور بهای تمام‌شده گرفته می‌شود و همان مبلغ در دفتر
// (بدهکار ۲۱۰۱ / بستانکار ۱۳۰۱) ثبت می‌شود تا تغییرناپذیری «ارزش انبار ==
// مانده ۱۳۰۱» حفظ شود. اگر فاکتور خرید نسیه باشد، بدهی تأمین‌کننده کاهش
// می‌یابد؛ در خرید نقدی، مانده بدهکار تأمین‌کننده (طلب ما) ایجاد می‌شود.
func (s *Service) Return(ctx context.Context, req ReturnRequest) (ReturnResult, error) {
	if len(req.Items) == 0 {
		return ReturnResult{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"برگشت بدون قلم مجاز نیست")
	}
	if req.FinancialDate == "" {
		return ReturnResult{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"تاریخ مالی الزامی است")
	}

	returnID := ids.New("pret")
	var result ReturnResult
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		opKey := ""
		contentHash := ""
		if req.IdempotencyKey != "" {
			opKey = idempotency.Key("purchase.return", req.IdempotencyKey)
			var hashErr error
			contentHash, hashErr = idempotency.Hash(req)
			if hashErr != nil {
				return hashErr
			}
			var replay ReturnResult
			if found, replayErr := idempotency.Replay(ctx, tx, opKey, contentHash, &replay); replayErr != nil {
				return replayErr
			} else if found {
				result = replay
				return nil
			}
		}
		period, err := fiscal.RequireOpen(ctx, tx, req.FinancialDate)
		if err != nil {
			return err
		}

		var status string
		var supplierID string
		var dueTotal int64
		if err := tx.QueryRowContext(ctx,
			`SELECT invoice_status, supplier_id, due_total FROM purchases WHERE id = ?`, req.PurchaseID).
			Scan(&status, &supplierID, &dueTotal); err != nil {
			if err == sql.ErrNoRows {
				return domainerrors.NewWithDetail(domainerrors.CodeDocumentNotFound,
					"فاکتور خرید یافت نشد", req.PurchaseID)
			}
			return fmt.Errorf("cannot load purchase: %w", err)
		}
		if status != "posted" {
			return domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"برگشت فقط برای فاکتور قطعی مجاز است", status)
		}

		// نوع سند در جدول شماره‌گذاری فقط 'return' است؛ پیشوند PR- آن را از
		// برگشت فروش (SR-) جدا می‌کند.
		docNo, err := audit.NextDocumentNo(ctx, tx, "return", period.ID,
			"PR-"+yearOf(req.FinancialDate), 6)
		if err != nil {
			return err
		}
		eventKey := "purchase.returned:" + returnID
		eventHash := events.HashContent(returnID, req.PurchaseID, fmt.Sprint(len(req.Items)))
		if opKey != "" {
			eventKey = opKey
			eventHash = contentHash
		}
		ev, err := events.Record(ctx, tx, events.BusinessEvent{
			EventType:        events.EventTypePurchaseReturned,
			SourceDocumentID: returnID,
			SourceDocType:    "purchase",
			OccurredAt:       time.Now().UTC(),
			FinancialDate:    req.FinancialDate,
			FiscalPeriodID:   period.ID,
			IdempotencyKey:   eventKey,
			ContentHash:      eventHash,
		})
		if err != nil {
			return err
		}

		now := time.Now().UTC().UnixMilli()
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO purchase_returns
			 (id, business_event_id, original_purchase_id, document_no, financial_date,
			  fiscal_period_id, return_total, document_status, notes, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, 0, 'posted', ?, ?)`,
			returnID, ev.EventID, req.PurchaseID, docNo, req.FinancialDate, period.ID,
			nullString(req.Notes), now); err != nil {
			return fmt.Errorf("cannot insert purchase return: %w", err)
		}

		// Aggregate repeated purchase-item IDs before validation and allocation.
		// Otherwise each duplicate line would read the same pre-update returned
		// quantity and could bypass the original-quantity ceiling.
		aggregatedItems := make([]ReturnItem, 0, len(req.Items))
		itemIndexes := make(map[string]int, len(req.Items))
		for _, item := range req.Items {
			if item.PurchaseItemID == "" || item.Quantity <= 0 {
				return domainerrors.New(domainerrors.CodeValidationFailed,
					"قلم و مقدار مثبت برای برگشت الزامی است")
			}
			if index, exists := itemIndexes[item.PurchaseItemID]; exists {
				totalQuantity, addErr := money.AddInt64(aggregatedItems[index].Quantity, item.Quantity)
				if addErr != nil {
					return domainerrors.New(domainerrors.CodeValidationFailed,
						"مقدار تجمیعی برگشت از محدوده مجاز بیشتر است")
				}
				aggregatedItems[index].Quantity = totalQuantity
				continue
			}
			itemIndexes[item.PurchaseItemID] = len(aggregatedItems)
			aggregatedItems = append(aggregatedItems, item)
		}

		var returnTotal, removedTotal, returnTaxTotal int64
		stockLines := make([]inventory.Line, 0, len(aggregatedItems))
		for _, ri := range aggregatedItems {
			var productID, productUnitID string
			var quantity, returned, lineTotal, lineTax, landedCostAllocated int64
			if err := tx.QueryRowContext(ctx,
				`SELECT product_id, product_unit_id, quantity, returned_quantity, line_total,
				        COALESCE(line_tax, 0), COALESCE(landed_cost_allocated, 0)
				   FROM purchase_items WHERE id = ? AND purchase_id = ?`,
				ri.PurchaseItemID, req.PurchaseID).
				Scan(&productID, &productUnitID, &quantity, &returned, &lineTotal, &lineTax, &landedCostAllocated); err != nil {
				if err == sql.ErrNoRows {
					return domainerrors.NewWithDetail(domainerrors.CodeDocumentNotFound,
						"قلم فاکتور خرید یافت نشد", ri.PurchaseItemID)
				}
				return fmt.Errorf("cannot load purchase item: %w", err)
			}
			if ri.Quantity <= 0 {
				return domainerrors.New(domainerrors.CodeValidationFailed,
					"مقدار برگشت باید مثبت باشد")
			}
			newReturned, addErr := money.AddInt64(returned, ri.Quantity)
			if addErr != nil {
				return domainerrors.New(domainerrors.CodeValidationFailed,
					"مقدار تجمعی برگشت از محدوده مجاز بیشتر است")
			}
			if newReturned > quantity {
				return domainerrors.ErrReturnExceedsOriginal(ri.PurchaseItemID, quantity, newReturned)
			}

			// مقدار پایهٔ برگشتی: مقدار قلم در واحد انتخابی است، اما موتور
			// بهای تمام‌شده و انبار با مقدار پایه کار می‌کنند. تبدیل باید دقیق
			// باشد؛ مقدار غیرقابل تبدیل (مثلاً نیم بسته) رد می‌شود.
			baseQty, err := returnBaseQuantity(ctx, tx, productID, productUnitID, ri.Quantity)
			if err != nil {
				return err
			}
			issue, err := s.cost.Issue(ctx, tx, costing.IssueRequest{
				EventID:            ev.EventID,
				ProductID:          productID,
				FinancialDate:      req.FinancialDate,
				Quantity:           baseQty,
				SourceDocumentID:   returnID,
				SourceDocumentType: "purchase",
			})
			if err != nil {
				return err
			}

			// تخصیص تجمعی تا برگشت کامل قلم دقیقاً کل مبلغ فاکتور را برگرداند.
			returnAmount, err := proportionalShare(lineTotal, returned, ri.Quantity, quantity)
			if err != nil {
				return err
			}
			// مالیات برگشت دقیقاً از مالیات نهایی قلم مبدأ و با همان تخصیص تجمعی گرفته می‌شود.
			taxShare, err := proportionalShare(lineTax, returned, ri.Quantity, quantity)
			if err != nil {
				return err
			}
			// سهم هزینهٔ جانبی قلم نیز بخشی از جمع فاکتور و بدهی تأمین‌کننده
			// بود؛ برگشت باید همان سهم را هم از بدهی کم کند.
			landedShare, err := proportionalShare(landedCostAllocated, returned, ri.Quantity, quantity)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO purchase_return_items
				 (id, purchase_return_id, original_purchase_item_id, product_id,
				  return_quantity, return_amount, return_tax, landed_cost_reversed, created_at)
				 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				ids.New("pri"), returnID, ri.PurchaseItemID, productID,
				ri.Quantity, returnAmount, taxShare, landedShare, now); err != nil {
				return fmt.Errorf("cannot insert purchase return item: %w", err)
			}
			if _, err := tx.ExecContext(ctx,
				`UPDATE purchase_items SET returned_quantity = returned_quantity + ? WHERE id = ?`,
				ri.Quantity, ri.PurchaseItemID); err != nil {
				return fmt.Errorf("cannot update returned quantity: %w", err)
			}

			stockLines = append(stockLines, inventory.Line{
				ProductID:     productID,
				LocationID:    "loc-main",
				QuantityDelta: -baseQty,
			})
			returnTaxTotal, err = money.AddInt64(returnTaxTotal, taxShare)
			if err != nil {
				return domainerrors.New(domainerrors.CodeValidationFailed, "جمع مالیات برگشت از محدوده مجاز بیشتر است")
			}
			returnTotal, err = money.AddInt64(returnTotal, returnAmount)
			if err != nil {
				return domainerrors.New(domainerrors.CodeValidationFailed, "جمع مبلغ برگشت از محدوده مجاز بیشتر است")
			}
			returnTotal, err = money.AddInt64(returnTotal, landedShare)
			if err != nil {
				return domainerrors.New(domainerrors.CodeValidationFailed, "جمع مبلغ برگشت از محدوده مجاز بیشتر است")
			}
			removedTotal, err = money.AddInt64(removedTotal, issue.Amount)
			if err != nil {
				return domainerrors.New(domainerrors.CodeValidationFailed, "جمع بهای خروج انبار از محدوده مجاز بیشتر است")
			}
		}

		if _, err := s.inv.PostDocument(ctx, tx, inventory.Document{
			EventID:            ev.EventID,
			DocumentType:       "purchase_return",
			FinancialDate:      req.FinancialDate,
			SourceDocumentID:   returnID,
			SourceDocumentType: "purchase",
			Reason:             "برگشت به تأمین‌کننده",
		}, stockLines); err != nil {
			return err
		}

		if _, err := tx.ExecContext(ctx,
			`UPDATE purchase_returns SET return_total = ? WHERE id = ?`, returnTotal, returnID); err != nil {
			return fmt.Errorf("cannot update return total: %w", err)
		}

		// بدهی تأمین‌کننده به اندازهٔ «مبلغ فاکتور» قلم برگشتی (کالا + مالیات) کاهش
		// می‌یابد؛ اگر از مانده بدهی بیشتر باشد (خرید پرداخت‌شده)، مازاد به‌عنوان
		// پیش‌پرداخت نزد تأمین‌کننده (۱۴۰۱) ثبت می‌شود. موجودی کالا (۱۳۰۱) به
		// «بهای تمام‌شدهٔ» خروج (میانگین/FIFO) بستانکار می‌شود و اختلاف این دو
		// (مثلاً وقتی میانگین با قیمت فاکتور فرق دارد) در حساب تعدیل ارزش
		// موجودی (۶۰۰۱) ثبت می‌شود تا هیچ ریالی گم نشود و سند متوازن بماند.
		// line_total در خرید شامل مالیات است؛ returnTotal اکنون «کالا + مالیات
		// + سهم هزینهٔ جانبی برگشتی» است، یعنی همان مبلغی که در جمع فاکتور و
		// بدهی تأمین‌کننده ثبت شده بود، پس نباید مالیات دوباره اضافه شود.
		returnGross := returnTotal

		applied := int64(0)
		if dueTotal > 0 {
			var err error
			applied, err = s.applyReturnToPayable(ctx, tx, req.PurchaseID, returnGross)
			if err != nil {
				return err
			}
		}
		excess := returnGross - applied

		lines := make([]accounting.LineSpec, 0, 5)
		if applied > 0 {
			lines = append(lines, accounting.LineSpec{AccountCode: "2101", Debit: applied})
		}
		if excess > 0 {
			lines = append(lines, accounting.LineSpec{AccountCode: "1401", Debit: excess})
		}
		if removedTotal > 0 {
			lines = append(lines, accounting.LineSpec{AccountCode: "1301", Credit: removedTotal})
		}
		if returnTaxTotal > 0 {
			lines = append(lines, accounting.LineSpec{AccountCode: "2200", Credit: returnTaxTotal})
		}
		if variance := returnGross - removedTotal - returnTaxTotal; variance > 0 {
			lines = append(lines, accounting.LineSpec{AccountCode: "6001", Credit: variance})
		} else if variance < 0 {
			lines = append(lines, accounting.LineSpec{AccountCode: "6001", Debit: -variance})
		}
		if _, err := s.acc.PostLines(ctx, tx, accounting.PostLinesRequest{
			EventID:            ev.EventID,
			EventType:          "purchase.returned",
			FinancialDate:      req.FinancialDate,
			PeriodID:           period.ID,
			Description:        "برگشت به تأمین‌کننده " + docNo,
			Lines:              lines,
			SourceDocumentID:   returnID,
			SourceDocumentType: "purchase",
		}); err != nil {
			return err
		}

		// اگر همه اقلام خرید برگشت خورده باشند، رویداد خرید «معکوس‌شده» می‌شود.
		var remaining int64
		if err := tx.QueryRowContext(ctx,
			`SELECT COALESCE(SUM(quantity - returned_quantity), 0)
			   FROM purchase_items WHERE purchase_id = ?`, req.PurchaseID).Scan(&remaining); err != nil {
			return fmt.Errorf("cannot check remaining purchase items: %w", err)
		}
		if remaining == 0 {
			var originalEventID string
			if err := tx.QueryRowContext(ctx,
				`SELECT business_event_id FROM purchases WHERE id = ?`, req.PurchaseID).
				Scan(&originalEventID); err != nil {
				return fmt.Errorf("cannot load purchase event: %w", err)
			}
			if originalEventID != "" {
				if err := events.MarkReversed(ctx, tx, originalEventID, ev.EventID); err != nil {
					return err
				}
			}
		}

		result = ReturnResult{
			ReturnID: returnID, DocumentNo: docNo,
			ReturnTotal: returnTotal, RemovedValue: removedTotal,
		}
		return idempotency.Complete(ctx, tx, opKey, result)
	})
	if err != nil {
		return ReturnResult{}, err
	}
	return result, nil
}

// applyReturnToPayable بدهی فاکتور خرید را به اندازه مبلغ برگشت کاهش می‌دهد.
func (s *Service) applyReturnToPayable(ctx context.Context, tx *sql.Tx, purchaseID string, amount int64) (int64, error) {
	if amount <= 0 {
		return 0, nil
	}
	var payableID string
	var balance int64
	err := tx.QueryRowContext(ctx,
		`SELECT id, balance FROM payables WHERE source_document_id = ? AND status IN ('open','partial')`,
		purchaseID).Scan(&payableID, &balance)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("cannot load payable: %w", err)
	}
	applied := amount
	if applied > balance {
		applied = balance
	}
	newBalance := balance - applied
	status := "partial"
	if newBalance == 0 {
		status = "settled"
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE payables SET balance = ?, allocated_amount = allocated_amount + ?, status = ?
		  WHERE id = ?`, newBalance, applied, status, payableID); err != nil {
		return 0, fmt.Errorf("cannot update payable: %w", err)
	}
	return applied, nil
}

// ListItem یک سند خرید در فهرست
type ListItem struct {
	PurchaseID    string `json:"purchaseId"`
	DocumentNo    string `json:"documentNo"`
	FinancialDate string `json:"financialDate"`
	SupplierName  string `json:"supplierName,omitempty"`
	Total         int64  `json:"total"`
	Paid          int64  `json:"paid"`
	Due           int64  `json:"due"`
	Status        string `json:"status"`
}

// List اسناد خرید را با فیلتر بازه تاریخ و جست‌وجو برمی‌گرداند.
func (s *Service) List(ctx context.Context, from, to, search string, includeDrafts bool, limit int) ([]ListItem, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	query := `SELECT p.id, p.document_no, p.financial_date, COALESCE(c.name, ''),
	                 p.total, p.paid_total, p.due_total, p.invoice_status
	            FROM purchases p
	            LEFT JOIN contacts c ON c.id = p.supplier_id
	           WHERE p.financial_date >= ? AND p.financial_date <= ?`
	args := []any{from, to}
	if !includeDrafts {
		query += ` AND p.invoice_status = 'posted'`
	}
	if search != "" {
		query += ` AND (p.document_no LIKE ? OR COALESCE(c.name, '') LIKE ?)`
		like := "%" + search + "%"
		args = append(args, like, like)
	}
	query += ` ORDER BY p.financial_date DESC, p.document_no DESC LIMIT ?`
	args = append(args, limit)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("cannot list purchases: %w", err)
	}
	defer rows.Close()

	out := []ListItem{}
	for rows.Next() {
		var it ListItem
		if err := rows.Scan(&it.PurchaseID, &it.DocumentNo, &it.FinancialDate, &it.SupplierName,
			&it.Total, &it.Paid, &it.Due, &it.Status); err != nil {
			return nil, fmt.Errorf("cannot scan purchase: %w", err)
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// DetailItem یک قلم سند خرید
type DetailItem struct {
	PurchaseItemID string `json:"purchaseItemId"`
	ProductID      string `json:"productId"`
	ProductName    string `json:"productName"`
	SKU            string `json:"sku"`
	UnitName       string `json:"unitName"`
	Quantity       int64  `json:"quantity"`
	UnitPrice      int64  `json:"unitPrice"`
	LineDiscount   int64  `json:"lineDiscount"`
	LineTotal      int64  `json:"lineTotal"`
	ReturnedQty    int64  `json:"returnedQuantity"`
}

// Detail سند خرید را با اقلامش برمی‌گرداند.
func (s *Service) Detail(ctx context.Context, purchaseID string) (ListItem, []DetailItem, error) {
	var head ListItem
	err := s.db.QueryRowContext(ctx,
		`SELECT p.id, p.document_no, p.financial_date, COALESCE(c.name, ''),
		        p.total, p.paid_total, p.due_total, p.invoice_status
		   FROM purchases p LEFT JOIN contacts c ON c.id = p.supplier_id
		  WHERE p.id = ?`, purchaseID).
		Scan(&head.PurchaseID, &head.DocumentNo, &head.FinancialDate, &head.SupplierName,
			&head.Total, &head.Paid, &head.Due, &head.Status)
	if err == sql.ErrNoRows {
		return ListItem{}, nil, domainerrors.NewWithDetail(domainerrors.CodeNotFound,
			"سند خرید یافت نشد", purchaseID)
	}
	if err != nil {
		return ListItem{}, nil, fmt.Errorf("cannot load purchase: %w", err)
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT id, product_id, product_name_snapshot, product_sku_snapshot, unit_name_snapshot,
		        quantity, unit_price, line_discount, line_total, returned_quantity
		   FROM purchase_items WHERE purchase_id = ? ORDER BY line_order`, purchaseID)
	if err != nil {
		return ListItem{}, nil, fmt.Errorf("cannot load purchase items: %w", err)
	}
	defer rows.Close()

	items := []DetailItem{}
	for rows.Next() {
		var it DetailItem
		if err := rows.Scan(&it.PurchaseItemID, &it.ProductID, &it.ProductName, &it.SKU, &it.UnitName,
			&it.Quantity, &it.UnitPrice, &it.LineDiscount, &it.LineTotal, &it.ReturnedQty); err != nil {
			return ListItem{}, nil, fmt.Errorf("cannot scan purchase item: %w", err)
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return ListItem{}, nil, err
	}
	return head, items, nil
}

// Post خرید را در یک تراکنش ثبت و قطعی می‌کند (پیش‌نویس + قطعی‌سازی).
func (s *Service) Post(ctx context.Context, req PurchaseRequest) (Result, error) {
	totals, err := req.validate()
	if err != nil {
		return Result{}, err
	}
	var result Result
	err = s.withTx(ctx, func(tx *sql.Tx) error {
		opKey := ""
		contentHash := ""
		if req.IdempotencyKey != "" {
			opKey = idempotency.Key("purchase.post", req.IdempotencyKey)
			var hashErr error
			contentHash, hashErr = idempotency.Hash(req)
			if hashErr != nil {
				return hashErr
			}
			var replay Result
			if found, replayErr := idempotency.Replay(ctx, tx, opKey, contentHash, &replay); replayErr != nil {
				return replayErr
			} else if found {
				result = replay
				return nil
			}
		}
		purchaseID, docNo, err := s.createDraftTx(ctx, tx, req, totals)
		if err != nil {
			return err
		}
		eventKey := "purchase.posted:" + purchaseID
		if opKey != "" {
			eventKey = opKey
		}
		result, err = s.postDraftTx(ctx, tx, purchaseID, eventKey, contentHash)
		if err != nil {
			return err
		}
		if result.DocumentNo == "" {
			result.DocumentNo = docNo
		}
		return idempotency.Complete(ctx, tx, opKey, result)
	})
	if err != nil {
		return Result{}, err
	}
	return result, nil
}

// CreateDraft پیش‌نویس فاکتور خرید را ذخیره می‌کند (بدون اثر انبار یا حسابداری).
func (s *Service) CreateDraft(ctx context.Context, req PurchaseRequest) (string, string, error) {
	totals, err := req.validate()
	if err != nil {
		return "", "", err
	}
	var purchaseID, docNo string
	err = s.withTx(ctx, func(tx *sql.Tx) error {
		var err error
		purchaseID, docNo, err = s.createDraftTx(ctx, tx, req, totals)
		return err
	})
	if err != nil {
		return "", "", err
	}
	return purchaseID, docNo, nil
}

// PostDraft پیش‌نویس را قطعی می‌کند و اثرات انبار/لایه هزینه/حسابداری را اعمال می‌کند.
func (s *Service) PostDraft(ctx context.Context, purchaseID, idempotencyKey string) (Result, error) {
	var result Result
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		opKey := ""
		contentHash := ""
		if idempotencyKey != "" {
			opKey = idempotency.Key("purchase.post_draft", idempotencyKey)
			var hashErr error
			contentHash, hashErr = idempotency.Hash(struct {
				PurchaseID string `json:"purchaseId"`
			}{PurchaseID: purchaseID})
			if hashErr != nil {
				return hashErr
			}
			var replay Result
			if found, replayErr := idempotency.Replay(ctx, tx, opKey, contentHash, &replay); replayErr != nil {
				return replayErr
			} else if found {
				result = replay
				return nil
			}
		}
		eventKey := "purchase.posted:" + purchaseID
		if opKey != "" {
			eventKey = opKey
		}
		var err error
		result, err = s.postDraftTx(ctx, tx, purchaseID, eventKey, contentHash)
		if err != nil {
			return err
		}
		return idempotency.Complete(ctx, tx, opKey, result)
	})
	if err != nil {
		return Result{}, err
	}
	return result, nil
}

// AddItem یک قلم به پیش‌نویس خرید اضافه می‌کند و مبالغ را بازمحاسبه می‌کند.
func (s *Service) AddItem(ctx context.Context, purchaseID string, item Item) error {
	if item.Quantity <= 0 || item.UnitPrice <= 0 || item.LineDiscount < 0 || item.Tax < 0 {
		return domainerrors.New(domainerrors.CodeValidationFailed, "مقادیر قلم نامعتبر است")
	}
	lineGross, err := money.MulInt64(item.Quantity, item.UnitPrice)
	if err != nil {
		return err
	}
	if lineGross-item.LineDiscount < 0 {
		return domainerrors.New(domainerrors.CodeValidationFailed, "تخفیف سطر از مبلغ سطر بیشتر است")
	}
	return s.withTx(ctx, func(tx *sql.Tx) error {
		if err := requireDraftPurchase(ctx, tx, purchaseID); err != nil {
			return err
		}
		name, sku, _, _, err := s.productSnapshot(ctx, tx, item.ProductID)
		if err != nil {
			return err
		}
		unit, err := s.resolveUnit(ctx, tx, item.ProductID, item.ProductUnitID, item.Quantity)
		if err != nil {
			return err
		}
		var order int
		if err := tx.QueryRowContext(ctx,
			`SELECT COALESCE(MAX(line_order), 0) + 1 FROM purchase_items WHERE purchase_id = ?`, purchaseID).
			Scan(&order); err != nil {
			return fmt.Errorf("cannot compute line order: %w", err)
		}
		taxCfg, err := tax.Load(ctx, tx)
		if err != nil {
			return err
		}
		taxRateBP := int64(0)
		if taxCfg.Enabled {
			taxRateBP = taxCfg.RateBP
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO purchase_items
			 (id, purchase_id, line_order, product_id, product_unit_id, product_name_snapshot,
			  product_sku_snapshot, unit_name_snapshot, quantity, quantity_base, unit_price,
			  line_discount, invoice_discount_allocated, tax_input, tax_rate_bp, line_tax, line_total, landed_cost_allocated, received_quantity,
			  returned_quantity, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, 0, 0, 0, 0, 0, ?)`,
			ids.New("pi"), purchaseID, order, item.ProductID, unit.UnitRowID, name, sku, unit.UnitName,
			item.Quantity, unit.QuantityInBase, item.UnitPrice, item.LineDiscount, item.Tax, taxRateBP,
			time.Now().UTC().UnixMilli(),
		); err != nil {
			return fmt.Errorf("cannot insert purchase item: %w", err)
		}
		return s.recomputeDraft(ctx, tx, purchaseID)
	})
}

// RemoveItem یک قلم را از پیش‌نویس خرید حذف می‌کند.
func (s *Service) RemoveItem(ctx context.Context, purchaseID, purchaseItemID string) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		if err := requireDraftPurchase(ctx, tx, purchaseID); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx,
			`DELETE FROM purchase_items WHERE id = ? AND purchase_id = ?`, purchaseItemID, purchaseID)
		if err != nil {
			return fmt.Errorf("cannot delete purchase item: %w", err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("cannot read affected rows: %w", err)
		}
		if n == 0 {
			return domainerrors.NewWithDetail(domainerrors.CodeDocumentNotFound,
				"قلم فاکتور یافت نشد", purchaseItemID)
		}
		return s.recomputeDraft(ctx, tx, purchaseID)
	})
}

func (s *Service) recomputeDraft(ctx context.Context, tx *sql.Tx, purchaseID string) error {
	var invoiceDiscount int64
	if err := tx.QueryRowContext(ctx,
		`SELECT invoice_discount_total FROM purchases WHERE id = ?`, purchaseID,
	).Scan(&invoiceDiscount); err != nil {
		return fmt.Errorf("cannot read invoice discount: %w", err)
	}

	type draftLine struct {
		id                                            string
		qty, price, lineDiscount, taxInput, taxRateBP int64
	}
	rows, err := tx.QueryContext(ctx,
		`SELECT id, quantity, unit_price, line_discount, tax_input, tax_rate_bp
		   FROM purchase_items WHERE purchase_id = ? ORDER BY line_order`, purchaseID)
	if err != nil {
		return fmt.Errorf("cannot read draft items: %w", err)
	}
	var lines []draftLine
	var weights []int64
	var subtotal, lineDiscountTotal int64
	for rows.Next() {
		var line draftLine
		if err := rows.Scan(
			&line.id, &line.qty, &line.price, &line.lineDiscount, &line.taxInput, &line.taxRateBP,
		); err != nil {
			rows.Close()
			return fmt.Errorf("cannot scan draft item: %w", err)
		}
		gross, err := money.MulInt64(line.qty, line.price)
		if err != nil {
			rows.Close()
			return err
		}
		if gross < line.lineDiscount {
			rows.Close()
			return domainerrors.New(domainerrors.CodeValidationFailed,
				"تخفیف سطر از مبلغ سطر بیشتر است")
		}
		net := gross - line.lineDiscount
		subtotal, err = money.AddInt64(subtotal, gross)
		if err != nil {
			rows.Close()
			return domainerrors.New(domainerrors.CodeValidationFailed,
				"جمع مبلغ اقلام از محدوده مجاز بیشتر است")
		}
		lineDiscountTotal, err = money.AddInt64(lineDiscountTotal, line.lineDiscount)
		if err != nil {
			rows.Close()
			return domainerrors.New(domainerrors.CodeValidationFailed,
				"جمع تخفیف سطری از محدوده مجاز بیشتر است")
		}
		lines = append(lines, line)
		weights = append(weights, net)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	if len(lines) == 0 {
		return domainerrors.New(domainerrors.CodeValidationFailed,
			"پیش‌نویس بدون قلم قابل نگهداری نیست؛ آن را حذف کنید")
	}

	allocations, err := money.AllocateProportionally(invoiceDiscount, weights)
	if err != nil {
		return domainerrors.New(domainerrors.CodeValidationFailed,
			"تخفیف کل فاکتور از جمع خالص اقلام بیشتر است")
	}
	var taxTotal int64
	for i, line := range lines {
		gross, err := money.MulInt64(line.qty, line.price)
		if err != nil {
			return err
		}
		net := gross - line.lineDiscount
		taxable := net - allocations[i]
		var lineTax int64
		if line.taxInput > 0 {
			lineTax, err = money.AdjustExplicitTax(line.taxInput, net, allocations[i], invoiceDiscount > 0)
		} else {
			lineTax, err = tax.LineTax(0, taxable, tax.Config{
				Enabled: line.taxRateBP > 0,
				RateBP:  line.taxRateBP,
			})
		}
		if err != nil {
			return err
		}
		lineTotal, addErr := money.AddInt64(taxable, lineTax)
		if addErr != nil {
			return domainerrors.New(domainerrors.CodeValidationFailed,
				"مبلغ نهایی سطر از محدوده مجاز بیشتر است")
		}
		taxTotal, err = money.AddInt64(taxTotal, lineTax)
		if err != nil {
			return domainerrors.New(domainerrors.CodeValidationFailed,
				"جمع مالیات از محدوده مجاز بیشتر است")
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE purchase_items
			    SET invoice_discount_allocated = ?, line_tax = ?, line_total = ?
			  WHERE id = ?`,
			allocations[i], lineTax, lineTotal, line.id,
		); err != nil {
			return fmt.Errorf("cannot update allocated purchase item: %w", err)
		}
	}

	discount, err := money.AddInt64(lineDiscountTotal, invoiceDiscount)
	if err != nil {
		return domainerrors.New(domainerrors.CodeValidationFailed,
			"جمع تخفیف فاکتور از محدوده مجاز بیشتر است")
	}
	net, err := money.Money(subtotal).Sub(money.Money(discount))
	if err != nil {
		return domainerrors.New(domainerrors.CodeValidationFailed,
			"مبلغ خالص فاکتور از محدوده مجاز خارج است")
	}
	withTax, err := net.Add(money.Money(taxTotal))
	if err != nil {
		return domainerrors.New(domainerrors.CodeValidationFailed,
			"مبلغ فاکتور از محدوده مجاز خارج است")
	}

	var landedTotal int64
	if err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(landed_cost_total, 0) FROM purchases WHERE id = ?`, purchaseID,
	).Scan(&landedTotal); err != nil {
		return fmt.Errorf("cannot read landed cost: %w", err)
	}
	if err := allocateLandedCost(ctx, tx, purchaseID, landedTotal); err != nil {
		return err
	}
	totalValue, err := withTax.Add(money.Money(landedTotal))
	if err != nil {
		return domainerrors.New(domainerrors.CodeValidationFailed,
			"مبلغ نهایی فاکتور از محدوده مجاز بیشتر است")
	}
	total := int64(totalValue)

	var paid int64
	if err := tx.QueryRowContext(ctx,
		`SELECT paid_total FROM purchases WHERE id = ?`, purchaseID,
	).Scan(&paid); err != nil {
		return fmt.Errorf("cannot read draft: %w", err)
	}
	if paid > total {
		return domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"مبلغ پرداختی از مبلغ جدید فاکتور بیشتر است",
			fmt.Sprintf("پرداخت: %d، مبلغ: %d", paid, total))
	}
	due := total - paid
	paymentStatus := "unpaid"
	switch {
	case due == 0:
		paymentStatus = "paid"
	case paid > 0:
		paymentStatus = "partial"
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE purchases
		    SET subtotal = ?, discount_total = ?, tax_deductible = ?, total = ?, due_total = ?,
		        payment_status = ?, updated_at = ?
		  WHERE id = ?`,
		subtotal, discount, taxTotal, total, due, paymentStatus,
		time.Now().UTC().UnixMilli(), purchaseID,
	); err != nil {
		return fmt.Errorf("cannot update draft totals: %w", err)
	}
	return nil
}

// allocateLandedCost هزینه‌های جانبی خرید را به نسبت ارزش هر قلم سرشکن
// می‌کند؛ باقیمانده گردکردن به آخرین قلم می‌رود تا جمع دقیقاً برابر باشد.
func allocateLandedCost(ctx context.Context, tx *sql.Tx, purchaseID string, landedTotal int64) error {
	type line struct {
		id       string
		value    int64
		quantity int64
	}
	rows, err := tx.QueryContext(ctx,
		`SELECT id, line_total - COALESCE(line_tax, 0), quantity FROM purchase_items WHERE purchase_id = ? ORDER BY line_order`, purchaseID)
	if err != nil {
		return fmt.Errorf("cannot load items for landed cost: %w", err)
	}
	var lines []line
	var sum int64
	var qtySum int64
	for rows.Next() {
		var l line
		if err := rows.Scan(&l.id, &l.value, &l.quantity); err != nil {
			rows.Close()
			return fmt.Errorf("cannot scan item for landed cost: %w", err)
		}
		lines = append(lines, l)
		sum, err = money.AddInt64(sum, l.value)
		if err != nil {
			rows.Close()
			return domainerrors.New(domainerrors.CodeValidationFailed,
				"ارزش اقلام فاکتور برای سرشکن هزینه جانبی از محدوده مجاز بیشتر است")
		}
		qtySum, err = money.AddInt64(qtySum, l.quantity)
		if err != nil {
			rows.Close()
			return domainerrors.New(domainerrors.CodeValidationFailed,
				"جمع مقدار اقلام فاکتور از محدوده مجاز بیشتر است")
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	if len(lines) == 0 {
		return nil
	}
	if landedTotal <= 0 {
		_, err := tx.ExecContext(ctx,
			`UPDATE purchase_items SET landed_cost_allocated = 0 WHERE purchase_id = ?`, purchaseID)
		return err
	}
	// اگر ارزش خالص اقلام صفر باشد (کالای رایگان/هدیه)، هزینهٔ جانبی نباید
	// بی‌صدا حذف شود؛ به نسبت مقدار و در نهایت به‌صورت مساوی سرشکن می‌شود تا
	// جمع تخصیص‌ها دقیقاً برابر هزینهٔ جانبی و ارزش انبار درست بماند.
	weightOf := func(l line) int64 { return l.value }
	weightSum := sum
	if weightSum <= 0 {
		weightOf = func(l line) int64 { return l.quantity }
		weightSum = qtySum
	}
	if weightSum <= 0 {
		weightOf = func(line) int64 { return 1 }
		weightSum = int64(len(lines))
	}

	var allocated int64
	for i, l := range lines {
		var share int64
		if i == len(lines)-1 {
			remainder, subErr := money.Money(landedTotal).Sub(money.Money(allocated))
			if subErr != nil {
				return subErr
			}
			share = int64(remainder)
		} else {
			share, err = money.MulDiv(landedTotal, weightOf(l), weightSum)
			if err != nil {
				return err
			}
		}
		allocated, err = money.AddInt64(allocated, share)
		if err != nil {
			return domainerrors.New(domainerrors.CodeValidationFailed,
				"جمع تخصیص هزینه جانبی از محدوده مجاز بیشتر است")
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE purchase_items SET landed_cost_allocated = ? WHERE id = ?`, share, l.id); err != nil {
			return fmt.Errorf("cannot store landed cost share: %w", err)
		}
	}
	return nil
}

func requireDraftPurchase(ctx context.Context, tx *sql.Tx, purchaseID string) error {
	var status string
	if err := tx.QueryRowContext(ctx,
		`SELECT invoice_status FROM purchases WHERE id = ?`, purchaseID).Scan(&status); err != nil {
		if err == sql.ErrNoRows {
			return domainerrors.NewWithDetail(domainerrors.CodeDocumentNotFound, "فاکتور خرید یافت نشد", purchaseID)
		}
		return fmt.Errorf("cannot load purchase: %w", err)
	}
	if status != "draft" {
		return domainerrors.NewWithDetail(domainerrors.CodePostedDocImmutable,
			"ویرایش فقط برای پیش‌نویس مجاز است", status)
	}
	return nil
}

// DeleteDraft پیش‌نویس را حذف می‌کند. سند قطعی هرگز حذف نمی‌شود.
func (s *Service) DeleteDraft(ctx context.Context, purchaseID string) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		var status string
		if err := tx.QueryRowContext(ctx,
			`SELECT invoice_status FROM purchases WHERE id = ?`, purchaseID).Scan(&status); err != nil {
			if err == sql.ErrNoRows {
				return domainerrors.NewWithDetail(domainerrors.CodeDocumentNotFound, "فاکتور خرید یافت نشد", purchaseID)
			}
			return fmt.Errorf("cannot load purchase: %w", err)
		}
		if status != "draft" {
			return domainerrors.NewWithDetail(domainerrors.CodePostedDocImmutable,
				"فقط پیش‌نویس قابل حذف است", status)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM purchase_items WHERE purchase_id = ?`, purchaseID); err != nil {
			return fmt.Errorf("cannot delete draft items: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM purchases WHERE id = ?`, purchaseID); err != nil {
			return fmt.Errorf("cannot delete draft: %w", err)
		}
		return nil
	})
}

func (s *Service) createDraftTx(ctx context.Context, tx *sql.Tx, req PurchaseRequest, totals purchaseTotals) (string, string, error) {
	period, err := fiscal.RequireOpen(ctx, tx, req.FinancialDate)
	if err != nil {
		return "", "", err
	}
	docNo, err := audit.NextDocumentNo(ctx, tx, "purchase", period.ID, "P-"+yearOf(req.FinancialDate), 6)
	if err != nil {
		return "", "", err
	}

	purchaseID := ids.New("pur")
	now := time.Now().UTC().UnixMilli()
	paymentStatus := "unpaid"
	switch {
	case totals.due == 0:
		paymentStatus = "paid"
	case req.PaidTotal > 0:
		paymentStatus = "partial"
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO purchases
		 (id, document_no, business_event_id, supplier_id, financial_date, receipt_date,
		  fiscal_period_id, subtotal, discount_total, invoice_discount_total, tax_deductible, tax_nondeductible,
		  landed_cost_total, total, paid_total, due_total, invoice_status, receipt_status,
		  payment_status, notes, created_at, updated_at)
		 VALUES (?, ?, NULL, ?, ?, NULL, ?, ?, ?, ?, 0, 0, ?, ?, ?, ?, 'draft', 'pending', ?, ?, ?, ?)`,
		purchaseID, docNo, req.SupplierID, req.FinancialDate, period.ID,
		totals.subtotal, totals.discount, req.InvoiceDiscountTotal, req.LandedCost, totals.total, req.PaidTotal, totals.due,
		paymentStatus, nullString(req.Notes), now, now,
	); err != nil {
		return "", "", fmt.Errorf("cannot insert purchase draft: %w", err)
	}

	taxCfg, err := tax.Load(ctx, tx)
	if err != nil {
		return "", "", err
	}
	taxRateBP := int64(0)
	if taxCfg.Enabled {
		taxRateBP = taxCfg.RateBP
	}
	for i, it := range req.Items {
		name, sku, _, _, err := s.productSnapshot(ctx, tx, it.ProductID)
		if err != nil {
			return "", "", err
		}
		unit, err := s.resolveUnit(ctx, tx, it.ProductID, it.ProductUnitID, it.Quantity)
		if err != nil {
			return "", "", err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO purchase_items
			 (id, purchase_id, line_order, product_id, product_unit_id, product_name_snapshot,
			  product_sku_snapshot, unit_name_snapshot, quantity, quantity_base, unit_price,
			  line_discount, invoice_discount_allocated, tax_input, tax_rate_bp, line_tax, line_total,
			  landed_cost_allocated, received_quantity, returned_quantity, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, 0, 0, 0, 0, 0, ?)`,
			ids.New("pi"), purchaseID, i+1, it.ProductID, unit.UnitRowID, name, sku, unit.UnitName,
			it.Quantity, unit.QuantityInBase, it.UnitPrice, it.LineDiscount, it.Tax, taxRateBP, now,
		); err != nil {
			return "", "", fmt.Errorf("cannot insert purchase item: %w", err)
		}
	}
	// Recompute item allocations/tax first, then allocate landed cost over discounted net values.
	if err := s.recomputeDraft(ctx, tx, purchaseID); err != nil {
		return "", "", err
	}
	return purchaseID, docNo, nil
}

func (s *Service) postDraftTx(ctx context.Context, tx *sql.Tx, purchaseID, idempotencyKey, contentHash string) (Result, error) {
	var (
		docNo       string
		supplierID  string
		date        string
		periodID    string
		subtotal    int64
		discount    int64
		taxTotal    int64
		landedTotal int64
		total       int64
		paid        int64
		due         int64
		status      string
	)
	err := tx.QueryRowContext(ctx,
		`SELECT document_no, supplier_id, financial_date, fiscal_period_id, subtotal, discount_total,
		        tax_deductible, landed_cost_total, total, paid_total, due_total, invoice_status
		   FROM purchases WHERE id = ?`, purchaseID).
		Scan(&docNo, &supplierID, &date, &periodID, &subtotal, &discount, &taxTotal,
			&landedTotal, &total, &paid, &due, &status)
	if err == sql.ErrNoRows {
		return Result{}, domainerrors.NewWithDetail(domainerrors.CodeDocumentNotFound, "فاکتور خرید یافت نشد", purchaseID)
	}
	if err != nil {
		return Result{}, fmt.Errorf("cannot load purchase: %w", err)
	}
	if status != "draft" {
		return Result{}, domainerrors.NewWithDetail(domainerrors.CodeConflict,
			"این خرید قبلاً قطعی شده است", status)
	}

	period, err := fiscal.RequireOpen(ctx, tx, date)
	if err != nil {
		return Result{}, err
	}
	if period.ID != periodID {
		return Result{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"دوره مالی سند با تاریخ مالی هم‌خوانی ندارد", periodID)
	}

	if contentHash == "" {
		contentHash = events.HashContent(purchaseID, fmt.Sprint(total))
	}
	ev, err := events.Record(ctx, tx, events.BusinessEvent{
		EventType:        events.EventTypePurchasePosted,
		SourceDocumentID: purchaseID,
		SourceDocType:    "purchase",
		OccurredAt:       time.Now().UTC(),
		FinancialDate:    date,
		FiscalPeriodID:   period.ID,
		IdempotencyKey:   idempotencyKey,
		ContentHash:      contentHash,
	})
	if err != nil {
		return Result{}, err
	}
	if ev.Replayed {
		return Result{}, domainerrors.NewWithDetail(domainerrors.CodeConflict,
			"این خرید قبلاً ثبت شده است", purchaseID)
	}

	items, err := s.loadItems(ctx, tx, purchaseID)
	if err != nil {
		return Result{}, err
	}
	if len(items) == 0 {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed, "فاکتور خرید بدون قلم قابل قطعی‌سازی نیست")
	}

	stockLines := make([]inventory.Line, 0, len(items))
	var costAdjustment int64
	for _, it := range items {
		settlement, err := s.cost.Receive(ctx, tx, costing.Receipt{
			EventID:            ev.EventID,
			ProductID:          it.product,
			FinancialDate:      date,
			Quantity:           it.quantityBase,
			UnitCost:           it.unitCost,
			TotalValue:         it.totalValue,
			SourceDocumentID:   purchaseID,
			SourceDocumentType: "purchase",
			PurchaseItemID:     it.id,
		})
		if err != nil {
			return Result{}, err
		}
		costAdjustment, err = money.AddInt64(costAdjustment, settlement.Adjustment)
		if err != nil {
			return Result{}, domainerrors.New(domainerrors.CodeValidationFailed,
				"جمع تعدیل بهای تمام‌شده از محدوده مجاز بیشتر است")
		}

		if _, err := tx.ExecContext(ctx,
			`UPDATE purchase_items SET received_quantity = quantity WHERE id = ?`, it.id); err != nil {
			return Result{}, fmt.Errorf("cannot update received quantity: %w", err)
		}
		stockLines = append(stockLines, inventory.Line{
			ProductID:     it.product,
			LocationID:    mainLocation,
			QuantityDelta: it.quantityBase,
		})
	}

	if _, err := s.inv.PostDocument(ctx, tx, inventory.Document{
		EventID:            ev.EventID,
		DocumentType:       "purchase_receipt",
		FinancialDate:      date,
		SourceDocumentID:   purchaseID,
		SourceDocumentType: "purchase",
	}, stockLines); err != nil {
		return Result{}, err
	}

	if _, err := s.acc.Post(ctx, tx, accounting.PostRequest{
		EventID:       ev.EventID,
		EventType:     "purchase.posted",
		FinancialDate: date,
		PeriodID:      period.ID,
		Description:   "خرید " + docNo,
		Amounts: accounting.Amounts{
			Subtotal: subtotal, Discount: discount, Tax: taxTotal,
			Total: total, Amount: subtotal - discount + landedTotal,
		},
		SourceDocumentID:   purchaseID,
		SourceDocumentType: "purchase",
	}); err != nil {
		return Result{}, err
	}
	if paid > 0 {
		if err := cash.RecordCashMovement(ctx, tx, cash.CashMovement{
			EventID:       ev.EventID,
			AccountCode:   "1101",
			IsReceipt:     false,
			Amount:        paid,
			FinancialDate: date,
			PeriodID:      period.ID,
			ContactID:     supplierID,
			Description:   "پرداخت هم‌زمان با خرید " + docNo,
		}); err != nil {
			return Result{}, err
		}
		if _, err := s.acc.Post(ctx, tx, accounting.PostRequest{
			EventID:            ev.EventID,
			EventType:          "purchase.cash_paid",
			FinancialDate:      date,
			PeriodID:           period.ID,
			Description:        "پرداخت هم‌زمان با خرید " + docNo,
			Amounts:            accounting.Amounts{Amount: paid},
			SourceDocumentID:   purchaseID,
			SourceDocumentType: "purchase",
		}); err != nil {
			return Result{}, err
		}
	}
	if costAdjustment != 0 {
		if _, err := s.acc.Post(ctx, tx, accounting.PostRequest{
			EventID:            ev.EventID,
			EventType:          "inventory.revalued",
			FinancialDate:      date,
			PeriodID:           period.ID,
			Description:        "تعدیل بهای تمام‌شده کسری موجودی " + docNo,
			Amounts:            accounting.Amounts{Amount: costAdjustment},
			SourceDocumentID:   purchaseID,
			SourceDocumentType: "purchase",
		}); err != nil {
			return Result{}, err
		}
	}

	now := time.Now().UTC().UnixMilli()
	if due > 0 {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO payables
			 (id, contact_id, source_document_id, source_document_type, business_event_id,
			  original_amount, allocated_amount, balance, status, created_at)
			 VALUES (?, ?, ?, 'purchase', ?, ?, ?, ?, ?, ?)`,
			ids.New("pay"), supplierID, purchaseID, ev.EventID,
			total, paid, due, payableStatus(due, paid), now,
		); err != nil {
			return Result{}, fmt.Errorf("cannot insert payable: %w", err)
		}
	}

	if _, err := tx.ExecContext(ctx,
		`UPDATE purchases
		    SET business_event_id = ?, invoice_status = 'posted', receipt_status = 'received',
		        receipt_date = ?, posted_at = ?, updated_at = ?
		  WHERE id = ?`,
		ev.EventID, date, now, now, purchaseID,
	); err != nil {
		return Result{}, fmt.Errorf("cannot post purchase: %w", err)
	}
	if err := audit.Record(ctx, tx, audit.Entry{
		Action: "post", EntityType: "purchase", EntityID: purchaseID,
		Reason: "فاکتور خرید " + docNo,
	}); err != nil {
		return Result{}, err
	}

	return Result{
		PurchaseID: purchaseID, DocumentNo: docNo, EventID: ev.EventID,
		Subtotal: subtotal, Discount: discount, Total: total,
		Paid: paid, Due: due, CostAdjustment: costAdjustment,
	}, nil
}

func (s *Service) loadItems(ctx context.Context, tx *sql.Tx, purchaseID string) ([]purchaseItemRow, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT id, product_id, quantity, quantity_base, unit_price, line_discount, line_total,
		        COALESCE(line_tax, 0), COALESCE(landed_cost_allocated, 0), COALESCE(invoice_discount_allocated, 0)
		   FROM purchase_items WHERE purchase_id = ? ORDER BY line_order`, purchaseID)
	if err != nil {
		return nil, fmt.Errorf("cannot load purchase items: %w", err)
	}
	defer rows.Close()
	var out []purchaseItemRow
	for rows.Next() {
		var it purchaseItemRow
		var unitPrice, lineDiscount, lineTotal, lineTax, landedShare int64
		if err := rows.Scan(&it.id, &it.product, &it.quantity, &it.quantityBase,
			&unitPrice, &lineDiscount, &lineTotal, &lineTax, &landedShare, &it.invoiceDiscountAllocated); err != nil {
			return nil, fmt.Errorf("cannot scan purchase item: %w", err)
		}
		// ارزش کل قلم = مبلغ خالص کالا (بدون مالیات) + سهم هزینه جانبی.
		// مالیات ورودی به ۲۲۰۰ می‌رود و نباید بهای تمام‌شده انبار را بالا ببرد.
		it.totalValue, err = money.AddInt64(lineTotal-lineTax, landedShare)
		if err != nil {
			return nil, domainerrors.New(domainerrors.CodeValidationFailed,
				"ارزش بهای تمام‌شده قلم از محدوده مجاز بیشتر است")
		}
		it.unitCost = unitPrice
		if lineDiscount > 0 || it.invoiceDiscountAllocated > 0 || landedShare > 0 {
			it.unitCost = it.totalValue / it.quantity
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// resolvedUnit نتیجه تبدیل مقدار یک سطر به واحد پایه
type resolvedUnit struct {
	UnitRowID      string
	UnitName       string
	QuantityInBase int64
}

// resolveUnit واحد انتخابی سطر را اعتبارسنجی و مقدار را به واحد پایه تبدیل می‌کند.
func (s *Service) resolveUnit(ctx context.Context, tx *sql.Tx, productID, unitRowID string, quantity int64) (resolvedUnit, error) {
	var (
		rowID       string
		unitName    string
		numerator   int64
		denominator int64
	)
	query := `SELECT pu.id, u.name, pu.factor_numerator, pu.factor_denominator
	            FROM product_units pu
	            JOIN units u ON u.id = pu.unit_id
	           WHERE pu.product_id = ? AND pu.is_active = 1`
	args := []any{productID}
	if unitRowID != "" {
		query += ` AND pu.id = ?`
		args = append(args, unitRowID)
	} else {
		query += ` AND pu.is_base = 1`
	}
	if err := tx.QueryRowContext(ctx, query, args...).
		Scan(&rowID, &unitName, &numerator, &denominator); err != nil {
		if err == sql.ErrNoRows {
			return resolvedUnit{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"واحد انتخابی برای این کالا معتبر نیست", unitRowID)
		}
		return resolvedUnit{}, fmt.Errorf("cannot resolve unit: %w", err)
	}
	if numerator <= 0 || denominator <= 0 {
		return resolvedUnit{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"ضریب تبدیل واحد نامعتبر است")
	}
	scaled, err := money.MulInt64(quantity, numerator)
	if err != nil {
		return resolvedUnit{}, err
	}
	if scaled%denominator != 0 {
		return resolvedUnit{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"مقدار با این واحد قابل تبدیل دقیق به واحد پایه نیست",
			fmt.Sprintf("مقدار %d × %d ÷ %d", quantity, numerator, denominator))
	}
	return resolvedUnit{UnitRowID: rowID, UnitName: unitName, QuantityInBase: scaled / denominator}, nil
}

func (s *Service) productSnapshot(ctx context.Context, tx *sql.Tx, productID string) (name, sku, unitID, unitName string, err error) {
	var active int
	err = tx.QueryRowContext(ctx,
		`SELECT p.name, p.sku, pu.id, u.name, p.is_active
		   FROM products p
		   JOIN product_units pu ON pu.product_id = p.id AND pu.is_base = 1
		   JOIN units u ON u.id = pu.unit_id
		  WHERE p.id = ?`, productID).Scan(&name, &sku, &unitID, &unitName, &active)
	if err == sql.ErrNoRows {
		return "", "", "", "", domainerrors.NewWithDetail(domainerrors.CodeProductNotFound,
			"کالا یا واحد پایه آن یافت نشد", productID)
	}
	if err != nil {
		return "", "", "", "", fmt.Errorf("cannot load product snapshot: %w", err)
	}
	// کالای غیرفعال (متوقف‌شده) نباید در سند جدید بیاید
	if active == 0 {
		return "", "", "", "", domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"کالا غیرفعال است و در سند جدید قابل استفاده نیست", sku)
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

// returnBaseQuantity مقدار برگشتی را از واحد انتخابی سطر به واحد پایه تبدیل
// می‌کند. واحد غیرفعال هم پذیرفته می‌شود تا اسناد تاریخی قابل برگشت بمانند؛
// تبدیل باید دقیق باشد و در غیر این صورت خطای اعتبارسنجی برمی‌گردد.
func returnBaseQuantity(ctx context.Context, tx *sql.Tx, productID, unitRowID string, quantity int64) (int64, error) {
	if quantity <= 0 {
		return 0, domainerrors.New(domainerrors.CodeValidationFailed, "مقدار برگشت باید مثبت باشد")
	}
	var numerator, denominator int64
	var err error
	if unitRowID == "" {
		err = tx.QueryRowContext(ctx,
			`SELECT factor_numerator, factor_denominator FROM product_units
			  WHERE product_id = ? AND is_base = 1`, productID).Scan(&numerator, &denominator)
	} else {
		err = tx.QueryRowContext(ctx,
			`SELECT factor_numerator, factor_denominator FROM product_units
			  WHERE product_id = ? AND id = ?`, productID, unitRowID).Scan(&numerator, &denominator)
	}
	if err == sql.ErrNoRows {
		return 0, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"واحد قلم برای تبدیل به واحد پایه یافت نشد", unitRowID)
	}
	if err != nil {
		return 0, fmt.Errorf("cannot resolve return unit: %w", err)
	}
	if numerator <= 0 || denominator <= 0 {
		return 0, domainerrors.New(domainerrors.CodeValidationFailed, "ضریب تبدیل واحد نامعتبر است")
	}
	scaled, err := money.MulInt64(quantity, numerator)
	if err != nil {
		return 0, err
	}
	if scaled%denominator != 0 {
		return 0, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"مقدار برگشت با این واحد قابل تبدیل دقیق به واحد پایه نیست",
			fmt.Sprintf("مقدار %d × %d ÷ %d", quantity, numerator, denominator))
	}
	return scaled / denominator, nil
}

// proportionalShare سهم گردش جاری را از کل مبلغ به روش تجمعی برمی‌گرداند تا
// مجموع سهم‌ها تا برگشت کامل دقیقاً برابر کل مبلغ باشد.
func proportionalShare(total, alreadyReturned, returning, quantity int64) (int64, error) {
	if quantity <= 0 {
		return 0, domainerrors.New(domainerrors.CodeValidationFailed, "مقدار قلم نامعتبر است")
	}
	newReturned, err := money.AddInt64(alreadyReturned, returning)
	if err != nil {
		return 0, domainerrors.New(domainerrors.CodeValidationFailed,
			"مقدار تجمعی برگشت از محدوده مجاز بیشتر است")
	}
	upTo, err := money.MulDiv(total, newReturned, quantity)
	if err != nil {
		return 0, err
	}
	before, err := money.MulDiv(total, alreadyReturned, quantity)
	if err != nil {
		return 0, err
	}
	return upTo - before, nil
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
