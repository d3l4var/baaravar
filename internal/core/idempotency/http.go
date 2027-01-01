// HTTP-layer response replay helpers.
//
// قرارداد یکسان ایدمپوتنسی برای مسیرهای POST اثرگذار مالی که حفاظت «فقط یک
// اثر» آن‌ها با کلید رویداد قطعی (business_events.idempotency_key) و گارد
// وضعیت سند تضمین شده است: همان کلید + همان method/path/body → بازپخش پاسخ
// ذخیره‌شده؛ همان کلید + محتوای متفاوت → CodeConflict (HTTP 409).
package idempotency

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/core/ids"
)

// ResponseEnvelope پاسخ ذخیره‌شدهٔ یک درخواست HTTP
type ResponseEnvelope struct {
	Status      int    `json:"status"`
	ContentType string `json:"contentType,omitempty"`
	Body        string `json:"body,omitempty"`
}

// RequestHash hash پایدار از method و مسیر و بدنهٔ خام درخواست می‌سازد تا
// «همان درخواست» در سطح کلید ایدمپوتنسی قابل تشخیص باشد.
func RequestHash(method, path string, body []byte) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\n%s\n", method, path)
	h.Write(body)
	return hex.EncodeToString(h.Sum(nil))
}

// LookupResponse پاسخ قبلی را برای کلید برمی‌گرداند. hash مغایر یعنی کلید
// برای درخواست دیگری مصرف شده (CodeConflict). رکورد Begin-شدهٔ سرویس‌ها با
// نتیجهٔ خالی به‌عنوان miss تلقی می‌شود تا بازپخش خالی رخ ندهد.
func LookupResponse(ctx context.Context, db *sql.DB, key, hash string) (ResponseEnvelope, bool, error) {
	if key == "" {
		return ResponseEnvelope{}, false, nil
	}
	var existingHash, raw string
	err := db.QueryRowContext(ctx,
		`SELECT content_hash, COALESCE(result, '') FROM operation_idempotency WHERE idempotency_key = ?`, key).
		Scan(&existingHash, &raw)
	if err == sql.ErrNoRows {
		return ResponseEnvelope{}, false, nil
	}
	if err != nil {
		return ResponseEnvelope{}, false, fmt.Errorf("cannot read idempotency record: %w", err)
	}
	if existingHash != hash {
		return ResponseEnvelope{}, false, domainerrors.NewWithDetail(domainerrors.CodeConflict,
			"این کلید ایدمپوتنسی قبلاً برای درخواست دیگری استفاده شده است", key)
	}
	if raw == "" {
		return ResponseEnvelope{}, false, nil
	}
	var env ResponseEnvelope
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		return ResponseEnvelope{}, false, fmt.Errorf("cannot decode stored idempotency response: %w", err)
	}
	return env, true, nil
}

// StoreResponse پاسخ را با INSERT OR IGNORE ذخیره می‌کند؛ اگر رکوردی برای
// کلید موجود باشد (مثلاً Begin یک سرویس یا ذخیرهٔ هم‌زمان درخواست تکراری)
// دست‌نخورده می‌ماند و اولین پاسخ برنده است.
func StoreResponse(ctx context.Context, db *sql.DB, key, hash string, env ResponseEnvelope) error {
	if key == "" {
		return nil
	}
	raw, err := json.Marshal(env)
	if err != nil {
		return fmt.Errorf("cannot encode idempotency response: %w", err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT OR IGNORE INTO operation_idempotency
		 (id, idempotency_key, content_hash, event_id, result, processed_at)
		 VALUES (?, ?, ?, NULL, ?, ?)`,
		ids.New("idem"), key, hash, string(raw), time.Now().UTC().UnixMilli()); err != nil {
		return fmt.Errorf("cannot store idempotency response: %w", err)
	}
	return nil
}
