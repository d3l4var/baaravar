# Critical Integrity Remediation Plan

Status: active audit and remediation
Base: `main` at `33268873fc207acbd7aa94f58a0b0133a91f095d`
Working branch: `fix/critical-integrity-remediation`
Last reviewed: 2026-12-25

## Scope and rules

This plan tracks the 21 numbered findings supplied for the Baaravar repository. Finding 13 duplicates finding 12 (live stocktake double-counting) and is tracked as the same defect, not as a separate implementation.

The audit distinguishes:
- **main**: behavior currently present in the default branch.
- **P0 branch**: code found in `fix/p0-financial-integrity`; its changes are not part of main and are not treated as shipped.
- **Verified**: supported by inspected source. **Claimed** means the P0 PR description or tests claim coverage but the behavior still requires independent regression validation.

No production data, migration history, or main branch is to be rewritten. All remediation is developed on this branch and proposed through a Draft PR. Do not merge without owner approval and green CI plus upgrade/restore acceptance.

## Audit refresh — 2026-12-25 (current-branch source review)

This section supersedes any older statement below that describes the current remediation branch or its latest CI state. The numbered finding register's **Main assessment** remains a historical source review against the earlier baseline and is not a fresh audit of every current-main commit.

- Current branch: `fix/critical-integrity-remediation`, HEAD `dfb0ad895ea292092274882da567450496d75c41`; PR #11 remains open/Draft. Current main baseline: `33268873fc207acbd7aa94f58a0b0133a91f095d`. Compare reports 217 commits ahead and 2 behind. No merge or release.
- The separate P0 branch/PR #5 remains divergent (190 commits ahead, 13 behind current main) and must not be merged directly. Its migration range still requires dependency-ordered porting.
- Re-review of the current branch confirms the local API browser boundary is applied by the CLI: Host/Origin and cross-site checks, JSON content-type checks for body-bearing mutations, and token + TLS + explicit public-host requirements for non-loopback binding. The embedded desktop handler is intentionally local and does not use the network boundary.
- Backup scheduling now recovers the latest valid backup timestamp from the backup directory; the previous "interval resets on every process start" finding is no longer an accurate description of this branch.
- Stocktake posting now uses movement-sequence boundaries. A further defect was found and fixed on 2026-12-25: count quantity and its optional unit cost are now saved atomically; unit-cost edits are rejected after posting. See DEBUG_REPORT round 64 and commits 410008a, 22dbdd2, ab6868d, dfb0ad8.
- Migration 0040 remains marked `migrate:no-transaction`, but the current runner detects foreign-key rebuilds, pins one SQLite connection, performs the rebuild plus migration-ledger insert in one transaction, and restores/verifies foreign-key enforcement. The marker alone is not evidence that the migration remains non-atomic.
- Release workflow now uses Go 1.27.5, runs validation before packaging/publishing, pins actions by full SHA, and grants release write permission only to the publisher job.
- Partner snapshot retention/fingerprint work is present in migrations 0065/0066. Migration inventory currently contains 54 files through 0068; 0051–0064 remain intentionally reserved for dependency-ordered P0 ports. Do not publish this branch as a migration baseline until the final sequence and upgrades are tested.
- CI run 51719237828 on HEAD dfb0ad8: Go vet and gofmt passed; UI build/E2E, desktop/Xvfb, Linux package and Gitleaks passed; Race Detector remained in progress at the last check. No full-green claim.
- Confirmed financial blocker remains: costing layers and moving-average valuation are product-scoped, not location-scoped. The location test currently proves quantities and the aggregate 1301 amount, not independent values for sellable, quarantine and waste locations. The reconciliation gate remains blocking.
- The repository has a critical accounting scenario for negative inventory with moving average and a substantial review suite, but the full R01–R25 matrix, both costing methods across all applicable scenarios, historical upgrade coverage and independent restore acceptance are not yet evidenced on this branch.

## Executive findings

1. The existing P0 branch contains substantial prior work: transaction-scoped idempotency, cash subledger postings, receivable/payable allocation, fiscal period bootstrap, backup permission/restore hardening, purchase-return valuation, base-unit return conversion, and expanded financial audit tests.
2. The P0 branch is not a safe direct merge: comparison against current main reports **diverged**, P0 is 190 commits ahead and 11 behind, and P0 migration IDs 0045–0060 collide with main's 0045 installation identity and 0046 partner snapshot migrations.
3. Several critical findings remain visible even in P0 source: API requests bypass all middleware when the local token is empty; the backup scheduler initializes its interval clock at process start; no-op cash-account update/adjustment paths can query the DB while a transaction is still holding the only SQLite connection; stocktake posting still uses stored `expected_qty`; migration 0040 remains explicitly marked `migrate:no-transaction`; and the release workflow still selects Go 1.22 and does not run the Go test suite.
4. The partner snapshot schema prevents deletion of snapshots and snapshot items with triggers, while snapshots expire after 24 hours. No retention/cleanup mechanism was found in the inspected partner service/schema paths. This is an unbounded-growth risk.
5. CI success on main and earlier P0 CI runs are evidence for their exact commits only; they do not validate this new branch or prove physical acceptance.

## Finding register

| ID | Finding | Main assessment | P0 assessment | Remediation / acceptance |
|---|---|---|---|---|
| 01 | Cash balance ignores sales and misclassifies payment channels | Sales posting creates ledger effects; the inspected main posting path does not write corresponding cash-subledger rows. Cash receipt/payment service updates its own balance. | P0 PR claims cash-subledger writes for cash sales, returns, purchases and cheque events. Verify all channels and ledger/subledger parity. | Model tender type explicitly (cash, POS clearing, bank, credit); post each cash movement and ledger effect atomically; reject missing mapped accounts. Assert cash subledger = GL per account. |
| 02 | Debts are never settled | Cash API has allocation concepts, but frontend and cheque lifecycle must be verified end-to-end. | P0 adds allocation UI/service paths and oldest-first prior-debt settlement; cheque-to-open-item lifecycle remains unproven. | Introduce/retain explicit open-item allocation for receivables/payables; cheque collection/bounce/settlement must transition the correct open items. Test partial, multi-invoice, overpayment and reversal. |
| 03 | External websites can post/read through local API | Verified: `Handler()` returns raw routes when token is empty. No host/origin/content-type guard exists in that branch. | Same bypass remains in P0 source. | Add local-server-only browser boundary middleware; strict Host allow-list, same-origin validation, JSON content-type for mutations, loopback binding policy and DNS-rebinding tests. Desktop embedded handler must remain unaffected. |
| 04 | Duplicate sale entries on repeated F9/retry | Main UI path has no visible in-progress guard in the inspected finish handler; main service fallback generates operation identity rather than requiring stable client retry identity. | P0 adds persistent idempotency and client request key handling. Verify sales draft/post sequence, uncertain timeout retries and key retention. | Disable/reject concurrent submit in UI; stable key across retries; unique server-side operation record and atomic replay. Test concurrent F9 and lost-response retry. |
| 05 | Return more than sold via repeated line IDs | Verified in main: each request line checks the same preloaded returned quantity; duplicate IDs can bypass the per-line ceiling. | P0 sales-return path needs explicit inspection; purchase return aggregation alone does not prove sales return is fixed. | Aggregate duplicate sale item IDs with checked arithmetic before validating and posting; validate against current returned quantity under transaction. |
| 06 | SQLite one-connection deadlocks on no-op edits | Main no-op cash paths require review. | Verified residual in P0: `UpdateAccount` opens a transaction then calls `accountByID` on an empty update; zero-difference adjustment has the same risk. | Return a row read through the current transaction or rollback before querying DB. Add one-connection regression tests with bounded deadlines. |
| 07 | Fiscal period absent on desktop / Nowruz and leap-year errors | Main startup behavior is not sufficient for fresh desktop installs. | P0 adds `EnsureYearPeriod`, desktop bootstrap, Jalali year-end calculation and period tests. Validate all serve/desktop startup paths and Esfand 30 in leap years. | Ensure period creation is idempotent, conflict-safe and never overlaps custom periods. Test 29/30 Esfand and Nowruz rollover across CLI/server/desktop. |
| 08 | Debian package service fails / backup behavior unsafe | Main package and backup scheduler need correction. | P0 package still lacks an explicit service user and WorkingDirectory in the inspected unit; scheduler still resets `lastRun` on process start. P0 restore path is improved but CLI output safety needs proof. | Service runs unprivileged from the installed app directory; persistent schedule timestamp; safe explicit output semantics; validated restore staging and rollback. Test actual installed .deb on clean Debian. |
| 09 | Purchase return uses wrong supplier debt amount | Main requires invoice-price/tax/landed-cost proof. | P0 contains invoice return allocation and landed-cost/tax handling claims; tests exist but require scenario validation. | Reverse supplier payable at the original invoice's effective gross price; keep inventory cost reversal separate and post variance explicitly. Test purchase price != average cost. |
| 10 | Quarantine/scrap stock remains sellable | Not yet fully verified against all location filters and posting guards. | P0 branch does not establish a complete location eligibility contract in the inspected evidence. | Separate physical, sellable and valued quantities; enforce sellable location/status in service-level sales validation and product search; test direct API bypass. |
| 11 | Tax/fees cause full purchase payment rejection | Main validation uses a pre-tax total in the inspected validation function. | P0 totals include landed cost, but tax inclusion in the payment ceiling still needs explicit test proof. | Derive payable total once from line net + invoice discount + tax + fees/landed cost according to accounting policy; use the same canonical total in draft, validation, posting and UI. |
| 12 | Stocktake double-counts sales | Main stocktake needs live-movement reconciliation. | Verified residual in P0: posting reads `counted_qty - expected_qty` from stored stocktake items. | Preserve snapshot for audit, but at posting reconcile stock movements since snapshot; compute expected quantity as snapshot + subsequent movements, then post only true variance. |
| 13 | Duplicate of finding 12 | Duplicate report entry. | Same as finding 12. | No separate code change; keep one regression suite and cross-reference this ID. |
| 14 | P&L omits cash overages; cash flow omits deactivated accounts | Main P&L account selection and active-only cash account query are incomplete. | P0 cash-flow query includes inactive accounts; P&L expense classification may cover overage account 4901 but needs a dedicated regression assertion. | Define account classification for cash over/short and include historical inactive-account activity. Test 4901 positive/negative and deactivated accounts. |
| 15 | Network HTTP token exposure and permissive file modes | Main network mode and all data paths need security audit. | P0 tightens DB/backup permissions, but does not provide TLS/rate-limiting or safe non-loopback server policy in the inspected API/package changes. | Default to loopback; refuse non-loopback HTTP; require TLS + token for LAN mode; rate limit authentication and mutations; enforce 0700/0600 and symlink rejection. |
| 16 | Partner snapshots can grow DB without bound | Verified schema: immutable update/delete triggers block normal cleanup; snapshot expiry is 24h. | Not part of P0 remediation. | Add retention policy with controlled cleanup of expired snapshots and dependent idempotency records, preserving audit evidence and active cursor guarantees. Add quota/metrics and storage-growth tests. |
| 17 | Return quantities ignore unit conversion | Main behavior needs base-unit proof. | P0 adds base quantity conversion and migration 0060; verify sale and purchase returns use the original line's factor snapshot, not current product settings. | Persist unit factor snapshots on invoice lines; return movement in base units using original factor; test 1 carton = 12 pieces after product unit changes. |
| 18 | Migration 0040 can leave a half-rebuilt table | Migration 0040 explicitly declares `migrate:no-transaction` and uses PRAGMA foreign_keys OFF. | P0 migrator adds special no-transaction handling, but the migration itself has no explicit BEGIN/COMMIT; inspect connection-scoped atomicity and crash recovery tests. | Use one pinned connection; ensure the rebuild and migration bookkeeping are atomic where SQLite permits. If FK PRAGMA requires an out-of-transaction phase, design a recoverable staged rebuild and verify post-crash invariants. |
| 19 | Release workflow is untested / outdated / overprivileged | Main release workflow must be upgraded. | Verified residual in P0: release workflow uses Go 1.22, lacks Go tests, and third-party release action is tag-pinned with write permission at workflow scope. | Pin Go to supported tested version; run all required tests before artifact build; pin third-party actions by full SHA; split build and publish permissions; attest/checksum artifacts. |
| 20 | No regression check for sales/cash balance | Main lacks the required invariant proof in the inspected baseline. | P0 adds audit tests and cash health helpers; verify sale-to-cash assertion is included in both health-check and randomized tests. | Add end-to-end cash/GL/subledger reconciliation after sale, purchase, return, POS settlement, cheque lifecycle and transfers. Health-check must report account-level discrepancies. |
| 21 | Cash health sign and backup path inconsistencies | Main behavior needs verification. | P0 adds a cash health package and private backup paths; desktop/manual-vs-auto path consistency remains unproven. | Determine adjustment sign from event direction; unify backup directory resolution across CLI, desktop, automatic scheduler and UI. Add path and sign regression tests. |

## Integration constraints

### Migration numbering collision

Current main already owns:
- `0045_installation_identity.sql`
- `0046_partner_catalog_snapshots.sql`

P0 currently owns:
- `0045_cheque_subledger.sql` through `0060_sales_return_base_quantity.sql`

This remediation branch now reserves `0047_stocktake_count_timestamp.sql`. During the eventual port, keep main's 0045/0046 and this 0047 unchanged; renumber the 16 P0 migrations, preserving their internal order, to 0049–0064. Partner retention, content-hash reuse and cheque allocation migrations are 0065/0066/0067.

Do not rename or edit migrations already applied in users' databases. The safe integration plan is to preserve main's 0045/0046 and this branch's 0047/0048, assign sequential IDs 0049–0064 to the 16 P0 migrations, update only not-yet-released migration references/tests/docs, keep partner/cheque migrations 0065/0066/0067 after them, and verify upgrades from every supported historical migration state. Before choosing final IDs, inspect schema_migrations/checksum semantics and all hard-coded migration-version references. The partner snapshot migration's retention fix must be a new forward migration, never an edit to 0046.

### Port ledger (updated 2026-12-25)

Each ported migration gets the next free slot in 0049–0064 and the mapping is recorded here;
superseded items are not ported because this branch already has an equivalent:

| P0 migration | Branch slot | Status |
|---|---|---|
| 0045_cheque_subledger | — | superseded by branch 0067 (`cheque_allocations` + prepayment entries; receivables/payables are adjusted in place, no 'cheque' receivable document type needed) |
| 0046_perf_indexes | **0051** | ported verbatim (`migrations/0051_p0_perf_indexes.sql`): account_code/date/status and lookup indexes |
| 0047_journal_line_denormalize | **0052** | ported verbatim (`migrations/0052_p0_journal_line_denormalize.sql`): `journal_lines.financial_date/source_event_type` + backfill + immutability trigger; the engine now writes both columns on insert |
| 0048_journal_cover_indexes | **0053** | ported verbatim (`migrations/0053_p0_journal_cover_indexes.sql`): covering indexes replace the 0051/0052 helper indexes |
| 0049_product_price_unit_index | **0054** | ported verbatim (`migrations/0054_p0_product_price_unit_index.sql`): `idx_product_prices_unit` |
| 0050_sales_return_tax | **0049** | ported: `sales_return_items.return_tax`, historical backfill, `sales.Return` writes the per-line share, `SalesByProduct`/`ProfitByCategory`/`MonthlySales` revenue excludes tax (sale `line_tax` and return `return_tax`) |
| 0051_invoice_discount | **0055 (partial) + 0074 (rest)** | `purchase_return_items.return_tax` ported in 0055; invoice-level discount / `tax_input` / `tax_rate_bp` ported in **0074** (round 93): `money.AllocateProportionally`/`AdjustExplicitTax`, sales & purchasing validate/recomputeDraft/createDraftTx/AddItem, API `invoiceDiscountTotal`, UI Sales/Purchases (تخفیف کل فاکتور + نمایش مالیات خرید)، آزمون‌های `internal/sales/invoice_discount_test.go`، `internal/purchasing/invoice_discount_test.go`، `internal/api/invoice_discount_test.go`، `tests/upgrade/invoice_discount_migration_test.go`, Playwright. P0 port کامل شد. |
| 0052_exact_return_tax_backfill | **0055** | ported verbatim (`migrations/0055_p0_exact_return_tax_backfill.sql`) with the SQLite scalar function `baravar_mul_div_floor` registered in `adapters/database/sqlite/integer_math.go`; backfills both purchase and sales return tax exactly |
| 0053_purchase_return_landed_cost | **0050** | ported: `purchase_return_items.landed_cost_reversed`, `purchasing.Return` adds the proportional landed share to `return_total` and supplier debt (via cumulative `proportionalShare`), so no artificial 6001 variance remains |
| 0054_account_6001_expense | — | superseded by branch 0068 (same idempotent UPDATE) |
| 0055_reorder_point | **0056** | ported (`migrations/0056_p0_reorder_point.sql`): `products.reorder_point`; effective threshold = reorder_point when > 0 else min_stock in StockOnHand/LowStock/PurchaseSuggestions; products create/list/detail/update + API payloads + Products UI field; `tests/reconcile/reorder_point_test.go` |
| 0056_currency_display_setting | **0057** | ported (`migrations/0057_p0_currency_display_setting.sql`): `ui/currency_display` setting; UI display switches between rial/toman (`api.ts` `rial()` + `setCurrencyDisplay`, App reads setting, Settings select + save applies immediately), settings service allowlists `ui/currency_display` with rial/toman validation; test `TestCurrencyDisplaySettingEditableAndValidated` + Playwright «نمایش مبالغ به تومان» |
| 0057_manual_journal | **0060** | ported (`migrations/0060_p0_manual_journal.sql`): `journal.adjustment` event type + `journal_entry` source document type; `internal/core/idempotency` + `internal/journal` service (balanced, open period, restricted subledger accounts denied, idempotent replay, audit log); `POST /api/journal-entries`; Reports UI panel «سند اصلاحی دستی»; tests `internal/journal/service_test.go` + Playwright panel test |
| 0058..0060_sales_return_base_quantity | — | already present in branch 0048 (`return_quantity_base` columns) | to a backfill check |
| (no migration) internal/reconcile | **ported (round 92)** | مغایرت‌گیری صورت‌حساب بانکی: `internal/reconcile/service.go` (تطبیق دقیق تاریخ+مبلغ، سپس مبلغ با نزدیک‌ترین تاریخ؛ مانده دفتری as-of از دفتر کل؛ اقلام فقط‌صورت‌حساب/فقط‌دفتر؛ اختلاف مانده پایان)، `POST /api/cash/accounts/{id}/reconcile`, پنل «مغایرت‌گیری بانکی» در صفحهٔ صندوق/بانک، آزمون‌های `internal/reconcile/service_test.go`، `internal/api/reconcile_test.go` و Playwright «مغایرت‌گیری صورت‌حساب بانک» |

Ported migrations keep P0's SQL verbatim except header/renumbering comments; since none of these
files has ever run on a user database, the slots are free to assign out of P0 order as long as
dependencies are respected (0050/0051/0052 before the exact backfill).

### Merge strategy

Do not merge the divergent P0 branch directly. Port and reconcile changes in dependency-ordered slices on this branch:
1. Financial posting and cash/open-item reconciliation.
2. Idempotency and transaction/SQLite correctness.
3. Stock movement, returns, units and stocktake.
4. Fiscal periods and migration safety.
5. Local API/network security and file permissions.
6. Backup/package and partner snapshot retention.
7. Reporting, health checks and release pipeline.

Each slice must include service tests, API tests where applicable, migration upgrade tests, and a clean CI run. Preserve the optional Keyavar partner plane; it must not become a dependency of offline sales/accounting.

## Release gates

A remediation is not complete because code compiles or a PR description says it is fixed. Required evidence:
- Go formatting, build, vet and full race-enabled tests.
- Frontend typecheck/build and Playwright E2E.
- Migration upgrades from supported historical schemas plus fresh install.
- Ledger/subledger and inventory valuation invariants.
- Backup/restore tests including corrupt input and interrupted operations.
- Local API browser-boundary and DNS-rebinding tests.
- Clean Debian install/service smoke test.
- Actual USB barcode scanner and low-spec device acceptance.
- No release until all P0 invariants pass and physical acceptance is recorded.

## Current execution state

This branch is based on current main and now contains source changes and regression tests for the following:

- Sales receipts persist a selected cash/POS/bank channel and update cash subledger plus the mapped GL control account atomically.
- Purchase payments persist a selected cash/bank channel and create same-invoice payable allocations.
- Cheque collection and settlement update the selected/default active cash/bank account and mapped GL account.
- Cheque receipt/issuance allocates oldest-first to open receivables/payables in the same transaction; excess becomes a customer/supplier prepayment, consistent with the cheque-control journal rules. Bounce reverses active allocations and customer prepayment; collection/settlement only moves cheque-control value into cash/bank. Migration 0067, allocation consistency health-check and legacy-cheque reconciliation flag added. Existing cheques are not silently reallocated by migration; they are explicitly marked legacy_unreconciled, surfaced in health-check/UI, and lifecycle transitions are blocked until an explicit reconciliation workflow resolves them.
- Cash receipts/payments without explicit allocations auto-allocate oldest-first to open receivables/payables; residual amounts remain prepayments.
- Cash sale refunds use current receivable balance and the original or explicitly selected refund account.
- SQLite no-op cash operations avoid acquiring a second connection while a transaction is open.
- Duplicate sales return lines are aggregated before validation; over-return is rejected.
- Purchase returns reduce supplier debt at invoice value while preserving inventory costing value.
- Sales and purchase returns use the original invoice-line base quantity, independent of later unit-factor changes; migration backfills historical return quantities.
- Purchase payments are validated against the final tax-inclusive total.
- Stocktake uses movement-sequence boundaries to avoid counting live sales twice; migration 0047 added.
- Backup scheduling recovers the last successful backup time; explicit output no longer deletes unrelated DB files; staged restore images are validated before replacement.
- SQLite DB/WAL/SHM, backup and metadata files receive private POSIX permissions; restore-corruption and permission tests added.
- CLI manual backups, desktop automatic scheduling and desktop/API manual backups resolve to the same `<database-directory>/backups` location; CLI `--dir` remains an explicit override.
- Debian service runs unprivileged from the correct working directory.
- Local API checks Host/Origin and body Content-Type; non-loopback binding requires token and TLS and uses rate limiting. Bodyless POST actions remain supported.
- Desktop startup ensures a Jalali fiscal period; leap-year Esfand 30 is supported.
- Foreign-key-off table rebuild migrations execute atomically on a pinned SQLite connection; migration 0040 itself is not rewritten.
- P&L includes cash overages; cash flow includes history for deactivated accounts.
- Product/category/monthly sales reports exclude output tax from sale revenue and from return amounts (`sales_return_items.return_tax`, migration 0049 ported from P0-0050).
- Health Check reconciles cash accounts to signed cash transactions and mapped GL accounts; dedicated regressions verify both cash and POS sales update only the selected subledger and remain reconciled to the GL.
- Partner snapshots are reused when the catalog fingerprint is unchanged and are purged after a 30-day post-expiry retention window; migrations 0065/0066 added.
- Release workflow gates publishing on tests and frontend validation, uses Go 1.27.5, full-SHA action pins and job-scoped publish permissions.
- Historical upgrade tests restored (`tests/upgrade`): databases at migration states 22, 30, 38, 41, 44 and 46 (current main) upgrade to the branch head with legacy fiscal rows, journal balance and pragma integrity preserved, and the ported columns `sales_return_items.return_tax` and `purchase_return_items.landed_cost_reversed` present afterwards.

### Not yet implemented or not yet fully proven

- Cheque-to-open-item allocation is applied atomically when the cheque instrument is accepted/issued, matching the existing posting rules that transfer receivable/payable balances to cheque-control accounts. A bounced received cheque reverses both open-item allocations and any excess customer prepayment in the same transaction. Bank collection/settlement moves the cheque-control balance to the selected cash/bank account without allocating the invoice a second time. Regression tests cover partial allocation, excess prepayment, bounce reversal, paid-cheque settlement and detection of legacy cheques requiring reconciliation.
- Explicit invoice allocation selection in the cash UI is not implemented; backend oldest-first auto-allocation is the current default.
- Product detail and stock reports now separate sellable `loc-main`, quarantine `loc-quarantine`, scrap `loc-waste`, and physical totals; sales issue movements are explicitly written only against `loc-main`. The remaining defect is valuation: costing layers are product-scoped, not location-scoped, so quarantine/scrap value cannot yet be reconciled safely to sellable versus held versus written-off stock. Do not claim the full finding fixed until location-aware valuation and scrap write-off rules are implemented.
- Windows ACL behavior requires platform-specific verification; POSIX mode-bit tests do not prove Windows file confidentiality.
- Full restore/recovery acceptance on interrupted/corrupt DB images, physical barcode scanners and low-memory devices remains pending.
- Full P0 branch port, migration renumbering, branch conflict resolution and historical upgrade tests remain pending.
- Independent financial acceptance and real bank-statement reconciliation remain pending.

### Validation state

- CI run 51657251783 tested merge HEAD ded333b (PR head 3c049bfb), not the current branch HEAD. Desktop/Xvfb, Gitleaks and Linux package jobs passed. Go failed the gofmt gate on three files; those formatting differences have been corrected. UI E2E passed 47/48: the cheque-create flow exposed that the new customer/supplier cheque-prepayment event codes were absent from the closed events.EventType.IsValid registry. The three prepayment event constants, validation and allowed-effects declarations have now been added. The failed run evidence is at https://github.com/d3l4var/baaravar/actions/runs/51657251783. These corrections have not yet been validated by a CI run on the current HEAD; no green result is claimed.
- No production data has been migrated; no existing migration file has been rewritten.
- No merge or release has been performed.

The PR remains Draft. This is a staged remediation branch, not a release candidate.

## Audit refresh — 2026-12-25 (follow-up)

- Branch advanced with the location-aware valuation ADR and settings hardening ported from current main. Current commits include `e4082f3` (explicit editable system-key allowlist), `765c931` (regression coverage), `7577f83` (ADR-005), and `c49e380` (reconciliation-gate link). Re-read PR #11 before relying on this note for the exact latest HEAD.
- The two commits missing from the branch were `ae9d3be` and `3326887`, both the same settings guard fix (the second is a merge commit). Their effective change was ported as a focused code/test change; the branch remains graph-diverged and is not declared synchronized with main.
- Settings audit found the branch allowed changing any system setting other than `general/installation_id`. It now reads `is_system` and rejects all system keys outside the explicit approved list; regression coverage includes `general/currency` and an unknown future system key. CI for this new HEAD is pending/in progress; no test-pass claim is made yet.
- Costing call-site review confirms the location omission is systemic: sales issue and returns, purchase receipt and purchase returns, and stock adjustments call the product-scoped engine without location. The current stocktake snapshot and adjustment are also product-aggregate and force differences into `loc-main`.
- ADR-005 proposes the required product+location valuation contract and a fail-closed historical migration. It is not implemented. Do not add a default `loc-main` to historical valuation rows; that would misclassify quarantine/waste value.
- The financial reconciliation gate remains blocking. R01–R25, both costing methods, location-level valuation, historical upgrades, and restore acceptance remain unproven.


## Audit refresh — 2026-12-25 (migration ledger integrity)

- A second migration integrity defect was found during review of the upgrade runner: previously applied versions absent from the current migration directory were silently ignored; stored migration names were not compared with the current file name; malformed SQL migration filenames were skipped; duplicate version numbers were not rejected.
- The runner now fails closed for missing applied files, version/name reuse, malformed SQL migration names/versions, and duplicate versions. Regression tests cover deletion of an applied migration, renaming while retaining a version, and duplicate version files.
- Code commit: 9febb715ad524acb0e4dfb2cf583c9621d29fe80. Regression tests: 1973a49c841a464d9f862921e73bb7b76414fc53. Debug record: c663f72440f312fb117974d28678c2e7f4d41614.
- CI runs 51721836427 (code) and 51721853910 (tests) are still in progress at the time of this note. Earlier run 51720198940 on 765c931 completed successfully across Go/race, UI E2E, Xvfb, Linux package, and Gitleaks; that run does not include the new migrator hardening.
- The upgrade suite covers schema snapshots by migration-file count (22, 30, 38, 41, 44, 46) and validates a retained fiscal-period row, journal balance, SQLite integrity, selected ported columns, and fiscal-period startup. It does not yet prove historical subledger/value reconstruction or location-aware 1301 reconciliation.

## Gate closeout — 2026-12-25 (dual-method matrix + randomized location sequence)

- `tests/reconcile`: every R01–R25 scenario and the purchase-return tax test now run under
  both costing methods (`reconcileMethods` in `methods_test.go`); R22 asserts method-specific
  numbers (FIFO COGS 320 / returns 213+107, moving average COGS 330 / returns 220+110).
- R26 (`long_random_location_test.go`) adds a 60-step deterministic location-aware sequence per
  method: purchase with/without landed cost, credit sale, sales return in all three qualities,
  purchase return, customer receipt, main↔quarantine transfers and damage write-off, with the
  full invariant harness after every step and a final `1301 == main + quarantine` assertion.
- The earlier note that "R01–R25, both costing methods ... remain unproven" is superseded for
  those items: the matrix and randomized sequences are green on this branch. Still open: per-
  location stocktake (ADR-005 item 6, needs a quarantine write-off policy decision), historical
  upgrade fixtures for location-aware valuation, and independent restore/physical acceptance.
- Freshest local evidence: `go build ./...`, `go vet ./...`, `gofmt -l .` clean;
  `go test ./... -count=1` EXIT=0; fresh `migrate up` 68 files + `health-check` clean.

## Gate closeout — 2026-12-25 (location-aware stocktake, ADR-005 item 6)

- Migration 0073 rebuilds `stocktake_items` with `stock_location_id` and
  `UNIQUE(stocktake_id, product_id, stock_location_id)`; historical rows copy as `loc-main`.
- `internal/stocktake`: snapshot per (product, asset location) — every active product at
  `loc-main` plus products with non-zero quarantine stock — with a per-pair movement
  boundary; `SetCountAndUnitCostAt`/`SetUnitCostAt` (old signatures default to `loc-main`);
  `Post` posts each difference to its own location; Detail/List compute expected-at-count
  per location. API payload accepts `locationId`; UI stocktake table shows the location
  column and sends `locationId` per row.
- `internal/costing`: new `WriteOff` (shared implementation with `Issue`) allows damage/
  shrinkage from `loc-quarantine` (carrying value of that location → 5401) and rejects
  `loc-waste`; `Issue` still rejects quarantine so sales cannot consume it.
- `internal/stockadj`: validates the location is active and not `waste` for every adjustment;
  non-inbound adjustments use `WriteOff`.
- Evidence: `TestLocationScopedStocktake`, `TestStockAdjustmentLocationPolicy`
  (`tests/reconcile/location_stocktake_test.go`, both costing methods),
  `TestStocktakeLocationAwareAPI` (`internal/api/stocktake_location_test.go`).
- Remaining gate items: historical-upgrade fixtures carrying quarantine/waste history through
  the 0070 backfill, and physical acceptance (restore, USB scanner, low-spec device).
