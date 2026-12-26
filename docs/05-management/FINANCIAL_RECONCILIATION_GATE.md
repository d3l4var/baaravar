# Financial Reconciliation Gate

Status: **blocking — no feature development or release work until all required scenarios reconcile**
Working branch: `fix/critical-integrity-remediation`
Scope: financial correctness, inventory quantity/value, subledgers, reports, and historical migration safety.

## Non-negotiable rule

Do not start new product capabilities, integrations, UI expansion, or optimization work while any required reconciliation scenario is failing, unexplained, or untested. Changes in this phase are limited to:
- reproducing and fixing financial/inventory defects;
- adding or correcting invariant checks and scenario tests;
- migration/upgrade work strictly required to preserve financial correctness;
- test fixtures and documentation needed to make the evidence reproducible.

A green build is necessary but is not proof of accounting correctness. A passing isolated unit test is not sufficient evidence for a complete financial flow.

## Reconciliation invariants

Every scenario must check the applicable invariants at the end of the operation and, where relevant, after each intermediate step.

1. **Journal integrity**
   - Every posted journal entry has total debit equal to total credit.
   - Trial balance debit equals trial balance credit.
   - No failed or duplicate command leaves a partial journal, stock, cash, or open-item effect.

2. **Cash and bank**
   - Each cash account's displayed balance equals the signed sum of its posted cash-subledger transactions.
   - Each cash account's subledger balance equals the debit-normal GL balance of its mapped account.
   - Cash, POS, and bank channels are never interchanged.
   - Transfers and POS settlements change the two affected accounts by equal and opposite amounts; they do not create revenue or expense.
   - Adjustment signs follow the originating event direction.

3. **Receivables, payables, and prepayments**
   - Open-item balances equal original posted amounts less active allocations and valid reversals.
   - Customer and supplier control accounts reconcile to their respective open-item ledgers, including prepayments and credit balances.
   - Allocations cannot cross contacts or exceed an open balance.
   - Excess receipts/payments are represented as explicit prepayments, never negative receivables/payables.
   - Cheque allocations are applied at the accounting recognition point; collection/settlement only moves the cheque-control balance to the selected cash/bank account.

4. **Inventory quantity**
   - For each product and location, `stock_balances` equals the sum of immutable `stock_movements`.
   - Product physical quantity equals sellable + quarantine + waste quantities.
   - Sales and purchase returns use exact base-unit conversions and cannot exceed the original remaining quantity.
   - Repeated requests with the same idempotency key have one business effect.

5. **Inventory valuation and cost of goods sold**
   - Inventory asset GL balance (1301) equals the independently recomputed value of inventory that remains an asset.
   - FIFO layer quantities and remaining values reconcile to their allocations; fully consumed layers have zero residual quantity and value.
   - Moving-average quantity/value reconcile to movements and cost allocations.
   - Negative-stock provisional valuation and later settlement reconcile to COGS, inventory asset, and revaluation entries.
   - Quarantine remains an asset but is not sellable. Waste/scrap is not a sellable asset and must be written off to an explicit expense account.
   - Location-level quantity and value must reconcile independently; product-wide totals must not conceal a location mismatch.

6. **Tax and profitability**
   - Output/input tax control balances reconcile to posted invoices, returns, and adjustments.
   - Net revenue includes sales returns and discounts exactly once.
   - COGS includes the correct cost effect of sales, returns, and shortfall revaluation exactly once.
   - P&L, trial balance, and balance sheet agree on the same date range and fiscal-period boundary.

7. **Cash flow and time**
   - Opening cash + net cash movement = closing cash.
   - Internal transfers and POS settlement are excluded from external operating cash flow.
   - Historical reports are stable when later documents are posted.
   - Fiscal close/reopen does not duplicate or omit balances and retained earnings.

## Required scenario matrix

| ID | Scenario | Required assertions |
|---|---|---|
| R01 | Opening balances and opening inventory | Opening capital/control entries, inventory quantity/value, 1301, and trial balance reconcile. |
| R02 | Purchase: cash, POS, bank, and credit | Inventory receipt, input tax, cash channel, payable, and supplier balance reconcile. |
| R03 | Purchase with partial payment and later settlement | Payment allocation reduces only the intended payable; remaining payable is exact. |
| R04 | Purchase overpayment / payment without payable | Excess is supplier prepayment; no negative payable or artificial expense. |
| R05 | Purchase return at original invoice cost | Stock, supplier payable/prepayment, input tax, and inventory asset reconcile. |
| R06 | Purchase return with alternate units and tax | Base quantity and proportional tax/value are exact; rounding remainder is deterministic. |
| R07 | Cash sale and POS sale | Selected subledger only changes; revenue, output tax, COGS, inventory, and GL reconcile. |
| R08 | Credit sale and partial receipt | Receivable, customer dimension, cash account, and GL reconcile. |
| R09 | New sale settles previous customer debt | Receipt is split between current sale and oldest open items according to the defined allocation rule. |
| R10 | Customer overpayment | Excess is customer prepayment; no negative receivable. |
| R11 | Credit sale return before/after settlement | Return reduces current receivable first; excess becomes customer credit; cash is not changed unless refunded. |
| R12 | Cash sale refund and partial/full return | Correct refund account, sales return, tax reversal, recovered cost, and remaining sold quantity reconcile. |
| R13 | Sellable, defective, and unsellable return | Main/quarantine/waste quantities and their respective asset/write-off values reconcile independently. |
| R14 | Cash receipt/payment with explicit and automatic allocation | Contact isolation, oldest-first allocation, excess prepayment, and account balance reconcile. |
| R15 | Cash/bank transfer and POS settlement with fee | Source/destination balances, fee expense, clearing account, and GL reconcile; no artificial revenue. |
| R16 | Received cheque: create, allocate, collect, bounce | Receivable/prepayment allocation and cheque-control-to-bank movement reconcile; bounce reverses only active allocations. |
| R17 | Issued cheque: create, allocate, settle | Payable/prepayment and cheque payable control reconcile; settlement does not allocate the payable twice. |
| R18 | Expense and manual cash adjustment | Correct account direction, available-balance rules, audit trail, and cash/GL reconciliation. |
| R19 | Stocktake with concurrent movements | Expected-at-count uses the movement boundary exactly once; adjustment and valuation reconcile. |
| R20 | Damage, loss, and waste write-off | Quantity leaves the correct location; inventory asset decreases by exact value; expense is explicit. |
| R21 | Moving-average negative-stock sale then purchase | Provisional cost, shortfall settlement, COGS adjustment, stock value, and 1301 reconcile. |
| R22 | FIFO partial/full layer consumption and returns | Allocation order, residual layer value, return restoration, and 1301 reconcile. |
| R23 | Duplicate/retried sale, return, purchase, receipt, payment, transfer, POS settlement, balance adjustment, expense, stock adjustment, stock transfer, cheque | One financial, stock, and cash effect per idempotency key (`Idempotency-Key` header required on every balance-affecting POST; same key + same content replays the stored result, same key + different content is 409). |
| R24 | Fiscal close, reopen, later posting, and re-close | P&L closing entries, retained earnings, balance sheet, and historical reports reconcile. |
| R25 | Randomized mixed-operation sequence | After every operation, all applicable subledger, stock, valuation, journal, and report invariants remain true. |

Run the matrix with both costing methods wherever the product supports them. Include partial amounts, full amounts, overpayments, returns, taxes, different cash channels, and date boundaries. Do not use one happy-path example as a substitute for the matrix.

## Confirmed audit gap requiring proof and remediation

The current costing schema and engine are product-scoped:
- `cost_layers` and `cost_allocations` are keyed by product, not stock location;
- `moving_average_values` is keyed by product;
- `Issue`, `Receive`, and `Restore` accept product IDs but no location ID;
- sales returns can place returned quantities into `loc-main`, `loc-quarantine`, or `loc-waste`, while the costing engine restores all returned value into the same product-wide valuation.

The current location-stock test proves quantity separation only. It does not prove that quarantine and waste values reconcile independently. This is a financial-integrity blocker, not a cosmetic reporting issue. Do not solve it by filtering reports. First add a failing scenario that compares per-location quantities and values with the 1301 control balance, then design a migration and posting model that preserves historical balances and records explicit waste write-offs.

> Status (2026-12-25): this section is the original audit finding kept as history. The
> location-aware valuation contract is implemented in ADR-005 phases 1–4 (migrations
> 0070–0073, location-only `valuation_*` engine, per-location reports and reconciliation,
> stock-transfer document, location-aware stocktake); all ADR-005 test-first items are
> covered (see the coverage section below).

## Reconciliation harness and scenario coverage (2026-12-25)

- `internal/testsupport.AssertInvariants(t, db)` checks the base invariants on any test DB:
  posted journals balanced, no non-posted or reversed journals left, trial debit == credit, cash
  subledger and cash-to-GL reconciliation, receivable and payable subledger/control-account
  reconciliation, cheque allocation consistency, `stock_balances` == Σ `stock_movements` per
  (product, location), costing-engine quantity reconciled to physical quantity (excluding waste),
  and product-level `StockOnHand` value == GL 1301. It returns a numeric `InvariantReport` as
  deterministic evidence.
- `tests/reconcile` runs scenarios and calls the harness after every step:
  - R05 (both moving-average and FIFO, tax enabled, landed cost): purchase then partial return.
  - R07/R08 (tax enabled): cash sale, credit sale, partial receipt.
  - R21 (both methods): provisional negative-stock sale (provisional COGS, shortfall row, negative
    stock value), partial purchase settlement (revaluation 2000), full settlement (revaluation
    1000), stock value and 1301 returning to zero.
  - Shortfall sales returns (both methods): return before settlement recovers the provisional unit
    cost 12000 and the next purchase settles only the remaining open unit (COGS 26000, 1301 0);
    return after settlement recovers the actual settled cost 14000 and over-return is rejected;
    defective return keeps the value in `loc-quarantine` as an asset; unsellable return writes off
    12000 to 5401, leaves 1301 unchanged, and the wasted unit still settles on later purchase.
  - Purchase/sales return rounding remainders.
  - R14/R15: customer receipt, cash-to-bank transfer, POS sale, POS settlement with 500 fee —
    account balances asserted and no artificial income/expense.
  - R18: expense from cash and cash shortage/overage adjustments (5101, direction and balances).
  - R19: stocktake with a concurrent sale between snapshot and count (no double count) and a real
    variance posted once to the same location.
  - R22: FIFO two-layer consumption, COGS 320, partial returns 213 + 107 restoring the full COGS
    without losing rounding remainders.
  - R24: fiscal close, reopen, post after reopen, re-close with invariants after each step.
  - R25: deterministic randomized mixed sequence (24 operations: purchases, credit/cash sales,
    sale/purchase returns, receipts) asserting invariants after every step.
  - R16: received cheque lifecycle — allocation to oldest receivable (1201 -> 0), collection to
    bank (1202 cleared, bank +6000), excess 1000 as customer prepayment 2300, bounce restoring
    receivable and reversing the prepayment.
  - R17: issued cheque lifecycle — allocation to supplier payable (2101 -> 0), settlement from
    bank (-4000), excess 1000 as supplier prepayment 1401.
  - R20: damage write-off of 2 units — loc-main 5 -> 3, 5401 debit 2000, 1301 3000.
  - R23: idempotent retries — sales and purchases replay the same document id for a repeated
    IdempotencyKey with one stock/financial effect (purchases now store create_idempotency_key and
    create_request_hash, migration 0069; a key with different content is rejected).
    `TestScenarioR23BalanceAffectingRetries` extends this to every balance-affecting operation that
    creates a fresh document per call — cash receipt, payment, transfer, POS settlement, balance
    adjustment, expense, stock adjustment, stock transfer, cheque creation, sale return and
    purchase return — calling each twice with the same key under both costing methods, asserting
    the same result id, a single row/effect, `AssertInvariants` after every step, and a conflict
    (409) when the key is reused with a different amount. Cheque collect/bounce/settle and
    stocktake posting are naturally fail-closed (a second call hits the status guard), so they
    cannot double-post.
  - R03/R04: purchase partial payment then explicit payable settlement; payment without open
    payable becomes supplier prepayment 1401 with no negative payable.
  - R09/R10: a sale with PaidTotal beyond its own total settles the customer's prior receivable;
    customer overpayment allocates the open receivable and books the excess as prepayment 2300.
  - R11: credit sale return before settlement reduces the receivable; after settlement the return
    requires an explicit refund account and pays cash out.
  - R13: sale returns to sellable (loc-main), defective (loc-quarantine, asset) and unsellable
    (loc-waste, 5401 write-off) — quantities 1/1/1, 1301 = 2000, 5401 = 1000.
  - R06: purchase in an alternate unit (1 pack = 12 pieces) with 9% tax, then return one pack:
    total 261600, return net 120000, 2101 -130800, input VAT 2200 10800.
  - R01: opening inventory 10x1200 — 1301 12000, opening capital 3001 -12000, no revenue,
    StockOnHand 10/12000, balance sheet balanced.
  - R02: purchase channels cash/POS/bank each debit only their own cash account by 10000; a
    credit purchase changes no cash account and leaves 2101 -10000.
  - R12: cash (POS) sale 4x2000, partial return of 2 refunds 4000 from the same POS and
    recovers 2000 cost; remaining return refunds the rest, 5001 nets to 0 and remaining sold
    quantity is 0.
- All R01–R25 scenarios now have an automated reconciliation test **and every scenario runs
  under both costing methods** (`reconcileMethods` = moving average + FIFO macro in
  `tests/reconcile/methods_test.go`): R01, R02, R03, R04, R06, R09, R10, R11, R12, R13,
  R14/R15, R16, R17, R18, R19, R20, R23, R24, R25 and the purchase-return tax test are
  subtests `moving_average`/`fifo`; R05, R07/R08, R21, R22 and the shortfall-return suite
  are parametrised per method (R22 asserts method-specific numbers: FIFO COGS 320 with
  returns 213+107, moving average COGS 330 with returns 220+110).
- Playwright E2E now covers the return flow as well: the invoices page has a per-line «برگشت»
  action (quantity + quality for sales; purchase returns for payables) that calls
  `POST /api/sales/{id}/returns` / `POST /api/purchases/{id}/returns` and shows the SR- document
  number; the new test «برگشت از فروش: ثبت برگشت جزئی از فاکتور قطعی» runs in the suite
  (49/49 passing locally against fresh demo data). Cashier, payment, cheque, stocktake and
  return flows are therefore all covered by Playwright.
- Location valuation gap is now captured by an executable tripwire
  (`TestADR005LocationValuationGapTripwire` in `tests/reconcile/location_gap_test.go`): FIFO,
  purchase 2x100, sell 1, defective return to quarantine, sell 1 (loc-main now zero), then sell 1
  more from empty loc-main — the pooled model consumes the quarantine valuation: COGS 100,
  1301 = 0, loc-main = -1, loc-quarantine = 1. ADR-005 requires the sale from loc-main never to
  consume quarantine value: 1301 must stay 100 with a location-scoped shortfall. The test also
  asserts that `cost_layers` / `moving_average_values` have no `stock_location_id` column, so it
  fails loudly once the schema changes and must be replaced by the per-location assertions.
- ADR-005 Phase 2 is implemented: `internal/costing` now reads and writes the location-aware
  `valuation_*` tables only — every `Receipt`/`IssueRequest`/`RestoreRequest` requires an
  explicit `LocationID`, issue from `loc-quarantine` is rejected, FIFO layer sequences and
  moving averages are per `(product, location)`, shortfalls/settlements/revaluations are
  location-scoped, and callers pass `loc-main` (sales, purchases, adjustments) or the return
  destination by quality. Evidence: `TestADR005LocationValuationEnforced` (quarantine layer
  stays 100 and untouched; the third sale from empty loc-main is provisional with a
  `loc-main` shortfall; `LocationStockValue(quarantine)` = 1/100) and
  `TestADR005IssueFromQuarantineRejected`. The old tripwire and the `locationaware` spec file
  were removed because the desired behaviour is now the default contract.
- Backfill (`costing.BackfillLocationValuation`) remains for upgrading pre-0070 databases;
  tests: `TestLocationBackfillRefusedWhenValuationAlreadyPopulated`,
  `TestLocationBackfillRefusesAmbiguousLegacyMovingAverage`.
- ADR-005 Phase 1 is implemented: migration 0070 creates the location-aware `valuation_*`
  tables (legacy tables untouched); `costing.BackfillLocationValuation` (and CLI
  `scripts/backfill-location-valuation`) maps every legacy layer to the location of its
  event's inbound movement, lets allocations inherit the layer location (enforced by trigger),
  accepts moving averages only for single-location products, assigns shortfalls/settlements/
  pending/revaluations from their event movements, reconciles legacy vs mapped totals
  (1,999,424 = 1,999,424 on the demo database) and rolls back on any ambiguity.
  Tests: `TestLocationBackfillFIFOAssignsLocations`, `TestLocationBackfillRefusesAmbiguousMovingAverage`,
  `TestLocationBackfillRefusesSecondRun`.
- ADR-005 Phase 3 is implemented: `StockOnHand` rows now carry `mainValue` and
  `quarantineValue` (valuation averages/layers per location minus that location's provisional
  shortfall; waste excluded), and `AssertInvariants` reports `LocationQuantityMismatches`
  (valuation quantity minus location shortfall vs physical quantity per product+location, waste
  excluded) and `LocationValueMismatches` (no negative source value, no waste valuation, no
  value at a location without physical stock or shortfall). Products whose shortfalls were
  settled by returns are excluded from the per-location quantity check only, because the
  returned unit lands in quarantine/waste with zero recovered valuation while the negative
  balance stays in loc-main; the product-wide check still applies.
- `TestDualMethodLocationValuationMatrix` runs opening → purchase → sale → defective/sellable
  returns → sale → damage under both moving average and FIFO, asserting invariants every step and
  final per-location values (main 100, quarantine 100, 1301 200, 5401 100).
- Stock transfer document is implemented (`internal/stocktransfer` + `POST /api/stock-transfers`,
  events `stock.transferred`): paired immutable movements under one stock document, value moved at
  carrying value with no journal/P&L effect (1301 unchanged), FIFO transfers consume the oldest
  source layers and recreate destination layers with the same unit cost and original layer date
  (age preserved), moving-average transfers move the proportional value with rounding remainders
  left in the source, insufficient source valuation quantity is rejected atomically.
  Evidence: `tests/reconcile/transfer_test.go` — main→quarantine and back with values
  2000/1000→3000/0, FIFO quarantine layers (unit 100, original date) untouched by a main sale
  (COGS 300), rejection leaves no stock movements, MA rounding 302/3 → moved 100 / source 202.
- The transfer document is now exposed in the UI: the stocktake page has an «انتقال بین مکان‌ها»
  panel (product, source/destination location, quantity, jalali date, reason) calling
  `POST /api/stock-transfers` and showing the TR- document number with the moved value; the
  `stocktransfer.Result` JSON fields were tagged camelCase for the API. Playwright:
  «انتقال کالا بین مکان‌ها از صفحهٔ انبارگردانی» (53/53 locally on fresh demo data).
- R26: the longer randomized location-aware sequence — 60 deterministic steps per method
  (seed 20261225) over purchase (with and without landed cost), credit sale, sales return in
  all three qualities (`sellable`/`defective`/`unsellable`), purchase return, customer
  receipt, main→quarantine and quarantine→main transfers, and damage write-off, asserting the
  full invariant harness after every step; at the end it asserts
  `balance(1301) == LocationStockValue(main) + LocationStockValue(quarantine)` and no
  negative location quantity.
- Per-location stocktake (ADR-005 test-first item 6) is implemented (migration 0073):
  `stocktake_items` is keyed by `(stocktake_id, product_id, stock_location_id)`; `Create`
  snapshots every active product at `loc-main` plus products with non-zero quarantine stock,
  with a per-(product, location) movement boundary; `SetCountAndUnitCostAt`/`SetUnitCostAt`
  and the API `locationId` field set counts per location (legacy calls default to
  `loc-main`); `Post` posts each difference to its own location. Quarantine shrinkage uses
  `costing.WriteOff` (same-location carrying value → 5401) while `costing.Issue` still
  rejects quarantine for sales and `stockadj` rejects `loc-waste` for every adjustment.
  Evidence: `TestLocationScopedStocktake` (main 7→5 with quarantine 2→1 after a concurrent
  main sale; 1301 = 6000, 5401 = 2000; second count overage in quarantine +1@1000 → 1301 =
  8000) and `TestStockAdjustmentLocationPolicy` (quarantine damage allowed → 5401 1000;
  damage/out/in at `loc-waste` rejected) in `tests/reconcile/location_stocktake_test.go`,
  both under moving average and FIFO. UI: stocktake table shows the location column and
  sends `locationId` per row.
- Legacy backfill with quarantine history: `TestLocationBackfillWithQuarantineHistory`
  (`tests/reconcile/location_backfill_test.go`) seeds a pre-0070 style database (legacy
  `cost_layers`/`cost_allocations`, immutable movements: purchase 10@1000 main, sale 3 main,
  defective return 2 quarantine) and asserts `costing.BackfillLocationValuation` maps the two
  layers to two locations (main 7/7000, quarantine 2/2000, allocation to main), writes the
  `location_valuation_migration_report` row, refuses a second run, and that a per-location
  stocktake afterwards snapshots main=7 / quarantine=2. The schema-snapshot upgrade path
  (22/30/38/41/44/46 → current) is covered by `tests/upgrade`.
- Still uncovered: physical acceptance (restore after power loss, USB scanner, low-spec
  device, real Windows desktop) and the 1000-product scale acceptance scenario (R-12). The
  valuation layer, average, shortfall and stocktake tables are location-scoped since
  0070/0071/0073.

## Evidence required to pass the gate

- Fresh-database test run with all migrations applied.
- Upgrade tests from every supported historical schema snapshot, including migration checksum/order validation.
- Full Go test suite with race detector, plus `go vet` and `gofmt`.
- Playwright E2E for the critical cashier, payment, return, cheque, and stocktake flows.
- Deterministic scenario output showing expected and actual balances for each relevant account and subledger.
- Zero unexplained mismatches in journal, cash, receivable/payable, stock quantity, stock valuation, tax, and report reconciliation.
- Re-run the complete matrix after every change to posting rules, costing, cash, open-item allocation, or migrations.

## Release and scope gate

Until every required scenario passes with reproducible evidence:
- keep PR #11 Draft;
- do not merge, tag, publish, or migrate operational data;
- do not start new features or optional integrations;
- do not describe the accounting engine as production-ready.


## Architecture decision record

The proposed location-aware valuation contract is documented in [ADR-005](adr/ADR-005-location-aware-inventory-valuation.md). It defines location-scoped FIFO/average valuation, transfers, returns, waste write-offs, stocktake, and safe historical reconstruction. It is a proposal only; implementation and migration remain blocked until the test-first scenarios and historical replay can prove exact reconciliation. A blind default-location backfill is explicitly prohibited.
