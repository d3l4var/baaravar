// Package api — API محلی REST بارآور
//
// این لایه فقط قراردادهای سرویس‌های دامنه را به HTTP نگاشت می‌کند و هیچ منطق
// کسب‌وکار مستقلی ندارد؛ همه عملیات از مسیر سرویس‌های دامنه انجام می‌شود.
package api

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/d3l4var/baaravar/internal/alerts"
	"github.com/d3l4var/baaravar/internal/backup"
	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/categories"
	"github.com/d3l4var/baaravar/internal/cheques"
	"github.com/d3l4var/baaravar/internal/closing"
	"github.com/d3l4var/baaravar/internal/contacts"
	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/expenses"
	"github.com/d3l4var/baaravar/internal/journal"
	"github.com/d3l4var/baaravar/internal/partner"
	"github.com/d3l4var/baaravar/internal/products"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reconcile"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/settings"
	"github.com/d3l4var/baaravar/internal/stockadj"
	"github.com/d3l4var/baaravar/internal/stocktake"
	"github.com/d3l4var/baaravar/internal/stocktransfer"
)

// Server سرور API محلی
type Server struct {
	webDir    string
	webFS     fs.FS
	db        *sql.DB
	sales     *sales.Service
	purch     *purchasing.Service
	prod      *products.Service
	cash      *cash.Service
	report    *reporting.Service
	closer    *closing.Service
	cont      *contacts.Service
	set       *settings.Service
	bk        *backup.Service
	exp       *expenses.Service
	adj       *stockadj.Service
	transfer  *stocktransfer.Service
	take      *stocktake.Service
	chq       *cheques.Service
	alerts    *alerts.Service
	cat       *categories.Service
	partner   *partner.Service
	backupDir string
	token     string

	localBoundary bool
	allowedHost   string
	requireTLS    bool
}

// New ایجاد سرور
func New(db *sql.DB) *Server {
	return &Server{
		db:        db,
		sales:     sales.New(db),
		purch:     purchasing.New(db),
		prod:      products.New(db),
		cash:      cash.New(db),
		report:    reporting.New(db),
		closer:    closing.New(db),
		cont:      contacts.New(db),
		set:       settings.New(db),
		bk:        backup.New(db, "api"),
		exp:       expenses.New(db),
		adj:       stockadj.New(db),
		transfer:  stocktransfer.New(db),
		take:      stocktake.New(db),
		chq:       cheques.New(db),
		alerts:    alerts.New(db),
		cat:       categories.New(db),
		partner:   partner.New(db),
		backupDir: backup.DefaultDir(),
	}
}

// WithBackupDir پوشه پشتیبان‌ها را تنظیم می‌کند (پیش‌فرض: backups).
func (s *Server) WithBackupDir(dir string) *Server {
	if dir != "" {
		s.backupDir = dir
	}
	return s
}

// WithWebDirFS رابط کاربری را از یک فایل‌سیستم جاسازی‌شده سرو می‌کند
// (برای پوسته دسکتاپ که فایل‌ها داخل باینری هستند).
func (s *Server) WithWebDirFS(fsys fs.FS) *Server {
	s.webFS = fsys
	return s
}

// WithToken در حالت دسترسی غیرمحلی، توکن دسترسی را الزامی می‌کند.
// همهٔ درخواست‌های /api/* باید هدر «Authorization: Bearer <token>» داشته باشند.
func (s *Server) WithToken(token string) *Server {
	s.token = token
	return s
}

// WithLocalBrowserBoundary protects the HTTP server boundary against browser
// cross-origin requests and DNS rebinding. It is enabled only by the CLI HTTP
// server; the embedded desktop handler intentionally does not use this guard.
func (s *Server) WithLocalBrowserBoundary(allowedHost string, requireTLS bool) *Server {
	s.localBoundary = true
	s.allowedHost = normalizeRequestHost(allowedHost)
	s.requireTLS = requireTLS
	return s
}

// WithWebDir پوشه فایل‌های ساخته‌شده رابط کاربری را تنظیم می‌کند.
// اگر پوشه وجود نداشته باشد، فقط API سرو می‌شود.
func (s *Server) WithWebDir(dir string) *Server {
	s.webDir = dir
	return s
}

// Handler مسیرها را با میان‌افزار برمی‌گرداند.
func (s *Server) Handler() http.Handler {
	handler := s.routes()
	if s.token != "" {
		handler = s.requireToken(handler)
	}
	if s.localBoundary {
		handler = s.localBrowserBoundary(handler)
	}
	return handler
}

// requireToken همهٔ /api/* را پشت توکن می‌گذارد؛ فایل‌های ثابت رابط کاربری
// باز می‌مانند تا صفحهٔ ورود کد بتواند بارگذاری شود.
func (s *Server) requireToken(next http.Handler) http.Handler {
	expected := []byte(s.token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(got), expected) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="baravar"`)
			writeJSON(w, http.StatusUnauthorized, map[string]string{
				"code": "unauthorized", "message": "کد دسترسی نامعتبر است",
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// routes جدول مسیرها را می‌سازد.
func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/categories", s.handleListCategories)
	mux.HandleFunc("POST /api/categories", s.handleCreateCategory)
	mux.HandleFunc("DELETE /api/categories/{id}", s.handleDeleteCategory)

	mux.HandleFunc("GET /api/products", s.handleListProducts)
	mux.HandleFunc("POST /api/products", s.handleCreateProduct)
	mux.HandleFunc("POST /api/products/import", s.handleImportProducts)
	mux.HandleFunc("GET /api/products/search", s.handleSearchProducts)
	mux.HandleFunc("GET /api/products/{id}/detail", s.handleProductDetail)
	mux.HandleFunc("PATCH /api/products/{id}", s.handleUpdateProduct)
	mux.HandleFunc("DELETE /api/products/{id}", s.handleDeleteProduct)
	mux.HandleFunc("GET /api/products/{id}/units", s.handleProductUnits)
	mux.HandleFunc("GET /api/products/{id}/movements", s.handleStockCardex)
	mux.HandleFunc("GET /api/products/{barcode}", s.handleLookup)
	mux.HandleFunc("GET /api/units", s.handleUnits)
	mux.HandleFunc("POST /api/products/{id}/prices", s.handleSetPrice)
	mux.HandleFunc("GET /api/reports/pnl", s.handlePnL)
	mux.HandleFunc("GET /api/reports/trial-balance", s.handleTrialBalance)
	mux.HandleFunc("GET /api/reports/stock", s.handleStock)
	mux.HandleFunc("GET /api/reports/low-stock", s.handleLowStock)
	mux.HandleFunc("GET /api/reports/expiring", s.handleExpiring)
	mux.HandleFunc("GET /api/reports/daily-sales", s.handleDailySales)
	mux.HandleFunc("GET /api/reports/product-sales", s.handleProductSales)
	mux.HandleFunc("GET /api/reports/balance-sheet", s.handleBalanceSheet)
	mux.HandleFunc("GET /api/reports/ledger", s.handleAccountLedger)
	mux.HandleFunc("GET /api/reports/profit-by-category", s.handleProfitByCategory)
	mux.HandleFunc("GET /api/reports/monthly-sales", s.handleMonthlySales)
	mux.HandleFunc("GET /api/reports/cash-flow", s.handleCashFlow)
	mux.HandleFunc("GET /api/reports/z-report", s.handleZReport)
	mux.HandleFunc("GET /api/reports/purchase-suggestions", s.handlePurchaseSuggestions)
	mux.HandleFunc("GET /api/accounts", s.handleListAccounts)

	mux.HandleFunc("GET /api/sales", s.handleListSales)
	mux.HandleFunc("GET /api/sales/{id}", s.handleSaleDetail)
	mux.HandleFunc("POST /api/sales/drafts", s.handleCreateSaleDraft)
	mux.Handle("POST /api/sales/{id}/post", s.requireKeyNext(s.handlePostSale))
	mux.HandleFunc("POST /api/sales/{id}/items", s.handleAddSaleItem)
	mux.HandleFunc("DELETE /api/sales/{id}/items/{itemId}", s.handleRemoveSaleItem)
	mux.HandleFunc("POST /api/sales/{id}/returns", s.handleSaleReturn)
	mux.HandleFunc("DELETE /api/sales/{id}", s.handleDeleteSaleDraft)

	mux.HandleFunc("GET /api/purchases", s.handleListPurchases)
	mux.HandleFunc("GET /api/purchases/{id}", s.handlePurchaseDetail)
	mux.HandleFunc("POST /api/purchases/drafts", s.handleCreatePurchaseDraft)
	mux.Handle("POST /api/purchases/{id}/post", s.requireKeyNext(s.handlePostPurchase))
	mux.HandleFunc("POST /api/purchases/{id}/returns", s.handlePurchaseReturn)
	mux.HandleFunc("DELETE /api/purchases/{id}", s.handleDeletePurchaseDraft)

	mux.HandleFunc("GET /api/cash/accounts", s.handleCashAccounts)
	mux.HandleFunc("POST /api/cash/accounts", s.handleCreateCashAccount)
	mux.HandleFunc("PATCH /api/cash/accounts/{id}", s.handleUpdateCashAccount)
	mux.HandleFunc("DELETE /api/cash/accounts/{id}", s.handleDeleteCashAccount)
	mux.HandleFunc("POST /api/cash/accounts/{id}/balance", s.handleAdjustCashBalance)
	mux.HandleFunc("POST /api/cash/accounts/{id}/reconcile", s.handleReconcileAccount)
	mux.HandleFunc("POST /api/cash/receipts", s.handleReceipt)
	mux.HandleFunc("POST /api/cash/payments", s.handlePayment)
	mux.HandleFunc("POST /api/cash/transfers", s.handleTransfer)
	mux.HandleFunc("POST /api/cash/pos-settlements", s.handlePOSSettlement)

	mux.HandleFunc("GET /api/contacts", s.handleContacts)
	mux.HandleFunc("POST /api/contacts", s.handleCreateContact)
	mux.HandleFunc("GET /api/contacts/{id}/balance", s.handleContactBalance)
	mux.HandleFunc("GET /api/contacts/{id}", s.handleContactDetail)
	mux.HandleFunc("PATCH /api/contacts/{id}", s.handleUpdateContact)
	mux.HandleFunc("DELETE /api/contacts/{id}", s.handleDeleteContact)

	mux.HandleFunc("GET /api/alerts/low-stock", s.handleListAlerts)
	mux.HandleFunc("POST /api/alerts/low-stock/sync", s.handleSyncAlerts)
	mux.HandleFunc("POST /api/alerts/{id}/dismiss", s.handleDismissAlert)

	mux.HandleFunc("GET /api/stock-adjustments", s.handleListAdjustments)
	mux.HandleFunc("GET /api/cheques", s.handleListCheques)
	mux.HandleFunc("POST /api/cheques", s.handleCreateCheque)
	mux.HandleFunc("GET /api/cheques/upcoming", s.handleUpcomingCheques)
	mux.Handle("POST /api/cheques/{id}/collect", s.requireKeyNext(s.handleCollectCheque))
	mux.Handle("POST /api/cheques/{id}/bounce", s.requireKeyNext(s.handleBounceCheque))
	mux.Handle("POST /api/cheques/{id}/settle", s.requireKeyNext(s.handleSettleCheque))
	mux.HandleFunc("GET /api/stocktakes", s.handleListStocktakes)
	mux.HandleFunc("POST /api/stocktakes", s.handleCreateStocktake)
	mux.HandleFunc("GET /api/stocktakes/{id}", s.handleStocktakeDetail)
	mux.HandleFunc("PUT /api/stocktakes/{id}/items", s.handleSetCount)
	mux.Handle("POST /api/stocktakes/{id}/post", s.requireKeyNext(s.handlePostStocktake))
	mux.HandleFunc("POST /api/stock-adjustments", s.handleCreateAdjustment)
	mux.HandleFunc("POST /api/stock-transfers", s.handleStockTransfer)
	mux.HandleFunc("POST /api/journal-entries", s.handleCreateJournalEntry)

	mux.HandleFunc("GET /api/expenses", s.handleListExpenses)
	mux.HandleFunc("POST /api/expenses", s.handleCreateExpense)
	mux.HandleFunc("GET /api/expense-accounts", s.handleExpenseAccounts)

	mux.HandleFunc("GET /api/backup", s.handleListBackups)
	mux.HandleFunc("POST /api/backup", s.handleCreateBackup)

	mux.HandleFunc("GET /api/settings", s.handleSettings)
	mux.HandleFunc("PUT /api/settings", s.handleUpdateSetting)

	mux.HandleFunc("GET /api/periods", s.handlePeriods)
	mux.Handle("POST /api/periods/{id}/close", s.requireKeyNext(s.handleClosePeriod))
	mux.Handle("POST /api/periods/{id}/reopen", s.requireKeyNext(s.handleReopenPeriod))

	// سطح شریک (مسیر A): احراز هویت مستقل با اعتبارنامهٔ شریک؛
	// میان‌افزار توکن محلی فقط مسیرهای /api/ را می‌گیرد (قرارداد §7).
	// الگوها متد-محورند تا با «GET /» رابط کاربری تعارض نداشته باشند.
	for _, method := range []string{"GET", "POST", "PUT", "PATCH", "DELETE"} {
		mux.Handle(method+" /partner/v1/", s.partner)
	}

	// مسیر ناشناخته زیر /api باید 404 جیسون بدهد، نه صفحه HTML رابط کاربری.
	// ثبت باید متد‌محور باشد؛ الگوی بدون متد با «GET /» تعارض دارد و ServeMux
	// در زمان ثبت panic می‌کند.
	for _, method := range []string{"GET", "POST", "PUT", "PATCH", "DELETE"} {
		mux.HandleFunc(method+" /api/", func(w http.ResponseWriter, r *http.Request) {
			writeError(w, http.StatusNotFound, "not_found", "مسیر API یافت نشد")
		})
	}

	// رابط کاربری جاسازی‌شده (پوسته دسکتاپ)
	if s.webFS != nil {
		mux.Handle("GET /", spaHandlerFS(s.webFS))
	}

	// رابط کاربری ساخته‌شده (React) در صورت وجود
	if s.webDir != "" {
		if st, err := os.Stat(s.webDir); err == nil && st.IsDir() {
			mux.Handle("GET /", spaHandler(s.webDir))
		}
	}

	return withRecover(withLogging(mux))
}

// --- میان‌افزارها ---

func withLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s (%s)", r.Method, r.URL.Path, time.Since(start).Round(time.Millisecond))
	})
}

func withRecover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("panic: %v", rec)
				writeError(w, http.StatusInternalServerError, "internal_error", "خطای غیرمنتظره در سرور")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// --- کمکی‌ها ---

func writeJSON(w http.ResponseWriter, status int, payload any) {
	// Content-Type فقط برای پاسخ‌های API تنظیم می‌شود؛ فایل‌های ثابت رابط
	// کاربری باید با نوع خودشان (text/html، javascript، css) سرو شوند.
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if payload == nil {
		return
	}
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		log.Printf("cannot encode response: %v", err)
	}
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"code": code, "message": message})
}

// writeDomainError خطای دامنه را به کد وضعیت HTTP نگاشت می‌کند.
func writeDomainError(w http.ResponseWriter, err error) {
	var de *domainerrors.DomainError
	if !errors.As(err, &de) {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	status := http.StatusInternalServerError
	switch de.Code {
	case domainerrors.CodeValidationFailed, domainerrors.CodeConversionInvalid:
		status = http.StatusBadRequest
	case domainerrors.CodeNotFound, domainerrors.CodeProductNotFound,
		domainerrors.CodeDocumentNotFound, domainerrors.CodeAccountNotFound,
		domainerrors.CodeCashAccountNotFound, domainerrors.CodeCustomerNotFound,
		domainerrors.CodeSupplierNotFound, domainerrors.CodeStockNotFound:
		status = http.StatusNotFound
	case domainerrors.CodeConflict, domainerrors.CodeDuplicateEffect,
		domainerrors.CodePostedDocImmutable, domainerrors.CodePeriodClosed,
		domainerrors.CodeValuationPending:
		status = http.StatusConflict
	case domainerrors.CodeAllocationExceeds, domainerrors.CodeReturnExceedsOrig,
		domainerrors.CodeUnbalancedJournal, domainerrors.CodeInsufficientStock:
		status = http.StatusUnprocessableEntity
	}
	writeJSON(w, status, map[string]string{
		"code":    string(de.Code),
		"message": de.Message,
		"detail":  de.Detail,
	})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	defer r.Body.Close()
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "بدنه درخواست معتبر نیست: "+err.Error())
		return false
	}
	return true
}

// --- سلامت ---

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	var version string
	if err := s.db.QueryRowContext(r.Context(), "SELECT sqlite_version()").Scan(&version); err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	var migrations int
	_ = s.db.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM schema_migrations").Scan(&migrations)
	writeJSON(w, http.StatusOK, map[string]any{
		"status":     "ok",
		"sqlite":     version,
		"migrations": migrations,
	})
}

// --- کالا و بارکد ---

func (s *Server) handleListProducts(w http.ResponseWriter, r *http.Request) {
	includeInactive := r.URL.Query().Get("all") == "1"
	items, err := s.prod.ListFiltered(r.Context(), includeInactive, r.URL.Query().Get("categoryId"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

type createProductPayload struct {
	SKU          string `json:"sku"`
	Name         string `json:"name"`
	BaseUnitID   string `json:"baseUnitId"`
	CostMethod   string `json:"costMethod"`
	MinStock     int64  `json:"minStock"`
	ReorderPoint int64  `json:"reorderPoint"`
	SalePrice    int64  `json:"salePrice"`
	Barcode      string `json:"barcode"`
	BarcodeTyp   string `json:"barcodeType"`
	CategoryID   string `json:"categoryId"`
	SupplierID   string `json:"defaultSupplierId"`
	ExpiryDate   string `json:"expiryDate"`
}

func (s *Server) handleImportProducts(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		CSV string `json:"csv"`
	}
	if !decodeJSON(w, r, &payload) {
		return
	}
	res, err := s.prod.ImportCSV(r.Context(), payload.CSV)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleCreateProduct(w http.ResponseWriter, r *http.Request) {
	var payload createProductPayload
	if !decodeJSON(w, r, &payload) {
		return
	}
	req := products.CreateRequest{
		SKU:               payload.SKU,
		Name:              payload.Name,
		BaseUnitID:        payload.BaseUnitID,
		CostMethod:        payload.CostMethod,
		MinStock:          payload.MinStock,
		ReorderPoint:      payload.ReorderPoint,
		SalePrice:         payload.SalePrice,
		CategoryID:        payload.CategoryID,
		DefaultSupplierID: payload.SupplierID,
		ExpiryDate:        payload.ExpiryDate,
	}
	if payload.Barcode != "" {
		req.Barcodes = []products.BarcodeInput{{
			Barcode: payload.Barcode,
			Type:    payload.BarcodeTyp,
		}}
	}
	p, err := s.prod.Create(r.Context(), req)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

type setPricePayload struct {
	UnitRowID string `json:"unitRowId"`
	PriceType string `json:"priceType"`
	Amount    int64  `json:"amount"`
}

func (s *Server) handleSetPrice(w http.ResponseWriter, r *http.Request) {
	var payload setPricePayload
	if !decodeJSON(w, r, &payload) {
		return
	}
	productID := r.PathValue("id")
	// اگر ردیف واحد ارسال نشده باشد، ردیف واحد پایه استفاده می‌شود.
	if payload.UnitRowID == "" {
		if err := s.db.QueryRowContext(r.Context(),
			`SELECT id FROM product_units WHERE product_id = ? AND is_base = 1`,
			productID).Scan(&payload.UnitRowID); err != nil {
			writeDomainError(w, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"واحد پایه کالا یافت نشد", productID))
			return
		}
	}
	if payload.PriceType == "" {
		payload.PriceType = "sale"
	}
	if err := s.prod.SetPrice(r.Context(), productID, payload.UnitRowID,
		payload.PriceType, payload.Amount, time.Now()); err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"productId": productID,
		"unitRowId": payload.UnitRowID,
		"priceType": payload.PriceType,
		"amount":    payload.Amount,
	})
}

func (s *Server) handleListAlerts(w http.ResponseWriter, r *http.Request) {
	items, err := s.alerts.Active(r.Context())
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleSyncAlerts(w http.ResponseWriter, r *http.Request) {
	res, err := s.alerts.Sync(r.Context())
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDismissAlert(w http.ResponseWriter, r *http.Request) {
	if err := s.alerts.Dismiss(r.Context(), r.PathValue("id")); err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "dismissed"})
}

func (s *Server) handleListCheques(w http.ResponseWriter, r *http.Request) {
	rows, err := s.chq.List(r.Context(), r.URL.Query().Get("direction"), r.URL.Query().Get("status"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *Server) handleUpcomingCheques(w http.ResponseWriter, r *http.Request) {
	days := 7
	if v := r.URL.Query().Get("days"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			days = n
		}
	}
	rows, err := s.chq.Upcoming(r.Context(), days)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *Server) handleCreateCheque(w http.ResponseWriter, r *http.Request) {
	key, ok := requireIdempotencyKey(w, r)
	if !ok {
		return
	}
	var payload struct {
		Direction     string `json:"direction"`
		ContactID     string `json:"contactId"`
		Amount        int64  `json:"amount"`
		DueDate       string `json:"dueDate"`
		ChequeNo      string `json:"chequeNo"`
		BankName      string `json:"bankName"`
		FinancialDate string `json:"financialDate"`
		Notes         string `json:"notes"`
	}
	if !decodeJSON(w, r, &payload) {
		return
	}
	c, err := s.chq.Create(r.Context(), cheques.CreateRequest{
		Direction: payload.Direction, ContactID: payload.ContactID, Amount: payload.Amount,
		DueDate: payload.DueDate, ChequeNo: payload.ChequeNo, BankName: payload.BankName,
		FinancialDate: payload.FinancialDate, Notes: payload.Notes,
		IdempotencyKey: key,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

func (s *Server) handleCollectCheque(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		CashAccountID string `json:"cashAccountId"`
	}
	if r.ContentLength != 0 && !decodeJSON(w, r, &payload) {
		return
	}
	c, err := s.chq.Collect(r.Context(), r.PathValue("id"), payload.CashAccountID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) handleBounceCheque(w http.ResponseWriter, r *http.Request) {
	c, err := s.chq.Bounce(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) handleSettleCheque(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		CashAccountID string `json:"cashAccountId"`
	}
	if r.ContentLength != 0 && !decodeJSON(w, r, &payload) {
		return
	}
	c, err := s.chq.Settle(r.Context(), r.PathValue("id"), payload.CashAccountID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) handleListStocktakes(w http.ResponseWriter, r *http.Request) {
	rows, err := s.take.List(r.Context(), 20)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *Server) handleCreateStocktake(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		FinancialDate string `json:"financialDate"`
		Notes         string `json:"notes"`
	}
	if !decodeJSON(w, r, &payload) {
		return
	}
	d, err := s.take.Create(r.Context(), payload.FinancialDate, payload.Notes)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, d)
}

func (s *Server) handleStocktakeDetail(w http.ResponseWriter, r *http.Request) {
	d, err := s.take.Detail(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) handleSetCount(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		ProductID  string `json:"productId"`
		LocationID string `json:"locationId"`
		Counted    int64  `json:"counted"`
		UnitCost   int64  `json:"unitCost"`
	}
	if !decodeJSON(w, r, &payload) {
		return
	}
	var unitCost *int64
	if payload.UnitCost != 0 {
		unitCost = &payload.UnitCost
	}
	if err := s.take.SetCountAndUnitCostAt(r.Context(), r.PathValue("id"), payload.ProductID,
		payload.LocationID, payload.Counted, unitCost); err != nil {
		writeDomainError(w, err)
		return
	}
	d, err := s.take.Detail(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) handlePostStocktake(w http.ResponseWriter, r *http.Request) {
	d, err := s.take.Post(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	s.syncAlerts(r.Context())
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) handleListAdjustments(w http.ResponseWriter, r *http.Request) {
	items, err := s.adj.List(r.Context(), r.URL.Query().Get("productId"),
		r.URL.Query().Get("from"), r.URL.Query().Get("to"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

type adjustmentPayload struct {
	Kind          string `json:"kind"`
	ProductID     string `json:"productId"`
	Quantity      int64  `json:"quantity"`
	UnitCost      int64  `json:"unitCost"`
	FinancialDate string `json:"financialDate"`
	Reason        string `json:"reason"`
	LocationID    string `json:"locationId"`
}

type stockTransferPayload struct {
	ProductID      string `json:"productId"`
	FromLocationID string `json:"fromLocationId"`
	ToLocationID   string `json:"toLocationId"`
	Quantity       int64  `json:"quantity"`
	FinancialDate  string `json:"financialDate"`
	Reason         string `json:"reason"`
}

// requireIdempotencyKey هدر Idempotency-Key را می‌خواند و در صورت نبود، خطای
// 400 idempotency_key_required برمی‌گرداند. همهٔ مسیرهای POST اثرگذار مالی از
// این قرارداد پیروی می‌کنند تا تکرار درخواست فقط یک اثر بسازد.
func requireIdempotencyKey(w http.ResponseWriter, r *http.Request) (string, bool) {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" {
		writeError(w, http.StatusBadRequest, "idempotency_key_required", "هدر Idempotency-Key الزامی است")
		return "", false
	}
	return key, true
}

func (s *Server) handleCreateJournalEntry(w http.ResponseWriter, r *http.Request) {
	key, ok := requireIdempotencyKey(w, r)
	if !ok {
		return
	}
	var payload struct {
		FinancialDate string `json:"financialDate"`
		Description   string `json:"description"`
		Lines         []struct {
			AccountCode string `json:"accountCode"`
			Debit       int64  `json:"debit"`
			Credit      int64  `json:"credit"`
		} `json:"lines"`
	}
	if !decodeJSON(w, r, &payload) {
		return
	}
	lines := make([]journal.Line, 0, len(payload.Lines))
	for _, l := range payload.Lines {
		lines = append(lines, journal.Line{AccountCode: l.AccountCode, Debit: l.Debit, Credit: l.Credit})
	}
	res, err := journal.New(s.db).Create(r.Context(), journal.Request{
		IdempotencyKey: key,
		FinancialDate:  payload.FinancialDate,
		Description:    payload.Description,
		Lines:          lines,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (s *Server) handleStockTransfer(w http.ResponseWriter, r *http.Request) {
	key, ok := requireIdempotencyKey(w, r)
	if !ok {
		return
	}
	var payload stockTransferPayload
	if !decodeJSON(w, r, &payload) {
		return
	}
	res, err := s.transfer.Transfer(r.Context(), stocktransfer.Request{
		ProductID:      payload.ProductID,
		FromLocationID: payload.FromLocationID,
		ToLocationID:   payload.ToLocationID,
		Quantity:       payload.Quantity,
		FinancialDate:  payload.FinancialDate,
		Reason:         payload.Reason,
		IdempotencyKey: key,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (s *Server) handleCreateAdjustment(w http.ResponseWriter, r *http.Request) {
	key, ok := requireIdempotencyKey(w, r)
	if !ok {
		return
	}
	var payload adjustmentPayload
	if !decodeJSON(w, r, &payload) {
		return
	}
	res, err := s.adj.Create(r.Context(), stockadj.Request{
		Kind:           stockadj.Kind(payload.Kind),
		ProductID:      payload.ProductID,
		Quantity:       payload.Quantity,
		UnitCost:       payload.UnitCost,
		FinancialDate:  payload.FinancialDate,
		Reason:         payload.Reason,
		LocationID:     payload.LocationID,
		IdempotencyKey: key,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	s.syncAlerts(r.Context())
	writeJSON(w, http.StatusCreated, res)
}

func (s *Server) handleListExpenses(w http.ResponseWriter, r *http.Request) {
	items, err := s.exp.List(r.Context(), r.URL.Query().Get("from"), r.URL.Query().Get("to"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

type expensePayload struct {
	ExpenseAccountCode string `json:"expenseAccountCode"`
	CashAccountID      string `json:"cashAccountId"`
	Amount             int64  `json:"amount"`
	FinancialDate      string `json:"financialDate"`
	ContactID          string `json:"contactId"`
	Description        string `json:"description"`
}

func (s *Server) handleCreateExpense(w http.ResponseWriter, r *http.Request) {
	key, ok := requireIdempotencyKey(w, r)
	if !ok {
		return
	}
	var payload expensePayload
	if !decodeJSON(w, r, &payload) {
		return
	}
	res, err := s.exp.Create(r.Context(), expenses.Request{
		ExpenseAccountCode: payload.ExpenseAccountCode,
		CashAccountID:      payload.CashAccountID,
		Amount:             payload.Amount,
		FinancialDate:      payload.FinancialDate,
		ContactID:          payload.ContactID,
		Description:        payload.Description,
		IdempotencyKey:     key,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (s *Server) handleExpenseAccounts(w http.ResponseWriter, r *http.Request) {
	accounts, err := s.exp.ExpenseAccounts(r.Context())
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, accounts)
}

func (s *Server) handleListBackups(w http.ResponseWriter, r *http.Request) {
	list, err := s.bk.List(s.backupDir)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateBackup(w http.ResponseWriter, r *http.Request) {
	info, err := s.bk.Create(r.Context(), s.backupDir, "")
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, info)
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	items, err := s.set.List(r.Context())
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

type settingPayload struct {
	Category string `json:"category"`
	Key      string `json:"key"`
	Value    string `json:"value"`
}

func (s *Server) handleUpdateSetting(w http.ResponseWriter, r *http.Request) {
	var payload settingPayload
	if !decodeJSON(w, r, &payload) {
		return
	}
	if err := s.set.Set(r.Context(), payload.Category, payload.Key, payload.Value); err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"category": payload.Category, "key": payload.Key, "value": payload.Value,
	})
}

type unitRow struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Symbol   string `json:"symbol"`
	UnitType string `json:"unitType"`
}

func (s *Server) handleUnits(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(),
		`SELECT id, name, symbol, unit_type FROM units WHERE is_active = 1 ORDER BY name`)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	defer rows.Close()
	out := []unitRow{}
	for rows.Next() {
		var u unitRow
		if err := rows.Scan(&u.ID, &u.Name, &u.Symbol, &u.UnitType); err != nil {
			writeDomainError(w, err)
			return
		}
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateCashAccount(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Name        string `json:"name"`
		AccountType string `json:"accountType"`
		AccountNo   string `json:"accountNo"`
		BankName    string `json:"bankName"`
		Branch      string `json:"branch"`
		IBAN        string `json:"iban"`
		CardNo      string `json:"cardNo"`
		Notes       string `json:"notes"`
	}
	if !decodeJSON(w, r, &payload) {
		return
	}
	a, err := s.cash.CreateAccount(r.Context(), cash.AccountRequest{
		Name: payload.Name, AccountType: payload.AccountType,
		AccountNo: payload.AccountNo, BankName: payload.BankName, Branch: payload.Branch,
		IBAN: payload.IBAN, CardNo: payload.CardNo, Notes: payload.Notes,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, a)
}

func (s *Server) handleUpdateCashAccount(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Name        string `json:"name"`
		AccountType string `json:"accountType"`
		IsActive    *bool  `json:"isActive"`
		AccountNo   string `json:"accountNo"`
		BankName    string `json:"bankName"`
		Branch      string `json:"branch"`
		IBAN        string `json:"iban"`
		CardNo      string `json:"cardNo"`
		Notes       string `json:"notes"`
	}
	if !decodeJSON(w, r, &payload) {
		return
	}
	a, err := s.cash.UpdateAccount(r.Context(), r.PathValue("id"), cash.AccountRequest{
		Name: payload.Name, AccountType: payload.AccountType, IsActive: payload.IsActive,
		AccountNo: payload.AccountNo, BankName: payload.BankName, Branch: payload.Branch,
		IBAN: payload.IBAN, CardNo: payload.CardNo, Notes: payload.Notes,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

func (s *Server) handleAdjustCashBalance(w http.ResponseWriter, r *http.Request) {
	key, ok := requireIdempotencyKey(w, r)
	if !ok {
		return
	}
	var payload struct {
		ActualBalance int64  `json:"actualBalance"`
		Reason        string `json:"reason"`
		FinancialDate string `json:"financialDate"`
	}
	if !decodeJSON(w, r, &payload) {
		return
	}
	a, err := s.cash.AdjustBalance(r.Context(), r.PathValue("id"), cash.AdjustRequest{
		ActualBalance: payload.ActualBalance, Reason: payload.Reason,
		FinancialDate: payload.FinancialDate, IdempotencyKey: key,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

func (s *Server) handleReconcileAccount(w http.ResponseWriter, r *http.Request) {
	var payload reconcile.Request
	if !decodeJSON(w, r, &payload) {
		return
	}
	res, err := reconcile.New(s.db).Reconcile(r.Context(), r.PathValue("id"), payload)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDeleteCashAccount(w http.ResponseWriter, r *http.Request) {
	if err := s.cash.DeleteAccount(r.Context(), r.PathValue("id")); err != nil {
		writeDomainError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleCashAccounts(w http.ResponseWriter, r *http.Request) {
	accounts, err := s.cash.Accounts(r.Context())
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, accounts)
}

func (s *Server) handleDeleteCategory(w http.ResponseWriter, r *http.Request) {
	if err := s.cat.Delete(r.Context(), r.PathValue("id")); err != nil {
		writeDomainError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleSearchProducts(w http.ResponseWriter, r *http.Request) {
	rows, err := s.prod.Search(r.Context(), r.URL.Query().Get("q"), 10)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *Server) handleProductDetail(w http.ResponseWriter, r *http.Request) {
	d, err := s.prod.Detail(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) handleUpdateProduct(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Name         *string `json:"name"`
		CategoryID   *string `json:"categoryId"`
		MinStock     *int64  `json:"minStock"`
		ReorderPoint *int64  `json:"reorderPoint"`
		ExpiryDate   *string `json:"expiryDate"`
	}
	if !decodeJSON(w, r, &payload) {
		return
	}
	if err := s.prod.Update(r.Context(), r.PathValue("id"), products.UpdateRequest{
		Name: payload.Name, CategoryID: payload.CategoryID,
		MinStock: payload.MinStock, ReorderPoint: payload.ReorderPoint, ExpiryDate: payload.ExpiryDate,
	}); err != nil {
		writeDomainError(w, err)
		return
	}
	d, err := s.prod.Detail(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) handleDeleteProduct(w http.ResponseWriter, r *http.Request) {
	if err := s.prod.Deactivate(r.Context(), r.PathValue("id")); err != nil {
		writeDomainError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListCategories(w http.ResponseWriter, r *http.Request) {
	items, err := s.cat.List(r.Context())
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleCreateCategory(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Code     string `json:"code"`
		Name     string `json:"name"`
		ParentID string `json:"parentId"`
	}
	if !decodeJSON(w, r, &payload) {
		return
	}
	item, err := s.cat.Create(r.Context(), payload.Code, payload.Name, payload.ParentID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (s *Server) handleStockCardex(w http.ResponseWriter, r *http.Request) {
	cardex, err := s.report.StockCardex(r.Context(), r.PathValue("id"),
		r.URL.Query().Get("from"), r.URL.Query().Get("to"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, cardex)
}

func (s *Server) handleProfitByCategory(w http.ResponseWriter, r *http.Request) {
	rows, err := s.report.ProfitByCategory(r.Context(),
		r.URL.Query().Get("from"), r.URL.Query().Get("to"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *Server) handlePurchaseSuggestions(w http.ResponseWriter, r *http.Request) {
	rows, err := s.report.PurchaseSuggestions(r.Context())
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *Server) handleZReport(w http.ResponseWriter, r *http.Request) {
	date := r.URL.Query().Get("date")
	if date == "" {
		date = time.Now().Format("2006-01-02")
	}
	z, err := s.report.DayClosing(r.Context(), date)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, z)
}

func (s *Server) handleCashFlow(w http.ResponseWriter, r *http.Request) {
	cf, err := s.report.CashFlow(r.Context(),
		r.URL.Query().Get("from"), r.URL.Query().Get("to"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, cf)
}

func (s *Server) handleMonthlySales(w http.ResponseWriter, r *http.Request) {
	rows, err := s.report.MonthlySales(r.Context(),
		r.URL.Query().Get("from"), r.URL.Query().Get("to"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *Server) handleAccountLedger(w http.ResponseWriter, r *http.Request) {
	ledger, err := s.report.AccountLedger(r.Context(), r.URL.Query().Get("account"),
		r.URL.Query().Get("from"), r.URL.Query().Get("to"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ledger)
}

// handleListAccounts حساب‌های دفتر کل را برای انتخاب در گزارش برمی‌گرداند.
func (s *Server) handleListAccounts(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(),
		`SELECT code, name, account_type, nature FROM accounts
		  WHERE level >= 2 AND is_active = 1 ORDER BY code`)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	defer rows.Close()
	type account struct {
		Code        string `json:"code"`
		Name        string `json:"name"`
		AccountType string `json:"accountType"`
		Nature      string `json:"nature"`
	}
	out := []account{}
	for rows.Next() {
		var a account
		if err := rows.Scan(&a.Code, &a.Name, &a.AccountType, &a.Nature); err != nil {
			writeDomainError(w, err)
			return
		}
		out = append(out, a)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleBalanceSheet(w http.ResponseWriter, r *http.Request) {
	bs, err := s.report.BalanceSheet(r.Context(), r.URL.Query().Get("asOf"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, bs)
}

func (s *Server) handleProductUnits(w http.ResponseWriter, r *http.Request) {
	units, err := s.prod.Units(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, units)
}

func (s *Server) handleLookup(w http.ResponseWriter, r *http.Request) {
	m, err := s.prod.LookupByBarcode(r.Context(), r.PathValue("barcode"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

// --- گزارش‌ها ---

func (s *Server) handleProductSales(w http.ResponseWriter, r *http.Request) {
	rows, err := s.report.SalesByProduct(r.Context(),
		r.URL.Query().Get("from"), r.URL.Query().Get("to"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *Server) handleDailySales(w http.ResponseWriter, r *http.Request) {
	from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	rows, err := s.report.DailySales(r.Context(), from, to)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *Server) handlePnL(w http.ResponseWriter, r *http.Request) {
	from := r.URL.Query().Get("from")
	to := r.URL.Query().Get("to")
	if from == "" {
		from = "0000-01-01"
	}
	if to == "" {
		to = "9999-12-31"
	}
	p, err := s.report.ProfitAndLoss(r.Context(), from, to)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleTrialBalance(w http.ResponseWriter, r *http.Request) {
	asOf := r.URL.Query().Get("asOf")
	if asOf == "" {
		asOf = "9999-12-31"
	}
	rows, err := s.report.TrialBalance(r.Context(), asOf)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	var debit, credit int64
	for _, row := range rows {
		debit += row.Debit
		credit += row.Credit
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"accounts":    rows,
		"totalDebit":  debit,
		"totalCredit": credit,
		"balanced":    debit == credit,
	})
}

func (s *Server) handleStock(w http.ResponseWriter, r *http.Request) {
	rows, err := s.report.StockOnHand(r.Context())
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *Server) handleExpiring(w http.ResponseWriter, r *http.Request) {
	days := 7
	if v := r.URL.Query().Get("days"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			days = n
		}
	}
	rows, err := s.report.ExpiringSoon(r.Context(), days)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *Server) handleLowStock(w http.ResponseWriter, r *http.Request) {
	rows, err := s.report.LowStock(r.Context())
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

// --- فروش ---

type itemPayload struct {
	ProductID    string `json:"productId"`
	UnitRowID    string `json:"unitRowId"`
	Quantity     int64  `json:"quantity"`
	UnitPrice    int64  `json:"unitPrice"`
	LineDiscount int64  `json:"lineDiscount"`
	Tax          int64  `json:"tax"`
}

type saleDraftPayload struct {
	CustomerID           string        `json:"customerId"`
	FinancialDate        string        `json:"financialDate"`
	Items                []itemPayload `json:"items"`
	PaidTotal            int64         `json:"paidTotal"`
	CashAccountID        string        `json:"cashAccountId"`
	IdempotencyKey       string        `json:"idempotencyKey"`
	Notes                string        `json:"notes"`
	InvoiceDiscountTotal int64         `json:"invoiceDiscountTotal"`
}

func toSaleItems(items []itemPayload) []sales.Item {
	out := make([]sales.Item, 0, len(items))
	for _, it := range items {
		out = append(out, sales.Item{
			ProductID: it.ProductID, ProductUnitID: it.UnitRowID,
			Quantity: it.Quantity, UnitPrice: it.UnitPrice, LineDiscount: it.LineDiscount,
			Tax: it.Tax,
		})
	}
	return out
}

func (s *Server) handleCreateSaleDraft(w http.ResponseWriter, r *http.Request) {
	var payload saleDraftPayload
	if !decodeJSON(w, r, &payload) {
		return
	}
	id, docNo, err := s.sales.CreateDraft(r.Context(), sales.SaleRequest{
		CustomerID: payload.CustomerID, FinancialDate: payload.FinancialDate,
		Items: toSaleItems(payload.Items), PaidTotal: payload.PaidTotal, CashAccountID: payload.CashAccountID, IdempotencyKey: payload.IdempotencyKey, Notes: payload.Notes,
		InvoiceDiscountTotal: payload.InvoiceDiscountTotal,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"saleId": id, "documentNo": docNo})
}

// syncAlerts اعلان‌های کمبود موجودی را پس از عملیات اثرگذار بر انبار
// به‌روزرسانی می‌کند. خطای این مرحله درخواست اصلی را ناموفق نمی‌کند.
func (s *Server) syncAlerts(ctx context.Context) {
	if s.alerts == nil {
		return
	}
	if _, err := s.alerts.Sync(ctx); err != nil {
		log.Printf("alerts: sync after operation failed: %v", err)
	}
}

func (s *Server) handlePostSale(w http.ResponseWriter, r *http.Request) {
	res, err := s.sales.PostDraft(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	s.syncAlerts(r.Context())
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleAddSaleItem(w http.ResponseWriter, r *http.Request) {
	var payload itemPayload
	if !decodeJSON(w, r, &payload) {
		return
	}
	if err := s.sales.AddItem(r.Context(), r.PathValue("id"), sales.Item{
		ProductID: payload.ProductID, Quantity: payload.Quantity,
		UnitPrice: payload.UnitPrice, LineDiscount: payload.LineDiscount,
	}); err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusNoContent, nil)
}

func (s *Server) handleRemoveSaleItem(w http.ResponseWriter, r *http.Request) {
	if err := s.sales.RemoveItem(r.Context(), r.PathValue("id"), r.PathValue("itemId")); err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusNoContent, nil)
}

func (s *Server) handleListPurchases(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	from, to := q.Get("from"), q.Get("to")
	if from == "" {
		from = "0000-01-01"
	}
	if to == "" {
		to = "9999-12-31"
	}
	limit := 100
	if v := q.Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			limit = n
		}
	}
	items, err := s.purch.List(r.Context(), from, to, q.Get("q"), q.Get("drafts") == "1", limit)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

type purchaseReturnItemPayload struct {
	PurchaseItemID string `json:"purchaseItemId"`
	Quantity       int64  `json:"quantity"`
}

type purchaseReturnPayload struct {
	FinancialDate string                      `json:"financialDate"`
	Items         []purchaseReturnItemPayload `json:"items"`
	Notes         string                      `json:"notes"`
}

func (s *Server) handlePurchaseReturn(w http.ResponseWriter, r *http.Request) {
	key, ok := requireIdempotencyKey(w, r)
	if !ok {
		return
	}
	var payload purchaseReturnPayload
	if !decodeJSON(w, r, &payload) {
		return
	}
	items := make([]purchasing.ReturnItem, 0, len(payload.Items))
	for _, it := range payload.Items {
		items = append(items, purchasing.ReturnItem{
			PurchaseItemID: it.PurchaseItemID, Quantity: it.Quantity,
		})
	}
	res, err := s.purch.Return(r.Context(), purchasing.ReturnRequest{
		PurchaseID:     r.PathValue("id"),
		FinancialDate:  payload.FinancialDate,
		Items:          items,
		Notes:          payload.Notes,
		IdempotencyKey: key,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	s.syncAlerts(r.Context())
	writeJSON(w, http.StatusCreated, res)
}

func (s *Server) handlePurchaseDetail(w http.ResponseWriter, r *http.Request) {
	head, items, err := s.purch.Detail(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"purchase": head, "items": items})
}

func (s *Server) handleSaleDetail(w http.ResponseWriter, r *http.Request) {
	head, items, err := s.sales.Detail(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sale": head, "items": items})
}

func (s *Server) handleListSales(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	from, to := q.Get("from"), q.Get("to")
	if from == "" {
		from = "0000-01-01"
	}
	if to == "" {
		to = "9999-12-31"
	}
	limit := 100
	if v := q.Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			limit = n
		}
	}
	items, err := s.sales.List(r.Context(), from, to, q.Get("q"), q.Get("drafts") == "1", limit)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

type returnItemPayload struct {
	SaleItemID    string `json:"saleItemId"`
	Quantity      int64  `json:"quantity"`
	QualityStatus string `json:"qualityStatus"`
}

type saleReturnPayload struct {
	FinancialDate string              `json:"financialDate"`
	CashAccountID string              `json:"cashAccountId"`
	Items         []returnItemPayload `json:"items"`
	Notes         string              `json:"notes"`
}

func (s *Server) handleSaleReturn(w http.ResponseWriter, r *http.Request) {
	key, ok := requireIdempotencyKey(w, r)
	if !ok {
		return
	}
	var payload saleReturnPayload
	if !decodeJSON(w, r, &payload) {
		return
	}
	items := make([]sales.ReturnItem, 0, len(payload.Items))
	for _, it := range payload.Items {
		items = append(items, sales.ReturnItem{
			SaleItemID: it.SaleItemID, Quantity: it.Quantity, QualityStatus: it.QualityStatus,
		})
	}
	res, err := s.sales.Return(r.Context(), sales.ReturnRequest{
		SaleID:         r.PathValue("id"),
		FinancialDate:  payload.FinancialDate,
		CashAccountID:  payload.CashAccountID,
		Items:          items,
		Notes:          payload.Notes,
		IdempotencyKey: key,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	s.syncAlerts(r.Context())
	writeJSON(w, http.StatusCreated, res)
}

func (s *Server) handleDeleteSaleDraft(w http.ResponseWriter, r *http.Request) {
	if err := s.sales.DeleteDraft(r.Context(), r.PathValue("id")); err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusNoContent, nil)
}

// --- خرید ---

type purchaseDraftPayload struct {
	SupplierID           string        `json:"supplierId"`
	FinancialDate        string        `json:"financialDate"`
	Items                []itemPayload `json:"items"`
	LandedCost           int64         `json:"landedCost"`
	PaidTotal            int64         `json:"paidTotal"`
	CashAccountID        string        `json:"cashAccountId"`
	Notes                string        `json:"notes"`
	InvoiceDiscountTotal int64         `json:"invoiceDiscountTotal"`
}

func (s *Server) handleCreatePurchaseDraft(w http.ResponseWriter, r *http.Request) {
	var payload purchaseDraftPayload
	if !decodeJSON(w, r, &payload) {
		return
	}
	items := make([]purchasing.Item, 0, len(payload.Items))
	for _, it := range payload.Items {
		items = append(items, purchasing.Item{
			ProductID: it.ProductID, ProductUnitID: it.UnitRowID, Quantity: it.Quantity,
			UnitPrice: it.UnitPrice, LineDiscount: it.LineDiscount, Tax: it.Tax,
		})
	}
	id, docNo, err := s.purch.CreateDraft(r.Context(), purchasing.PurchaseRequest{
		SupplierID: payload.SupplierID, FinancialDate: payload.FinancialDate,
		Items: items, LandedCost: payload.LandedCost,
		PaidTotal: payload.PaidTotal, CashAccountID: payload.CashAccountID, Notes: payload.Notes,
		InvoiceDiscountTotal: payload.InvoiceDiscountTotal,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"purchaseId": id, "documentNo": docNo})
}

func (s *Server) handlePostPurchase(w http.ResponseWriter, r *http.Request) {
	res, err := s.purch.PostDraft(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	s.syncAlerts(r.Context())
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDeletePurchaseDraft(w http.ResponseWriter, r *http.Request) {
	if err := s.purch.DeleteDraft(r.Context(), r.PathValue("id")); err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusNoContent, nil)
}

// --- صندوق ---

type allocationPayload struct {
	ReceivableID string `json:"receivableId"`
	PayableID    string `json:"payableId"`
	Amount       int64  `json:"amount"`
}

type cashPayload struct {
	CashAccountID string              `json:"cashAccountId"`
	ContactID     string              `json:"contactId"`
	Amount        int64               `json:"amount"`
	FinancialDate string              `json:"financialDate"`
	Description   string              `json:"description"`
	Allocations   []allocationPayload `json:"allocations"`
}

func toAllocations(in []allocationPayload) []cash.Allocation {
	out := make([]cash.Allocation, 0, len(in))
	for _, a := range in {
		out = append(out, cash.Allocation{ReceivableID: a.ReceivableID, PayableID: a.PayableID, Amount: a.Amount})
	}
	return out
}

func (s *Server) handleReceipt(w http.ResponseWriter, r *http.Request) {
	key, ok := requireIdempotencyKey(w, r)
	if !ok {
		return
	}
	var payload cashPayload
	if !decodeJSON(w, r, &payload) {
		return
	}
	res, err := s.cash.Receive(r.Context(), cash.Request{
		CashAccountID: payload.CashAccountID, ContactID: payload.ContactID,
		Amount: payload.Amount, FinancialDate: payload.FinancialDate,
		Description: payload.Description, Allocations: toAllocations(payload.Allocations),
		IdempotencyKey: key,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

type transferPayload struct {
	FromAccountID string `json:"fromAccountId"`
	ToAccountID   string `json:"toAccountId"`
	Amount        int64  `json:"amount"`
	FinancialDate string `json:"financialDate"`
	Description   string `json:"description"`
}

func (s *Server) handleTransfer(w http.ResponseWriter, r *http.Request) {
	key, ok := requireIdempotencyKey(w, r)
	if !ok {
		return
	}
	var payload transferPayload
	if !decodeJSON(w, r, &payload) {
		return
	}
	res, err := s.cash.Transfer(r.Context(), cash.TransferRequest{
		FromAccountID: payload.FromAccountID, ToAccountID: payload.ToAccountID,
		Amount: payload.Amount, FinancialDate: payload.FinancialDate,
		Description: payload.Description, IdempotencyKey: key,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

type posSettlementPayload struct {
	POSAccountID  string `json:"posAccountId"`
	BankAccountID string `json:"bankAccountId"`
	Amount        int64  `json:"amount"`
	Fee           int64  `json:"fee"`
	FinancialDate string `json:"financialDate"`
	Description   string `json:"description"`
}

func (s *Server) handlePOSSettlement(w http.ResponseWriter, r *http.Request) {
	key, ok := requireIdempotencyKey(w, r)
	if !ok {
		return
	}
	var payload posSettlementPayload
	if !decodeJSON(w, r, &payload) {
		return
	}
	res, err := s.cash.SettlePOS(r.Context(), cash.POSSettlementRequest{
		POSAccountID: payload.POSAccountID, BankAccountID: payload.BankAccountID,
		Amount: payload.Amount, Fee: payload.Fee,
		FinancialDate: payload.FinancialDate, Description: payload.Description,
		IdempotencyKey: key,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (s *Server) handlePayment(w http.ResponseWriter, r *http.Request) {
	key, ok := requireIdempotencyKey(w, r)
	if !ok {
		return
	}
	var payload cashPayload
	if !decodeJSON(w, r, &payload) {
		return
	}
	res, err := s.cash.Pay(r.Context(), cash.Request{
		CashAccountID: payload.CashAccountID, ContactID: payload.ContactID,
		Amount: payload.Amount, FinancialDate: payload.FinancialDate,
		Description: payload.Description, Allocations: toAllocations(payload.Allocations),
		IdempotencyKey: key,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

// --- طرف حساب‌ها ---

func (s *Server) handleContacts(w http.ResponseWriter, r *http.Request) {
	rows, err := s.cont.List(r.Context(), r.URL.Query().Get("role"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

type createContactPayload struct {
	Name       string   `json:"name"`
	Type       string   `json:"type"`
	Roles      []string `json:"roles"`
	Phone      string   `json:"phone"`
	Mobile     string   `json:"mobile"`
	NationalID string   `json:"nationalId"`
	Address    string   `json:"address"`
}

func (s *Server) handleCreateContact(w http.ResponseWriter, r *http.Request) {
	var payload createContactPayload
	if !decodeJSON(w, r, &payload) {
		return
	}
	c, err := s.cont.Create(r.Context(), contacts.CreateRequest{
		Name: payload.Name, Type: payload.Type, Roles: payload.Roles,
		Phone: payload.Phone, Mobile: payload.Mobile,
		NationalID: payload.NationalID, Address: payload.Address,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

func (s *Server) handleContactDetail(w http.ResponseWriter, r *http.Request) {
	c, err := s.cont.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) handleUpdateContact(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Name       *string  `json:"name"`
		Type       *string  `json:"type"`
		Phone      *string  `json:"phone"`
		Mobile     *string  `json:"mobile"`
		NationalID *string  `json:"nationalId"`
		Address    *string  `json:"address"`
		Notes      *string  `json:"notes"`
		Roles      []string `json:"roles"`
	}
	if !decodeJSON(w, r, &payload) {
		return
	}
	c, err := s.cont.Update(r.Context(), r.PathValue("id"), contacts.UpdateRequest{
		Name: payload.Name, Type: payload.Type, Phone: payload.Phone,
		Mobile: payload.Mobile, NationalID: payload.NationalID,
		Address: payload.Address, Notes: payload.Notes, Roles: payload.Roles,
	})
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) handleDeleteContact(w http.ResponseWriter, r *http.Request) {
	if err := s.cont.Delete(r.Context(), r.PathValue("id")); err != nil {
		writeDomainError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleContactBalance(w http.ResponseWriter, r *http.Request) {
	bal, err := s.cont.GetBalance(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, bal)
}

// --- دوره مالی ---

func (s *Server) handlePeriods(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(),
		`SELECT id, name, start_date, end_date, status, is_current FROM fiscal_periods ORDER BY start_date`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	type period struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		StartDate string `json:"startDate"`
		EndDate   string `json:"endDate"`
		Status    string `json:"status"`
		IsCurrent bool   `json:"isCurrent"`
	}
	out := []period{}
	for rows.Next() {
		var p period
		var isCurrent int
		if err := rows.Scan(&p.ID, &p.Name, &p.StartDate, &p.EndDate, &p.Status, &isCurrent); err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		p.IsCurrent = isCurrent == 1
		out = append(out, p)
	}
	writeJSON(w, http.StatusOK, out)
}

type periodActionPayload struct {
	Reason string `json:"reason"`
	User   string `json:"user"`
}

func (s *Server) handleClosePeriod(w http.ResponseWriter, r *http.Request) {
	var payload periodActionPayload
	if r.ContentLength > 0 && !decodeJSON(w, r, &payload) {
		return
	}
	res, err := s.closer.Close(r.Context(), r.PathValue("id"), payload.Reason, payload.User)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleReopenPeriod(w http.ResponseWriter, r *http.Request) {
	var payload periodActionPayload
	if r.ContentLength > 0 && !decodeJSON(w, r, &payload) {
		return
	}
	if err := s.closer.Reopen(r.Context(), r.PathValue("id"), payload.Reason, payload.User); err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusNoContent, nil)
}

// ListenAndServe سرور را روی پورت مشخص اجرا می‌کند.
func (s *Server) ListenAndServe(ctx context.Context, addr string) error {
	srv := &http.Server{
		Addr:              addr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("server error: %w", err)
	}
	return nil
}

// ListenAndServeTLS serves the same protected handler over HTTPS.
func (s *Server) ListenAndServeTLS(ctx context.Context, addr, certFile, keyFile string) error {
	srv := &http.Server{
		Addr:              addr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	if err := srv.ListenAndServeTLS(certFile, keyFile); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("TLS server error: %w", err)
	}
	return nil
}

type localRateWindow struct {
	start time.Time
	count int
}

func (s *Server) localBrowserBoundary(next http.Handler) http.Handler {
	var mu sync.Mutex
	windows := make(map[string]localRateWindow)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := normalizeRequestHost(r.Host)
		allowed := isLoopbackRequestHost(host)
		if s.allowedHost != "" && host == s.allowedHost {
			allowed = true
		}
		if !allowed {
			writeError(w, http.StatusForbidden, "invalid_host", "درخواست از میزبان مجاز ارسال نشده است")
			return
		}
		if s.requireTLS && r.TLS == nil {
			writeError(w, http.StatusUpgradeRequired, "https_required", "دسترسی شبکه فقط از طریق HTTPS مجاز است")
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || u.Host == "" || !strings.EqualFold(u.Host, r.Host) ||
				(r.TLS == nil && u.Scheme != "http") || (r.TLS != nil && u.Scheme != "https") {
				writeError(w, http.StatusForbidden, "invalid_origin", "مبدأ درخواست مجاز نیست")
				return
			}
		}
		if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
			writeError(w, http.StatusForbidden, "cross_site_request", "درخواست بین‌مبدأیی مجاز نیست")
			return
		}
		if (r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodPatch) &&
			(r.ContentLength != 0 || len(r.TransferEncoding) > 0) {
			mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if err != nil || mediaType != "application/json" {
				writeError(w, http.StatusUnsupportedMediaType, "json_required", "نوع محتوای درخواست باید application/json باشد")
				return
			}
		}
		// Network mode is rate-limited per remote IP. Loopback desktop/local
		// usage is not throttled by this network-only limiter.
		if s.requireTLS {
			ip, _, err := net.SplitHostPort(r.RemoteAddr)
			if err != nil || ip == "" {
				ip = r.RemoteAddr
			}
			now := time.Now()
			mu.Lock()
			window := windows[ip]
			if window.start.IsZero() || now.Sub(window.start) >= time.Minute {
				window = localRateWindow{start: now, count: 0}
			}
			window.count++
			windows[ip] = window
			if len(windows) > 2048 {
				for key, value := range windows {
					if now.Sub(value.start) >= 2*time.Minute {
						delete(windows, key)
					}
				}
			}
			limited := window.count > 600
			mu.Unlock()
			if limited {
				w.Header().Set("Retry-After", "60")
				writeError(w, http.StatusTooManyRequests, "rate_limited", "تعداد درخواست‌ها بیش از حد مجاز است")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func normalizeRequestHost(raw string) string {
	raw = strings.TrimSpace(strings.ToLower(raw))
	if host, _, err := net.SplitHostPort(raw); err == nil {
		return strings.Trim(host, "[]")
	}
	return strings.Trim(raw, "[]")
}

func isLoopbackRequestHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// parseInt برای پارامترهای عددی اختیاری
// spaHandler فایل‌های ثابت را سرو می‌کند و برای مسیرهای ناشناخته
// index.html را برمی‌گرداند (رفتار SPA).
// spaHandlerFS همان رفتار SPA را روی یک fs.FS اجرا می‌کند.
func spaHandlerFS(fsys fs.FS) http.Handler {
	fileServer := http.FileServer(http.FS(fsys))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clean := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if clean != "" {
			if st, err := fs.Stat(fsys, clean); err == nil && !st.IsDir() {
				fileServer.ServeHTTP(w, r)
				return
			}
		}
		index, err := fs.ReadFile(fsys, "index.html")
		if err != nil {
			http.Error(w, "رابط کاربری یافت نشد", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(index)
	})
}

func spaHandler(dir string) http.Handler {
	fs := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clean := path.Clean("/" + r.URL.Path)
		if clean != "/" {
			candidate := filepath.Join(dir, filepath.FromSlash(clean))
			// محافظت صریح در برابر خروج از پوشه رابط کاربری
			if rel, err := filepath.Rel(dir, candidate); err == nil &&
				!strings.HasPrefix(rel, "..") && rel != "." {
				if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
					fs.ServeHTTP(w, r)
					return
				}
			}
		}
		http.ServeFile(w, r, filepath.Join(dir, "index.html"))
	})
}

func parseInt(s string, def int64) int64 {
	if s == "" {
		return def
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return def
	}
	return v
}
