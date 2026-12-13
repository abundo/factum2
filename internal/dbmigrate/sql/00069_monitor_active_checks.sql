-- Active checks (M4): collectors registry, multi-perspective assignments,
-- feature flags for ICMP/TCP/HTTP/DNS/plugin execution (lab; off by default).
--
-- +goose Up

ALTER TABLE public.settings
    ADD COLUMN IF NOT EXISTS active_checks_enabled boolean,
    ADD COLUMN IF NOT EXISTS active_check_plugin_dirs text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS active_check_stale_after_seconds integer NOT NULL DEFAULT 180;

-- Allow the same check to be leased to multiple collectors (perspectives).
DROP INDEX IF EXISTS public.idx_monitor_assignments_check;
CREATE UNIQUE INDEX IF NOT EXISTS idx_monitor_assignments_check_collector
    ON public.monitor_assignments (check_id, collector_id);

CREATE SEQUENCE IF NOT EXISTS public.monitor_collectors_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

CREATE TABLE IF NOT EXISTS public.monitor_collectors (
    id bigint NOT NULL DEFAULT nextval('public.monitor_collectors_id_seq'::regclass),
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    collector_id character varying(128) NOT NULL,
    site character varying(128) NOT NULL DEFAULT '',
    capabilities text NOT NULL DEFAULT '',
    last_seen timestamp with time zone,
    version character varying(64) NOT NULL DEFAULT '',
    desired_generation bigint NOT NULL DEFAULT 1,
    CONSTRAINT monitor_collectors_pkey PRIMARY KEY (id)
);

ALTER SEQUENCE public.monitor_collectors_id_seq OWNED BY public.monitor_collectors.id;

CREATE UNIQUE INDEX IF NOT EXISTS idx_monitor_collectors_collector_id
    ON public.monitor_collectors (collector_id);
CREATE INDEX IF NOT EXISTS idx_monitor_collectors_last_seen
    ON public.monitor_collectors (last_seen);

-- +goose Down

DROP TABLE IF EXISTS public.monitor_collectors;
DROP SEQUENCE IF EXISTS public.monitor_collectors_id_seq;

DROP INDEX IF EXISTS public.idx_monitor_assignments_check_collector;
CREATE UNIQUE INDEX IF NOT EXISTS idx_monitor_assignments_check
    ON public.monitor_assignments (check_id);

ALTER TABLE public.settings
    DROP COLUMN IF EXISTS active_check_stale_after_seconds,
    DROP COLUMN IF EXISTS active_check_plugin_dirs,
    DROP COLUMN IF EXISTS active_checks_enabled;
