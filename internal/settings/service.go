// Package settings — تنظیمات سیستم (کلید/مقدار)
//
// تنظیمات در جدول settings با دسته‌بندی نگهداری می‌شوند. کلیدهای سیستمی
// (is_system=1) قابل حذف نیستند و فقط مقدارشان تغییر می‌کند.
package settings

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"time"

	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
)

// Setting یک تنظیم
type Setting struct {
	Category    string `json:"category"`
	Key         string `json:"key"`
	Value       string `json:"value"`
	ValueType   string `json:"valueType"`
	Description string `json:"description,omitempty"`
	IsSystem    bool   `json:"isSystem"`
}

// Service سرویس تنظیمات
type Service struct {
	db *sql.DB
}

// New ایجاد سرویس
func New(db *sql.DB) *Service { return &Service{db: db} }

// List همه تنظیمات را برمی‌گرداند.
// ردیف شناسهٔ نصب (general/installation_id) از فهرست عمومی حذف می‌شود تا
// هرگز از APIهای عمومی برگردانده نشود (KEY-SPEC-BAARAVAR-ID-001 §6).
func (s *Service) List(ctx context.Context) ([]Setting, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT category, key, value, value_type, COALESCE(description, ''), is_system
		   FROM settings
		  WHERE NOT (category = 'general' AND key = 'installation_id')
		  ORDER BY category, key`)
	if err != nil {
		return nil, fmt.Errorf("cannot list settings: %w", err)
	}
	defer rows.Close()

	out := []Setting{}
	for rows.Next() {
		var it Setting
		var system int
		if err := rows.Scan(&it.Category, &it.Key, &it.Value, &it.ValueType, &it.Description, &system); err != nil {
			return nil, fmt.Errorf("cannot scan setting: %w", err)
		}
		it.IsSystem = system == 1
		out = append(out, it)
	}
	return out, rows.Err()
}

// Get یک تنظیم را برمی‌گرداند (برای مصرف داخلی).
func (s *Service) Get(ctx context.Context, category, key string) (string, error) {
	var value string
	err := s.db.QueryRowContext(ctx,
		`SELECT value FROM settings WHERE category = ? AND key = ?`, category, key).Scan(&value)
	if err == sql.ErrNoRows {
		return "", domainerrors.NewWithDetail(domainerrors.CodeNotFound,
			"تنظیم یافت نشد", category+"/"+key)
	}
	if err != nil {
		return "", fmt.Errorf("cannot read setting: %w", err)
	}
	return value, nil
}

// Set مقدار یک تنظیم موجود را به‌روزرسانی می‌کند و مقدار را اعتبارسنجی می‌کند.
func (s *Service) Set(ctx context.Context, category, key, value string) error {
	if category == "" || key == "" {
		return domainerrors.New(domainerrors.CodeValidationFailed, "دسته و کلید تنظیم الزامی است")
	}
	// شناسهٔ نصب از مسیر سرویس تنظیمات قابل تغییر نیست؛ تنها رویهٔ
	// بازکلیدزنی (§7) می‌تواند آن را عوض کند (KEY-SPEC-BAARAVAR-ID-001 §6).
	if category == "general" && key == "installation_id" {
		return domainerrors.New(domainerrors.CodeValidationFailed,
			"شناسهٔ نصب قابل ویرایش نیست؛ تنها با رویهٔ بازکلیدزنی تغییر می‌کند")
	}
	var valueType string
	err := s.db.QueryRowContext(ctx,
		`SELECT value_type FROM settings WHERE category = ? AND key = ?`, category, key).Scan(&valueType)
	if err == sql.ErrNoRows {
		return domainerrors.NewWithDetail(domainerrors.CodeNotFound,
			"تنظیم یافت نشد", category+"/"+key)
	}
	if err != nil {
		return fmt.Errorf("cannot read setting: %w", err)
	}
	if err := validate(valueType, value); err != nil {
		return err
	}
	// محدوده‌های معنادار برای تنظیمات عددی پشتیبان‌گیری؛ مقدار نامعتبر
	// نباید بی‌صدا نادیده گرفته شود.
	if valueType == "int" {
		n, _ := strconv.ParseInt(value, 10, 64)
		switch category + "/" + key {
		case "backup/interval_hours":
			if n < 1 || n > 24*30 {
				return domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
					"فاصله پشتیبان‌گیری باید بین ۱ ساعت و ۳۰ روز باشد", value)
			}
		case "backup/max_versions":
			if n < 1 || n > 1000 {
				return domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
					"تعداد نسخه‌های نگهداری باید بین ۱ و ۱۰۰۰ باشد", value)
			}
		}
	}
	if _, err := s.db.ExecContext(ctx,
		`UPDATE settings SET value = ?, updated_at = ? WHERE category = ? AND key = ?`,
		value, time.Now().UTC().UnixMilli(), category, key); err != nil {
		return fmt.Errorf("cannot update setting: %w", err)
	}
	return nil
}

func validate(valueType, value string) error {
	switch valueType {
	case "int":
		if _, err := strconv.ParseInt(value, 10, 64); err != nil {
			return domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"مقدار باید عدد صحیح باشد", value)
		}
	case "bool":
		if value != "0" && value != "1" {
			return domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"مقدار باید ۰ یا ۱ باشد", value)
		}
	case "json":
		// اعتبارسنجی ساختار JSON در لایه API انجام می‌شود؛ اینجا فقط خالی نبودن
		if value == "" {
			return domainerrors.New(domainerrors.CodeValidationFailed, "مقدار JSON نمی‌تواند خالی باشد")
		}
	}
	return nil
}
