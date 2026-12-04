-- Virtual machines store NetBox virtualization.VirtualMachine resources.
-- start_on_boot is on, off, or laststate. vcpus is a count (0 = unset).
-- memory and disk are megabytes (0 = unset). Physical devices keep the
-- defaults.
--
-- +goose Up

ALTER TABLE public.devices
    ADD COLUMN IF NOT EXISTS start_on_boot character varying(32) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS vcpus double precision NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS memory integer NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS disk integer NOT NULL DEFAULT 0;

-- +goose Down

ALTER TABLE public.devices DROP COLUMN IF EXISTS disk;
ALTER TABLE public.devices DROP COLUMN IF EXISTS memory;
ALTER TABLE public.devices DROP COLUMN IF EXISTS vcpus;
ALTER TABLE public.devices DROP COLUMN IF EXISTS start_on_boot;
