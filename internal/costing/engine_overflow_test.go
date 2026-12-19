package costing_test

import (
	"context"
	"math"
	"testing"

	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestReceiveRejectsQuantityUnitCostMultiplicationOverflow(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-COST-OVERFLOW-1", "کالای مرزی", costing.MethodMovingAverage)
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatalf("cannot begin transaction: %v", err)
	}
	defer tx.Rollback()

	_, err = costing.New(db).Receive(context.Background(), tx, costing.Receipt{
		EventID: "evt-cost-overflow-1", ProductID: productID,
		FinancialDate: testsupport.FinancialDate,
		Quantity:      math.MaxInt64, UnitCost: 2,
	})
	if err == nil {
		t.Fatal("expected receipt total multiplication overflow")
	}
}

func TestReceiveRejectsMovingAverageQuantityOverflow(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-COST-OVERFLOW-2", "کالای مرزی دوم", costing.MethodMovingAverage)
	if _, err := db.Exec(`INSERT INTO moving_average_values
		(product_id, quantity_total, value_total, updated_at) VALUES (?, ?, 0, 0)
		ON CONFLICT(product_id) DO UPDATE SET quantity_total = excluded.quantity_total, value_total = 0, updated_at = 0`,
		productID, int64(math.MaxInt64)); err != nil {
		t.Fatalf("cannot seed moving average: %v", err)
	}
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatalf("cannot begin transaction: %v", err)
	}
	defer tx.Rollback()

	_, err = costing.New(db).Receive(context.Background(), tx, costing.Receipt{
		EventID: "evt-cost-overflow-2", ProductID: productID,
		FinancialDate: testsupport.FinancialDate,
		Quantity:      1, UnitCost: 1,
	})
	if err == nil {
		t.Fatal("expected moving-average quantity overflow")
	}
}
