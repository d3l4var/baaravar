package api

import (
	"bytes"
	"io"
	"log"
	"net/http"

	"github.com/d3l4var/baaravar/internal/core/idempotency"
)

// recordedResponse وضعیت و بدنهٔ پاسخ هندلر را برای ذخیرهٔ بازپخش ثبت می‌کند.
type recordedResponse struct {
	http.ResponseWriter
	status      int
	contentType string
	body        bytes.Buffer
}

func (w *recordedResponse) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *recordedResponse) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if w.contentType == "" {
		w.contentType = w.Header().Get("Content-Type")
	}
	w.body.Write(b)
	return w.ResponseWriter.Write(b)
}

// requireKeyNext قرارداد یکسان ایدمپوتنسی را برای مسیرهای POST اثرگذار مالی
// برقرار می‌کند که «فقط یک اثر» آن‌ها با کلید رویداد قطعی و گارد وضعیت سند
// تضمین شده (sale/purchase post، چرخهٔ عمر چک، انبارگردانی، دورهٔ مالی):
//
//	بدون کلید                    → 400 idempotency_key_required
//	همان کلید + همان درخواست     → بازپخش پاسخ ذخیره‌شده
//	همان کلید + محتوای متفاوت    → 409 (CodeConflict)
//
// پاسخ هر اجرا (status < 500) پس از اتمام هندلر ذخیره می‌شود؛ ذخیرهٔ ناموفق
// پاسخ را خراب نمی‌کند و درخواست تکراری بعدی به بازپخشِ معادلِ وضعیتِ سند
// می‌رسد (نتیجهٔ یکسان از گارد وضعیت).
func (s *Server) requireKeyNext(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key, ok := requireIdempotencyKey(w, r)
		if !ok {
			return
		}
		var body []byte
		if r.Body != nil {
			body, _ = io.ReadAll(r.Body)
			_ = r.Body.Close()
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		hash := idempotency.RequestHash(r.Method, r.URL.RequestURI(), body)
		opKey := idempotency.Key("api.request", key)

		env, found, err := idempotency.LookupResponse(r.Context(), s.db, opKey, hash)
		if err != nil {
			writeDomainError(w, err)
			return
		}
		if found {
			if env.ContentType != "" {
				w.Header().Set("Content-Type", env.ContentType)
			}
			w.WriteHeader(env.Status)
			_, _ = w.Write([]byte(env.Body))
			return
		}

		rec := &recordedResponse{ResponseWriter: w}
		next(rec, r)
		if rec.status == 0 {
			rec.status = http.StatusOK
		}
		if rec.status < http.StatusInternalServerError {
			ct := rec.contentType
			if ct == "" {
				ct = w.Header().Get("Content-Type")
			}
			if err := idempotency.StoreResponse(r.Context(), s.db, opKey, hash,
				idempotency.ResponseEnvelope{Status: rec.status, ContentType: ct, Body: rec.body.String()}); err != nil {
				log.Printf("idempotency: cannot store response for %s %s: %v", r.Method, r.URL.Path, err)
			}
		}
	}
}
