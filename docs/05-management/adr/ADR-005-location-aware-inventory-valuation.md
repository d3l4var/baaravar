# ADR-005: Location-Aware Inventory Valuation

- Status: **implemented (Phases 1–4): location-aware `valuation_*` tables, engine,
  per-location reporting/reconciliation, stock transfers at carrying value, location-aware
  stocktake (migration 0073); R01–R25 dual-method matrix + R26 60-step randomized
  location-aware sequence green; all ADR-005 test-first items covered**
- Date: 2026-12-25
- Scope: inventory valuation, costing, returns, transfers, stocktake, and GL account 1301
- Decision owner: product owner; this ADR records the engineering proposal, not approval to release it.

## Context

Physical stock is already tracked by `(product_id, stock_location_id)`, with immutable stock movements and projected balances. The costing engine is not location-aware:

- `cost_layers`, `cost_allocations`, `moving_average_values`, negative-stock shortfalls, and revaluations are product-scoped.
- `costing.Issue`, `Receive`, and `Restore` accept a product but no location.
- Sales issue stock from the sellable location, while returns can place goods in sellable, quarantine, or waste locations.
- Stocktake snapshots and adjustments are product-aggregate and post differences to `loc-main`.

Consequently, a correct product-wide value or account 1301 balance does not prove that the value is assigned to the correct physical location. In particular, quarantine must remain an asset but must not be sold, while waste must be removed from inventory and expensed.

## Required accounting semantics

1. **loc-main (sellable):** asset; eligible for sale; sales COGS consumes only this location's valuation.
2. **loc-quarantine:** asset; unavailable for sale; retains its own carrying value. Moving goods into/out of quarantine is an internal location transfer, not revenue or expense.
3. **loc-waste:** not an inventory asset. A write-off moves the carrying value out of account 1301 into the approved waste/loss expense account (currently 5401, subject to chart-of-accounts approval).
4. **Internal transfer:** source location value decreases by exactly the value received by the destination. No P&L effect, no tax effect, and no new cost basis. FIFO transfers preserve source layer provenance and residual value; moving-average transfers carry an exact proportional value with deterministic remainder allocation.
5. **Negative inventory:** provisional shortfalls are scoped to product + location. A sale from loc-main must never consume quarantine or waste valuation. Later receipts settle only the matching location's shortfalls.
6. **Returns:** sellable returns restore the original recovered cost to loc-main; defective returns restore that value to quarantine; unsellable returns create a waste movement and explicit write-off, not an asset restoration. A return must not create a second valuation restoration when the stock movement already represents a waste disposition.

## Proposed data model

Introduce a location key to every valuation aggregate and provenance record:

- FIFO: `cost_layers(product_id, stock_location_id, ...)`; unique layer sequence per product + location.
- FIFO allocations: retain the layer foreign key and store `stock_location_id` as a checked denormalized audit dimension; enforce equality with the referenced layer.
- Moving average: primary key `(product_id, stock_location_id)` for quantity and value.
- Negative-stock shortfalls and settlements: product + location; source movement/event remains traceable.
- Cost revaluations and pending valuations: product + location.
- All costing request types (`Receipt`, `IssueRequest`, `RestoreRequest`) require a validated location. No silent default is permitted in internal APIs.

Location IDs must reference `stock_locations`; application-level allow/deny rules must prevent issue from non-sellable locations even if a caller bypasses the UI.

## Posting contract

All stock movement, valuation mutation, and GL journal effects remain inside the caller's single SQLite transaction.

- Purchase receipt: receive into loc-main by default; location must be explicit in the posting command.
- Sale: issue only from loc-main.
- Sales return: select destination by quality outcome and route recovered cost exactly once.
- Stock adjustment: receive/issue valuation at the same location as the stock movement.
- Transfer: create paired immutable movement rows under one transfer document and move valuation at identical carrying value. It must not post to revenue, COGS, or expense.
- Waste write-off: issue from the source location into loc-waste or directly record a waste disposition according to the final stock-location policy; credit 1301 and debit the approved expense account exactly once.
- Stocktake: snapshot and count by product + location, capture a movement-sequence boundary per pair, and post each difference to that same location.

## Migration and historical-data safety

Do not implement this as a blind `ALTER TABLE ... ADD stock_location_id DEFAULT 'loc-main'` on every valuation row. That would silently misclassify historical quarantine/waste value.

The migration must:

1. Create versioned location-aware valuation tables (or a fully reversible equivalent) without deleting legacy valuation records.
2. Reconstruct historical layer/valuation location from immutable stock movements and their business-event/source-document links, using a deterministic chronological replay.
3. Reconcile replayed product-wide quantities and values to the legacy costing state and account 1301 before switching reads/writes.
4. Refuse migration and roll back if any historical event cannot be mapped unambiguously, any negative-stock settlement cannot be assigned, or any product's quantity/value/GL totals differ.
5. Preserve source IDs and provenance so the migration is auditable and repeatable.
6. Include upgrade fixtures for every supported schema snapshot, not only a fresh database.
7. Keep a documented operator recovery path; never repair historical balances by silently inserting balancing journals.

If exact historical reconstruction is impossible for a supported database, stop and require an explicit, reviewed opening valuation by location. Do not invent a split of aggregate value.

## Required test-first sequence

1. Add failing tests for the same product having distinct main/quarantine/waste quantities and values under both FIFO and moving average.
2. Test that loc-main sales consume only loc-main layers/value, even when quarantine contains older FIFO layers.
3. Test defective return -> quarantine asset; unsellable return -> 5401 write-off; ensure 1301 retains quarantine value and excludes waste value.
4. Test transfers in both directions, partial FIFO layer transfer, moving-average rounding remainders, and no P&L movement.
5. Test negative stock and later settlement independently per location.
6. Test location-scoped stocktake with concurrent movements and ensure no cross-location adjustment.
7. After every scenario, assert: movement-derived quantity = balance projection; valuation-derived location values = 1301; FIFO layer residuals = remaining values; moving-average quantities/values reconcile; journals balance; P&L and balance sheet agree.
8. Run R01–R25 with both costing methods where applicable, plus randomized mixed-operation sequences.

## Rollout boundary

No new product capability, no UI expansion, no release, and no operational-data migration until the scenario suite and historical-upgrade proof pass. Keep PR #11 Draft. This ADR is a proposed implementation contract only; it does not claim that location-aware valuation has been implemented.

> Implementation status (2026-12-25): all phases are implemented on the remediation branch
> (migrations 0070–0073, location-only `valuation_*` engine, per-location reporting and
> reconciliation harness, stock-transfer document + UI, location-aware stocktake + UI).
> Test-first items 1–8 are covered by `tests/reconcile` (R01–R25 under both costing methods,
> R26 60-step randomized location sequence, transfer and shortfall suites,
> `TestLocationScopedStocktake`, `TestStockAdjustmentLocationPolicy`). Quarantine shrink is
> handled by `costing.WriteOff` (same-location carrying value → 5401); sales still cannot
> issue from quarantine and `stockadj` rejects `loc-waste` for every adjustment.

## Current evidence (reconciliation fixtures)

- R01–R25 automated scenarios exist under `tests/reconcile` and pass with `AssertInvariants`
  after each step; every scenario runs under both costing methods (`reconcileMethods`), and
  R26 adds a 60-step randomized location-aware sequence (purchase, credit sale, returns in all
  three qualities, purchase return, receipt, transfers both ways, damage) per method.
- R22 asserts method-specific numbers: FIFO COGS 320 with returns 213+107, moving average
  COGS 330 with returns 220+110.
- The gap that the former tripwire reproduced (pooled FIFO consuming quarantine valuation for a
  sale from an empty loc-main) is closed by Phase 2: `TestADR005LocationValuationEnforced`
  asserts the per-location contract instead (quarantine layer untouched at 100, provisional
  shortfall recorded at loc-main, `LocationStockValue(quarantine)` = 1/100).
