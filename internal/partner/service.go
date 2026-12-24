// Package partner — API شریک خروجی snapshot کاتالوگ/قیمت پایه (مسیر A)
//
// مرجع: قرارداد Catalog/Price Snapshot v0.2 (Keyavar: KEY-INT-I1) و
// KEY-REQ-001 FR-A-01…FR-A-16. این بسته فقط سمت تولیدکننده (بارآور) را
// پیاده می‌کند: ایجاد snapshot ماده‌ای‌شدهٔ تغییرناپذیر از یک خواندن سازگار،
// صفحه‌بندی با cursor امضاشده، idempotency، سطح شریک با اعتبارنامهٔ هش‌شده و
// رویدادنگاری ممیزی. هیچ نوشتنی روی کالا/قیمت/سند/موجودی انجام نمی‌دهد.
package partner

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/d3l4var/baaravar/internal/core/ids"
	"github.com/d3l4var/baaravar/internal/identity"
)

// ثابت‌های قرارداد (نسخهٔ 0.2 / JSON Schema v1)
const (
	ContractVersion = "1.0"
	SourceSystem    = "baaravar"

	ScopeCatalogRead = "catalog:read"
	ScopePriceRead   = "price:read"

	DefaultPageSize   = 200
	MaxPageSize       = 500
	MaxItems          = 100000
	SnapshotTTL       = 24 * time.Hour
	SnapshotRetention = 30 * 24 * time.Hour

	defaultRateLimit = 120 // درخواست در دقیقه برای هر اعتبارنامه
	tokenPrefix      = "pcred_"
)

// کدهای خطای قرارداد (§8)
const (
	CodeInvalidRequest         = "invalid_request"
	CodeUnauthenticated        = "unauthenticated"
	CodeInsufficientScope      = "insufficient_scope"
	CodeResourceNotFound       = "resource_not_found"
	CodeIdempotencyConflict    = "idempotency_conflict"
	CodeSnapshotExpired        = "snapshot_expired"
	CodeRequestTooLarge        = "request_too_large"
	CodeSnapshotLimitExceeded  = "snapshot_limit_exceeded"
	CodeRateLimited            = "rate_limited"
	CodeInternalError          = "internal_error"
	CodeTemporarilyUnavailable = "temporarily_unavailable"
)

// InvalidParam یک ورودی نامعتبر در Problem Details
type InvalidParam struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// APIError خطای سطح قرارداد؛ لایهٔ HTTP آن را به RFC 9457 تبدیل می‌کند.
type APIError struct {
	Status        int
	Code          string
	Title         string
	Detail        string
	Retryable     bool
	InvalidParams []InvalidParam
	RetryAfter    int // ثانیه؛ فقط برای 429/503
	WWWAuth       bool
}

func (e *APIError) Error() string { return e.Code + ": " + e.Title }

func errInvalid(detail string, params ...InvalidParam) *APIError {
	return &APIError{
		Status: 400, Code: CodeInvalidRequest, Title: "Invalid request",
		Detail: detail, InvalidParams: params,
	}
}

// Credential اعتبارنامهٔ شریک (سطح API؛ هش توکن ذخیره می‌شود)
type Credential struct {
	ID             string
	InstallationID string
	IntegrationID  string
	Scopes         string
	CreatedAt      int64
	RevokedAt      *int64
}

// HasScope بررسی وجود scope در اعتبارنامه
func (c *Credential) HasScope(scope string) bool {
	for _, s := range strings.Split(c.Scopes, ",") {
		if s == scope {
			return true
		}
	}
	return false
}

// Page پاسخ صفحهٔ snapshot؛ دقیقاً مطابق JSON Schema v1 (§5)
type Page struct {
	ContractVersion  string  `json:"contract_version"`
	SnapshotID       string  `json:"snapshot_id"`
	SourceSystem     string  `json:"source_system"`
	SourceInstanceID string  `json:"source_instance_id"`
	GeneratedAt      string  `json:"generated_at"`
	ExpiresAt        string  `json:"expires_at"`
	IncludeInactive  bool    `json:"include_inactive"`
	PageSize         int     `json:"page_size"`
	Items            []Item  `json:"items"`
	HasMore          bool    `json:"has_more"`
	NextCursor       *string `json:"next_cursor"`
}

// Item قلم snapshot (فقط فیلدهای allow-list قرارداد)
type Item struct {
	SourceProductID     string  `json:"source_product_id"`
	SourceProductUnitID string  `json:"source_product_unit_id"`
	SourceUnitID        string  `json:"source_unit_id"`
	SKU                 *string `json:"sku"`
	ProductName         string  `json:"product_name"`
	UnitName            string  `json:"unit_name"`
	ItemState           string  `json:"item_state"`
	FactorNumerator     string  `json:"factor_numerator"`
	FactorDenominator   string  `json:"factor_denominator"`
	Price               *Price  `json:"price"`
	SourceUpdatedAt     string  `json:"source_updated_at"`
	DeactivatedAt       *string `json:"deactivated_at"`
}

// Price بخش قیمت؛ priced یا unpriced (§5)
type Price struct {
	Status     string  `json:"status"`
	AmountRial *string `json:"amount_rial"`
	Currency   string  `json:"currency"`
	ValidFrom  *string `json:"valid_from"`
	ValidUntil *string `json:"valid_until"`
}

// Service سرویس سطح شریک
type Service struct {
	db        *sql.DB
	mux       http.Handler
	clk       func() time.Time
	maxItems  int
	rateLimit int

	mu        sync.Mutex
	rateState map[string]*rateWindow
}

type rateWindow struct {
	start time.Time
	count int
}

// New ایجاد سرویس
func New(db *sql.DB) *Service {
	s := &Service{
		db: db, clk: time.Now, maxItems: MaxItems, rateLimit: defaultRateLimit,
		rateState: map[string]*rateWindow{},
	}
	s.mux = s.buildMux()
	return s
}

// WithClock ساعت را برای آزمون‌های انقضا جایگزین می‌کند.
func (s *Service) WithClock(fn func() time.Time) *Service {
	if fn != nil {
		s.clk = fn
	}
	return s
}

// WithMaxItems سقف اقلام snapshot را (برای آزمون) تغییر می‌دهد.
func (s *Service) WithMaxItems(n int) *Service {
	if n > 0 {
		s.maxItems = n
	}
	return s
}

// WithRateLimit سقف نرخ درخواست در دقیقه را تغییر می‌دهد (برای آزمون).
func (s *Service) WithRateLimit(n int) *Service {
	if n > 0 {
		s.rateLimit = n
	}
	return s
}

// ---------- اعتبارنامه‌ها ----------

var integrationRe = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

// NormalizeScopes مجموعهٔ مجاز scope را مرتب و یکتا می‌کند؛ scope ناشناخته رد می‌شود.
func NormalizeScopes(scopes []string) (string, error) {
	seen := map[string]bool{}
	out := make([]string, 0, len(scopes))
	for _, sc := range scopes {
		sc = strings.TrimSpace(sc)
		if sc == "" {
			continue
		}
		if sc != ScopeCatalogRead && sc != ScopePriceRead {
			return "", fmt.Errorf("scope ناشناخته: %s", sc)
		}
		if !seen[sc] {
			seen[sc] = true
			out = append(out, sc)
		}
	}
	if len(out) == 0 {
		return "", errors.New("دست‌کم یک scope لازم است")
	}
	sort.Strings(out)
	return strings.Join(out, ","), nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return tokenPrefix + base64.RawURLEncoding.EncodeToString(b), nil
}

func newCursorKey() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// IssueCredential اعتبارنامهٔ شریک جدید گره‌خورده به شناسهٔ نصب فعلی می‌سازد.
// توکن فقط همین یک‌بار برگردانده می‌شود؛ در پایگاه‌داده فقط هش می‌ماند.
func (s *Service) IssueCredential(ctx context.Context, integrationID string, scopes []string) (Credential, string, error) {
	if !integrationRe.MatchString(integrationID) {
		return Credential{}, "", errors.New("شناسهٔ یکپارچگی نامعتبر است")
	}
	norm, err := NormalizeScopes(scopes)
	if err != nil {
		return Credential{}, "", err
	}
	installationID, err := identity.Current(ctx, s.db)
	if err != nil {
		return Credential{}, "", fmt.Errorf("شناسهٔ نصب معتبر نیست: %w", err)
	}
	token, err := newToken()
	if err != nil {
		return Credential{}, "", fmt.Errorf("cannot generate token: %w", err)
	}
	now := s.clk().UTC().UnixMilli()
	cred := Credential{
		ID: ids.New("pc"), InstallationID: installationID, IntegrationID: integrationID,
		Scopes: norm, CreatedAt: now,
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO partner_credentials (id, installation_id, integration_id, scopes, token_hash, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		cred.ID, cred.InstallationID, cred.IntegrationID, cred.Scopes, hashToken(token), now); err != nil {
		return Credential{}, "", fmt.Errorf("cannot store credential: %w", err)
	}
	return cred, token, nil
}

// RotateCredential توکن جدید برای همان اعتبارنامه صادر و هش را جایگزین می‌کند.
func (s *Service) RotateCredential(ctx context.Context, id string) (string, error) {
	var revokedAt sql.NullInt64
	var installationID string
	err := s.db.QueryRowContext(ctx,
		`SELECT installation_id, revoked_at FROM partner_credentials WHERE id = ?`, id).
		Scan(&installationID, &revokedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errors.New("اعتبارنامه یافت نشد")
	}
	if err != nil {
		return "", fmt.Errorf("cannot read credential: %w", err)
	}
	if revokedAt.Valid {
		return "", errors.New("اعتبارنامهٔ ابطال‌شده قابل چرخش نیست")
	}
	current, err := identity.Current(ctx, s.db)
	if err != nil || current != installationID {
		return "", errors.New("شناسهٔ نصب فعلی با اعتبارنامه هم‌خوان نیست")
	}
	token, err := newToken()
	if err != nil {
		return "", fmt.Errorf("cannot generate token: %w", err)
	}
	if _, err := s.db.ExecContext(ctx,
		`UPDATE partner_credentials SET token_hash = ? WHERE id = ?`, hashToken(token), id); err != nil {
		return "", fmt.Errorf("cannot rotate credential: %w", err)
	}
	return token, nil
}

// RevokeCredential اعتبارنامه را فوراً ابطال می‌کند (idempotent).
func (s *Service) RevokeCredential(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE partner_credentials SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL`,
		s.clk().UTC().UnixMilli(), id)
	if err != nil {
		return fmt.Errorf("cannot revoke credential: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var exists int
		if err := s.db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM partner_credentials WHERE id = ?`, id).Scan(&exists); err != nil {
			return fmt.Errorf("cannot read credential: %w", err)
		}
		if exists == 0 {
			return errors.New("اعتبارنامه یافت نشد")
		}
	}
	return nil
}

// Authenticate اعتبارنامه را از توکن Bearer بازیابی و دروازه‌های شناسهٔ نصب و
// اتصال نصب را fail-closed بررسی می‌کند.
func (s *Service) Authenticate(ctx context.Context, token string) (*Credential, *APIError) {
	if token == "" {
		return nil, &APIError{Status: 401, Code: CodeUnauthenticated, Title: "Authentication required",
			Detail: "partner bearer credential is required", WWWAuth: true}
	}
	unauth := &APIError{Status: 401, Code: CodeUnauthenticated, Title: "Invalid credential",
		Detail: "credential is missing, invalid or revoked", WWWAuth: true}
	var c Credential
	var revoked sql.NullInt64
	err := s.db.QueryRowContext(ctx,
		`SELECT id, installation_id, integration_id, scopes, created_at, revoked_at
		   FROM partner_credentials WHERE token_hash = ?`, hashToken(token)).
		Scan(&c.ID, &c.InstallationID, &c.IntegrationID, &c.Scopes, &c.CreatedAt, &revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, unauth
	}
	if err != nil {
		return nil, &APIError{Status: 500, Code: CodeInternalError, Title: "Internal error"}
	}
	if revoked.Valid {
		return nil, unauth
	}
	current, ierr := identity.Current(ctx, s.db)
	if ierr != nil {
		return nil, &APIError{Status: 503, Code: CodeTemporarilyUnavailable,
			Title:  "Installation identity unavailable",
			Detail: "partner surface is disabled because the installation identity is missing or invalid"}
	}
	if current != c.InstallationID {
		return nil, unauth
	}
	c.RevokedAt = nil
	return &c, nil
}

// checkScopes هر دو scope لازم قرارداد را بررسی می‌کند.
func checkScopes(c *Credential) *APIError {
	if !c.HasScope(ScopeCatalogRead) || !c.HasScope(ScopePriceRead) {
		return &APIError{Status: 403, Code: CodeInsufficientScope, Title: "Insufficient scope",
			Detail: "catalog:read and price:read scopes are required"}
	}
	return nil
}

// allowRate محدودیت نرخ پنجرهٔ ثابت یک‌دقیقه‌ای برای هر اعتبارنامه.
func (s *Service) allowRate(credID string) (bool, int) {
	now := s.clk().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	w := s.rateState[credID]
	if w == nil || now.Sub(w.start) >= time.Minute {
		s.rateState[credID] = &rateWindow{start: now, count: 1}
		return true, 0
	}
	if w.count >= s.rateLimit {
		retry := int((time.Minute - now.Sub(w.start)).Seconds()) + 1
		return false, retry
	}
	w.count++
	return true, 0
}

// ---------- snapshot ----------

type snapshot struct {
	ID             string
	InstallationID string
	IntegrationID  string
	CredentialID   string
	PageSize       int
	GeneratedAt    int64
	ExpiresAt      int64
	ItemCount      int
	CursorKey      string
}

// CreateRequest ورودی اعتبارسنجی‌شدهٔ ایجاد snapshot
type CreateRequest struct {
	IncludeInactive bool
	PageSize        int
	IdempotencyKey  string
}

var idemKeyRe = regexp.MustCompile(`^[\x21-\x7E]{1,128}$`)

const (
	eventCreated   = "catalog_snapshot_created"
	eventPage      = "catalog_snapshot_page_served"
	eventExpired   = "catalog_snapshot_expired"
	eventRejected  = "catalog_snapshot_rejected"
	outcomeSuccess = "success"
	outcomeFail    = "failure"
)

// auditEvent یک رویداد ممیزی سطح شریک؛ هرگز راز یا cursor در آن نیست.
type auditEvent struct {
	Event          string
	ActorID        string
	IntegrationID  string
	InstallationID string
	SnapshotID     string
	Outcome        string
	ItemCount      *int64
	TraceID        string
}

func (s *Service) auditDB(ctx context.Context, e auditEvent) {
	now := s.clk().UTC().UnixMilli()
	_, _ = s.db.ExecContext(ctx,
		`INSERT INTO partner_audit_events
		   (id, timestamp, event, actor_id, integration_id, installation_id, snapshot_id,
		    contract_version, outcome, item_count, trace_id, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ids.New("pae"), now, e.Event, nullStr(e.ActorID), nullStr(e.IntegrationID),
		nullStr(e.InstallationID), nullStr(e.SnapshotID), ContractVersion, e.Outcome,
		nullInt(e.ItemCount), nullStr(e.TraceID), now)
}

func (s *Service) auditTx(ctx context.Context, tx *sql.Tx, e auditEvent) error {
	now := s.clk().UTC().UnixMilli()
	_, err := tx.ExecContext(ctx,
		`INSERT INTO partner_audit_events
		   (id, timestamp, event, actor_id, integration_id, installation_id, snapshot_id,
		    contract_version, outcome, item_count, trace_id, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ids.New("pae"), now, e.Event, nullStr(e.ActorID), nullStr(e.IntegrationID),
		nullStr(e.InstallationID), nullStr(e.SnapshotID), ContractVersion, e.Outcome,
		nullInt(e.ItemCount), nullStr(e.TraceID), now)
	if err != nil {
		return fmt.Errorf("cannot insert partner audit: %w", err)
	}
	return nil
}

// CreateSnapshot یک snapshot ماده‌ای‌شدهٔ تغییرناپذیر می‌سازد و صفحهٔ اول را
// برمی‌گرداند؛ با همان کلید idempotency و همان بدنه، snapshot اصلی را دوباره
// برمی‌گرداند (200 با Idempotency-Replayed: true).

func catalogContentHashTx(ctx context.Context, tx *sql.Tx, nowMs int64) (string, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT p.id, pu.id, pu.unit_id,
		        CASE WHEN p.sku = '' THEN NULL ELSE p.sku END,
		        p.name, u.name,
		        CASE WHEN p.is_active = 1 AND pu.is_active = 1 THEN 'active' ELSE 'inactive' END,
		        CASE WHEN pu.is_base = 1 THEN 1 ELSE pu.factor_numerator END,
		        CASE WHEN pu.is_base = 1 THEN 1 ELSE pu.factor_denominator END,
		        CASE WHEN pr.amount IS NOT NULL OR pu.sell_price IS NOT NULL THEN 'priced' ELSE 'unpriced' END,
		        COALESCE(pr.amount, pu.sell_price),
		        CASE WHEN pr.amount IS NOT NULL THEN pr.valid_from ELSE NULL END,
		        CASE WHEN pr.amount IS NOT NULL THEN pr.valid_until ELSE NULL END,
		        MAX(p.updated_at, pu.created_at),
		        CASE WHEN p.is_active = 1 AND pu.is_active = 1 THEN NULL
		             ELSE MAX(p.updated_at, pu.created_at) END
		   FROM products p
		   JOIN product_units pu ON pu.product_id = p.id
		   JOIN units u ON u.id = pu.unit_id
		   LEFT JOIN product_prices pr ON pr.id = (
		        SELECT pr2.id FROM product_prices pr2
		         WHERE pr2.product_id = p.id AND pr2.product_unit_id = pu.id
		           AND pr2.price_type = 'sale'
		           AND pr2.valid_from <= ?
		           AND (pr2.valid_until IS NULL OR pr2.valid_until > ?)
		         ORDER BY pr2.valid_from DESC LIMIT 1)
		  ORDER BY p.id, pu.id`, nowMs, nowMs)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	type rowHash struct {
		ProductID, ProductUnitID, UnitID             string
		SKU                                          sql.NullString
		ProductName, UnitName, ItemState             string
		FactorNumerator, FactorDenominator           int64
		PriceStatus                                  string
		PriceAmount, PriceValidFrom, PriceValidUntil sql.NullInt64
		SourceUpdatedAt                              int64
		DeactivatedAt                                sql.NullInt64
	}
	var canonical strings.Builder
	for rows.Next() {
		var item rowHash
		if err := rows.Scan(&item.ProductID, &item.ProductUnitID, &item.UnitID,
			&item.SKU, &item.ProductName, &item.UnitName, &item.ItemState,
			&item.FactorNumerator, &item.FactorDenominator, &item.PriceStatus,
			&item.PriceAmount, &item.PriceValidFrom, &item.PriceValidUntil,
			&item.SourceUpdatedAt, &item.DeactivatedAt); err != nil {
			return "", err
		}
		payload, err := json.Marshal(item)
		if err != nil {
			return "", err
		}
		canonical.Write(payload)
		canonical.WriteByte('\n')
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	return sha256Hex(canonical.String()), nil
}

func purgeExpiredSnapshotsTx(ctx context.Context, tx *sql.Tx, nowMs int64, limit int) (int, error) {
	if limit < 1 {
		limit = 100
	}
	cutoff := nowMs - SnapshotRetention.Milliseconds()
	rows, err := tx.QueryContext(ctx,
		`SELECT id FROM partner_snapshots WHERE expires_at <= ? ORDER BY expires_at LIMIT ?`,
		cutoff, limit)
	if err != nil {
		return 0, err
	}
	idsToPurge := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		idsToPurge = append(idsToPurge, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	for _, id := range idsToPurge {
		if _, err := tx.ExecContext(ctx,
			`INSERT OR REPLACE INTO partner_snapshot_purge_authorizations(snapshot_id, authorized_at, reason)
			 VALUES (?, ?, 'expired_retention')`, id, nowMs); err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM partner_idempotency WHERE snapshot_id = ?", id); err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM partner_snapshot_items WHERE snapshot_id = ?", id); err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM partner_snapshots WHERE id = ?", id); err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM partner_snapshot_purge_authorizations WHERE snapshot_id = ?", id); err != nil {
			return 0, err
		}
	}
	return len(idsToPurge), nil
}

func (s *Service) CreateSnapshot(ctx context.Context, cred *Credential, req CreateRequest, traceID string) (status int, replay bool, page *Page, apiErr *APIError) {
	if apiErr := checkScopes(cred); apiErr != nil {
		return 0, false, nil, apiErr
	}
	if !idemKeyRe.MatchString(req.IdempotencyKey) {
		return 0, false, nil, errInvalid("Idempotency-Key must be 1–128 non-space printable ASCII characters",
			InvalidParam{Name: "Idempotency-Key", Reason: "missing or invalid"})
	}
	if !req.IncludeInactive {
		return 0, false, nil, errInvalid("include_inactive must be true for reconciliation snapshots",
			InvalidParam{Name: "include_inactive", Reason: "must be true"})
	}
	if req.PageSize < 1 || req.PageSize > MaxPageSize {
		return 0, false, nil, errInvalid("page_size must be between 1 and 500",
			InvalidParam{Name: "page_size", Reason: "out of range"})
	}

	now := s.clk().UTC()
	nowMs := now.UnixMilli()
	reqHash := sha256Hex(fmt.Sprintf("contract=%s;include_inactive=true;page_size=%d", ContractVersion, req.PageSize))

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		s.auditDB(ctx, auditEvent{Event: eventRejected, ActorID: cred.ID, IntegrationID: cred.IntegrationID,
			InstallationID: cred.InstallationID, Outcome: outcomeFail, TraceID: traceID})
		return 0, false, nil, &APIError{Status: 500, Code: CodeInternalError, Title: "Internal error"}
	}
	defer func() { _ = tx.Rollback() }()

	// Remove only snapshots that have been expired for the full retention
	// window. The authorization row is required by the immutable-row triggers.
	if _, err := purgeExpiredSnapshotsTx(ctx, tx, nowMs, 100); err != nil {
		return 0, false, nil, &APIError{Status: 500, Code: CodeInternalError, Title: "Snapshot retention cleanup failed"}
	}

	// 1) idempotency: همان کلید/همان بدنه → همان snapshot
	var storedHash, existingSnapID string
	var idemExpires int64
	err = tx.QueryRowContext(ctx,
		`SELECT request_hash, snapshot_id, expires_at FROM partner_idempotency
		  WHERE installation_id = ? AND integration_id = ? AND idem_key = ?`,
		cred.InstallationID, cred.IntegrationID, req.IdempotencyKey).
		Scan(&storedHash, &existingSnapID, &idemExpires)
	switch {
	case err == nil:
		if storedHash != reqHash {
			_ = tx.Rollback()
			s.auditDB(ctx, auditEvent{Event: eventRejected, ActorID: cred.ID, IntegrationID: cred.IntegrationID,
				InstallationID: cred.InstallationID, SnapshotID: existingSnapID, Outcome: outcomeFail, TraceID: traceID})
			return 0, false, nil, &APIError{Status: 409, Code: CodeIdempotencyConflict,
				Title: "Idempotency conflict", Detail: "Idempotency-Key was already used with a different request body"}
		}
		snap, err := loadSnapshot(ctx, tx, existingSnapID)
		if err != nil {
			return 0, false, nil, &APIError{Status: 500, Code: CodeInternalError, Title: "Internal error"}
		}
		if nowMs >= snap.ExpiresAt || nowMs >= idemExpires {
			_ = tx.Rollback()
			s.auditDB(ctx, auditEvent{Event: eventExpired, ActorID: cred.ID, IntegrationID: cred.IntegrationID,
				InstallationID: cred.InstallationID, SnapshotID: existingSnapID, Outcome: outcomeFail, TraceID: traceID})
			return 0, false, nil, &APIError{Status: 410, Code: CodeSnapshotExpired,
				Title: "Snapshot expired", Detail: "create a new snapshot; the idempotency key has expired"}
		}
		page, perr := s.readPage(ctx, tx, snap, cred, "", "")
		if perr != nil {
			return 0, false, nil, &APIError{Status: 500, Code: CodeInternalError, Title: "Internal error"}
		}
		ev := auditEvent{Event: eventPage, ActorID: cred.ID, IntegrationID: cred.IntegrationID,
			InstallationID: cred.InstallationID, SnapshotID: snap.ID, Outcome: outcomeSuccess,
			ItemCount: intPtr(int64(len(page.Items))), TraceID: traceID}
		if err := s.auditTx(ctx, tx, ev); err != nil {
			return 0, false, nil, &APIError{Status: 500, Code: CodeInternalError, Title: "Internal error"}
		}
		if err := tx.Commit(); err != nil {
			return 0, false, nil, &APIError{Status: 500, Code: CodeInternalError, Title: "Internal error"}
		}
		return 200, true, page, nil
	case err != sql.ErrNoRows:
		return 0, false, nil, &APIError{Status: 500, Code: CodeInternalError, Title: "Internal error"}
	}

	// 2) سقف اقلام: پیش از ساخت هرگونه فراداده (§4.3)
	var count int64
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM products p JOIN product_units pu ON pu.product_id = p.id`).
		Scan(&count); err != nil {
		return 0, false, nil, &APIError{Status: 500, Code: CodeInternalError, Title: "Internal error"}
	}
	if count > int64(s.maxItems) {
		_ = tx.Rollback()
		s.auditDB(ctx, auditEvent{Event: eventRejected, ActorID: cred.ID, IntegrationID: cred.IntegrationID,
			InstallationID: cred.InstallationID, Outcome: outcomeFail,
			ItemCount: intPtr(count), TraceID: traceID})
		return 0, false, nil, &APIError{Status: 422, Code: CodeSnapshotLimitExceeded,
			Title: "Snapshot limit exceeded", Detail: "materialized item count exceeds the documented v1 limit"}
	}

	contentHash, err := catalogContentHashTx(ctx, tx, nowMs)
	if err != nil {
		return 0, false, nil, &APIError{Status: 500, Code: CodeInternalError, Title: "Cannot fingerprint catalog"}
	}
	var reusableID string
	err = tx.QueryRowContext(ctx,
		`SELECT id FROM partner_snapshots
		  WHERE installation_id = ? AND integration_id = ? AND credential_id = ?
		    AND page_size = ? AND content_hash = ? AND expires_at > ?
		  ORDER BY generated_at DESC LIMIT 1`,
		cred.InstallationID, cred.IntegrationID, cred.ID, req.PageSize, contentHash, nowMs,
	).Scan(&reusableID)
	if err == nil {
		snap, loadErr := loadSnapshot(ctx, tx, reusableID)
		if loadErr != nil {
			return 0, false, nil, &APIError{Status: 500, Code: CodeInternalError, Title: "Cannot load reusable snapshot"}
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO partner_idempotency
			   (installation_id, integration_id, idem_key, request_hash, snapshot_id, created_at, expires_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?)`,
			cred.InstallationID, cred.IntegrationID, req.IdempotencyKey, reqHash,
			reusableID, nowMs, snap.ExpiresAt); err != nil {
			return 0, false, nil, &APIError{Status: 500, Code: CodeInternalError, Title: "Cannot map idempotency key to reusable snapshot"}
		}
		page, pageErr := s.readPage(ctx, tx, snap, cred, "", "")
		if pageErr != nil {
			return 0, false, nil, &APIError{Status: 500, Code: CodeInternalError, Title: "Cannot read reusable snapshot"}
		}
		if err := s.auditTx(ctx, tx, auditEvent{Event: eventPage, ActorID: cred.ID,
			IntegrationID: cred.IntegrationID, InstallationID: cred.InstallationID,
			SnapshotID: reusableID, Outcome: outcomeSuccess,
			ItemCount: intPtr(int64(len(page.Items))), TraceID: traceID}); err != nil {
			return 0, false, nil, &APIError{Status: 500, Code: CodeInternalError, Title: "Cannot audit reused snapshot"}
		}
		if err := tx.Commit(); err != nil {
			return 0, false, nil, &APIError{Status: 500, Code: CodeInternalError, Title: "Cannot commit reused snapshot"}
		}
		return 200, false, page, nil
	}
	if err != sql.ErrNoRows {
		return 0, false, nil, &APIError{Status: 500, Code: CodeInternalError, Title: "Cannot find reusable snapshot"}
	}

	snapID := ids.New("snap")
	cursorKey, err := newCursorKey()
	if err != nil {
		return 0, false, nil, &APIError{Status: 500, Code: CodeInternalError, Title: "Internal error"}
	}
	generated := nowMs
	expires := now.Add(SnapshotTTL).UnixMilli()

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO partner_snapshots
		   (id, installation_id, integration_id, credential_id, contract_version,
		    include_inactive, page_size, generated_at, expires_at, item_count, cursor_key, content_hash)
		 VALUES (?, ?, ?, ?, ?, 1, ?, ?, ?, ?, ?, ?)`,
		snapID, cred.InstallationID, cred.IntegrationID, cred.ID, ContractVersion,
		req.PageSize, generated, expires, count, cursorKey, contentHash); err != nil {
		return 0, false, nil, &APIError{Status: 500, Code: CodeInternalError, Title: "Internal error"}
	}

	// 3) ماده‌ای‌سازی در همان تراکنش از یک خواندن سازگار؛ فقط ستون‌های allow-list.
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO partner_snapshot_items
		   (snapshot_id, source_product_id, source_product_unit_id, source_unit_id, sku,
		    product_name, unit_name, item_state, factor_numerator, factor_denominator,
		    price_status, price_amount_rial, price_valid_from, price_valid_until,
		    source_updated_at, deactivated_at)
		 SELECT ?, p.id, pu.id, pu.unit_id,
		        CASE WHEN p.sku = '' THEN NULL ELSE p.sku END,
		        p.name, u.name,
		        CASE WHEN p.is_active = 1 AND pu.is_active = 1 THEN 'active' ELSE 'inactive' END,
		        CASE WHEN pu.is_base = 1 THEN 1 ELSE pu.factor_numerator END,
		        CASE WHEN pu.is_base = 1 THEN 1 ELSE pu.factor_denominator END,
		        CASE
		            WHEN pr.amount IS NOT NULL THEN 'priced'
		            WHEN pu.sell_price IS NOT NULL THEN 'priced'
		            ELSE 'unpriced'
		        END,
		        COALESCE(pr.amount, pu.sell_price),
		        CASE WHEN pr.amount IS NOT NULL THEN pr.valid_from ELSE NULL END,
		        CASE WHEN pr.amount IS NOT NULL THEN pr.valid_until ELSE NULL END,
		        MAX(p.updated_at, pu.created_at),
		        CASE WHEN p.is_active = 1 AND pu.is_active = 1 THEN NULL
		             ELSE MAX(p.updated_at, pu.created_at) END
		   FROM products p
		   JOIN product_units pu ON pu.product_id = p.id
		   JOIN units u ON u.id = pu.unit_id
		   LEFT JOIN product_prices pr ON pr.id = (
		        SELECT pr2.id FROM product_prices pr2
		         WHERE pr2.product_id = p.id AND pr2.product_unit_id = pu.id
		           AND pr2.price_type = 'sale'
		           AND pr2.valid_from <= ?
		           AND (pr2.valid_until IS NULL OR pr2.valid_until > ?)
		         ORDER BY pr2.valid_from DESC LIMIT 1)
		  ORDER BY p.id, pu.id`,
		snapID, nowMs, nowMs); err != nil {
		return 0, false, nil, &APIError{Status: 500, Code: CodeInternalError, Title: "Internal error"}
	}

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO partner_idempotency
		   (installation_id, integration_id, idem_key, request_hash, snapshot_id, created_at, expires_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		cred.InstallationID, cred.IntegrationID, req.IdempotencyKey, reqHash, snapID, generated, expires); err != nil {
		return 0, false, nil, &APIError{Status: 500, Code: CodeInternalError, Title: "Internal error"}
	}

	ev := auditEvent{Event: eventCreated, ActorID: cred.ID, IntegrationID: cred.IntegrationID,
		InstallationID: cred.InstallationID, SnapshotID: snapID, Outcome: outcomeSuccess,
		ItemCount: intPtr(count), TraceID: traceID}
	if err := s.auditTx(ctx, tx, ev); err != nil {
		return 0, false, nil, &APIError{Status: 500, Code: CodeInternalError, Title: "Internal error"}
	}

	snap := &snapshot{
		ID: snapID, InstallationID: cred.InstallationID, IntegrationID: cred.IntegrationID,
		CredentialID: cred.ID, PageSize: req.PageSize, GeneratedAt: generated,
		ExpiresAt: expires, ItemCount: int(count), CursorKey: cursorKey,
	}
	page, perr := s.readPage(ctx, tx, snap, cred, "", "")
	if perr != nil {
		return 0, false, nil, &APIError{Status: 500, Code: CodeInternalError, Title: "Internal error"}
	}
	if err := tx.Commit(); err != nil {
		return 0, false, nil, &APIError{Status: 500, Code: CodeInternalError, Title: "Internal error"}
	}
	return 201, false, page, nil
}

// GetPage صفحهٔ بعدی را از همان ماده‌ای‌سازی تغییرناپذیر برمی‌گرداند.
func (s *Service) GetPage(ctx context.Context, cred *Credential, snapshotID, cursor, traceID string) (*Page, *APIError) {
	if apiErr := checkScopes(cred); apiErr != nil {
		return nil, apiErr
	}
	if snapshotID == "" || !printableRe.MatchString(snapshotID) || len(snapshotID) < 16 || len(snapshotID) > 128 {
		return nil, errInvalid("snapshot_id is invalid", InvalidParam{Name: "snapshot_id", Reason: "invalid"})
	}
	if cursor == "" || len(cursor) > 4096 {
		return nil, errInvalid("cursor is required",
			InvalidParam{Name: "cursor", Reason: "missing or too long"})
	}
	nowMs := s.clk().UTC().UnixMilli()

	snap, err := loadSnapshotFor(ctx, s.db, snapshotID, cred.InstallationID, cred.IntegrationID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, &APIError{Status: 404, Code: CodeResourceNotFound, Title: "Snapshot not found",
			Detail: "snapshot is absent or not visible to this credential"}
	}
	if err != nil {
		return nil, &APIError{Status: 500, Code: CodeInternalError, Title: "Internal error"}
	}
	if nowMs >= snap.ExpiresAt {
		s.auditDB(ctx, auditEvent{Event: eventExpired, ActorID: cred.ID, IntegrationID: cred.IntegrationID,
			InstallationID: cred.InstallationID, SnapshotID: snap.ID, Outcome: outcomeFail, TraceID: traceID})
		return nil, &APIError{Status: 410, Code: CodeSnapshotExpired, Title: "Snapshot expired",
			Detail: "snapshot expired; create a new snapshot"}
	}

	payload, apiErr := decodeCursor(cursor, snap, cred)
	if apiErr != nil {
		return nil, apiErr
	}
	if nowMs > payload.E {
		s.auditDB(ctx, auditEvent{Event: eventExpired, ActorID: cred.ID, IntegrationID: cred.IntegrationID,
			InstallationID: cred.InstallationID, SnapshotID: snap.ID, Outcome: outcomeFail, TraceID: traceID})
		return nil, &APIError{Status: 410, Code: CodeSnapshotExpired, Title: "Cursor expired",
			Detail: "cursor expired; create a new snapshot"}
	}

	page, rerr := s.readPage(ctx, s.db, snap, cred, payload.A, payload.B)
	if rerr != nil {
		return nil, &APIError{Status: 500, Code: CodeInternalError, Title: "Internal error"}
	}
	s.auditDB(ctx, auditEvent{Event: eventPage, ActorID: cred.ID, IntegrationID: cred.IntegrationID,
		InstallationID: cred.InstallationID, SnapshotID: snap.ID, Outcome: outcomeSuccess,
		ItemCount: intPtr(int64(len(page.Items))), TraceID: traceID})
	return page, nil
}

// ---------- cursor ----------
//
// قالب: base64url(JSON) + "." + base64url(HMAC-SHA256)
// محتوا به snapshot، نصب، یکپارچگی، scopes، نسخهٔ قرارداد، اندازهٔ صفحه،
// آخرین کلید مرتب‌سازی و انقضا گره خورده است (§4.2).
type cursorPayload struct {
	V string `json:"v"`
	S string `json:"s"`
	I string `json:"i"`
	G string `json:"g"`
	C string `json:"c"`
	P int    `json:"p"`
	A string `json:"a"`
	B string `json:"b"`
	E int64  `json:"e"`
}

var printableRe = regexp.MustCompile(`^[!-~]+$`)

func signCursor(snap *snapshot, cred *Credential, afterP, afterU string) (string, error) {
	payload := cursorPayload{
		V: ContractVersion, S: snap.ID, I: snap.InstallationID, G: snap.IntegrationID,
		C: cred.Scopes, P: snap.PageSize, A: afterP, B: afterU, E: snap.ExpiresAt,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	b64 := base64.RawURLEncoding.EncodeToString(raw)
	key, err := hex.DecodeString(snap.CursorKey)
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(b64))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return b64 + "." + sig, nil
}

func decodeCursor(cursor string, snap *snapshot, cred *Credential) (cursorPayload, *APIError) {
	var p cursorPayload
	invalid := &APIError{Status: 400, Code: CodeInvalidRequest, Title: "Invalid cursor",
		Detail:        "cursor is malformed or not valid for this request",
		InvalidParams: []InvalidParam{{Name: "cursor", Reason: "invalid"}}}
	parts := strings.Split(cursor, ".")
	if len(parts) != 2 {
		return p, invalid
	}
	key, err := hex.DecodeString(snap.CursorKey)
	if err != nil {
		return p, invalid
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(parts[0]))
	want := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(want), []byte(parts[1])) {
		return p, invalid
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return p, invalid
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return p, invalid
	}
	if p.V != ContractVersion || p.S != snap.ID || p.I != snap.InstallationID ||
		p.G != snap.IntegrationID || p.C != cred.Scopes || p.P != snap.PageSize {
		return p, invalid
	}
	if p.A == "" || p.B == "" {
		return p, invalid
	}
	return p, nil
}

// ---------- خواندن صفحه و کمکی‌ها ----------

type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func loadSnapshot(ctx context.Context, q queryer, id string) (*snapshot, error) {
	return scanSnapshot(q.QueryRowContext(ctx,
		`SELECT id, installation_id, integration_id, credential_id, page_size,
		        generated_at, expires_at, item_count, cursor_key
		   FROM partner_snapshots WHERE id = ?`, id))
}

func loadSnapshotFor(ctx context.Context, db *sql.DB, id, installationID, integrationID string) (*snapshot, error) {
	return scanSnapshot(db.QueryRowContext(ctx,
		`SELECT id, installation_id, integration_id, credential_id, page_size,
		        generated_at, expires_at, item_count, cursor_key
		   FROM partner_snapshots
		  WHERE id = ? AND installation_id = ? AND integration_id = ?`,
		id, installationID, integrationID))
}

func scanSnapshot(row *sql.Row) (*snapshot, error) {
	var s snapshot
	err := row.Scan(&s.ID, &s.InstallationID, &s.IntegrationID, &s.CredentialID, &s.PageSize,
		&s.GeneratedAt, &s.ExpiresAt, &s.ItemCount, &s.CursorKey)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func (s *Service) readPage(ctx context.Context, q queryer, snap *snapshot, cred *Credential, afterP, afterU string) (*Page, error) {
	limit := snap.PageSize + 1
	var rows *sql.Rows
	var err error
	if afterP == "" {
		rows, err = q.QueryContext(ctx,
			`SELECT source_product_id, source_product_unit_id, source_unit_id, sku, product_name,
			        unit_name, item_state, factor_numerator, factor_denominator,
			        price_status, price_amount_rial, price_valid_from, price_valid_until,
			        source_updated_at, deactivated_at
			   FROM partner_snapshot_items
			  WHERE snapshot_id = ?
			  ORDER BY source_product_id, source_product_unit_id
			  LIMIT ?`, snap.ID, limit)
	} else {
		rows, err = q.QueryContext(ctx,
			`SELECT source_product_id, source_product_unit_id, source_unit_id, sku, product_name,
			        unit_name, item_state, factor_numerator, factor_denominator,
			        price_status, price_amount_rial, price_valid_from, price_valid_until,
			        source_updated_at, deactivated_at
			   FROM partner_snapshot_items
			  WHERE snapshot_id = ?
			    AND (source_product_id > ? OR (source_product_id = ? AND source_product_unit_id > ?))
			  ORDER BY source_product_id, source_product_unit_id
			  LIMIT ?`, snap.ID, afterP, afterP, afterU, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]Item, 0, snap.PageSize)
	for rows.Next() {
		var (
			it                                    Item
			sku                                   sql.NullString
			fn, fd                                int64
			priceStatus                           string
			amount                                sql.NullInt64
			validFrom, validUntil                 sql.NullInt64
			srcUpdated                            int64
			deactivated                           sql.NullInt64
			pName, uName, srcUnit, srcProd, srcPU string
			state                                 string
		)
		if err := rows.Scan(&srcProd, &srcPU, &srcUnit, &sku, &pName, &uName, &state,
			&fn, &fd, &priceStatus, &amount, &validFrom, &validUntil, &srcUpdated, &deactivated); err != nil {
			return nil, err
		}
		it.SourceProductID = srcProd
		it.SourceProductUnitID = srcPU
		it.SourceUnitID = srcUnit
		if sku.Valid {
			v := sku.String
			it.SKU = &v
		}
		it.ProductName = pName
		it.UnitName = uName
		it.ItemState = state
		it.FactorNumerator = strconv.FormatInt(fn, 10)
		it.FactorDenominator = strconv.FormatInt(fd, 10)
		it.SourceUpdatedAt = formatTS(srcUpdated)
		if deactivated.Valid {
			v := formatTS(deactivated.Int64)
			it.DeactivatedAt = &v
		}
		if priceStatus == "priced" && amount.Valid {
			amt := strconv.FormatInt(amount.Int64, 10)
			pr := &Price{Status: "priced", AmountRial: &amt, Currency: "IRR"}
			if validFrom.Valid {
				v := formatTS(validFrom.Int64)
				pr.ValidFrom = &v
			}
			if validUntil.Valid {
				v := formatTS(validUntil.Int64)
				pr.ValidUntil = &v
			}
			it.Price = pr
		} else {
			it.Price = &Price{Status: "unpriced", AmountRial: nil, Currency: "IRR"}
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	hasMore := len(items) > snap.PageSize
	if hasMore {
		items = items[:snap.PageSize]
	}
	page := &Page{
		ContractVersion:  ContractVersion,
		SnapshotID:       snap.ID,
		SourceSystem:     SourceSystem,
		SourceInstanceID: snap.InstallationID,
		GeneratedAt:      formatTS(snap.GeneratedAt),
		ExpiresAt:        formatTS(snap.ExpiresAt),
		IncludeInactive:  true,
		PageSize:         snap.PageSize,
		Items:            items,
		HasMore:          hasMore,
	}
	if hasMore && len(items) > 0 {
		last := items[len(items)-1]
		cur, err := signCursor(snap, cred, last.SourceProductID, last.SourceProductUnitID)
		if err != nil {
			return nil, err
		}
		page.NextCursor = &cur
	}
	return page, nil
}

// formatTS قالب RFC 3339 UTC با میلی‌ثانیه و پسوند Z (§2)
func formatTS(ms int64) string {
	return time.UnixMilli(ms).UTC().Format("2006-01-02T15:04:05.000Z")
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullInt(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

func intPtr(v int64) *int64 { return &v }
