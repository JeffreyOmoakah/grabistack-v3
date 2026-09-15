-- +goose Up
-- Phase 5: webhook idempotency (PRD §4.3, design doc INV-9).

CREATE TABLE webhook_events (
    id          TEXT PRIMARY KEY,             -- webhook-id header (svix event id)
    provider    TEXT NOT NULL DEFAULT 'polar',
    received_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- +goose Down
DROP TABLE IF EXISTS webhook_events;
