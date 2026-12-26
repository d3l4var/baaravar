package costing

import (
	"context"
	"database/sql"
	"fmt"

	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
)

// fallbackCostMethodProvider فقط برای سازگاری آزمون‌ها و ابزارهای مستقلی است که
// costing.New(db) را بدون تزریق Provider صدا می‌زنند. مسیر تولید (سرویس‌ها و
// cmd/baravar) Provider را از ماژول products تزریق می‌کند تا مرز ماژولی
// costing → products (یافتهٔ H6/B5) حفظ شود.
type fallbackCostMethodProvider struct {
	db *sql.DB
}

func (p fallbackCostMethodProvider) CostMethodTx(ctx context.Context, tx *sql.Tx, productID string) (string, error) {
	return fallbackReadCostMethod(ctx, tx, productID)
}

func (p fallbackCostMethodProvider) CostMethod(ctx context.Context, productID string) (string, error) {
	return fallbackReadCostMethod(ctx, p.db, productID)
}

type fallbackQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func fallbackReadCostMethod(ctx context.Context, q fallbackQuerier, productID string) (string, error) {
	var method string
	err := q.QueryRowContext(ctx, `SELECT cost_method FROM products WHERE id = ?`, productID).Scan(&method)
	if err == sql.ErrNoRows {
		return "", domainerrors.NewWithDetail(domainerrors.CodeProductNotFound,
			"کالا یافت نشد", productID)
	}
	if err != nil {
		return "", fmt.Errorf("cannot read product cost method: %w", err)
	}
	return method, nil
}
