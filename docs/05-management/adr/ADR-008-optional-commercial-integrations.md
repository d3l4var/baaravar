# ADR-008: Optional Commercial Integrations and Offline Core

| Field | Value |
|---|---|
| Status | Accepted — product/architecture boundary; implementation pending |
| Date | 2026-12-23 |
| Decision owners | Baaravar product and architecture |
| Related | ADR-001, ADR-007, DOC-B-005 |

## Context

Baaravar is a local-first accounting and store-management application built around Go and SQLite. Commercial integrations such as online stores, marketplace connectors, cloud sync and third-party extensions may add value, but they must not increase the minimum runtime requirements or compromise financial integrity and offline operation.

## Decision

1. The Core Plane remains independently installable and operable without internet, central identity, Commerce, subscription validation or an enabled extension.
2. Online shop, marketplace, campaign, cloud sync and external plugins are optional commercial capabilities.
3. Entitlements gate only optional capabilities. Expiry or revocation must not lock local business data, posted financial documents, backups or core workflows.
4. Extension execution is outside the critical financial transaction path.
5. Third-party code must not execute inside the Baaravar core process. Until a secure isolated runtime exists, only controlled/official connectors may be distributed.
6. Connectors use versioned contracts, least-privilege credentials, durable queues, idempotency and audit.
7. Offline mode is authoritative for local operations; stale remote snapshots must never be represented as guaranteed stock.
8. Online reservation/order acceptance is not considered implemented until its transaction boundary and E2E failure behavior are proven.

## Consequences

### Positive
- Core remains usable on low-resource systems and during internet outages.
- Financial and inventory operations remain independent of commercial services.
- Commercial features can evolve without forcing a core rewrite.
- Connector failures can be isolated and recovered.

### Costs / follow-up
- Separate extension lifecycle, permissions and resource monitoring are required.
- Sync and reservation need explicit contracts and failure-state modeling.
- A secure third-party sandbox is a later engineering milestone, not an MVP assumption.

## Acceptance checks
- Core offline install and operation tests.
- Connector disabled/failed tests.
- Entitlement expiry tests that preserve core data and workflows.
- CPU/RAM/disk budget tests on low-spec hardware.
- Duplicate event/command idempotency tests.
- Stale inventory and reservation recovery E2E tests.

## Implementation note

This ADR does not claim that all extension, marketplace, reservation or sync capabilities exist today. It establishes the boundary that future code must satisfy.
