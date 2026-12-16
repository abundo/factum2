-- Factum interface ids for parent, bridge, and LAG. parent_id, bridge_id,
-- and lag_id stay NetBox ids so a NetBox sync can still match them.
-- device_sync_prefix_namespace is the IPAM namespace device-sync ensures
-- discovered prefixes in. Empty skips that ensure.
--
-- +goose Up

ALTER TABLE public.interfaces
    ADD COLUMN IF NOT EXISTS parent_interface_id bigint NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS bridge_interface_id bigint NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS lag_interface_id bigint NOT NULL DEFAULT 0;

ALTER TABLE public.settings
    ADD COLUMN IF NOT EXISTS device_sync_prefix_namespace character varying(255) NOT NULL DEFAULT '';

-- +goose Down

ALTER TABLE public.settings
    DROP COLUMN IF EXISTS device_sync_prefix_namespace;

ALTER TABLE public.interfaces
    DROP COLUMN IF EXISTS lag_interface_id,
    DROP COLUMN IF EXISTS bridge_interface_id,
    DROP COLUMN IF EXISTS parent_interface_id;
