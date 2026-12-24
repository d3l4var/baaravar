-- Track cheque-to-open-item allocations and classify any excess as a
-- customer/supplier prepayment instead of leaving an artificial open balance.
ALTER TABLE cheques ADD COLUMN allocated_amount INTEGER NOT NULL DEFAULT 0
    CHECK (allocated_amount >= 0);
ALTER TABLE cheques ADD COLUMN unallocated_amount INTEGER NOT NULL DEFAULT 0
    CHECK (unallocated_amount >= 0);

CREATE TABLE cheque_allocations (
    id TEXT PRIMARY KEY,
    cheque_id TEXT NOT NULL,
    allocation_type TEXT NOT NULL
        CHECK (allocation_type IN ('receivable', 'payable', 'customer_prepayment', 'supplier_prepayment')),
    receivable_id TEXT,
    payable_id TEXT,
    amount INTEGER NOT NULL CHECK (amount > 0),
    status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'reversed')),
    created_at INTEGER NOT NULL,
    FOREIGN KEY (cheque_id) REFERENCES cheques(id),
    FOREIGN KEY (receivable_id) REFERENCES receivables(id),
    FOREIGN KEY (payable_id) REFERENCES payables(id),
    CHECK (
        (allocation_type = 'receivable' AND receivable_id IS NOT NULL AND payable_id IS NULL) OR
        (allocation_type = 'payable' AND payable_id IS NOT NULL AND receivable_id IS NULL) OR
        (allocation_type IN ('customer_prepayment', 'supplier_prepayment') AND receivable_id IS NULL AND payable_id IS NULL)
    )
) STRICT;

CREATE INDEX idx_cheque_allocations_cheque ON cheque_allocations(cheque_id, status);
CREATE INDEX idx_cheque_allocations_receivable ON cheque_allocations(receivable_id) WHERE receivable_id IS NOT NULL;
CREATE INDEX idx_cheque_allocations_payable ON cheque_allocations(payable_id) WHERE payable_id IS NOT NULL;

INSERT INTO accounting_event_types (id, event_type_code, description, posting_rule_version, is_active, created_at)
VALUES
    ('aet-31', 'customer.cheque.prepayment', 'مازاد چک دریافتی مشتری', 1, 1, strftime('%s','now')*1000),
    ('aet-32', 'supplier.cheque.prepayment', 'مازاد چک پرداختی تأمین‌کننده', 1, 1, strftime('%s','now')*1000),
    ('aet-33', 'customer.cheque.prepayment.reversal', 'برگشت مازاد چک دریافتی مشتری', 1, 1, strftime('%s','now')*1000);

INSERT INTO posting_rules (id, event_type_code, version, effective_from, effective_until, is_active, created_at)
VALUES
    ('pr-cust-cheque-prepay-v1', 'customer.cheque.prepayment', 1, '2000-01-01', NULL, 1, strftime('%s','now')*1000),
    ('pr-sup-cheque-prepay-v1', 'supplier.cheque.prepayment', 1, '2000-01-01', NULL, 1, strftime('%s','now')*1000),
    ('pr-cust-cheque-prepay-reversal-v1', 'customer.cheque.prepayment.reversal', 1, '2000-01-01', NULL, 1, strftime('%s','now')*1000);

INSERT INTO posting_rule_lines (id, posting_rule_id, line_order, account_code, entry_type, amount_source, amount_factor, dimension_type, created_at)
VALUES
    ('prl-cchq-prepay-1', 'pr-cust-cheque-prepay-v1', 1, '1201', 'debit', 'event_amount', 100, 'contact', strftime('%s','now')*1000),
    ('prl-cchq-prepay-2', 'pr-cust-cheque-prepay-v1', 2, '2300', 'credit', 'event_amount', 100, 'contact', strftime('%s','now')*1000),
    ('prl-schq-prepay-1', 'pr-sup-cheque-prepay-v1', 1, '1401', 'debit', 'event_amount', 100, 'contact', strftime('%s','now')*1000),
    ('prl-schq-prepay-2', 'pr-sup-cheque-prepay-v1', 2, '2101', 'credit', 'event_amount', 100, 'contact', strftime('%s','now')*1000),
    ('prl-cchq-prepay-rev-1', 'pr-cust-cheque-prepay-reversal-v1', 1, '2300', 'debit', 'event_amount', 100, 'contact', strftime('%s','now')*1000),
    ('prl-cchq-prepay-rev-2', 'pr-cust-cheque-prepay-reversal-v1', 2, '1201', 'credit', 'event_amount', 100, 'contact', strftime('%s','now')*1000);
