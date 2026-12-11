-- Rendered NetBox config context for the device (device type, role,
-- platform, site, and local data already merged). {} when none.
--
-- +goose Up

ALTER TABLE public.devices
    ADD COLUMN IF NOT EXISTS config_context jsonb NOT NULL DEFAULT '{}';

-- +goose Down

ALTER TABLE public.devices
    DROP COLUMN IF EXISTS config_context;
