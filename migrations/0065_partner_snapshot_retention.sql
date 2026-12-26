-- Controlled retention cleanup for immutable partner snapshots.
-- Snapshot rows remain immutable to normal application paths. Only the
-- retention worker may delete a snapshot after writing an authorization row.
CREATE TABLE IF NOT EXISTS partner_snapshot_purge_authorizations (
    snapshot_id TEXT PRIMARY KEY,
    authorized_at INTEGER NOT NULL,
    reason TEXT NOT NULL CHECK (reason = 'expired_retention')
) STRICT;

DROP TRIGGER IF EXISTS trg_partner_snapshots_no_delete;
CREATE TRIGGER trg_partner_snapshots_no_delete
BEFORE DELETE ON partner_snapshots
WHEN NOT EXISTS (
    SELECT 1 FROM partner_snapshot_purge_authorizations
     WHERE snapshot_id = OLD.id AND reason = 'expired_retention'
)
BEGIN
    SELECT RAISE(ABORT, 'partner snapshot deletion requires retention authorization');
END;

DROP TRIGGER IF EXISTS trg_partner_snapshot_items_no_delete;
CREATE TRIGGER trg_partner_snapshot_items_no_delete
BEFORE DELETE ON partner_snapshot_items
WHEN NOT EXISTS (
    SELECT 1 FROM partner_snapshot_purge_authorizations
     WHERE snapshot_id = OLD.snapshot_id AND reason = 'expired_retention'
)
BEGIN
    SELECT RAISE(ABORT, 'partner snapshot item deletion requires retention authorization');
END;
