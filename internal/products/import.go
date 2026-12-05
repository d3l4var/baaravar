// Package products — ایمپورت دسته‌ای کالا از CSV
package products

import (
	"context"
	"database/sql"
	"encoding/csv"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ImportRowError خطای یک سطر در ایمپورت
type ImportRowError struct {
	Line    int    `json:"line"`
	Message string `json:"message"`
}

// ImportResult نتیجه ایمپورت دسته‌ای
type ImportResult struct {
	Created int              `json:"created"`
	Skipped int              `json:"skipped"`
	Errors  []ImportRowError `json:"errors"`
}

// ImportCSV کالاها را از متن CSV می‌سازد.
//
// ستون‌ها (با سربرگ یا بدون آن):
//
//	sku,name,barcode,sale_price,min_stock,unit
//
// هر سطر مستقل پردازش می‌شود تا یک سطر خراب کل ایمپورت را از بین نبرد؛
// نتیجه شامل تعداد ساخته‌شده، رد‌شده (SKU تکراری) و خطاهای سطری است.
func (s *Service) ImportCSV(ctx context.Context, text string) (ImportResult, error) {
	text = strings.TrimPrefix(text, "\ufeff")
	text = strings.TrimSpace(text)
	res := ImportResult{Errors: []ImportRowError{}}
	if text == "" {
		return res, nil
	}

	r := csv.NewReader(strings.NewReader(text))
	r.FieldsPerRecord = -1
	r.TrimLeadingSpace = true
	// جداکننده: اگر سطر اول نقطه‌ویرگول داشته باشد، Excel فارسی است.
	firstLine := text
	if i := strings.IndexByte(text, '\n'); i >= 0 {
		firstLine = text[:i]
	}
	if strings.Count(firstLine, ";") > strings.Count(firstLine, ",") {
		r.Comma = ';'
	}

	records, err := r.ReadAll()
	if err != nil {
		return res, fmt.Errorf("cannot parse csv: %w", err)
	}

	start := 0
	if len(records) > 0 && strings.EqualFold(strings.TrimSpace(records[0][0]), "sku") {
		start = 1
	}

	for i := start; i < len(records); i++ {
		line := i + 1
		rec := records[i]
		if len(rec) == 0 || strings.TrimSpace(strings.Join(rec, "")) == "" {
			continue
		}
		cell := func(n int) string {
			if n < len(rec) {
				return strings.TrimSpace(rec[n])
			}
			return ""
		}

		sku, name := cell(0), cell(1)
		if sku == "" || name == "" {
			res.Errors = append(res.Errors, ImportRowError{Line: line, Message: "کد کالا و نام الزامی است"})
			continue
		}

		var exists int
		if err := s.db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM products WHERE sku = ?`, sku).Scan(&exists); err != nil {
			return res, fmt.Errorf("cannot check sku: %w", err)
		}
		if exists > 0 {
			res.Skipped++
			continue
		}

		var salePrice, minStock int64
		if v := cell(3); v != "" {
			n, err := parseAmount(v)
			if err != nil {
				res.Errors = append(res.Errors, ImportRowError{Line: line, Message: "قیمت فروش نامعتبر است: " + v})
				continue
			}
			salePrice = n
		}
		if v := cell(4); v != "" {
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil || n < 0 {
				res.Errors = append(res.Errors, ImportRowError{Line: line, Message: "حداقل موجودی نامعتبر است: " + v})
				continue
			}
			minStock = n
		}

		unitID, err := s.resolveUnitID(ctx, cell(5))
		if err != nil {
			res.Errors = append(res.Errors, ImportRowError{Line: line, Message: err.Error()})
			continue
		}

		expiry := ""
		if v := cell(6); v != "" {
			iso, ok := normalizeISODate(v)
			if !ok {
				res.Errors = append(res.Errors,
					ImportRowError{Line: line, Message: "تاریخ انقضا نامعتبر است (قالب میلادی YYYY-MM-DD): " + v})
				continue
			}
			expiry = iso
		}

		req := CreateRequest{
			SKU: sku, Name: name, BaseUnitID: unitID,
			CostMethod: "moving_average", MinStock: minStock, SalePrice: salePrice,
			ExpiryDate: expiry,
		}
		if bc := cell(2); bc != "" {
			req.Barcodes = []BarcodeInput{{Barcode: bc, Type: "internal"}}
		}
		if _, err := s.Create(ctx, req); err != nil {
			res.Errors = append(res.Errors, ImportRowError{Line: line, Message: err.Error()})
			continue
		}
		res.Created++
	}
	return res, nil
}

// resolveUnitID نام واحد را به شناسه تبدیل می‌کند؛ خالی = واحد «عدد».
func (s *Service) resolveUnitID(ctx context.Context, name string) (string, error) {
	if name == "" {
		return "unit-piece", nil
	}
	var id string
	err := s.db.QueryRowContext(ctx,
		`SELECT id FROM units WHERE name = ? OR id = ? LIMIT 1`, name, name).Scan(&id)
	if err == sql.ErrNoRows {
		return "", fmt.Errorf("واحد «%s» یافت نشد", name)
	}
	if err != nil {
		return "", fmt.Errorf("cannot resolve unit: %w", err)
	}
	return id, nil
}

// parseAmount عدد را با جداکننده هزارگان و ارقام فارسی می‌پذیرد.
func parseAmount(v string) (int64, error) {
	repl := strings.NewReplacer(",", "", "٬", "", "،", "", " ", "", "٫", "")
	v = repl.Replace(toLatinDigits(v))
	return strconv.ParseInt(v, 10, 64)
}

func toLatinDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '۰' && r <= '۹' {
			b.WriteRune('0' + (r - '۰'))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// normalizeISODate تاریخ میلادی YYYY-MM-DD را اعتبارسنجی می‌کند. مقدار خالی
// مجاز است (ستون اختیاری)؛ قالب نامعتبر باید به کاربر گزارش شود تا داده
// بی‌صدا از دست نرود.
func normalizeISODate(v string) (string, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", true
	}
	if _, err := time.Parse("2006-01-02", v); err != nil {
		return "", false
	}
	return v, true
}
