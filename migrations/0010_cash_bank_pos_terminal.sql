-- ============================================================
-- Migration 0010: صندوق، بانک، کارت‌خوان و مغایرت‌گیری
-- ============================================================
-- FIX BUG-001: BOOLEAN → INTEGER
-- ============================================================

CREATE TABLE cash_accounts (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    account_type TEXT NOT NULL
        CHECK (account_type IN ('cash', 'pos', 'bank')),
    linked_account_id TEXT NOT NULL,
    account_code TEXT NOT NULL,
    is_active INTEGER NOT NULL DEFAULT 1,
    current_balance INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    FOREIGN KEY (linked_account_id) REFERENCES accounts(id)
) STRICT;

CREATE TABLE bank_accounts (
    id TEXT PRIMARY KEY,
    cash_account_id TEXT NOT NULL,
    bank_name TEXT NOT NULL,
    account_number TEXT NOT NULL,
    card_number TEXT,
    iban TEXT,
    branch TEXT,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (cash_account_id) REFERENCES cash_accounts(id)
) STRICT;

CREATE TABLE cash_transactions (
    id TEXT PRIMARY KEY,
    business_event_id TEXT NOT NULL,
    cash_account_id TEXT NOT NULL,
    transaction_type TEXT NOT NULL
        CHECK (transaction_type IN ('receipt', 'payment', 'transfer_in', 'transfer_out', 'pos_settlement')),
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

CREATE TABLE cash_transaction_allocations (
    id TEXT PRIMARY KEY,
    cash_transaction_id TEXT NOT NULL,
    target_document_id TEXT NOT NULL,
    target_document_type TEXT NOT NULL
        CHECK (target_document_type IN ('sale', 'purchase', 'receivable', 'payable')),
    allocated_amount INTEGER NOT NULL,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (cash_transaction_id) REFERENCES cash_transactions(id),
    CHECK (allocated_amount > 0)
) STRICT;

CREATE TABLE bank_statement_imports (
    id TEXT PRIMARY KEY,
    bank_account_id TEXT NOT NULL,
    import_date TEXT NOT NULL,
    period_from TEXT NOT NULL,
    period_to TEXT NOT NULL,
    records_count INTEGER NOT NULL DEFAULT 0,
    raw_data TEXT,
    imported_at INTEGER NOT NULL,
    FOREIGN KEY (bank_account_id) REFERENCES bank_accounts(id)
) STRICT;

CREATE TABLE bank_reconciliations (
    id TEXT PRIMARY KEY,
    bank_account_id TEXT NOT NULL,
    period TEXT NOT NULL,
    bank_balance INTEGER NOT NULL,
    book_balance INTEGER NOT NULL,
    difference INTEGER NOT NULL DEFAULT 0,
    matched_count INTEGER NOT NULL DEFAULT 0,
    unmatched_count INTEGER NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'matched', 'partial', 'resolved')),
    reconciled_at INTEGER,
    FOREIGN KEY (bank_account_id) REFERENCES bank_accounts(id)
) STRICT;

CREATE INDEX idx_cash_accounts_type ON cash_accounts(account_type);
CREATE INDEX idx_cash_accounts_active ON cash_accounts(is_active);
CREATE INDEX idx_cash_transactions_account ON cash_transactions(cash_account_id);
CREATE INDEX idx_cash_transactions_event ON cash_transactions(business_event_id);
CREATE INDEX idx_cash_transactions_date ON cash_transactions(transaction_date);
CREATE INDEX idx_cash_transactions_type ON cash_transactions(transaction_type);
CREATE INDEX idx_cash_txn_alloc_txn ON cash_transaction_allocations(cash_transaction_id);
CREATE INDEX idx_cash_txn_alloc_target ON cash_transaction_allocations(target_document_id);
CREATE INDEX idx_bank_recons_account ON bank_reconciliations(bank_account_id, period);

INSERT INTO cash_accounts (id, name, account_type, linked_account_id, account_code, is_active, current_balance, created_at, updated_at)
VALUES ('ca-cash-main', 'صندوق فروش', 'cash', 'acc-1101', '1101', 1, 0, strftime('%s','now')*1000, strftime('%s','now')*1000);

INSERT INTO cash_accounts (id, name, account_type, linked_account_id, account_code, is_active, current_balance, created_at, updated_at)
VALUES ('ca-pos-main', 'کارت‌خوان', 'pos', 'acc-1103', '1103', 1, 0, strftime('%s','now')*1000, strftime('%s','now')*1000);

INSERT INTO schema_migrations (version, name, applied_at, checksum)
VALUES (10, 'cash_bank_pos_terminal', strftime('%s', 'now') * 1000, '0010_checksum_placeholder');
