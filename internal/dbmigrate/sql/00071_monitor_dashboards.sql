-- Dashboards and SLA hard-state intervals (M6).
-- Chart library is Apache ECharts (vue-echarts) in the web UI — not Grafana import.
-- Native SLA/history starts at Settings.sla_history_starts_at (cutover); no legacy import.
-- Feature flag native_dashboards_enabled defaults off.
--
-- +goose Up

ALTER TABLE public.settings
    ADD COLUMN IF NOT EXISTS native_dashboards_enabled boolean,
    ADD COLUMN IF NOT EXISTS sla_history_starts_at character varying(64) NOT NULL DEFAULT '';

CREATE SEQUENCE IF NOT EXISTS public.monitor_dashboards_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

CREATE TABLE IF NOT EXISTS public.monitor_dashboards (
    id bigint NOT NULL DEFAULT nextval('public.monitor_dashboards_id_seq'::regclass),
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    name character varying(255) NOT NULL,
    slug character varying(128) NOT NULL DEFAULT '',
    owner_user_id bigint NOT NULL DEFAULT 0,
    current_revision integer NOT NULL DEFAULT 1,
    kind character varying(32) NOT NULL DEFAULT 'custom',
    CONSTRAINT monitor_dashboards_pkey PRIMARY KEY (id)
);

ALTER SEQUENCE public.monitor_dashboards_id_seq OWNED BY public.monitor_dashboards.id;

CREATE INDEX IF NOT EXISTS idx_monitor_dashboards_name ON public.monitor_dashboards (name);
CREATE INDEX IF NOT EXISTS idx_monitor_dashboards_kind ON public.monitor_dashboards (kind);
CREATE UNIQUE INDEX IF NOT EXISTS idx_monitor_dashboards_slug
    ON public.monitor_dashboards (slug)
    WHERE slug <> '';

CREATE SEQUENCE IF NOT EXISTS public.monitor_dashboard_revisions_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

CREATE TABLE IF NOT EXISTS public.monitor_dashboard_revisions (
    id bigint NOT NULL DEFAULT nextval('public.monitor_dashboard_revisions_id_seq'::regclass),
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    dashboard_id bigint NOT NULL,
    revision integer NOT NULL,
    author_user_id bigint NOT NULL DEFAULT 0,
    document_schema_version integer NOT NULL DEFAULT 1,
    document jsonb NOT NULL DEFAULT '{}'::jsonb,
    CONSTRAINT monitor_dashboard_revisions_pkey PRIMARY KEY (id)
);

ALTER SEQUENCE public.monitor_dashboard_revisions_id_seq OWNED BY public.monitor_dashboard_revisions.id;

CREATE UNIQUE INDEX IF NOT EXISTS idx_monitor_dashboard_revisions_dash_rev
    ON public.monitor_dashboard_revisions (dashboard_id, revision);
CREATE INDEX IF NOT EXISTS idx_monitor_dashboard_revisions_dashboard
    ON public.monitor_dashboard_revisions (dashboard_id);

-- Durable hard-state intervals for SLA (not sparse binary averages).
-- ends_at NULL means the interval is still open (current hard state).
CREATE SEQUENCE IF NOT EXISTS public.monitor_hard_state_intervals_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

CREATE TABLE IF NOT EXISTS public.monitor_hard_state_intervals (
    id bigint NOT NULL DEFAULT nextval('public.monitor_hard_state_intervals_id_seq'::regclass),
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    check_id bigint NOT NULL DEFAULT 0,
    perspective_id character varying(128) NOT NULL DEFAULT 'local',
    resource_kind character varying(64) NOT NULL DEFAULT 'device',
    resource_id bigint NOT NULL DEFAULT 0,
    state character varying(32) NOT NULL DEFAULT 'unknown',
    starts_at timestamp with time zone NOT NULL,
    ends_at timestamp with time zone,
    CONSTRAINT monitor_hard_state_intervals_pkey PRIMARY KEY (id)
);

ALTER SEQUENCE public.monitor_hard_state_intervals_id_seq OWNED BY public.monitor_hard_state_intervals.id;

CREATE INDEX IF NOT EXISTS idx_monitor_hard_state_intervals_check
    ON public.monitor_hard_state_intervals (check_id, perspective_id, starts_at);
CREATE INDEX IF NOT EXISTS idx_monitor_hard_state_intervals_resource
    ON public.monitor_hard_state_intervals (resource_kind, resource_id, starts_at);
CREATE UNIQUE INDEX IF NOT EXISTS idx_monitor_hard_state_intervals_open
    ON public.monitor_hard_state_intervals (check_id, perspective_id)
    WHERE ends_at IS NULL;

-- +goose Down

DROP TABLE IF EXISTS public.monitor_hard_state_intervals;
DROP SEQUENCE IF EXISTS public.monitor_hard_state_intervals_id_seq;
DROP TABLE IF EXISTS public.monitor_dashboard_revisions;
DROP SEQUENCE IF EXISTS public.monitor_dashboard_revisions_id_seq;
DROP TABLE IF EXISTS public.monitor_dashboards;
DROP SEQUENCE IF EXISTS public.monitor_dashboards_id_seq;

ALTER TABLE public.settings
    DROP COLUMN IF EXISTS sla_history_starts_at,
    DROP COLUMN IF EXISTS native_dashboards_enabled;
