# BARAVAR P0 — Financial Integrity & Reliability

Status: active — P0.1, P0.2, P0.3 implemented; P0.4 desktop smoke and upgrade tests added  
Base: `main` at `1166fce1f4f629b31b0ef7b090157e87477c8ae9`  
Working branch: `fix/p0-financial-integrity`  
Scope: correctness and recoverability; no feature expansion.

## Objective

Prevent duplicate financial effects, ensure every supported runtime starts with a valid fiscal period, and protect the local accounting database and its backups. The work is complete only when the acceptance criteria below are demonstrated by automated tests and CI.

## P0.1 — Request-level idempotency for financial mutations

### Observed design gap

Several financial services generate a new document/event ID inside the service and derive the event idempotency key from that newly generated ID. This makes the event unique per attempt, not per user request. Retrying a timed-out request can therefore create a second cash transaction, expense, stock adjustment, or cheque operation.

The event-level uniqueness mechanism is useful but does not replace request-level idempotency.

### Required contract

- Accept an `Idempotency-Key` on every externally initiated money- or stock-affecting mutation.
- Scope the key by operation/route and persist a canonical request hash.
- Persist the serialized successful response in the same SQLite transaction as the business mutation.
- Same key + same request hash: return the original response without repeating effects.
- Same key + different request hash: return a conflict; do not mutate data.
- A failed transaction must not leave a completed idempotency record.
- Internal compound operations must continue to be atomic and must not accidentally create a second idempotency boundary.
- Keep the single-user/local-first deployment model; no Redis or network dependency.

### Initial endpoint inventory

Cash receive/pay, expense create, stock adjustment, cheque lifecycle mutations, cash adjustment, POS settlement/transfer, and any other API mutation that changes balances or ledger entries. Audit the full route registry before implementation; this list is not assumed exhaustive.

### Acceptance tests

1. Replaying the same request key and payload returns the same resource/result identifiers.
2. Replaying it does not change cash balances, stock quantities, receivable/payable balances, journal line counts, or event counts.
3. Reusing the key with a different payload returns conflict and leaves all state unchanged.
4. A simulated failure before commit leaves no completed idempotency record and allows a safe retry.
5. Concurrent duplicate requests with the same key produce exactly one business effect.
6. Existing clients and internal service calls remain compatible under an explicit documented policy.

## P0.2 — Fiscal-period correctness and startup parity

### Known defects / gaps to resolve

- `EnsureYearPeriod` hardcodes the Jalali year end as Esfand 29; leap years require Esfand 30.
- The CLI server initializes the current period, while the Wails desktop startup path currently does not.
- The product requirement is a configurable fiscal-year range, not a permanently fixed Jalali calendar year.

### Required behavior

- Calculate the last day of a Jalali year from the first day of the next Jalali year minus one day; do not hardcode Esfand 29/30.
- Make period initialization a shared startup operation used by CLI and Wails.
- Add validated fiscal-period create/edit capabilities for custom start/end dates, with overlap prevention and rules for periods containing posted documents.
- Preserve closed-period immutability and existing close/reopen controls.
- Do not silently rewrite historical periods or posted financial documents during migration.

### Acceptance tests

1. Jalali leap and non-leap years produce the correct Gregorian start/end boundaries.
2. A transaction dated Esfand 30 in a leap year resolves to the correct open period.
3. Fresh CLI and Wails databases both have a usable current period before financial operations are enabled.
4. Custom periods can be created, non-overlapping ranges are accepted, overlaps are rejected.
5. Existing databases upgrade without changing historical period boundaries or posted ledger data.

## P0.3 — Local data and backup permissions

- Create application data and backup directories with owner-only permissions where supported (typically 0700).
- Create database, backup, temporary restore, and exported sensitive files with owner-only permissions (typically 0600).
- Apply permissions to existing files safely on startup/backup/restore without following symlinks.
- Ensure restore is atomic: validate backup, restore to a protected temporary file, fsync where supported, then replace the live database safely.
- Document platform-specific limitations, especially Windows ACL behavior.
- Encryption at rest remains a separate explicit decision; permissions alone are not encryption.

### Acceptance tests

1. Unix fresh-install directory and file modes are restrictive.
2. Backup and restore preserve restrictive modes.
3. Failed restore leaves the previous database usable.
4. Symlink/path traversal cases cannot overwrite files outside the application data directory.

## P0.4 — Release and operational verification

- Add a Wails desktop release artifact to the release pipeline for supported target platforms, or explicitly mark a platform unsupported until its build is validated.
- Separate CI smoke checks from production acceptance: a window opening is not proof of a usable accounting workflow.
- Add a desktop end-to-end smoke scenario that creates/opens a database, verifies fiscal-period availability, and posts a reversible test transaction against isolated test data.
- Add upgrade tests from representative released migration states to the current schema.
- Keep real barcode scanner and weak-hardware tests as physical acceptance tests; do not claim them as CI-verified.

## Execution order

1. Inventory all financial mutation routes and current idempotency support.
2. Implement request-level idempotency infrastructure and apply it to all money/stock mutation routes.
3. Fix shared fiscal initialization and Jalali leap-year boundaries; then implement custom periods.
4. Harden file/backup permissions and restore behavior.
5. Close desktop packaging, upgrade-test, and operational acceptance gaps.

## Definition of done

- All P0 acceptance tests pass in CI.
- Existing accounting critical scenario and full Go race test suite remain green.
- No changes are made directly to `main`; changes are reviewed through a pull request.
- Documentation, migrations, and implementation agree on the behavior delivered.
- No claim of real hardware or low-spec performance validation is made without recorded test evidence.

## Verified implementation notes — 2026-12-18

### P0.1 route/service audit

The route registry and service implementations were re-read on the working branch. Confirmed findings:

- Sales and purchasing request structs already expose an optional IdempotencyKey, but the HTTP handlers do not map the request header into those fields. Their direct Post methods create a new draft before recording the event; a retry with a reused key is not a successful replay and currently returns a conflict rather than the original result.
- Cash receive/pay, transfer, POS settlement, cheque creation/transitions, expense creation, and stock adjustment derive event keys from newly generated transaction/document IDs. These keys therefore change across client retries.
- The operation_idempotency.result column exists, but events.Record inserts an empty result. It currently protects event uniqueness inside the event transaction; it does not persist/replay a complete HTTP operation response.
- Stocktake is a compound stock mutation path and must be included in the idempotency boundary design rather than independently wrapping each generated adjustment.

Implementation consequence: do not add a response-cache middleware around handlers. The request key, canonical payload hash, business effect, and serialized result must be committed through the same transaction. The first transaction-aware slice is recorded below; it distinguishes top-level API operations from internal compound service calls and currently covers cash receipts/payments and expense creation only.

### P0.2 changes made on this branch

- Added jalali.LastDayOfYear, based on the existing Jalali calendar calculation (jalCal), and changed fiscal.EnsureYearPeriod to use the calculated last day instead of a fixed Esfand 29.
- Added tests for Jalali years 1403 and 1404, including Gregorian end-date expectations (2025-03-20 and 2026-03-20).
- Added current-period initialization to Wails startup after migrations, aligning its startup path with the CLI server.

Validation status (updated 2026-12-18): verified locally on the host and inside the Incus container `baaravar` on branch head `0fe08dd`. `internal/core/jalali` tests pass (`TestLastDayOfYear` covers 1403 leap and 1404 common years), and the full `go test -race -count=1 ./...` suite is green on both environments. Desktop startup parity is covered by code inspection only — the Wails shell is not built or exercised in this round.


### P0.1 implementation slice — 2026-12-18

The first transaction-scoped request-idempotency slice is now implemented on this branch:

- Added `internal/core/idempotency` with scoped keys, canonical JSON payload hashing, transactional replay lookup, and serialized-result persistence.
- Applied it to `cash.Receive`, `cash.Pay`, and `expenses.Create`. The idempotency record, business event, ledger effects, cash-balance changes, and stored result are committed in the same SQLite transaction.
- The HTTP handlers for `POST /api/cash/receipts`, `POST /api/cash/payments`, and `POST /api/expenses` require `Idempotency-Key`.
- The frontend API layer creates and stores a per-operation key in session storage, keyed by operation scope and a SHA-256 payload fingerprint. It retains the key after uncertain/failed requests and clears it only after a successful response, allowing a retry to replay rather than duplicate the operation.
- Added cash- and expense-service tests for same-key/same-payload replay, single-effect accounting, and same-key/changed-payload conflict.

Compatibility boundary: service-level callers that omit a request key retain the legacy event-level behavior. The three HTTP endpoints above enforce request keys. This is intentionally a first slice, not a claim that all financial mutation paths are protected.

### Request-idempotency coverage — transfers and POS settlement (2026-12-18)

`cash.Transfer` and `cash.SettlePOS` now take an `Idempotency-Key` and share the same transaction-scoped boundary as receipts/payments/expenses:

- `move()` computes a scoped key (`cash.transfer` / `pos.settlement`), hashes an explicit exported payload struct (the internal `moveRequest` has no exported fields, so hashing it directly would produce an identical `{}` hash for every request and defeat payload-conflict detection), checks `idempotency.Replay` inside the business transaction, records the business event with the request key/hash, and stores the serialized result with `idempotency.Complete` before commit.
- `POST /api/cash/transfers` and `POST /api/cash/pos-settlements` require `Idempotency-Key` (400 `idempotency_key_required` without it); the frontend `api.transfer` and `api.settlePOS` use `requestIdempotent`.
- Service tests: `TestTransferRequestIdempotencyReplaysResult`, `TestTransferRequestIdempotencyRejectsChangedPayload`, `TestPOSSettlementRequestIdempotencyReplaysResult`, `TestPOSSettlementRequestIdempotencyRejectsChangedPayload`.
- API tests: `TestTransferIdempotencyReplayHasNoDuplicateEffect` (one journal entry, two cash rows, cash −40,000 and bank +40,000 once, ledger balanced), `TestPOSSettlementIdempotencyReplayHasNoDuplicateEffect` (pos 0 / bank 45,000, bank fee 5,000 booked once), and both routes added to `TestFinancialEndpointsRequireIdempotencyKey`.

### Remaining request-idempotency coverage

None of the financial mutation paths listed in this plan remain uncovered. Draft creation (`POST /api/sales/drafts`, `POST /api/purchases/drafts`, `POST /api/stocktakes`) and draft editing (`PUT /api/stocktakes/{id}/items`, `POST /api/sales/{id}/items`) intentionally stay key-free: they create no stock, costing, or accounting effect.

All financial mutation paths must be integrated at their top-level transaction boundary. Do not independently wrap nested service calls where that would split one business operation across multiple idempotency records.

Validation note (updated 2026-12-18): verified on branch head `0fe08dd`. The two API tests that previously failed (missing `Idempotency-Key` header on receipts/expenses) were fixed, and API-level proof tests were added in `internal/api/idempotency_test.go`:

- `TestReceiptIdempotencyReplayHasNoDuplicateEffect` — replay returns the same `transactionId`/`eventId`; `cash_transactions`, `journal_entries`, `business_events` and `operation_idempotency` counts and the cash balance are unchanged; ledger stays balanced.
- `TestReceiptIdempotencyPayloadConflictLeavesStateUnchanged` — same key with a changed amount returns 409 and mutates nothing.
- `TestFinancialEndpointsRequireIdempotencyKey` — receipts, payments and expenses reject requests without the header with 400 `idempotency_key_required`.
- `TestExpenseIdempotencyReplayHasNoDuplicateEffect` — expense replay returns the same `expenseId`/`documentNo` with one expense, one cash transaction and one journal entry.
- `TestConcurrentDuplicateReceiptsProduceSingleEffect` — 8 concurrent requests with one key all return 201 and share one `transactionId`; exactly one cash transaction, journal entry and business event exist.

Service-level tests `TestReceiveRequestIdempotencyReplaysResult`, `TestReceiveRequestIdempotencyRejectsChangedPayload`, `TestCreateRequestIdempotencyReplaysResult` and `TestCreateRequestIdempotencyRejectsChangedPayload` also pass. Full `go test -race -count=1 ./...` is green on host and in container `baaravar`; fresh `migrate up` (44 migrations) + `health-check` pass.


### Cheque lifecycle audit — 2026-12-19

Read-only audit of `internal/cheques/service.go`, the cheque HTTP handlers in `internal/api/server.go`, and the frontend API methods in `frontend/src/api.ts` confirms that the cheque lifecycle is not yet request-idempotent:

- Top-level mutations are `POST /api/cheques`, `POST /api/cheques/{id}/collect`, `POST /api/cheques/{id}/bounce`, and `POST /api/cheques/{id}/settle`. None currently reads or requires `Idempotency-Key`.
- `cheques.Create` creates a new cheque ID and event key (`cheque:<new-id>`) inside its transaction. A retried HTTP request therefore creates a second cheque/event/journal effect.
- `transition` checks `status != in_hand` before recording the event. A retry after a successful first request therefore returns a state conflict rather than the original response. Its event key is derived from event type and cheque ID, not the client request.
- Both Create and transition commit, then call `s.Get` outside the transaction. To persist/replay the exact response atomically, introduce a transaction-aware cheque reader (or construct the complete response inside the transaction) and call `idempotency.Complete` before commit.
- Frontend methods `createCheque`, `collectCheque`, `bounceCheque`, and `settleCheque` still use ordinary `request`, not `requestIdempotent`.

Implementation contract for the cheque slice:

1. Add request keys to `CreateRequest`; pass a key into each transition operation.
2. Scope keys independently by `cheque.create`, `cheque.collect`, `cheque.bounce`, and `cheque.settle`. Hash the normalized semantic payload; transition hashes must include cheque ID and action.
3. In each existing service transaction, perform replay lookup before creating a cheque or applying the current-status guard. Same key/same payload returns the exact previously committed `Cheque`; same key/different payload returns conflict without state change.
4. Keep event, accounting post, cheque row/status update, audit entry, and serialized response in the same SQLite transaction.
5. Add API tests for missing key, replay, changed-payload conflict, and no duplicate journal/event/cheque effects; add service tests for all four operations. Add a concurrent duplicate-create test if SQLite transaction behavior permits deterministic coverage.
6. Update all four frontend methods to use `requestIdempotent` with stable operation scopes.

### Stock mutation boundary audit — 2026-12-19

Read-only audit of `internal/stockadj/service.go`, `internal/stocktake/service.go`, and their API routes confirms the correct transaction boundaries:

- `POST /api/stock-adjustments` calls `stockadj.Create`, which owns one transaction and delegates the actual inventory, costing, accounting, event, and audit work to `CreateTx`. Request idempotency belongs in `Create`; `CreateTx` must remain a transaction-aware internal primitive and must not open a nested idempotency boundary.
- `POST /api/stocktakes/{id}/post` calls `stocktake.Post`. This method owns one transaction, loads all count differences, invokes `stockadj.CreateTx` once per difference, and marks the stocktake posted before committing. The entire posting operation must have one `stocktake.post` key and one persisted `Detail` response; do not key each generated adjustment independently.
- Both endpoints currently lack HTTP key enforcement, and frontend `createStockAdjustment` / `postStocktake` still use ordinary `request`.
- `POST /api/stocktakes` creates a draft snapshot but does not post inventory or accounting. It is not part of the current financial-effect idempotency slice; duplicate draft creation can be considered separately as a UX consistency improvement.
- `PUT /api/stocktakes/{id}/items` changes a draft count but does not post stock/accounting effects. It is not included in the current P0.1 financial-effect boundary; the service should still enforce draft-only edits consistently (including `SetUnitCost`).

Implementation contract for stock mutations:

1. Add a key to `stockadj.Request` for the public `Create` path. Hash all semantic fields including kind, product, quantity, unit cost, financial date, reason, and location. Replay and persist the `Result` in the same transaction. Leave `CreateTx` key-free for compound callers.
2. Add a key parameter to `stocktake.Post`. Hash the stocktake ID and operation; the count snapshot is already persisted in the draft and is the authoritative input. Replay lookup must happen before the `status != draft` check so a successful retry returns the original `Detail`.
3. Add transaction-aware detail loading so the exact response can be serialized and stored before commit. Preserve one transaction for all generated adjustments, inventory movements, costing layers, journal entries, audit records, and the final stocktake status.
4. Add API/service replay and conflict tests. Assert stock quantities, stock movements/documents, costing layers, journal entries/lines, business events, and idempotency rows are unchanged on replay/conflict; assert ledger balance and inventory valuation/account 1301 consistency.
5. Update frontend `createStockAdjustment` and `postStocktake` to use `requestIdempotent`; require keys at the two HTTP routes.

No cheque or stock source code has been changed in this audit step. The contracts above are implementation requirements, not completed functionality.

### Cheque lifecycle and stock mutations — implementation slice (2026-12-19)

Implemented per the audit contracts above:

- `cheques.CreateRequest` takes `IdempotencyKey` (scope `cheque.create`); `Collect`, `Bounce`, `Settle` take a key (scopes `cheque.collect`, `cheque.bounce`, `cheque.settle`). Replay lookup runs before the `in_hand` status guard, so a retry of a successful transition returns the original `Cheque` instead of a state conflict. The cheque row is read inside the transaction (`getTx`) and the serialized response is stored with `idempotency.Complete` before commit.
- `stockadj.Request` takes `IdempotencyKey` (scope `stock.adjustment`); `Create` hashes all semantic fields and replays/stores `Result` in its transaction. `CreateTx` stays key-free for compound callers.
- `stocktake.Post(ctx, takeID, idempotencyKey)` uses one `stocktake.post` key for the whole compound operation; replay runs before the `draft` guard, and `detailTx` loads the response inside the transaction. Because a stocktake posting has no single business event of its own, `idempotency.Begin` inserts the operation-level record (with `event_id NULL`) in the same transaction and `Complete` fills the result.
- `stocktake.SetUnitCost` now enforces the draft-only guard and not-found check like `SetCount`.
- HTTP routes `POST /api/cheques`, `POST /api/cheques/{id}/{collect,bounce,settle}`, `POST /api/stock-adjustments`, and `POST /api/stocktakes/{id}/post` require `Idempotency-Key`; frontend `createCheque`, `collectCheque`, `bounceCheque`, `settleCheque`, `createStockAdjustment`, `postStocktake` use `requestIdempotent`.
- Service tests: `TestCreateChequeIdempotencyReplaysResult`, `TestCreateChequeIdempotencyRejectsChangedPayload`, `TestCollectChequeIdempotencyReplaysResult`, `TestCollectChequeIdempotencyRejectsChangedCheque`, `TestCreateAdjustmentIdempotencyReplaysResult`, `TestCreateAdjustmentIdempotencyRejectsChangedPayload`, `TestPostStocktakeIdempotencyReplaysResult`, `TestPostStocktakeIdempotencyRejectsChangedDocument`, `TestSetUnitCostRejectedAfterPost`.
- API tests: `TestChequeCreateIdempotencyReplayHasNoDuplicateEffect`, `TestChequeCollectIdempotencyReplayHasNoDuplicateEffect`, `TestStockAdjustmentIdempotencyReplayHasNoDuplicateEffect`, `TestStocktakePostIdempotencyReplayHasNoDuplicateEffect`, plus cheque-create and stock-adjustment routes in `TestFinancialEndpointsRequireIdempotencyKey`.

### Sales, purchases and returns — implementation slice (2026-12-19)

- `sales.Post` and `purchasing.Post` (service-level full post) take `SaleRequest.IdempotencyKey` / `PurchaseRequest.IdempotencyKey` under scopes `sale.post` / `purchase.post`. The request hash is stored as the business-event `content_hash`, so a retry with the same key and payload replays the stored `Result` instead of creating a second draft/invoice.
- `sales.PostDraft(ctx, saleID, key)` and `purchasing.PostDraft(ctx, purchaseID, key)` use scopes `sale.post_draft` / `purchase.post_draft` with hash `{saleId}` / `{purchaseId}`. Replay runs before the draft-status guard, so retrying a successful posting returns the original `Result` rather than a conflict.
- `sales.Return` and `purchasing.Return` take `ReturnRequest.IdempotencyKey` under scopes `sale.return` / `purchase.return`; the request hash covers the full payload (document ID, date, items, quality status, notes).
- HTTP routes `POST /api/sales/{id}/post`, `POST /api/purchases/{id}/post`, `POST /api/sales/{id}/returns`, `POST /api/purchases/{id}/returns` require `Idempotency-Key`; frontend `postSale` and `postPurchase` use `requestIdempotent` (the frontend has no return UI yet).
- Service tests: `TestPostSaleIdempotencyReplaysResult`, `TestPostSaleIdempotencyRejectsChangedPayload`, `TestPostDraftIdempotencyReplaysResult`, `TestPostDraftIdempotencyRejectsChangedDocument`, `TestReturnSaleIdempotencyReplaysResult`, `TestReturnSaleIdempotencyRejectsChangedPayload`, and the six purchasing equivalents (`TestPostPurchaseIdempotency*`, `TestPostPurchaseDraftIdempotency*`, `TestReturnPurchaseIdempotency*`).
- API tests: `TestSalePostIdempotencyReplayHasNoDuplicateEffect`, `TestPurchasePostIdempotencyReplayHasNoDuplicateEffect`, `TestSaleReturnIdempotencyReplayHasNoDuplicateEffect`, `TestPurchaseReturnIdempotencyReplayHasNoDuplicateEffect`, and `TestSaleAndPurchaseRoutesRequireIdempotencyKey`.
- `TestSalePostIsIdempotent` was updated: with a request key, a duplicate post now replays the original result (previously it asserted a conflict).

### P0.2 custom fiscal periods — implementation (2026-12-19)

- `fiscal.CreatePeriod(ctx, db, name, start, end)` validates ISO dates and `end > start` (matching the table CHECK), rejects any overlap with an existing period (`CodeConflict`), inserts an open period, and marks it current only when no current period exists.
- `fiscal.UpdatePeriod(ctx, db, id, name, start, end)` rejects edits to closed periods, rejects date changes when the period contains posted documents (`business_events` or `journal_entries`), allows renaming in that case, and rejects overlaps with other periods.
- API: `POST /api/periods` (201) and `PUT /api/periods/{id}` (200); existing `GET /api/periods`, close and reopen routes are unchanged.
- Tests: `TestCreateCustomPeriodAndRejectOverlap`, `TestUpdatePeriodRules` (fiscal), `TestFiscalPeriodEndpoints` (API).
- No migration or data rewrite: existing period boundaries and posted ledger rows are untouched.

### P0.3 permissions and atomic restore — implementation (2026-12-19)

- `internal/backup/perms.go` adds `EnsurePrivateDir` (0700), `TightenFile` (0600), `RejectSymlink`, and `syncDir`. All checks use `Lstat` and never follow symlinks.
- Connector creates/tightens the data directory (0700) and database plus `-wal`/`-shm` files (0600) on connect; desktop startup does the same for its data directory and database.
- `backup.Create` writes snapshots and sidecar metadata with 0600 in a 0700 directory; `CreateSafety` tightens the pre-restore snapshot.
- `backup.Replace` rejects symlinked source/target/temp paths, validates the backup, copies to a 0600 temp file with `fsync`, renames atomically, fsyncs the directory, removes stale WAL/SHM, and tightens the restored database.
- Tests: `TestFreshBackupPermissions`, `TestConnectorDataDirPermissions`, `TestReplacePreservesRestrictiveModes`, `TestFailedRestoreLeavesPreviousDatabase`, `TestReplaceRejectsSymlinks`.
- Platform note: on Windows `os.Chmod` only toggles the read-only attribute; NTFS ACL hardening is not provided by these calls and must be handled by the installer/user profile ACLs. Permissions are not encryption at rest.

### P0.4 release and upgrade verification — implementation (2026-12-19)

- `tests/upgrade/upgrade_test.go` upgrades databases created at migration states 22, 30, 38 and 41 to the current schema and asserts: all migrations applied, a pre-existing closed historical period is unchanged, `PRAGMA integrity_check` is `ok`, no unbalanced journal entries, and `fiscal.EnsureYearPeriod` works afterwards.
- `scripts/test-desktop-headless.sh` now also asserts the desktop-created data directory/database modes (700/600), runs `baravar health-check` on the desktop database, and requires the "open fiscal period for today" check to pass.
- `cmd/baravar health-check` reports whether an open fiscal period covers today, and `baravar migrate up` now ensures the current Jalali period exists (same as `serve` and the desktop shell) so a fresh install has an open period on every startup path.
- Permission tightening is best-effort when the parent directory is not owned by the user (e.g. `--db /tmp/x.db`): symlinks are still rejected and the database file itself is tightened to 0600, but a chmod permission error on a shared directory does not abort the connection.
- `.github/workflows/release.yml` gains a `desktop` job that builds the Wails shell on linux/amd64, packages `baaravar-desktop-<version>-linux-amd64.tar.gz` with a SHA-256 file, and attaches it to the GitHub Release.
- Still physical acceptance, not CI-verified: real barcode scanner behavior, weak-hardware performance, and Windows desktop packaging.

### Financial correctness audit (2026-12-19)

A post-P0 audit of accounting/data integrity is recorded in [FINANCIAL_INTEGRITY_AUDIT.md](./FINANCIAL_INTEGRITY_AUDIT.md): cash-account projection now mirrors every ledger cash movement (sales, purchase payments, cheque collection/settlement), partial returns use cumulative proportional allocation so full returns reverse exactly, purchase returns reduce the supplier payable at invoice price with the cost difference booked to 6001, and cheque creation/bounce now maintain the receivables/payables subledger (migration 0045). Invariant tests live in `tests/audit`.

### Performance baseline and restore/upgrade verification (2026-12-19)

- [PERFORMANCE_BASELINE.md](./PERFORMANCE_BASELINE.md): benchmark at 10,000 products / 50,000 sales (`scripts/bench`), product-list N+1 fixed via `product_prices(product_unit_id, ...)` index (74s → 0.4s), journal-line denormalized date/event columns + covering indexes cut reports ~2.5x.
- [RESTORE_UPGRADE_VERIFICATION.md](./RESTORE_UPGRADE_VERIFICATION.md): backup→restore round-trip, restore of an older-schema backup followed by upgrade, and rejection of databases created by a newer app version.
