-- Native monitoring vertical slice (M3): minimal monitor_* tables and
-- Settings for VictoriaMetrics / feature flag (off by default).
--
-- +goose Up

ALTER TABLE public.settings
    ADD COLUMN IF NOT EXISTS native_monitor_enabled boolean,
    ADD COLUMN IF NOT EXISTS victoria_metrics_url character varying(512) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS native_monitor_series_budget integer NOT NULL DEFAULT 500;

CREATE SEQUENCE IF NOT EXISTS public.monitor_targets_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

CREATE TABLE IF NOT EXISTS public.monitor_targets (
    id bigint NOT NULL DEFAULT nextval('public.monitor_targets_id_seq'::regclass),
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    resource_kind character varying(64) NOT NULL DEFAULT 'device',
    resource_id bigint NOT NULL,
    protocol character varying(32) NOT NULL DEFAULT 'snmp',
    address character varying(255) NOT NULL DEFAULT '',
    credential_ref character varying(255) NOT NULL DEFAULT '',
    enabled boolean NOT NULL DEFAULT true,
    CONSTRAINT monitor_targets_pkey PRIMARY KEY (id)
);

ALTER SEQUENCE public.monitor_targets_id_seq OWNED BY public.monitor_targets.id;

CREATE UNIQUE INDEX IF NOT EXISTS idx_monitor_targets_resource
    ON public.monitor_targets (resource_kind, resource_id);
CREATE INDEX IF NOT EXISTS idx_monitor_targets_enabled
    ON public.monitor_targets (enabled);

CREATE SEQUENCE IF NOT EXISTS public.monitor_checks_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

CREATE TABLE IF NOT EXISTS public.monitor_checks (
    id bigint NOT NULL DEFAULT nextval('public.monitor_checks_id_seq'::regclass),
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    target_id bigint NOT NULL,
    check_type character varying(64) NOT NULL DEFAULT 'snmp_ifmib',
    interval_seconds integer NOT NULL DEFAULT 60,
    timeout_seconds integer NOT NULL DEFAULT 10,
    config jsonb NOT NULL DEFAULT '{}'::jsonb,
    generation bigint NOT NULL DEFAULT 1,
    enabled boolean NOT NULL DEFAULT true,
    CONSTRAINT monitor_checks_pkey PRIMARY KEY (id)
);

ALTER SEQUENCE public.monitor_checks_id_seq OWNED BY public.monitor_checks.id;

CREATE INDEX IF NOT EXISTS idx_monitor_checks_target_id ON public.monitor_checks (target_id);
CREATE INDEX IF NOT EXISTS idx_monitor_checks_type ON public.monitor_checks (check_type);

CREATE SEQUENCE IF NOT EXISTS public.monitor_assignments_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

CREATE TABLE IF NOT EXISTS public.monitor_assignments (
    id bigint NOT NULL DEFAULT nextval('public.monitor_assignments_id_seq'::regclass),
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    check_id bigint NOT NULL,
    collector_id character varying(128) NOT NULL DEFAULT 'local',
    lease_until timestamp with time zone,
    epoch bigint NOT NULL DEFAULT 1,
    config_generation bigint NOT NULL DEFAULT 1,
    CONSTRAINT monitor_assignments_pkey PRIMARY KEY (id)
);

ALTER SEQUENCE public.monitor_assignments_id_seq OWNED BY public.monitor_assignments.id;

CREATE UNIQUE INDEX IF NOT EXISTS idx_monitor_assignments_check
    ON public.monitor_assignments (check_id);
CREATE INDEX IF NOT EXISTS idx_monitor_assignments_collector
    ON public.monitor_assignments (collector_id);

CREATE SEQUENCE IF NOT EXISTS public.monitor_check_states_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

CREATE TABLE IF NOT EXISTS public.monitor_check_states (
    id bigint NOT NULL DEFAULT nextval('public.monitor_check_states_id_seq'::regclass),
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    check_id bigint NOT NULL,
    perspective_id character varying(128) NOT NULL DEFAULT 'local',
    state character varying(32) NOT NULL DEFAULT 'unknown',
    hard_state character varying(32) NOT NULL DEFAULT 'unknown',
    last_observed timestamp with time zone,
    last_seq bigint NOT NULL DEFAULT 0,
    attempt integer NOT NULL DEFAULT 0,
    message text NOT NULL DEFAULT '',
    CONSTRAINT monitor_check_states_pkey PRIMARY KEY (id)
);

ALTER SEQUENCE public.monitor_check_states_id_seq OWNED BY public.monitor_check_states.id;

CREATE UNIQUE INDEX IF NOT EXISTS idx_monitor_check_states_check_perspective
    ON public.monitor_check_states (check_id, perspective_id);

CREATE SEQUENCE IF NOT EXISTS public.monitor_iface_maps_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Cache of last-seen SNMP ifIndex for a Factum interface. Identity is the
-- Factum interface id; ifIndex may change across reboot / reconfig.
CREATE TABLE IF NOT EXISTS public.monitor_iface_maps (
    id bigint NOT NULL DEFAULT nextval('public.monitor_iface_maps_id_seq'::regclass),
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    device_id bigint NOT NULL,
    interface_id bigint NOT NULL,
    if_index integer NOT NULL DEFAULT 0,
    if_name character varying(255) NOT NULL DEFAULT '',
    last_seen timestamp with time zone,
    CONSTRAINT monitor_iface_maps_pkey PRIMARY KEY (id)
);

ALTER SEQUENCE public.monitor_iface_maps_id_seq OWNED BY public.monitor_iface_maps.id;

CREATE UNIQUE INDEX IF NOT EXISTS idx_monitor_iface_maps_interface
    ON public.monitor_iface_maps (interface_id);
CREATE INDEX IF NOT EXISTS idx_monitor_iface_maps_device_ifindex
    ON public.monitor_iface_maps (device_id, if_index);

-- +goose Down

DROP TABLE IF EXISTS public.monitor_iface_maps;
DROP SEQUENCE IF EXISTS public.monitor_iface_maps_id_seq;
DROP TABLE IF EXISTS public.monitor_check_states;
DROP SEQUENCE IF EXISTS public.monitor_check_states_id_seq;
DROP TABLE IF EXISTS public.monitor_assignments;
DROP SEQUENCE IF EXISTS public.monitor_assignments_id_seq;
DROP TABLE IF EXISTS public.monitor_checks;
DROP SEQUENCE IF EXISTS public.monitor_checks_id_seq;
DROP TABLE IF EXISTS public.monitor_targets;
DROP SEQUENCE IF EXISTS public.monitor_targets_id_seq;

ALTER TABLE public.settings
    DROP COLUMN IF EXISTS native_monitor_series_budget,
    DROP COLUMN IF EXISTS victoria_metrics_url,
    DROP COLUMN IF EXISTS native_monitor_enabled;
