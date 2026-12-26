package partner

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"

	"github.com/d3l4var/baaravar/internal/core/ids"
)

// maxBodyBytes سقف بدنهٔ درخواست سطح شریک (بعد از آن 413 request_too_large).
const maxBodyBytes = 16 << 10

// Problem پاسخ خطا مطابق RFC 9457 با افزونه‌های پایدار قرارداد (§8).
type Problem struct {
	Type          string         `json:"type"`
	Title         string         `json:"title"`
	Status        int            `json:"status"`
	Detail        string         `json:"detail,omitempty"`
	Code          string         `json:"code"`
	TraceID       string         `json:"trace_id"`
	Retryable     bool           `json:"retryable"`
	InvalidParams []InvalidParam `json:"invalid_params,omitempty"`
}

// buildMux مسیرهای /partner/v1 را با احراز هویت مستقل شریک می‌سازد.
func (s *Service) buildMux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /partner/v1/catalog/snapshots", s.handleCreateSnapshot)
	mux.HandleFunc("GET /partner/v1/catalog/snapshots/{snapshot_id}/pages", s.handleGetPage)
	// هر مسیر/متد ناشناخته زیر /partner/v1 پاسخ Problem می‌دهد، نه HTML یا متن ساده.
	mux.HandleFunc("/partner/v1/", func(w http.ResponseWriter, r *http.Request) {
		writeProblem(w, r, "trc", &APIError{Status: 404, Code: CodeResourceNotFound,
			Title: "Resource not found", Detail: "unknown partner endpoint"})
	})
	return mux
}

// Handler مسیرهای /partner/v1 را سرو می‌کند (برای آزمون و mount مستقیم).
func (s *Service) Handler() http.Handler { return s.mux }

// ServeHTTP پیاده‌سازی http.Handler تا سرویس بتواند مستقیم روی ServeMux
// اصلی (با الگوهای متد-محور /partner/v1/) mount شود.
func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func writeProblem(w http.ResponseWriter, r *http.Request, traceID string, e *APIError) {
	if e == nil {
		e = &APIError{Status: 500, Code: CodeInternalError, Title: "Internal error"}
	}
	if e.WWWAuth {
		w.Header().Set("WWW-Authenticate", `Bearer realm="baravar-partner"`)
	}
	if e.RetryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(e.RetryAfter))
	}
	w.Header().Set("Content-Type", "application/problem+json; charset=utf-8")
	w.WriteHeader(e.Status)
	_ = json.NewEncoder(w).Encode(Problem{
		Type:          "urn:keyavar:problem:" + e.Code,
		Title:         e.Title,
		Status:        e.Status,
		Detail:        e.Detail,
		Code:          e.Code,
		TraceID:       traceID,
		Retryable:     e.Retryable,
		InvalidParams: e.InvalidParams,
	})
}

func bearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if len(h) > len(prefix) && h[:len(prefix)] == prefix {
		return h[len(prefix):]
	}
	return ""
}

// authenticate + scope + rate limit مشترک هر دو مسیر
func (s *Service) authorize(w http.ResponseWriter, r *http.Request, traceID string) (*Credential, bool) {
	cred, apiErr := s.Authenticate(r.Context(), bearerToken(r))
	if apiErr != nil {
		writeProblem(w, r, traceID, apiErr)
		return nil, false
	}
	if apiErr := checkScopes(cred); apiErr != nil {
		writeProblem(w, r, traceID, apiErr)
		return nil, false
	}
	if ok, retry := s.allowRate(cred.ID); !ok {
		writeProblem(w, r, traceID, &APIError{Status: 429, Code: CodeRateLimited,
			Title: "Rate limited", Detail: "slow down and retry after the indicated delay",
			Retryable: true, RetryAfter: retry})
		return nil, false
	}
	return cred, true
}

func (s *Service) handleCreateSnapshot(w http.ResponseWriter, r *http.Request) {
	traceID := ids.New("trc")
	w.Header().Set("X-Trace-Id", traceID)
	cred, ok := s.authorize(w, r, traceID)
	if !ok {
		return
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			writeProblem(w, r, traceID, &APIError{Status: 413, Code: CodeRequestTooLarge,
				Title: "Request too large", Detail: "request body exceeds the allowed size"})
			return
		}
		writeProblem(w, r, traceID, errInvalid("cannot read request body"))
		return
	}

	type createBody struct {
		IncludeInactive *bool `json:"include_inactive"`
		PageSize        *int  `json:"page_size"`
	}
	var in createBody
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		writeProblem(w, r, traceID, errInvalid("request body is not valid JSON or has unknown fields",
			InvalidParam{Name: "body", Reason: "invalid"}))
		return
	}
	// فقط یک شیء JSON مجاز است؛ داده‌های اضافه پس از آن رد می‌شوند.
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		writeProblem(w, r, traceID, errInvalid("request body must contain a single JSON object",
			InvalidParam{Name: "body", Reason: "trailing data"}))
		return
	}
	if in.IncludeInactive == nil || !*in.IncludeInactive {
		writeProblem(w, r, traceID, errInvalid("include_inactive must be true",
			InvalidParam{Name: "include_inactive", Reason: "required and must be true"}))
		return
	}
	pageSize := DefaultPageSize
	if in.PageSize != nil {
		pageSize = *in.PageSize
	}

	status, replay, page, apiErr := s.CreateSnapshot(r.Context(), cred, CreateRequest{
		IncludeInactive: true,
		PageSize:        pageSize,
		IdempotencyKey:  r.Header.Get("Idempotency-Key"),
	}, traceID)
	if apiErr != nil {
		writeProblem(w, r, traceID, apiErr)
		return
	}
	w.Header().Set("Idempotency-Replayed", strconv.FormatBool(replay))
	w.Header().Set("Location", "/partner/v1/catalog/snapshots/"+page.SnapshotID+"/pages")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(page); err != nil {
		log.Printf("partner: cannot encode snapshot page: %v", err)
	}
}

func (s *Service) handleGetPage(w http.ResponseWriter, r *http.Request) {
	traceID := ids.New("trc")
	w.Header().Set("X-Trace-Id", traceID)
	cred, ok := s.authorize(w, r, traceID)
	if !ok {
		return
	}

	snapshotID := r.PathValue("snapshot_id")
	cursor := r.URL.Query().Get("cursor")
	page, apiErr := s.GetPage(r.Context(), cred, snapshotID, cursor, traceID)
	if apiErr != nil {
		writeProblem(w, r, traceID, apiErr)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if err := json.NewEncoder(w).Encode(page); err != nil {
		log.Printf("partner: cannot encode snapshot page: %v", err)
	}
}
