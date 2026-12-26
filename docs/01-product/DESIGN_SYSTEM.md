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
- Do not rely on hover for any action or information.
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
The theme toggle changes semantic token values only. It must not change component geometry, information hierarchy, spacing, typography, or interaction behavior. Theme preference persistence belongs to the application settings layer; this standalone prototype toggle is intentionally ephemeral.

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
7. No hover-only affordances; error, empty, loading, disabled and destructive states are defined.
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
