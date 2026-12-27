-- ============================================================
-- Migration 0076: backdate posting rules that blocked pre-2026 documents
-- ============================================================
-- Several posting rules were seeded with effective_from = '2026-01-01'
-- (migrations 0013, 0014, 0015, 0019, 0020, 0022). Rule lookup requires
-- effective_from <= financial_date, so any document dated before
-- 2026-01-01 failed with «برای این رویداد قاعده ثبت فعالی تعریف نشده است»
-- (e.g. sale.posted, sale.cost_posted, sale.credit_posted,
-- sale.cash_received, sale.return_cost, expense.recorded, cash.received,
-- cash.paid, cash.transfer, customer/supplier.prepayment, pos.settlement,
-- stock.adjusted, inventory.revalued, sale.reversed, purchase.cash_paid).
-- A fiscal year such as 1404 (2025-03-21 .. 2026-03-20) was therefore only
-- usable for its last two months. Later rules (migrations 0035-0043) were
-- already seeded with effective_from = '2000-01-01'; align the older ones
-- so every Jalali year is fully postable. Rules that have a newer version
-- (purchase.posted v2, purchase.returned v2, sale.returned v2,
-- sale.returned_credit v2) keep resolving to the higher version because
-- lookup orders by version DESC.
-- ============================================================

UPDATE posting_rules
   SET effective_from = '2000-01-01'
 WHERE effective_from = '2026-01-01'
   AND is_active = 1;
