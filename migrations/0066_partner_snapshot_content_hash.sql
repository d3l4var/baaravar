-- Fingerprint the materialized catalog so repeated reads of an unchanged
-- catalog can reuse a still-valid immutable snapshot instead of copying it.
ALTER TABLE partner_snapshots ADD COLUMN content_hash TEXT NOT NULL DEFAULT '';
CREATE INDEX idx_partner_snapshots_reuse
    ON partner_snapshots(installation_id, integration_id, credential_id, page_size, content_hash, expires_at);
