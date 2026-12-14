-- Shared weathermap / logical topology documents (M1).
-- Layout JSON lives in map_revisions; bindings are extracted for lookup.
-- Layout edits never mutate inventory cables.
--
-- +goose Up

CREATE SEQUENCE IF NOT EXISTS public.map_definitions_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

CREATE TABLE IF NOT EXISTS public.map_definitions (
    id bigint NOT NULL DEFAULT nextval('public.map_definitions_id_seq'::regclass),
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    name character varying(255) NOT NULL,
    owner_user_id bigint NOT NULL DEFAULT 0,
    current_revision integer NOT NULL DEFAULT 1,
    mode character varying(32) NOT NULL DEFAULT 'weathermap',
    CONSTRAINT map_definitions_pkey PRIMARY KEY (id)
);

ALTER SEQUENCE public.map_definitions_id_seq OWNED BY public.map_definitions.id;

CREATE INDEX IF NOT EXISTS idx_map_definitions_name ON public.map_definitions (name);
CREATE INDEX IF NOT EXISTS idx_map_definitions_owner_user_id ON public.map_definitions (owner_user_id);

CREATE SEQUENCE IF NOT EXISTS public.map_revisions_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

CREATE TABLE IF NOT EXISTS public.map_revisions (
    id bigint NOT NULL DEFAULT nextval('public.map_revisions_id_seq'::regclass),
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    map_id bigint NOT NULL,
    revision integer NOT NULL,
    author_user_id bigint NOT NULL DEFAULT 0,
    document_schema_version integer NOT NULL DEFAULT 1,
    document jsonb NOT NULL DEFAULT '{}'::jsonb,
    CONSTRAINT map_revisions_pkey PRIMARY KEY (id)
);

ALTER SEQUENCE public.map_revisions_id_seq OWNED BY public.map_revisions.id;

CREATE UNIQUE INDEX IF NOT EXISTS idx_map_revisions_map_revision
    ON public.map_revisions (map_id, revision);
CREATE INDEX IF NOT EXISTS idx_map_revisions_map_id ON public.map_revisions (map_id);

CREATE SEQUENCE IF NOT EXISTS public.map_bindings_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

CREATE TABLE IF NOT EXISTS public.map_bindings (
    id bigint NOT NULL DEFAULT nextval('public.map_bindings_id_seq'::regclass),
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    map_id bigint NOT NULL,
    revision integer NOT NULL,
    visual_object_id character varying(128) NOT NULL,
    resource_kind character varying(64) NOT NULL,
    resource_id bigint NOT NULL,
    metric_key character varying(128) NOT NULL DEFAULT '',
    direction character varying(32) NOT NULL DEFAULT '',
    CONSTRAINT map_bindings_pkey PRIMARY KEY (id)
);

ALTER SEQUENCE public.map_bindings_id_seq OWNED BY public.map_bindings.id;

CREATE INDEX IF NOT EXISTS idx_map_bindings_map_revision
    ON public.map_bindings (map_id, revision);
CREATE INDEX IF NOT EXISTS idx_map_bindings_resource
    ON public.map_bindings (resource_kind, resource_id);

-- +goose Down

DROP TABLE IF EXISTS public.map_bindings;
DROP SEQUENCE IF EXISTS public.map_bindings_id_seq;
DROP TABLE IF EXISTS public.map_revisions;
DROP SEQUENCE IF EXISTS public.map_revisions_id_seq;
DROP TABLE IF EXISTS public.map_definitions;
DROP SEQUENCE IF EXISTS public.map_definitions_id_seq;
