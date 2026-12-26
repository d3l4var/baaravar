# Baaravar Design System v1

## Status
Foundational design specification for the UX audit branch. This is a product-wide contract for the prototype and the later React implementation; it is not evidence that every production component has already been migrated.

## Design objectives
- Fast, low-training workflows for a single-operator Iranian grocery / small-shop environment.
- Touch-first controls without sacrificing dense desktop workflows.
- One information architecture and one component geometry across all modules.
- Dark and light themes implemented through semantic tokens, not duplicated page styles.
- Clear hierarchy: operational actions first, financial context second, secondary detail on demand.
- Avoid decorative gradients, inconsistent card shapes, arbitrary colors, and nonfunctional affordances.

## Geometry tokens
Use a 4 px base spacing scale. Do not introduce one-off spacing values without a documented exception.

| Token | Value | Intended use |
|---|---:|---|
| space-1 | 4 px | icon-to-label micro gap |
| space-2 | 8 px | compact inline gap |
| space-3 | 12 px | control groups and grid gap |
| space-4 | 16 px | standard card padding |
| space-5 | 20 px | section separation |
| space-6 | 24 px | major page separation |
| control-height | 44 px | inputs, selects, buttons, tabs |
| control-height-large | 48 px | barcode / primary scan entry |
| radius-sm | 8 px | compact chips and nested controls |
| radius-md | 10 px | inputs, buttons, tabs |
| radius-lg | 14 px | cards and major panels |
| radius-xl | 16 px | large feature surfaces |

All controls in the same row must share a common baseline and height. Labels align to the inline-start edge of their control. Form columns use equal gaps and consistent label-to-control spacing. Buttons must not be taller or shorter than adjacent inputs except for the explicit large scan-entry variant.

## Responsive and touch rules
- Minimum interactive target: 44 × 44 CSS px. Increase to 48 px for primary high-frequency actions where space allows.
- Hover may preview navigation groups on pointer-capable desktop devices. Every destination and action must also remain available through click/tap and keyboard; hover must never be the only way to reach a function.
- Keep primary actions in predictable locations; destructive actions require explicit confirmation and visual separation.
- At the supported minimum width (1024 CSS px), reflow constrained multi-column forms deliberately and keep dense tables inside their own scrollable region rather than clipping columns. Viewports below 1024 px are out of scope.
- Avoid page-level horizontal overflow. Local horizontal scrolling is allowed only for genuinely tabular data.
- "No-scroll" is a goal for frequent point-of-sale tasks on supported desktop/tablet viewport sizes, not a promise for every screen height or every data state. Long lists and reports may scroll within their content region.

## Semantic color tokens

### Dark
| Role | Value |
|---|---|
| canvas | #101719 |
| surface-1 | #192326 |
| surface-2 | #222E30 |
| surface-3 | #2B393B |
| border | #39494B |
| text-primary | #EDF4F0 |
| text-secondary | #A7B5AF |
| accent | #9BCBB7 |
| accent-strong | #245B49 |
| danger | #E18B83 |
| warning | #E0BD79 |

### Light
| Role | Value |
|---|---|
| canvas | #F2F5F3 |
| surface-1 | #FFFFFF |
| surface-2 | #E8EEEA |
| surface-3 | #DCE6E0 |
| border | #CBD6CF |
| text-primary | #1C2B25 |
| text-secondary | #617269 |
| accent | #087F60 |
| accent-strong | #D9EEE5 |
| danger | #B64038 |
| warning | #91620B |

Status colors are semantic and must always be paired with text or an icon; never encode financial or inventory state by color alone. Validate text contrast against WCAG 2.2 AA for normal text and large text in both themes. Do not assume a token pairing passes without measuring it.

## Component contracts
- Button: primary, secondary, quiet, and destructive variants; consistent 44 px height, 10 px radius, visible keyboard focus, pressed/disabled/loading states.
- Text input / select: 44 px height, shared border, radius, typography, padding, error and helper-text slots.
- Barcode input: 48 px high, visually prominent, autofocus only in explicit scanning workflows; unknown or ambiguous barcode never silently adds the first search result.
- Tabs: same control height and typography as secondary controls; selected state uses both surface and border changes.
- Quantity stepper: 44 px touch targets; decrement at zero disabled; quantity and unit always visible.
- Card: shared surface, border, 14 px radius, 16 px padding; avoid nesting cards unless hierarchy requires it.
- Table: consistent row height, numeric alignment, tabular numerals, explicit empty/loading/error states.
- Dialog: clear title, concise consequence, explicit cancel and confirm; destructive confirmation is not a toast.
- Toast: transient confirmation only; never the sole record of a financial result or validation error.

## Layout and alignment
- Use a 12-column desktop grid with consistent gutters; use an 8-column grid for large landscape tablets and compact laptops (1024–1279 px). Phone layouts are not part of this product.
- Establish a shared page header pattern: title and contextual description on the inline-start; primary actions on the opposite side; preserve hierarchy at the 1024 px minimum supported width.
- Cards in a row align top edges and use consistent padding. KPI cards share label, value, and supporting-metadata positions.
- Form labels, controls, validation messages, and helper text follow a single vertical rhythm.
- Align monetary values to the inline-end and use tabular numerals. Always show the currency unit where ambiguity is possible.
- RTL is the default. Mixed LTR identifiers (barcode, SKU, invoice number, phone) must use isolated directionality so they do not disturb surrounding Persian layout.

## Theme behavior
The theme toggle changes semantic token values only. It must not change component geometry, information hierarchy, spacing, typography, or interaction behavior. The selected theme is persisted under `baaravar:theme` in local storage when storage is available. The HTML bootstrap applies the saved theme before the first paint to avoid a flash of the default theme; React remains the source of truth after mount.

## Module-specific application
- Dashboard: alert-first hierarchy, restrained KPIs, actionable exceptions; avoid vanity metrics.
- POS: scan/search, selected product, cart, totals and settlement form a stable working layout. Ambiguous product matching requires explicit choice.
- Purchases: supplier/document header, line items, discounts, freight allocation and review before posting.
- Products: searchable catalog plus a dedicated product record with barcodes, units, pricing, valuation, stock movement, supplier and reorder contact.
- Invoices: filters, document status, source links and safe view/print actions.
- Contacts: balance and ledger traceability, with customer/supplier role visible.
- Cash/bank: account balances, dated movements and explicit transfer source/destination.
- Expenses: category, payment account, counterparty, attachment and accounting effect preview.
- Cheques: receivable/payable separation, maturity, status and action history.
- Stocktake: count session, scan workflow, discrepancy review and separate approval before adjustment.
- Reports: period and basis selectors, drill-down to source documents, export status.
- Settings: grouped configuration, fiscal-year safeguards, tax, barcode/printing, backups and optional modules.

## Acceptance checklist
1. All controls on a shared form row have identical heights and aligned baselines.
2. Inputs, selects, buttons, tabs and steppers use the approved radius and spacing tokens.
3. No arbitrary per-page colors for common semantic roles.
4. Dark and light themes preserve the same layout and component dimensions.
5. Text contrast meets WCAG 2.2 AA in both themes, verified by automated and manual checks.
6. Keyboard focus is visible; touch targets are at least 44 × 44 px.
7. Hover is progressive disclosure only; the same navigation is available through click/tap and keyboard, with visible focus. Error, empty, loading, disabled and destructive states are defined.
8. RTL text and embedded LTR identifiers render without bidi layout defects.
9. POS scan, ambiguous search, cart clearing, quantity editing and settlement are covered by interaction tests.
10. Responsive screenshots are reviewed at 1366×768, 1280×720, 1024×768 and 1024×600; visual regression diffs are reviewed rather than blindly accepted.

## Implementation sequence
1. Tokens and theme provider.
2. Shared primitives: Button, Input, Select, Tabs, Card, Badge, Table, Dialog, Toast.
3. Shared page shell and responsive grid.
4. POS and purchase workflows.
5. Catalog/product record and inventory workflows.
6. Finance, contacts, cheques and reports.
7. Settings and optional-module surfaces.
8. Visual regression, accessibility, touch and end-to-end verification.

## Scope boundary
This design system changes presentation and interaction contracts only. It does not authorize changes to accounting postings, tax calculations, inventory valuation, document finalization, or migration behavior. Those remain governed by their domain contracts and tests.


## Visual Redesign v2 — Premium dark, task-led workspace

### Design thesis

Baaravar is an operational instrument for a shop owner, not a generic admin template. The interface should feel calm, deliberate and dependable during long daily sessions. Its visual identity uses a near-black graphite canvas, mineral/forest surfaces and a restrained warm-mint accent. Avoid the familiar dashboard-template look: no wall of identical cards, no ornamental gradients, no oversized empty hero panels, and no decorative charts without a decision attached.

The design language is based on three visual layers:
1. **Workspace canvas:** deep graphite, visually quiet and broad.
2. **Work surfaces:** elevated panels with subtle borders, not heavy shadows.
3. **Action surfaces:** high-contrast accent only for the next meaningful action.

A warm mineral accent communicates progress and confirmation without turning the whole product green. Amber is reserved for attention and upcoming obligations; red is reserved for actual errors, overdue items and destructive operations. Profit/loss and debit/credit must always be accompanied by explicit labels and signs.

### Global shell

- The top bar is a compact command/navigation rail, not a row of twelve peer tabs.
- Primary groups: Desk; Operations (Sales, Purchases, Invoices); Inventory (Products, Stocktake); Finance (Cash & Bank, Contacts, Expenses, Cheques); Analysis (Reports); Management (Settings).
- The current group and current destination must both be explicit. A selected group expands inline inside the navigation rail: mouse hover previews it; click/tap or keyboard activation pins it until destination selection, close, Escape or an outside click. Do not use a floating dropdown.
- Keep the shop identity and Jalali date/time in the masthead. The selected financial period belongs near reports and financial views, not as decorative global chrome unless it is a real global filter.
- Do not add a search box until it is wired to real product/invoice/contact search. A visual affordance that does nothing is prohibited.
- Main content width is fluid up to 1600px. Dense tables own their horizontal overflow; the application viewport must not.
- Minimum supported width remains 1024 CSS px. Do not spend implementation effort on phone-specific navigation or promise mobile support.

### Distinctive visual patterns

- **Operational ledger:** tables use a clear header band, tabular numerals, restrained row separators and a visible selected-row state. Avoid enclosing every row in a card.
- **Financial summary strip:** related totals share one aligned baseline and unit; the primary balance receives typographic emphasis, not a giant colored tile.
- **Action dock:** high-frequency commit actions stay in a stable location inside the work panel. This is especially important in POS and purchase entry.
- **Exception-first list:** shortages, overdue cheques, negative balances and failed imports surface as a short prioritized queue with a direct resolution action.
- **Progressive disclosure:** secondary metadata, audit details and historical breakdowns open in a detail panel or tab; do not crowd the primary workflow.
- **Touch geometry:** 44px minimum interactive targets; 48px for scanner entry and primary POS actions. Keep 8px minimum separation between adjacent high-frequency actions.
- **Contrast contract:** normal text and interactive labels target WCAG 2.2 AA (4.5:1); large text and non-text focus indicators must meet their applicable contrast requirements. Primary button foreground is theme-aware (`--on-brand`) rather than hard-coded, so the light theme remains legible on its darker green accent.
- **Responsive navigation:** grouped menus must remain fully visible and keyboard-operable at 1024px and wider. Expanded destinations are horizontal cards inside the navigation rail, not a floating dropdown; on narrower layouts they may wrap within the panel without creating page-level horizontal overflow.

### Module-specific composition and interaction contract

| Module | Signature composition | Primary action | Secondary information |
|---|---|---|---|
| Dashboard | Editorial overview: compact financial strip + exception queue + activity ledger | New sale | Trend and recent document details |
| Sales / POS | Split workbench: searchable scan lane + editable basket + fixed settlement dock | Complete sale | Customer balance, item margin, tax breakdown |
| Purchases | Supplier context rail + receiving basket + landed-cost settlement | Post purchase | Tax allocation, supplier balance, inventory impact |
| Products | Search-first catalogue with compact table/list and a contextual product dossier | Add product / scan barcode | Price history, margin, movements, supplier contact |
| Stocktake | Count session board with scan queue and variance review | Save count / approve adjustment | Previous counts and audit trail |
| Invoices | Document register with status filters and a side detail inspector | Open / print / return | Payment allocation, source documents, audit events |
| Contacts | Counterparty register with balance-first identity and transaction timeline | Receive / pay | Credit ceiling, contact details, aging |
| Cash & Bank | Account switcher + balance reconciliation + transaction ledger | Receive / pay / transfer | Reconciliation differences and linked documents |
| Expenses | Quick-entry form paired with a categorized expense ledger | Record expense | Period impact and account source |
| Cheques | Due-date queue separated into incoming/outgoing with lifecycle states | Register / settle / return | Bank, counterparty and source invoice |
| Reports | Report launcher organized by decision domain, then focused report workspace | Run report | Drill-down, export and calculation notes |
| Settings | Grouped configuration sections with a clear setup state and impact previews | Save setting / backup | Advanced options and diagnostics |

### Module-specific design rules

#### Dashboard
- Use a single strong page heading and a compact period selector.
- First row: sales, gross profit, cash/bank position and inventory value. Keep stock alerts and due cheques in an exception queue immediately below.
- Recent activity is a ledger, not a decorative feed; each row opens its source document.
- Do not imply net profit when only gross margin is available. Label the accounting basis and period.

#### Sales / POS
- Give the barcode/search lane the strongest visual affordance; scanner readiness is a status, not an animation.
- Basket rows are dense but touch-editable. Quantity and price are inline; destructive remove is separated from quantity controls.
- Settlement dock stays visible within the POS work area and shows subtotal, discounts, tax, paid amount, remaining amount and payment method.
- Cash, card, mixed and credit flows expose only relevant fields. Credit requires a selected customer.
- Unknown or ambiguous barcode never inserts an arbitrary item. Preserve the entered code and show explicit candidates.
- On the supported 1024px width, adapt to stacked columns inside the viewport; do not hide the finalization action below a page scroll.

#### Purchases
- The supplier and document metadata are a compact context header.
- Product receiving uses the same scan interaction as POS but highlights purchase quantity, purchase unit cost and unit conversion.
- Discount, tax and landed cost are a distinct cost-composition panel; explain which amounts affect inventory valuation and which are payable.
- Final action states the effect: post inventory and supplier payable. Do not use a generic “Save” label for a financial commit.

#### Products and stock
- Catalogue is search-first with fast filters for low stock, inactive and category.
- Product dossier uses tabs: Overview, Barcodes & units, Pricing & costing, Stock, Movements & profitability.
- The overview should show on-hand quantity, reorder threshold, selling price, cost basis and last movement.
- Supplier/marketer phone is only shown when explicitly recorded and linked to that SKU. Never fabricate a contact.
- Deactivation is the normal lifecycle action; physical deletion is exceptional and must be blocked when referenced by financial documents.

#### Stocktake
- Separate counting from adjustment posting. A saved count session is not an inventory mutation.
- Variance review displays system quantity, counted quantity and delta together; approval is an explicit second step.
- Make scan progress and uncounted items visible without requiring the operator to navigate away.

#### Invoices
- Treat the invoice register as an operational ledger with type, number, date, counterparty, total, paid and remaining balance.
- Status and action depend on document lifecycle. Return, void and correction must not appear as interchangeable actions.
- The detail inspector links payment, inventory movement and journal/source records where supported.

#### Contacts
- Balance is the key first-line datum, but show “بدهکار/بستانکار” text and signed amount, never color alone.
- Profile includes role, contact methods, balance, recent documents and aging/settlement context.
- Receive/pay from a profile preselects the counterparty without silently choosing the cash account.

#### Cash & bank
- Account cards are compact selectors, not KPI tiles. Selecting an account filters the ledger and reconciliation context.
- Receive, pay and transfer are separate actions with explicit direction and source/destination.
- Reconciliation distinguishes book balance, counted/bank statement balance and difference.

#### Expenses
- The quick form prioritizes date, category, amount, account and description; advanced allocation/attachment is secondary.
- The ledger groups by period/category and links each row to its financial source.
- Do not treat transfers as expenses or income.

#### Cheques
- Incoming and outgoing cheques are distinct queues. Due date and lifecycle status drive the hierarchy.
- Actions are constrained by valid state transitions; never show a generic “settle” action for a cheque in an incompatible state.
- Near-due items appear in dashboard exceptions with a direct route to the cheque record.

#### Reports
- Start with decision-oriented groups: Sales & Margin, Financial Position, Inventory, Counterparties, Cash Flow.
- Each report has a compact filter bar, a summary strip, optional lightweight visualization and a drillable ledger.
- Display date range, currency unit, calculation basis and generation timestamp.
- Charts must not replace the exact values or the underlying records.

#### Settings and backup
- Group settings by Store, Fiscal & Accounting, Tax, Barcode & Printing, Interface & Accessibility, Backup & Recovery.
- Explain the effect of accounting settings before saving.
- Backup creation and restore are separate workflows. Restore requires explicit confirmation, integrity verification and a clear completion report.

### Quality gates for visual acceptance

1. Inspect every module at 1366×768, 1280×720, 1024×768 and 1024×600 with realistic data density.
2. No page-level horizontal overflow; tables may scroll only inside their own region.
3. Every primary action is reachable by touch and keyboard; desktop hover is an enhancement, never the only access path.
4. Verify WCAG 2.2 AA contrast in dark and light themes with measured values, not visual intuition.
5. Check Persian labels, long product names, large monetary values, zero/negative balances and empty/error/loading states.
6. Verify all financial totals still come from the same authoritative API calculations. Styling must not duplicate business calculations.
7. Do not merge the visual redesign until build, Go tests, E2E and the 57 existing UI scenarios pass on the final commit SHA.


## V2 implementation progress — 2026-12-26

This section distinguishes implemented frontend composition from the broader module design contract above.

### Implemented in the current draft branch

- **Application shell:** grouped top navigation, explicit active destination, theme switch and shared visual tokens.
- **Dashboard:** compact four-metric financial overview, clearer report/exception hierarchy and horizontally contained data tables.
- **Sales / POS:** scan-first entry lane, distinct basket surface, selected-row treatment and a separated settlement grid. Existing barcode hook, keyboard shortcuts, pending-sale recovery and idempotency payload flow are preserved.
- **Products:** clearer product creation form, stock overview, catalogue cards and contextual product dossier; stock cardex remains a separate detail surface.
- **Purchases:** supplier-aware receiving surface, spreadsheet import disclosure, receiving basket and distinct landed-cost/payment settlement area.
- **Invoices:** dedicated page scope for document list, expanded document details and print area.
- **Stocktake:** clearer separation of count sheets, variance review and transfer workflow.
- **Contacts:** consistent contact-list and edit/create form hierarchy.
- **Cash & Bank:** improved grouping for receipt/payment, transfer/POS settlement and bank reconciliation panels.
- **Expenses:** more distinct entry and history surfaces.
- **Cheques:** improved table readability and touch target sizing.
- **Reports:** consistent financial-table hierarchy and emphasis for totals/balances.
- **Settings:** consistent grouped controls and touch target sizing.

### Remaining design and verification work

The current pass applies shared hierarchy and component styling to all twelve major page areas. It is not yet a completed high-fidelity redesign: detailed visual review of each page's real data density, empty/loading/error states, keyboard navigation, and exact tablet/desktop fit is still required.

### Verification gates

- TypeScript/Vite production build.
- Existing Playwright browser suite at the supported desktop/tablet widths (minimum 1024 CSS px).
- Go tests and desktop packaging smoke tests, to detect accidental cross-layer regressions.
- Manual visual review of 1024px, 1280px and 1440px viewports, including open navigation menus, dense tables, empty/loading/error states and long Persian labels.
- POS regression review: scanner input focus, keyboard shortcuts, cart editing, settlement fields, pending submission recovery and duplicate-submit protection.
- Confirm no accounting API, posting, tax, inventory valuation, persistence or migration code changed in this UI-only PR.
