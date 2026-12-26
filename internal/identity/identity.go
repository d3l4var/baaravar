// Package identity — شناسهٔ نصب بارآور
//
// مرجع: KEY-SPEC-BAARAVAR-ID-001 (مخزن کنترلی Keyavar) §3، §5، §9.
//
// شناسهٔ نصب یک UUIDv4 متعارف و بدون پیشوند است که در جدول settings با
// category='general' و key='installation_id' نگهداری می‌شود. Bootstrap آن را
// یک‌بار در هر راه‌اندازی ایجاد/تأیید می‌کند؛ مقدار پس از ایجاد تغییرناپذیر
// است و تنها رویهٔ بازکلیدزنی (§7، خارج از این بسته) می‌تواند آن را عوض کند.
// این بسته هیچ وابستگی شبکه‌ای ندارد و مقدار شناسه هرگز در لاگ نوشته نمی‌شود.
package identity

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"regexp"
	"time"

	"github.com/d3l4var/baaravar/internal/core/ids"
)

// canonicalRe الگوی شناسهٔ متعارف (UUIDv4، حروف کوچک، با خط تیره) — §3.
var canonicalRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// کدهای تشخیصی (KEY-SPEC-BAARAVAR-ID-001 §9)
const (
	CodeMissing    = "identity_missing"
	CodeMalformed  = "identity_malformed"
	CodeUnwritable = "identity_unwritable"
	CodeDuplicate  = "identity_duplicate"
)

const (
	settingID       = "set-installation-id"
	settingCat      = "general"
	settingKey      = "installation_id"
	eventCreated    = "identity_created"
	reasonBootstrap = "bootstrap"
)

// Diagnostic خطای تشخیصی شناسهٔ نصب؛ پیام هرگز مقدار شناسه را شامل نمی‌شود.
type Diagnostic struct {
	Code string
	Err  error
}

func (d *Diagnostic) Error() string {
	if d.Err != nil {
		return d.Code + ": " + d.Err.Error()
	}
	return d.Code
}

// Unwrap برای errors.Is/As
func (d *Diagnostic) Unwrap() error { return d.Err }

// IsCanonical بررسی می‌کند که مقدار، UUIDv4 متعارف با حروف کوچک است.
func IsCanonical(v string) bool { return canonicalRe.MatchString(v) }

// Result نتیجهٔ Bootstrap
type Result struct {
	ID      string
	Created bool
}

// Service سرویس شناسهٔ نصب
type Service struct {
	db *sql.DB
}

// New ایجاد سرویس روی اتصال داده‌ای موجود
func New(db *sql.DB) *Service { return &Service{db: db} }

var errDuplicate = errors.New("more than one installation_id row")

// Bootstrap شناسهٔ نصب را تأیید یا (فقط در صورت نبود ردیف) یک‌بار ایجاد می‌کند.
//
// باید در هر راه‌اندازی، پس از موفقیت Migrationها و پیش از شنود HTTP اجرا شود.
// هیچ تماس شبکه‌ای ندارد؛ همهٔ خطاها fail-closed هستند و مقدار شناسه هرگز
// لاگ نمی‌شود (فقط outcome).
func (s *Service) Bootstrap(ctx context.Context) (Result, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		log.Printf("installation identity: outcome=%s", CodeUnwritable)
		return Result{}, &Diagnostic{Code: CodeUnwritable, Err: err}
	}
	defer func() { _ = tx.Rollback() }()

	value, found, err := readIdentity(ctx, tx)
	if errors.Is(err, errDuplicate) {
		log.Printf("installation identity: outcome=%s", CodeDuplicate)
		return Result{}, &Diagnostic{Code: CodeDuplicate, Err: err}
	}
	if err != nil {
		log.Printf("installation identity: outcome=%s", CodeUnwritable)
		return Result{}, &Diagnostic{Code: CodeUnwritable, Err: err}
	}

	if found {
		if !IsCanonical(value) {
			log.Printf("installation identity: outcome=%s", CodeMalformed)
			return Result{}, &Diagnostic{Code: CodeMalformed}
		}
		if err := tx.Commit(); err != nil {
			log.Printf("installation identity: outcome=%s", CodeUnwritable)
			return Result{}, &Diagnostic{Code: CodeUnwritable, Err: err}
		}
		log.Printf("installation identity: outcome=verified")
		return Result{ID: value, Created: false}, nil
	}

	// ردیفی وجود ندارد: نامزد تولید و با INSERT OR IGNORE درج می‌شود تا در
	// صورت هم‌زمانی دو راه‌انداز، هر دو روی یک ردیف به توافق برسند (§5).
	now := time.Now().UTC().UnixMilli()
	res, err := tx.ExecContext(ctx,
		`INSERT OR IGNORE INTO settings
		   (id, category, key, value, value_type, description, is_system, created_at, updated_at)
		 VALUES (?, ?, ?, ?, 'text', ?, 1, ?, ?)`,
		settingID, settingCat, settingKey, ids.New(""), "شناسهٔ نصب", now, now)
	if err != nil {
		log.Printf("installation identity: outcome=%s", CodeUnwritable)
		return Result{}, &Diagnostic{Code: CodeUnwritable, Err: err}
	}
	created := false
	if n, err := res.RowsAffected(); err == nil && n == 1 {
		created = true
	}

	// مقدار بازخوانی‌شده معتبر است (نه لزوماً مقدار نامزد ما) — §5.
	value, found, err = readIdentity(ctx, tx)
	if errors.Is(err, errDuplicate) {
		log.Printf("installation identity: outcome=%s", CodeDuplicate)
		return Result{}, &Diagnostic{Code: CodeDuplicate, Err: err}
	}
	if err != nil {
		log.Printf("installation identity: outcome=%s", CodeUnwritable)
		return Result{}, &Diagnostic{Code: CodeUnwritable, Err: err}
	}
	if !found {
		log.Printf("installation identity: outcome=%s", CodeMissing)
		return Result{}, &Diagnostic{Code: CodeMissing}
	}
	if !IsCanonical(value) {
		log.Printf("installation identity: outcome=%s", CodeMalformed)
		return Result{}, &Diagnostic{Code: CodeMalformed}
	}

	if created {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO installation_events (id, event, old_id, new_id, reason, created_at)
			 VALUES (?, ?, NULL, ?, ?, ?)`,
			ids.New("iev"), eventCreated, value, reasonBootstrap, now); err != nil {
			log.Printf("installation identity: outcome=%s", CodeUnwritable)
			return Result{}, &Diagnostic{Code: CodeUnwritable, Err: err}
		}
	}
	if err := tx.Commit(); err != nil {
		log.Printf("installation identity: outcome=%s", CodeUnwritable)
		return Result{}, &Diagnostic{Code: CodeUnwritable, Err: err}
	}
	if created {
		log.Printf("installation identity: outcome=created")
	} else {
		log.Printf("installation identity: outcome=verified")
	}
	return Result{ID: value, Created: created}, nil
}

// Current شناسهٔ نصب فعلی را می‌خواند و در صورت نبود/نامتعارف‌بودن/تکراری‌بودن
// خطای تشخیصی برمی‌گرداند؛ هیچ نوشتنی انجام نمی‌دهد و مقدار را لاگ نمی‌کند.
// برای دروازه‌های fail-closed سطح شریک استفاده می‌شود (KEY-SPEC §5/§9).
func Current(ctx context.Context, db *sql.DB) (string, error) {
	rows, err := db.QueryContext(ctx,
		`SELECT value FROM settings WHERE category = ? AND key = ?`, settingCat, settingKey)
	if err != nil {
		return "", &Diagnostic{Code: CodeUnwritable, Err: err}
	}
	defer rows.Close()

	var value string
	count := 0
	for rows.Next() {
		if err := rows.Scan(&value); err != nil {
			return "", &Diagnostic{Code: CodeUnwritable, Err: err}
		}
		count++
		if count > 1 {
			return "", &Diagnostic{Code: CodeDuplicate, Err: errDuplicate}
		}
	}
	if err := rows.Err(); err != nil {
		return "", &Diagnostic{Code: CodeUnwritable, Err: err}
	}
	if count == 0 {
		return "", &Diagnostic{Code: CodeMissing}
	}
	if !IsCanonical(value) {
		return "", &Diagnostic{Code: CodeMalformed}
	}
	return value, nil
}

// readIdentity مقدار ردیف شناسه را می‌خواند. بیش از یک ردیف (نظری) خطای
// تشخیصی errDuplicate می‌دهد.
func readIdentity(ctx context.Context, tx *sql.Tx) (string, bool, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT value FROM settings WHERE category = ? AND key = ?`, settingCat, settingKey)
	if err != nil {
		return "", false, err
	}
	defer rows.Close()

	var value string
	count := 0
	for rows.Next() {
		if err := rows.Scan(&value); err != nil {
			return "", false, err
		}
		count++
		if count > 1 {
			return "", false, errDuplicate
		}
	}
	if err := rows.Err(); err != nil {
		return "", false, err
	}
	return value, count == 1, nil
}
