// Package stocktransfer — سند انتقال موجودی بین مکان‌های انبار (ADR-005)
//
// انتقال، حرکات زوجِ تغییرناپذیر (-مقدار از مبدأ، +مقدار به مقصد) را در یک سند
// انبار ثبت می‌کند و ارزش موجودی را با همان بهای دفتری جابه‌جا می‌کند؛ هیچ سند
// حسابداری درآمد/هزینه‌ای ساخته نمی‌شود و ۱۳۰۱ بدون تغییر خالص می‌ماند.
package stocktransfer

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/d3l4var/baaravar/internal/audit"
	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/core/events"
	"github.com/d3l4var/baaravar/internal/core/idempotency"
	"github.com/d3l4var/baaravar/internal/core/ids"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/fiscal"
	"github.com/d3l4var/baaravar/internal/inventory"
	"github.com/d3l4var/baaravar/internal/products"
)

// Request درخواست انتقال موجودی بین دو مکان
type Request struct {
	ProductID      string
	FromLocationID string
	ToLocationID   string
	Quantity       int64
	FinancialDate  string
	Reason         string
	// IdempotencyKey کلید ایدمپوتنسی درخواست (API الزامی می‌کند).
	IdempotencyKey string
}

// transferHash محتوای پایدار درخواست انتقال برای هش ایدمپوتنسی.
type transferHash struct {
	ProductID      string `json:"productId"`
	FromLocationID string `json:"fromLocationId"`
	ToLocationID   string `json:"toLocationId"`
	Quantity       int64  `json:"quantity"`
	FinancialDate  string `json:"financialDate"`
	Reason         string `json:"reason"`
}

// Result نتیجهٔ ثبت انتقال
type Result struct {
	TransferID    string `json:"transferId"`
	DocumentNo    string `json:"documentNo"`
	EventID       string `json:"eventId"`
	Quantity      int64  `json:"quantity"`
	ValueMoved    int64  `json:"valueMoved"`
	FromLocation  string `json:"fromLocation"`
	ToLocation    string `json:"toLocation"`
	FinancialDate string `json:"financialDate"`
}

// Service سرویس انتقال موجودی
type Service struct {
	db   *sql.DB
	inv  *inventory.Service
	cost *costing.Engine
}

// New ایجاد سرویس انتقال
func New(db *sql.DB) *Service {
	return &Service{db: db, inv: inventory.New(), cost: costing.NewWithProvider(db, products.NewCostMethodProvider(db))}
}

// Transfer انتقال را در یک تراکنش ثبت می‌کند.
func (s *Service) Transfer(ctx context.Context, req Request) (Result, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Result{}, fmt.Errorf("cannot begin transfer transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	opKey := ""
	if strings.TrimSpace(req.IdempotencyKey) != "" {
		hash, err := idempotency.Hash(transferHash{
			ProductID: req.ProductID, FromLocationID: req.FromLocationID,
			ToLocationID: req.ToLocationID, Quantity: req.Quantity,
			FinancialDate: req.FinancialDate, Reason: req.Reason,
		})
		if err != nil {
			return Result{}, err
		}
		opKey = idempotency.Key("stock.transferred", req.IdempotencyKey)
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

	res, err := s.TransferTx(ctx, tx, req)
	if err != nil {
		return Result{}, err
	}
	if opKey != "" {
		if err := idempotency.Complete(ctx, tx, opKey, res); err != nil {
			return Result{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Result{}, fmt.Errorf("cannot commit transfer: %w", err)
	}
	return res, nil
}

// TransferTx نسخهٔ تراکنشی انتقال برای اسناد مرکب.
func (s *Service) TransferTx(ctx context.Context, tx *sql.Tx, req Request) (Result, error) {
	if req.ProductID == "" || req.FromLocationID == "" || req.ToLocationID == "" {
		return Result{}, errValidation("کالا و مکان مبدأ و مقصد انتقال الزامی است")
	}
	if req.Quantity <= 0 {
		return Result{}, errValidation("مقدار انتقال باید بزرگ‌تر از صفر باشد")
	}
	if req.FromLocationID == req.ToLocationID {
		return Result{}, errValidation("مکان مبدأ و مقصد انتقال نباید یکسان باشند")
	}
	if req.FinancialDate == "" {
		return Result{}, errValidation("تاریخ مالی الزامی است")
	}

	period, err := fiscal.RequireOpen(ctx, tx, req.FinancialDate)
	if err != nil {
		return Result{}, err
	}
	docNo, err := audit.NextDocumentNo(ctx, tx, "stock_doc", period.ID, "TR-"+yearOf(req.FinancialDate), 6)
	if err != nil {
		return Result{}, err
	}
	transferID := ids.New("trf")

	ev, err := events.Record(ctx, tx, events.BusinessEvent{
		EventType:        events.EventTypeStockTransferred,
		SourceDocumentID: transferID,
		SourceDocType:    "stock_document",
		OccurredAt:       time.Now().UTC(),
		FinancialDate:    req.FinancialDate,
		FiscalPeriodID:   period.ID,
		IdempotencyKey:   "stock.transferred:" + transferID,
		ContentHash: events.HashContent(transferID, req.ProductID,
			req.FromLocationID, req.ToLocationID, fmt.Sprint(req.Quantity)),
	})
	if err != nil {
		return Result{}, err
	}

	if _, err := s.inv.PostDocument(ctx, tx, inventory.Document{
		EventID:            ev.EventID,
		DocumentType:       "transfer",
		FinancialDate:      req.FinancialDate,
		SourceDocumentID:   transferID,
		SourceDocumentType: "stock_document",
		Reason:             req.Reason,
	}, []inventory.Line{
		{ProductID: req.ProductID, LocationID: req.FromLocationID, QuantityDelta: -req.Quantity},
		{ProductID: req.ProductID, LocationID: req.ToLocationID, QuantityDelta: req.Quantity},
	}); err != nil {
		return Result{}, err
	}

	moved, err := s.cost.Transfer(ctx, tx, costing.TransferRequest{
		EventID:            ev.EventID,
		ProductID:          req.ProductID,
		FromLocationID:     req.FromLocationID,
		ToLocationID:       req.ToLocationID,
		FinancialDate:      req.FinancialDate,
		Quantity:           req.Quantity,
		SourceDocumentID:   transferID,
		SourceDocumentType: "stock_document",
	})
	if err != nil {
		return Result{}, err
	}

	return Result{
		TransferID:    transferID,
		DocumentNo:    docNo,
		EventID:       ev.EventID,
		Quantity:      req.Quantity,
		ValueMoved:    moved.Amount,
		FromLocation:  req.FromLocationID,
		ToLocation:    req.ToLocationID,
		FinancialDate: req.FinancialDate,
	}, nil
}

func yearOf(date string) string {
	if len(date) >= 4 {
		return date[:4]
	}
	return date
}

func errValidation(message string) error {
	return domainerrors.New(domainerrors.CodeValidationFailed, message)
}
