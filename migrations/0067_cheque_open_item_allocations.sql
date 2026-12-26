-- Track cheque-to-open-item allocations and classify any excess as a
-- customer/supplier prepayment instead of leaving an artificial open balance.
ALTER TABLE cheques ADD COLUMN allocated_amount INTEGER NOT NULL DEFAULT 0
    CHECK (allocated_amount >= 0);
ALTER TABLE cheques ADD COLUMN unallocated_amount INTEGER NOT NULL DEFAULT 0
    CHECK (unallocated_amount >= 0);
ALTER TABLE cheques ADD COLUMN allocation_state TEXT NOT NULL DEFAULT 'legacy_unreconciled'
    CHECK (allocation_state IN ('legacy_unreconciled', 'allocated', 'reversed'));

CREATE TRIGGER trg_cheques_allocation_totals_validate
BEFORE UPDATE OF allocated_amount, unallocated_amount, allocation_state ON cheques
WHEN (NEW.allocation_state = 'allocated' AND NEW.allocated_amount + NEW.unallocated_amount <> NEW.amount)
  OR (NEW.allocation_state = 'reversed' AND (NEW.status <> 'bounced' OR NEW.allocated_amount <> 0 OR NEW.unallocated_amount <> 0))
BEGIN
    SELECT RAISE(ABORT, 'cheque allocation totals must equal cheque amount');
END;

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
    ('aet-cheque-customer-prepayment', 'customer.cheque.prepayment', 'مازاد چک دریافتی مشتری', 1, 1, strftime('%s','now')*1000),
    ('aet-cheque-supplier-prepayment', 'supplier.cheque.prepayment', 'مازاد چک پرداختی تأمین‌کننده', 1, 1, strftime('%s','now')*1000),
    ('aet-cheque-customer-prepayment-reversal', 'customer.cheque.prepayment.reversal', 'برگشت مازاد چک دریافتی مشتری', 1, 1, strftime('%s','now')*1000);

INSERT INTO posting_rules (id, event_type_code, version, effective_from, effective_until, is_active, created_at)
VALUES
    ('pr-cheque-customer-prepayment-v1', 'customer.cheque.prepayment', 1, '2000-01-01', NULL, 1, strftime('%s','now')*1000),
    ('pr-cheque-supplier-prepayment-v1', 'supplier.cheque.prepayment', 1, '2000-01-01', NULL, 1, strftime('%s','now')*1000),
    ('pr-cheque-customer-prepayment-reversal-v1', 'customer.cheque.prepayment.reversal', 1, '2000-01-01', NULL, 1, strftime('%s','now')*1000);

INSERT INTO posting_rule_lines (id, posting_rule_id, line_order, account_code, entry_type, amount_source, amount_factor, dimension_type, created_at)
VALUES
    ('prl-cheque-customer-prepayment-1', 'pr-cheque-customer-prepayment-v1', 1, '1201', 'debit', 'event_amount', 100, 'contact', strftime('%s','now')*1000),
    ('prl-cheque-customer-prepayment-2', 'pr-cheque-customer-prepayment-v1', 2, '2300', 'credit', 'event_amount', 100, 'contact', strftime('%s','now')*1000),
    ('prl-cheque-supplier-prepayment-1', 'pr-cheque-supplier-prepayment-v1', 1, '1401', 'debit', 'event_amount', 100, 'contact', strftime('%s','now')*1000),
    ('prl-cheque-supplier-prepayment-2', 'pr-cheque-supplier-prepayment-v1', 2, '2101', 'credit', 'event_amount', 100, 'contact', strftime('%s','now')*1000),
    ('prl-cheque-customer-prepayment-reversal-1', 'pr-cheque-customer-prepayment-reversal-v1', 1, '2300', 'debit', 'event_amount', 100, 'contact', strftime('%s','now')*1000),
    ('prl-cheque-customer-prepayment-reversal-2', 'pr-cheque-customer-prepayment-reversal-v1', 2, '1201', 'credit', 'event_amount', 100, 'contact', strftime('%s','now')*1000);
