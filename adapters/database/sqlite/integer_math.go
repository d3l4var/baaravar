package sqlite

import (
	"database/sql/driver"
	"fmt"
	"math/big"

	modernsqlite "modernc.org/sqlite"
)

// baravarMulDivFloor computes floor(a*b/c) with exact integer arithmetic.
// It is registered as a SQLite scalar function for data migrations that must
// never fall back to SQLite REAL arithmetic on overflowing intermediate products.
func baravarMulDivFloor(_ *modernsqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
	if len(args) != 3 {
		return nil, fmt.Errorf("baravar_mul_div_floor expects 3 arguments")
	}
	a, okA := args[0].(int64)
	b, okB := args[1].(int64)
	c, okC := args[2].(int64)
	if !okA || !okB || !okC {
		return nil, fmt.Errorf("baravar_mul_div_floor arguments must be SQLite INTEGER values")
	}
	if a < 0 || b < 0 || c <= 0 {
		return nil, fmt.Errorf("baravar_mul_div_floor requires a >= 0, b >= 0 and c > 0")
	}

	product := new(big.Int).Mul(big.NewInt(a), big.NewInt(b))
	result := product.Quo(product, big.NewInt(c))
	if !result.IsInt64() {
		return nil, fmt.Errorf("baravar_mul_div_floor result overflows int64")
	}
	return result.Int64(), nil
}

func init() {
	if err := modernsqlite.RegisterDeterministicScalarFunction(
		"baravar_mul_div_floor", 3, baravarMulDivFloor,
	); err != nil {
		panic(fmt.Errorf("register exact SQLite integer math function: %w", err))
	}
}
