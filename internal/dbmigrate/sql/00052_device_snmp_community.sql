-- SNMPv2c read-only community from the device's rendered NetBox config
-- context (snmp.community_ro, first entry). Empty means the destination
-- default. Prometheus, Icinga, and LibreNMS read this per device.
--
-- +goose Up

ALTER TABLE public.devices
    ADD COLUMN IF NOT EXISTS snmp_community text NOT NULL DEFAULT '';

-- +goose Down

ALTER TABLE public.devices
    DROP COLUMN IF EXISTS snmp_community;
