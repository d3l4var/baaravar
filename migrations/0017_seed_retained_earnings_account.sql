-- ============================================================
-- Migration 0017: حساب سود و زیان انباشته (مقصد سند اختتامیه)
-- ============================================================
-- سند اختتامیه، مانده حساب‌های درآمد و هزینه دوره را بسته و خالص نتیجه را
-- به این حساب منتقل می‌کند (ACCOUNTING_RULES §10).
-- ============================================================

INSERT INTO accounts (id, code, name, parent_id, level, nature, account_type,
                     is_control, is_system, requires_contact, requires_product,
                     is_active, effective_from, version, created_at, updated_at)
VALUES ('acc-3002', '3002', 'سود و زیان انباشته', 'acc-3000', 2, 'credit', 'equity',
        0, 1, 0, 0, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000);
