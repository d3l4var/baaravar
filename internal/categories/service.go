// Package categories — دسته‌بندی کالا
package categories

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/core/ids"
)

// Item ردیف دسته‌بندی
type Item struct {
	ID           string `json:"id"`
	Code         string `json:"code"`
	Name         string `json:"name"`
	ParentID     string `json:"parentId,omitempty"`
	ProductCount int64  `json:"productCount"`
}

// Service سرویس دسته‌بندی
type Service struct{ db *sql.DB }

// New ایجاد سرویس
func New(db *sql.DB) *Service { return &Service{db: db} }

// List دسته‌بندی‌ها را با تعداد کالا برمی‌گرداند.
func (s *Service) List(ctx context.Context) ([]Item, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT c.id, c.code, c.name, COALESCE(c.parent_id, ''),
		        (SELECT COUNT(*) FROM products p WHERE p.category_id = c.id AND p.is_active = 1)
		   FROM categories c
		  WHERE c.is_active = 1
		  ORDER BY c.code`)
	if err != nil {
		return nil, fmt.Errorf("cannot list categories: %w", err)
	}
	defer rows.Close()

	out := []Item{}
	for rows.Next() {
		var it Item
		if err := rows.Scan(&it.ID, &it.Code, &it.Name, &it.ParentID, &it.ProductCount); err != nil {
			return nil, fmt.Errorf("cannot scan category: %w", err)
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// Create دسته‌بندی جدید می‌سازد.
func (s *Service) Create(ctx context.Context, code, name, parentID string) (Item, error) {
	code = strings.TrimSpace(code)
	name = strings.TrimSpace(name)
	if name == "" {
		return Item{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"نام دسته‌بندی الزامی است")
	}
	// کد اختیاری است؛ در صورت خالی‌بودن، کد یکتا ساخته می‌شود.
	if code == "" {
		var n int
		if err := s.db.QueryRowContext(ctx,
			`SELECT COUNT(*) + 1 FROM categories`).Scan(&n); err != nil {
			return Item{}, fmt.Errorf("cannot generate category code: %w", err)
		}
		for {
			candidate := fmt.Sprintf("CAT-%03d", n)
			var exists int
			if err := s.db.QueryRowContext(ctx,
				`SELECT COUNT(*) FROM categories WHERE code = ?`, candidate).Scan(&exists); err != nil {
				return Item{}, fmt.Errorf("cannot check category code: %w", err)
			}
			if exists == 0 {
				code = candidate
				break
			}
			n++
		}
	}

	var exists int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM categories WHERE code = ?`, code).Scan(&exists); err != nil {
		return Item{}, fmt.Errorf("cannot check category code: %w", err)
	}
	if exists > 0 {
		return Item{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"کد دسته‌بندی تکراری است", code)
	}

	level := 1
	if parentID != "" {
		var parentLevel int
		if err := s.db.QueryRowContext(ctx,
			`SELECT level FROM categories WHERE id = ? AND is_active = 1`, parentID).
			Scan(&parentLevel); err != nil {
			if err == sql.ErrNoRows {
				return Item{}, domainerrors.NewWithDetail(domainerrors.CodeNotFound,
					"دسته‌بندی والد یافت نشد", parentID)
			}
			return Item{}, fmt.Errorf("cannot load parent category: %w", err)
		}
		level = parentLevel + 1
	}

	id := ids.New("cat")
	now := time.Now().UTC().UnixMilli()
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO categories (id, name, code, parent_id, level, is_active, created_at)
		 VALUES (?, ?, ?, ?, ?, 1, ?)`,
		id, name, code, nullString(parentID), level, now); err != nil {
		return Item{}, fmt.Errorf("cannot insert category: %w", err)
	}
	return Item{ID: id, Code: code, Name: name, ParentID: parentID}, nil
}

func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// Delete دسته‌بندی را غیرفعال می‌کند. اگر کالای فعالی در آن باشد، رد می‌شود تا
// دسته‌بندی مرجع کالاها بی‌صدا حذف نشود.
func (s *Service) Delete(ctx context.Context, id string) error {
	var count int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM products WHERE category_id = ? AND is_active = 1`, id).Scan(&count); err != nil {
		return fmt.Errorf("cannot count category products: %w", err)
	}
	if count > 0 {
		return domainerrors.NewWithDetail(domainerrors.CodeConflict,
			"این دسته‌بندی کالای فعال دارد و قابل حذف نیست", fmt.Sprint(count))
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE categories SET is_active = 0 WHERE id = ? AND is_active = 1`, id)
	if err != nil {
		return fmt.Errorf("cannot delete category: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domainerrors.NewWithDetail(domainerrors.CodeNotFound, "دسته‌بندی یافت نشد", id)
	}
	return nil
}
