package products

import (
	"context"
	"database/sql"
	"fmt"

	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
)

// CostMethodProvider پیاده‌سازی قرارداد costing.CostMethodProvider است تا موتور
// بهای تمام‌شده جدول products را مستقیم نخواند (یافتهٔ H6/B5: مرز ماژولی
// costing → products). ماژول کالا مالک جدول products است و این خواندن را در
// اختیار مصرف‌کننده قرار می‌دهد؛ costing فقط قرارداد را می‌شناسد.
type CostMethodProvider struct {
	db *sql.DB
}

// NewCostMethodProvider سازندهٔ Provider برای تزریق در costing.NewWithProvider.
func NewCostMethodProvider(db *sql.DB) CostMethodProvider {
	return CostMethodProvider{db: db}
}

// CostMethodTx روش بهای تمام‌شدهٔ کالا را در تراکنش جاری می‌خواند.
func (p CostMethodProvider) CostMethodTx(ctx context.Context, tx *sql.Tx, productID string) (string, error) {
	return readCostMethod(ctx, tx, productID)
}

// CostMethod روش بهای تمام‌شدهٔ کالا را با اتصال پایگاه می‌خواند.
func (p CostMethodProvider) CostMethod(ctx context.Context, productID string) (string, error) {
	return readCostMethod(ctx, p.db, productID)
}

type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func readCostMethod(ctx context.Context, q rowQuerier, productID string) (string, error) {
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
