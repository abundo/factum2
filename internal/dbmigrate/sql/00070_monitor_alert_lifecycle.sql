-- Alert lifecycle (M5): incidents, silences, dependencies, notification outbox.
-- Feature flags default off. Dual-run: one notification owner per fingerprint.
--
-- +goose Up

ALTER TABLE public.settings
    ADD COLUMN IF NOT EXISTS native_alerts_enabled boolean,
    ADD COLUMN IF NOT EXISTS native_notifications_enabled boolean,
    ADD COLUMN IF NOT EXISTS alert_hard_after integer NOT NULL DEFAULT 3,
    ADD COLUMN IF NOT EXISTS alert_ok_hard_after integer NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS notification_owner character varying(32) NOT NULL DEFAULT 'icinga',
    ADD COLUMN IF NOT EXISTS notification_cutover_sites text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS notification_webhook_url character varying(1024) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS notification_email_to text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS outbox_max_attempts integer NOT NULL DEFAULT 8;

CREATE SEQUENCE IF NOT EXISTS public.monitor_incidents_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

CREATE TABLE IF NOT EXISTS public.monitor_incidents (
    id bigint NOT NULL DEFAULT nextval('public.monitor_incidents_id_seq'::regclass),
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    fingerprint character varying(512) NOT NULL,
    check_id bigint NOT NULL DEFAULT 0,
    check_type character varying(64) NOT NULL DEFAULT '',
    resource_kind character varying(64) NOT NULL DEFAULT 'device',
    resource_id bigint NOT NULL DEFAULT 0,
    perspective_id character varying(128) NOT NULL DEFAULT 'local',
    severity character varying(32) NOT NULL DEFAULT 'critical',
    status character varying(32) NOT NULL DEFAULT 'open',
    opened_at timestamp with time zone NOT NULL,
    resolved_at timestamp with time zone,
    last_seen timestamp with time zone,
    acked_at timestamp with time zone,
    acked_by character varying(255) NOT NULL DEFAULT '',
    ack_reason text NOT NULL DEFAULT '',
    message text NOT NULL DEFAULT '',
    site character varying(255) NOT NULL DEFAULT '',
    notification_owner character varying(32) NOT NULL DEFAULT 'native',
    CONSTRAINT monitor_incidents_pkey PRIMARY KEY (id)
);

ALTER SEQUENCE public.monitor_incidents_id_seq OWNED BY public.monitor_incidents.id;

CREATE UNIQUE INDEX IF NOT EXISTS idx_monitor_incidents_active_fingerprint
    ON public.monitor_incidents (fingerprint)
    WHERE status IN ('open', 'acked');
CREATE INDEX IF NOT EXISTS idx_monitor_incidents_status ON public.monitor_incidents (status);
CREATE INDEX IF NOT EXISTS idx_monitor_incidents_check ON public.monitor_incidents (check_id);
CREATE INDEX IF NOT EXISTS idx_monitor_incidents_resource
    ON public.monitor_incidents (resource_kind, resource_id);

CREATE SEQUENCE IF NOT EXISTS public.monitor_incident_events_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

CREATE TABLE IF NOT EXISTS public.monitor_incident_events (
    id bigint NOT NULL DEFAULT nextval('public.monitor_incident_events_id_seq'::regclass),
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    incident_id bigint NOT NULL,
    event_time timestamp with time zone NOT NULL,
    actor character varying(255) NOT NULL DEFAULT '',
    action character varying(64) NOT NULL,
    details text NOT NULL DEFAULT '',
    CONSTRAINT monitor_incident_events_pkey PRIMARY KEY (id)
);

ALTER SEQUENCE public.monitor_incident_events_id_seq OWNED BY public.monitor_incident_events.id;

CREATE INDEX IF NOT EXISTS idx_monitor_incident_events_incident
    ON public.monitor_incident_events (incident_id);

CREATE SEQUENCE IF NOT EXISTS public.monitor_silences_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

-- Separate from MaintenanceWindow (RFC §6.1); optional cross-link column.
CREATE TABLE IF NOT EXISTS public.monitor_silences (
    id bigint NOT NULL DEFAULT nextval('public.monitor_silences_id_seq'::regclass),
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    scope_kind character varying(32) NOT NULL DEFAULT 'resource',
    resource_kind character varying(64) NOT NULL DEFAULT '',
    resource_id bigint NOT NULL DEFAULT 0,
    check_id bigint NOT NULL DEFAULT 0,
    fingerprint character varying(512) NOT NULL DEFAULT '',
    starts_at timestamp with time zone NOT NULL,
    ends_at timestamp with time zone NOT NULL,
    reason text NOT NULL DEFAULT '',
    author character varying(255) NOT NULL DEFAULT '',
    maintenance_window_id bigint,
    CONSTRAINT monitor_silences_pkey PRIMARY KEY (id)
);

ALTER SEQUENCE public.monitor_silences_id_seq OWNED BY public.monitor_silences.id;

CREATE INDEX IF NOT EXISTS idx_monitor_silences_window
    ON public.monitor_silences (starts_at, ends_at);
CREATE INDEX IF NOT EXISTS idx_monitor_silences_resource
    ON public.monitor_silences (resource_kind, resource_id);
CREATE INDEX IF NOT EXISTS idx_monitor_silences_fingerprint
    ON public.monitor_silences (fingerprint);

CREATE SEQUENCE IF NOT EXISTS public.monitor_dependencies_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

CREATE TABLE IF NOT EXISTS public.monitor_dependencies (
    id bigint NOT NULL DEFAULT nextval('public.monitor_dependencies_id_seq'::regclass),
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    parent_kind character varying(64) NOT NULL,
    parent_id bigint NOT NULL,
    child_kind character varying(64) NOT NULL,
    child_id bigint NOT NULL,
    dependency_type character varying(32) NOT NULL DEFAULT 'suppress',
    CONSTRAINT monitor_dependencies_pkey PRIMARY KEY (id)
);

ALTER SEQUENCE public.monitor_dependencies_id_seq OWNED BY public.monitor_dependencies.id;

CREATE UNIQUE INDEX IF NOT EXISTS idx_monitor_dependencies_edge
    ON public.monitor_dependencies (parent_kind, parent_id, child_kind, child_id);
CREATE INDEX IF NOT EXISTS idx_monitor_dependencies_child
    ON public.monitor_dependencies (child_kind, child_id);

CREATE SEQUENCE IF NOT EXISTS public.monitor_outbox_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

CREATE TABLE IF NOT EXISTS public.monitor_outbox (
    id bigint NOT NULL DEFAULT nextval('public.monitor_outbox_id_seq'::regclass),
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    event_type character varying(64) NOT NULL,
    channel character varying(32) NOT NULL DEFAULT 'email',
    incident_id bigint NOT NULL DEFAULT 0,
    fingerprint character varying(512) NOT NULL DEFAULT '',
    payload text NOT NULL DEFAULT '{}',
    delivery_key character varying(512) NOT NULL,
    available_at timestamp with time zone NOT NULL,
    attempts integer NOT NULL DEFAULT 0,
    leased_until timestamp with time zone,
    lease_owner character varying(128) NOT NULL DEFAULT '',
    status character varying(32) NOT NULL DEFAULT 'pending',
    last_error text NOT NULL DEFAULT '',
    sent_at timestamp with time zone,
    CONSTRAINT monitor_outbox_pkey PRIMARY KEY (id)
);

ALTER SEQUENCE public.monitor_outbox_id_seq OWNED BY public.monitor_outbox.id;

CREATE UNIQUE INDEX IF NOT EXISTS idx_monitor_outbox_delivery_key
    ON public.monitor_outbox (delivery_key);
CREATE INDEX IF NOT EXISTS idx_monitor_outbox_claim
    ON public.monitor_outbox (status, available_at);

-- +goose Down

DROP TABLE IF EXISTS public.monitor_outbox;
DROP SEQUENCE IF EXISTS public.monitor_outbox_id_seq;
DROP TABLE IF EXISTS public.monitor_dependencies;
DROP SEQUENCE IF EXISTS public.monitor_dependencies_id_seq;
DROP TABLE IF EXISTS public.monitor_silences;
DROP SEQUENCE IF EXISTS public.monitor_silences_id_seq;
DROP TABLE IF EXISTS public.monitor_incident_events;
DROP SEQUENCE IF EXISTS public.monitor_incident_events_id_seq;
DROP TABLE IF EXISTS public.monitor_incidents;
DROP SEQUENCE IF EXISTS public.monitor_incidents_id_seq;

ALTER TABLE public.settings
    DROP COLUMN IF EXISTS outbox_max_attempts,
    DROP COLUMN IF EXISTS notification_email_to,
    DROP COLUMN IF EXISTS notification_webhook_url,
    DROP COLUMN IF EXISTS notification_cutover_sites,
    DROP COLUMN IF EXISTS notification_owner,
    DROP COLUMN IF EXISTS alert_ok_hard_after,
    DROP COLUMN IF EXISTS alert_hard_after,
    DROP COLUMN IF EXISTS native_notifications_enabled,
    DROP COLUMN IF EXISTS native_alerts_enabled;
