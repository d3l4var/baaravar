-- ============================================================
-- Migration 0044: افزودن نوع تراکنش «adjustment» به صندوق
-- ============================================================
-- SQLite برای تغییر CHECK نیاز به بازسازی جدول دارد. داده‌ها عیناً منتقل
-- می‌شوند و ایندکس‌ها و تریگرهای تغییرناپذیری دوباره ساخته می‌شوند.
-- ============================================================

-- تریگرهای جدول‌های وابسته باید موقتاً حذف شوند (به cash_transactions ارجاع دارند)
DROP TRIGGER IF EXISTS trg_recv_alloc_check_transaction;
DROP TRIGGER IF EXISTS trg_payb_alloc_check_transaction;

CREATE TABLE cash_transactions_new (
    id TEXT PRIMARY KEY,
    business_event_id TEXT NOT NULL,
    cash_account_id TEXT NOT NULL,
    transaction_type TEXT NOT NULL
        CHECK (transaction_type IN ('receipt', 'payment', 'transfer_in', 'transfer_out', 'pos_settlement', 'adjustment')),
    amount INTEGER NOT NULL,
    transaction_date TEXT NOT NULL,
    fiscal_period_id TEXT NOT NULL,
    counterparty_contact_id TEXT,
    description TEXT,
    status TEXT NOT NULL DEFAULT 'posted'
        CHECK (status IN ('draft', 'posted', 'reversed')),
    reversed_by TEXT,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (business_event_id) REFERENCES business_events(id),
    FOREIGN KEY (cash_account_id) REFERENCES cash_accounts(id),
    FOREIGN KEY (fiscal_period_id) REFERENCES fiscal_periods(id),
    FOREIGN KEY (counterparty_contact_id) REFERENCES contacts(id),
    CHECK (amount > 0)
) STRICT;

INSERT INTO cash_transactions_new
 (id, business_event_id, cash_account_id, transaction_type, amount, transaction_date,
  fiscal_period_id, counterparty_contact_id, description, status, reversed_by, created_at)
SELECT id, business_event_id, cash_account_id, transaction_type, amount, transaction_date,
       fiscal_period_id, counterparty_contact_id, description, status, reversed_by, created_at
  FROM cash_transactions;

DROP TABLE cash_transactions;

ALTER TABLE cash_transactions_new RENAME TO cash_transactions;

CREATE INDEX idx_cash_transactions_account ON cash_transactions(cash_account_id);
CREATE INDEX idx_cash_transactions_event ON cash_transactions(business_event_id);
CREATE INDEX idx_cash_transactions_date ON cash_transactions(transaction_date);
CREATE INDEX idx_cash_transactions_type ON cash_transactions(transaction_type);

CREATE TRIGGER trg_cash_transactions_no_update
BEFORE UPDATE ON cash_transactions
FOR EACH ROW
WHEN OLD.status = 'posted'
BEGIN
    SELECT RAISE(ABORT, 'posted cash transaction is immutable');
END;

CREATE TRIGGER trg_cash_transactions_no_delete
BEFORE DELETE ON cash_transactions
FOR EACH ROW
WHEN OLD.status = 'posted'
BEGIN
    SELECT RAISE(ABORT, 'posted cash transaction cannot be deleted');
END;

CREATE TRIGGER trg_recv_alloc_check_transaction
BEFORE INSERT ON receivable_allocations
FOR EACH ROW
BEGIN
    SELECT CASE
        WHEN (SELECT amount FROM cash_transactions WHERE id = NEW.cash_transaction_id)
             < (SELECT COALESCE(SUM(allocated_amount), 0) + NEW.allocated_amount
                FROM receivable_allocations
                WHERE cash_transaction_id = NEW.cash_transaction_id)
        THEN RAISE(ABORT, 'allocation exceeds transaction amount')
    END;
END;

CREATE TRIGGER trg_payb_alloc_check_transaction
BEFORE INSERT ON payable_allocations
FOR EACH ROW
BEGIN
    SELECT CASE
        WHEN (SELECT amount FROM cash_transactions WHERE id = NEW.cash_transaction_id)
             < (SELECT COALESCE(SUM(allocated_amount), 0) + NEW.allocated_amount
                FROM payable_allocations
                WHERE cash_transaction_id = NEW.cash_transaction_id)
        THEN RAISE(ABORT, 'allocation exceeds transaction amount')
    END;
END;
