-- Preserve the movement-ledger boundary at snapshot and physical count time.
-- Rowid sequence avoids millisecond timestamp collisions between concurrent operations.
ALTER TABLE stocktake_items ADD COLUMN counted_at INTEGER;
ALTER TABLE stocktake_items ADD COLUMN snapshot_movement_seq INTEGER;
ALTER TABLE stocktake_items ADD COLUMN counted_movement_seq INTEGER;
