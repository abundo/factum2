-- NETCONF TCP port from the device's rendered NetBox config context
-- (netconf.port). 0 means unset; drivers then dial 830.
--
-- +goose Up

ALTER TABLE public.devices
    ADD COLUMN IF NOT EXISTS netconf_port integer NOT NULL DEFAULT 0;

-- +goose Down

ALTER TABLE public.devices
    DROP COLUMN IF EXISTS netconf_port;
