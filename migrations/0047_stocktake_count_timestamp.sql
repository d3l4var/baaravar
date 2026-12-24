-- Record when a physical count value was entered. This lets posting reconcile
-- stock movements between the stocktake snapshot and the actual count, without
-- double-counting movements that occurred while the draft remained open.
ALTER TABLE stocktake_items ADD COLUMN counted_at INTEGER;
