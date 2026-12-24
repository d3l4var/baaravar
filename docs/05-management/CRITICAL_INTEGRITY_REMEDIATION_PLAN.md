# Critical Integrity Remediation Plan

Status: active audit and remediation
Base: `main` at `3569c2518197d3ea0fb5a8c6886266342dc039ab`
Working branch: `fix/critical-integrity-remediation`
Last reviewed: 2026-12-24

## Scope and rules

This plan tracks the 21 numbered findings supplied for the Baaravar repository. Finding 13 duplicates finding 12 (live stocktake double-counting) and is tracked as the same defect, not as a separate implementation.

The audit distinguishes:
- **main**: behavior currently present in the default branch.
- **P0 branch**: code found in `fix/p0-financial-integrity`; its changes are not part of main and are not treated as shipped.
- **Verified**: supported by inspected source. **Claimed** means the P0 PR description or tests claim coverage but the behavior still requires independent regression validation.

No production data, migration history, or main branch is to be rewritten. All remediation is developed on this branch and proposed through a Draft PR. Do not merge without owner approval and green CI plus upgrade/restore acceptance.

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

This remediation branch now reserves `0047_stocktake_count_timestamp.sql`. During the eventual port, keep main's 0045/0046 and this 0047 unchanged; renumber the 16 P0 migrations, preserving their internal order, to 0048–0063. New partner-retention work must then use a subsequent forward migration.

Do not rename or edit migrations already applied in users' databases. The safe integration plan is to preserve main's 0045/0046 and this branch's 0047, assign sequential IDs 0048–0063 to the 16 P0 migrations, update only not-yet-released migration references/tests/docs, and verify upgrades from every supported historical migration state. Before choosing final IDs, inspect schema_migrations/checksum semantics and all hard-coded migration-version references. The partner snapshot migration's retention fix must be a new forward migration, never an edit to 0046.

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

This branch is based on current main and now contains an initial set of executable remediations:
- Cash no-op update/unchanged-balance paths explicitly roll back before querying outside the transaction; single-connection regression tests added.
- Sales return validation aggregates duplicate sale-line IDs before any return effects; regression test covers 6 + 5 returned against 10 sold.
- Stocktake records the stock-movement rowid boundary at snapshot and physical-count entry; posting adjusts only the discrepancy at count time, preserving movements after the count. Migration 0047 and a live-sale regression test added. Legacy drafts with untracked count changes are blocked for recount rather than guessed.
- Backup scheduler recovers its last successful timestamp from validated backup files instead of resetting the interval on launch; regression tests added.
- CLI/API/desktop manual and automatic backup paths are aligned beside the database; explicit `--output` no longer prunes unrelated database files.
- Debian service now runs as an unprivileged `baaravar` user from `/usr/share/baaravar`, with a private state directory and restart backoff.
- Local HTTP API now rejects hostile Host/Origin and non-JSON mutation requests. Non-loopback binding requires a 32-character token, TLS certificate/key and explicit public Host; network requests are rate-limited. Desktop embedded handler remains outside this guard.
- Release workflow now gates packaging on Go vet/race tests and frontend validation, uses Go 1.27.5, pins the actions used by the workflow to full SHAs, and publishes through the GitHub CLI with write permission scoped only to the publish job.

Validation state:
- CI run 51644803159 was queued for the PR head at the time of this update. No passing result is claimed until all jobs complete.
- No production data has been migrated; no existing migration has been edited.
- No merge or release has been performed.

Still requiring implementation or port/verification:
- Sales/purchase/return/cheque cash-subledger movements and payment-channel selection; the main cash/GL mismatch is not yet resolved by the changes above.
- End-to-end open-item settlement through cheque collection/bounce and UI allocations.
- Sellable warehouse eligibility, supplier return invoice-price correctness, tax-inclusive purchase payment validation, P&L account 4901 and inactive-account history.
- Partner snapshot retention/cleanup and quota controls.
- Network/file permission audit across SQLite DB, WAL/SHM, backups and restore staging.
- Migration 0040 crash-safe rebuild semantics and recovery tests.
- Full restore corruption/atomicity acceptance and physical .deb/device/barcode acceptance.
- Full P0 branch port, migration renumbering and all historical upgrade tests.

The PR remains Draft. This is a staged remediation branch, not a release candidate.
