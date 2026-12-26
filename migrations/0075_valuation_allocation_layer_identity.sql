-- ============================================================
-- Migration 0075: enforce valuation allocation product/location identity
-- ============================================================
-- An allocation must belong to the same product and stock location as
-- its referenced valuation layer. Enforce this for INSERT and UPDATE.
-- The validation UPDATE below makes the migration fail closed if legacy
-- rows already violate the invariant.
-- ============================================================

CREATE TRIGGER trg_valuation_allocations_layer_identity_insert
BEFORE INSERT ON valuation_allocations
FOR EACH ROW
WHEN NOT EXISTS (
    SELECT 1
      FROM valuation_layers l
     WHERE l.id = NEW.layer_id
       AND l.product_id = NEW.product_id
       AND l.stock_location_id = NEW.stock_location_id
)
BEGIN
    SELECT RAISE(ABORT, 'valuation allocation product/location must match its layer');
END;

CREATE TRIGGER trg_valuation_allocations_layer_identity_update
BEFORE UPDATE OF layer_id, product_id, stock_location_id ON valuation_allocations
FOR EACH ROW
WHEN NOT EXISTS (
    SELECT 1
      FROM valuation_layers l
     WHERE l.id = NEW.layer_id
       AND l.product_id = NEW.product_id
       AND l.stock_location_id = NEW.stock_location_id
)
BEGIN
    SELECT RAISE(ABORT, 'valuation allocation product/location must match its layer');
END;

-- Fail the migration rather than silently accepting pre-existing mismatches.
UPDATE valuation_allocations
   SET product_id = product_id
 WHERE NOT EXISTS (
    SELECT 1
      FROM valuation_layers l
     WHERE l.id = valuation_allocations.layer_id
       AND l.product_id = valuation_allocations.product_id
       AND l.stock_location_id = valuation_allocations.stock_location_id
 );


-- The invariant is bidirectional: changing a layer identity must not detach
-- allocations that already reference it.
CREATE TRIGGER trg_valuation_layers_identity_update
BEFORE UPDATE OF id, product_id, stock_location_id ON valuation_layers
FOR EACH ROW
WHEN EXISTS (
    SELECT 1
      FROM valuation_allocations a
     WHERE a.layer_id = OLD.id
       AND (a.layer_id <> NEW.id
         OR a.product_id <> NEW.product_id
         OR a.stock_location_id <> NEW.stock_location_id)
)
BEGIN
    SELECT RAISE(ABORT, 'valuation layer identity is referenced by incompatible allocations');
END;
