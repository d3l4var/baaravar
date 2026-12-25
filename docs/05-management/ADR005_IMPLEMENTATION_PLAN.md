# ADR-005 Implementation Plan — Location-Aware Inventory Valuation

- Companion to: `ADR-005-location-aware-inventory-valuation.md` (status: implemented, all test-first items covered)
- Gate: `FINANCIAL_RECONCILIATION_GATE.md`
- Scope: costing engine, returns, transfers, stock adjustments, stocktake, 1301 reporting, migration

## Status 2026-12-25 — all phases implemented

The "Current state" section below is the pre-implementation baseline kept as history. Current
state: migrations 0070–0073 applied (location-aware valuation, shortfall return columns,
transfer event type, location-aware stocktake); engine reads/writes only `valuation_*`;
`costing.WriteOff` allows damage/shrinkage from `loc-quarantine` (value of that location to
5401) while `costing.Issue` still rejects quarantine for sales and `stockadj` rejects
`loc-waste` for every adjustment; stocktake snapshots/counts per (product, asset location)
with a per-pair movement boundary and posts each difference to its own location; R01–R25 run
under both costing methods plus R26 (60-step randomized location-aware sequence); evidence
for item 6 is `TestLocationScopedStocktake` and `TestStockAdjustmentLocationPolicy` in
`tests/reconcile/location_stocktake_test.go`.

## Current state (2026-12-25)

- Physical stock is located: `stock_movements` / `stock_balances` keyed by `(product_id,
  stock_location_id)`; locations are `loc-main`, `loc-quarantine`, `loc-waste`.
- Valuation is product-wide: `cost_layers`, `cost_allocations`, `moving_average_values`,
  `negative_stock_shortfalls`, `shortfall_settlements`, `pending_valuations` all lack a
  location key (asserted by `TestADR005LocationValuationGapTripwire`).
- Reproducible fixtures exist: R01–R25 under `tests/reconcile` (product-wide invariants after
  every step); FIFO-specific: R05, R21, R22, shortfall-return suite.
- Gap proof: tripwire scenario (FIFO 2x100 → sell 1 → defective return → sell 1 → sell 1 from
  empty loc-main) yields COGS 100, 1301 = 0, loc-main = -1, loc-quarantine = 1; ADR-005
  requires 1301 = 100 with a location-scoped shortfall and no consumption of quarantine value.

## Phase 1 — Schema and historical migration (✅ done)

1. Migration `0070_location_aware_valuation.sql` (slot after 0069):
   - `valuation_layers(id, product_id, stock_location_id, business_event_id,
     source_document_id, quantity_in, quantity_remaining, unit_cost, total_cost,
     remaining_value, layer_date, sequence_no, is_active, created_at)`
     with FK `stock_location_id → stock_locations(id)` and unique
     `(product_id, stock_location_id, sequence_no)`.
   - `valuation_allocations(id, layer_id, stock_location_id, business_event_id,
     source_document_id, source_document_type, product_id, quantity_allocated, unit_cost,
     total_cost, allocation_date, is_provisional)` with a trigger/check that
     `allocations.stock_location_id = layers.stock_location_id`.
   - `valuation_averages(product_id, stock_location_id, quantity_total, value_total, updated_at)`
     PK `(product_id, stock_location_id)`.
   - `valuation_shortfalls`, `valuation_settlements`, `valuation_pending_valuations` with
     `stock_location_id` (same columns as legacy + location).
   - Legacy tables stay untouched until Phase 4 read-switch.
2. Deterministic chronological replay backfill (Go migration helper, single transaction):
   - Walk `stock_movements` ordered by `(created_at, sequence)`; derive each movement's location
     and business event from `source_document_type/id`; map movement kind to valuation action
     (receipt, issue, restore, transfer-out/in, waste, stocktake ±).
   - Replay into `valuation_*` per (product, location) using the same FIFO/MA rules as
     `internal/costing`.
   - Reconcile before commit: per-product quantity and value from `valuation_*` must equal
     legacy `cost_layers`/`moving_average_values` totals and the 1301 GL balance computed from
     posted `sale.cogs` / `purchase.received` / `sales.return` / `stock.*` events.
   - Refuse and roll back if: any movement cannot be mapped to a location, any negative-stock
     settlement has no unambiguous location, any product's replayed quantity/value differs from
     legacy, or a location balance would go negative without a recorded shortfall.
   - Write a `location_valuation_migration_report` (per product: quantities, values, legacy vs
     replayed totals) for operator audit.
3. Upgrade coverage: extend `tests/upgrade` fixtures (states 22, 30, 38, 41, 44, 46, 57) with
   databases containing quarantine/waste history, and add refusal tests for ambiguous histories.

## Phase 2 — Engine and caller changes (✅ done: valuation tables only, explicit LocationID, quarantine issue denied)

1. `internal/costing`: every request type carries `LocationID` (validated against
   `stock_locations`; no silent default). Issue from `loc-quarantine` or `loc-waste` is rejected
   by policy unless explicitly allowed for transfers/write-offs.
2. Callers:
   - `internal/purchasing`: receipt into `loc-main` (explicit in request).
   - `internal/sales`: issue from `loc-main`; `Return` routes recovered cost to the returned
     quality's destination location exactly once (sellable → loc-main, defective →
     loc-quarantine, unsellable → write-off to 5401).
   - `internal/stockadj`: valuation and stock movement use the same location.
   - ✅ Stock transfer document (`internal/stocktransfer`, `POST /api/stock-transfers`): paired immutable movements under one document, value moves
     at identical carrying value, no P&L/tax effect; FIFO partial layer transfers keep layer
     identity; MA transfers move exact proportional value and keep rounding remainders in the
     source location.
   - `internal/stocktake`: snapshot/count per (product, location) with a movement-sequence
     boundary per pair; differences post to the same location. ✅ done (migration 0073,
     `SetCountAndUnitCostAt`/`SetUnitCostAt`, API `locationId`, UI location column).
   - Negative stock: shortfalls and settlements scoped to (product, location); receipts settle
     only shortfalls of the receiving location.

## Phase 3 — Reporting and reconciliation (✅ done including transfer document)

1. `internal/reporting`: `StockOnHand` per location value; `BalanceSheet` 1301 must equal
   `sum(loc-main value + loc-quarantine value)` — `loc-waste` is never in 1301.
2. `internal/testsupport/reconcile.go`: add per-location value reconciliation:
   `valuation-derived value by location == 1301` and `physical quantity by location ==
   valuation quantity by location`; keep product-wide checks.

## Phase 4 — Test switch and acceptance

1. Replace `TestADR005LocationValuationGapTripwire` with per-location assertions
   (tests marked `//go:build locationaware` in `tests/reconcile/location_spec_test.go` become
   part of the default suite).
2. Run R01–R25 under both FIFO and moving average where applicable plus a longer randomized
   mixed-operation sequence (location included in state assertions).
3. Acceptance: fresh migrate + upgrade from every supported snapshot; `go vet`, `gofmt`,
   Go race suite, UI E2E, desktop, package and gitleaks jobs green on the exact head SHA.

## Rollback

Legacy tables are untouched through Phases 1–2; a read-switch flag selects legacy vs
location-aware reads. Any failed reconciliation rolls the migration transaction back. After the
switch, recovery is by restoring the pre-migration backup (`docs/04-runbook/BUILD_MIGRATION_BACKUP.md`),
never by inserting balancing journals.
