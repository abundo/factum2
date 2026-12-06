-- BGP peering manager: sessions, prefix-lists, route-maps, and IRR fetch state.
-- CLI text stays in catalog CLI objects. These tables are the intent.
--
-- +goose Up

ALTER TABLE public.settings
    ADD COLUMN IF NOT EXISTS peeringdb_api_key text NOT NULL DEFAULT '';

ALTER TABLE public.settings
    ADD COLUMN IF NOT EXISTS peering_notify_to text NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS public.peering_local_as (
    id bigserial PRIMARY KEY,
    created_at timestamptz,
    updated_at timestamptz,
    asn bigint NOT NULL,
    name character varying(64) NOT NULL,
    ipam_asn_id bigint,
    description text NOT NULL DEFAULT ''
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_peering_local_as_asn
    ON public.peering_local_as (asn);

CREATE TABLE IF NOT EXISTS public.peering_router (
    id bigserial PRIMARY KEY,
    created_at timestamptz,
    updated_at timestamptz,
    device_id bigint NOT NULL REFERENCES public.devices (id) ON DELETE RESTRICT,
    local_as_id bigint NOT NULL REFERENCES public.peering_local_as (id) ON DELETE RESTRICT,
    router_id text
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_peering_router_device
    ON public.peering_router (device_id);

CREATE TABLE IF NOT EXISTS public.peering_table (
    id bigserial PRIMARY KEY,
    created_at timestamptz,
    updated_at timestamptz,
    device_id bigint NOT NULL REFERENCES public.devices (id) ON DELETE RESTRICT,
    vrf_name character varying(255) NOT NULL DEFAULT '',
    ipam_vrf_id bigint,
    local_as_id bigint REFERENCES public.peering_local_as (id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_peering_table_device_vrf
    ON public.peering_table (device_id, vrf_name);

CREATE TABLE IF NOT EXISTS public.peering_prefix_list (
    id bigserial PRIMARY KEY,
    created_at timestamptz,
    updated_at timestamptz,
    name character varying(64) NOT NULL,
    family character varying(4) NOT NULL,
    origin character varying(16) NOT NULL,
    as_set character varying(128),
    max_len integer NOT NULL,
    accepted_hash character varying(64) NOT NULL DEFAULT '',
    accepted_count integer NOT NULL DEFAULT 0
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_peering_prefix_list_name
    ON public.peering_prefix_list (name);

CREATE TABLE IF NOT EXISTS public.peering_prefix_entry (
    id bigserial PRIMARY KEY,
    created_at timestamptz,
    updated_at timestamptz,
    list_id bigint NOT NULL REFERENCES public.peering_prefix_list (id) ON DELETE RESTRICT,
    prefix text NOT NULL,
    ge integer,
    le integer,
    seq integer NOT NULL,
    source character varying(16) NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_peering_prefix_entry_canon
    ON public.peering_prefix_entry (list_id, prefix, COALESCE(ge, -1), COALESCE(le, -1));

CREATE TABLE IF NOT EXISTS public.peering_route_map (
    id bigserial PRIMARY KEY,
    created_at timestamptz,
    updated_at timestamptz,
    name character varying(64) NOT NULL,
    family character varying(4) NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_peering_route_map_name
    ON public.peering_route_map (name);

CREATE TABLE IF NOT EXISTS public.peering_route_map_clause (
    id bigserial PRIMARY KEY,
    created_at timestamptz,
    updated_at timestamptz,
    route_map_id bigint NOT NULL REFERENCES public.peering_route_map (id) ON DELETE CASCADE,
    seq integer NOT NULL,
    action character varying(8) NOT NULL,
    match_prefix_list_id bigint REFERENCES public.peering_prefix_list (id) ON DELETE RESTRICT,
    set_local_pref integer,
    set_prepend integer,
    set_community character varying(64)
);

CREATE TABLE IF NOT EXISTS public.peering_ix (
    id bigserial PRIMARY KEY,
    created_at timestamptz,
    updated_at timestamptz,
    name character varying(128) NOT NULL,
    slug character varying(64) NOT NULL,
    peeringdb_ix_id bigint,
    import_policy_kind character varying(16),
    import_policy_id bigint,
    export_policy_kind character varying(16),
    export_policy_id bigint,
    enabled boolean NOT NULL DEFAULT true
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_peering_ix_slug ON public.peering_ix (slug);

CREATE UNIQUE INDEX IF NOT EXISTS idx_peering_ix_peeringdb
    ON public.peering_ix (peeringdb_ix_id) WHERE peeringdb_ix_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS public.peering_ix_lan (
    id bigserial PRIMARY KEY,
    created_at timestamptz,
    updated_at timestamptz,
    ix_id bigint NOT NULL REFERENCES public.peering_ix (id) ON DELETE CASCADE,
    peeringdb_ixlan_id bigint,
    prefix4 text,
    prefix6 text,
    rs_asn bigint
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_peering_ix_lan_peeringdb
    ON public.peering_ix_lan (peeringdb_ixlan_id) WHERE peeringdb_ixlan_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS public.peering_ix_attachment (
    id bigserial PRIMARY KEY,
    created_at timestamptz,
    updated_at timestamptz,
    ix_lan_id bigint NOT NULL REFERENCES public.peering_ix_lan (id) ON DELETE RESTRICT,
    device_id bigint NOT NULL REFERENCES public.devices (id) ON DELETE RESTRICT,
    interface_id bigint NOT NULL REFERENCES public.interfaces (id) ON DELETE RESTRICT,
    local_ip4 text,
    local_ip6 text
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_peering_ix_attachment_port
    ON public.peering_ix_attachment (ix_lan_id, device_id, interface_id);

CREATE TABLE IF NOT EXISTS public.peering_pni (
    id bigserial PRIMARY KEY,
    created_at timestamptz,
    updated_at timestamptz,
    name character varying(128) NOT NULL,
    device_id bigint NOT NULL REFERENCES public.devices (id) ON DELETE RESTRICT,
    interface_id bigint NOT NULL REFERENCES public.interfaces (id) ON DELETE RESTRICT,
    local_ip text NOT NULL,
    peer_ip text NOT NULL,
    family character varying(4) NOT NULL,
    remote_asn bigint,
    enabled boolean NOT NULL DEFAULT true
);

CREATE TABLE IF NOT EXISTS public.peering_group (
    id bigserial PRIMARY KEY,
    created_at timestamptz,
    updated_at timestamptz,
    table_id bigint NOT NULL REFERENCES public.peering_table (id) ON DELETE RESTRICT,
    name character varying(64) NOT NULL,
    remote_asn bigint,
    md5_secret text,
    gtsm_hops integer,
    bfd_enabled boolean,
    bfd_min_tx_ms integer,
    bfd_min_rx_ms integer,
    bfd_multiplier integer,
    import_policy_kind character varying(16),
    import_policy_id bigint,
    export_policy_kind character varying(16),
    export_policy_id bigint,
    graceful_restart boolean,
    gr_restart_sec integer,
    gr_stale_sec integer,
    relationship character varying(16),
    multihop boolean
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_peering_group_table_name
    ON public.peering_group (table_id, name);

CREATE TABLE IF NOT EXISTS public.peering_session (
    id bigserial PRIMARY KEY,
    created_at timestamptz,
    updated_at timestamptz,
    table_id bigint NOT NULL REFERENCES public.peering_table (id) ON DELETE RESTRICT,
    group_id bigint REFERENCES public.peering_group (id) ON DELETE RESTRICT,
    kind character varying(8) NOT NULL,
    ix_attachment_id bigint REFERENCES public.peering_ix_attachment (id) ON DELETE RESTRICT,
    pni_id bigint REFERENCES public.peering_pni (id) ON DELETE RESTRICT,
    family character varying(4) NOT NULL,
    peer_ip text NOT NULL,
    remote_asn bigint,
    md5_secret text,
    md5_clear boolean NOT NULL DEFAULT false,
    gtsm_hops integer,
    bfd_enabled boolean,
    bfd_min_tx_ms integer,
    bfd_min_rx_ms integer,
    bfd_multiplier integer,
    import_policy_kind character varying(16),
    import_policy_id bigint,
    export_policy_kind character varying(16),
    export_policy_id bigint,
    graceful_restart boolean,
    gr_restart_sec integer,
    gr_stale_sec integer,
    relationship character varying(16),
    multihop boolean,
    max_prefix integer,
    max_prefix_source character varying(16) NOT NULL DEFAULT 'manual',
    max_prefix_action character varying(16) NOT NULL DEFAULT 'warning',
    enabled boolean NOT NULL DEFAULT true,
    description character varying(128) NOT NULL DEFAULT '',
    peeringdb_netixlan_id bigint,
    push_state character varying(16) NOT NULL DEFAULT 'none',
    pushed_at timestamptz,
    last_error text
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_peering_session_table_peer
    ON public.peering_session (table_id, peer_ip);

CREATE TABLE IF NOT EXISTS public.peering_relationship_policy (
    id bigserial PRIMARY KEY,
    created_at timestamptz,
    updated_at timestamptz,
    relationship character varying(16) NOT NULL,
    direction character varying(3) NOT NULL,
    object_kind character varying(16) NOT NULL,
    object_id bigint NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_peering_relationship_policy_dir
    ON public.peering_relationship_policy (relationship, direction);

CREATE TABLE IF NOT EXISTS public.peering_spoof_acl (
    id bigserial PRIMARY KEY,
    created_at timestamptz,
    updated_at timestamptz,
    name character varying(64) NOT NULL,
    kind character varying(8) NOT NULL,
    pni_id bigint NOT NULL REFERENCES public.peering_pni (id) ON DELETE RESTRICT,
    family character varying(4) NOT NULL,
    prefix_list_id bigint NOT NULL REFERENCES public.peering_prefix_list (id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_peering_spoof_acl_name ON public.peering_spoof_acl (name);

CREATE UNIQUE INDEX IF NOT EXISTS idx_peering_spoof_acl_pni ON public.peering_spoof_acl (pni_id);

CREATE TABLE IF NOT EXISTS public.peering_fetch_source (
    id bigserial PRIMARY KEY,
    created_at timestamptz,
    updated_at timestamptz,
    kind character varying(16) NOT NULL,
    enabled boolean NOT NULL,
    position integer NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_peering_fetch_source_kind
    ON public.peering_fetch_source (kind);

INSERT INTO public.peering_fetch_source (created_at, updated_at, kind, enabled, position)
SELECT now(), now(), v.kind, v.enabled, v.position
FROM (VALUES
    ('ripe', true, 1),
    ('radb', true, 2),
    ('apnic', false, 3),
    ('arin', false, 4),
    ('afrinic', false, 5),
    ('lacnic', false, 6)
) AS v(kind, enabled, position)
WHERE NOT EXISTS (
    SELECT 1 FROM public.peering_fetch_source s WHERE s.kind = v.kind
);

CREATE TABLE IF NOT EXISTS public.peering_fetch_run (
    id bigserial PRIMARY KEY,
    created_at timestamptz,
    updated_at timestamptz,
    list_id bigint NOT NULL REFERENCES public.peering_prefix_list (id) ON DELETE CASCADE,
    started_at timestamptz,
    finished_at timestamptz,
    status character varying(16) NOT NULL,
    prefix_count integer NOT NULL DEFAULT 0,
    canonical_hash character varying(64) NOT NULL DEFAULT '',
    error text NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS public.peering_list_change (
    id bigserial PRIMARY KEY,
    created_at timestamptz,
    updated_at timestamptz,
    list_id bigint NOT NULL REFERENCES public.peering_prefix_list (id) ON DELETE CASCADE,
    run_id bigint REFERENCES public.peering_fetch_run (id) ON DELETE SET NULL,
    state character varying(16) NOT NULL,
    before_hash character varying(64) NOT NULL DEFAULT '',
    after_hash character varying(64) NOT NULL DEFAULT '',
    added integer NOT NULL DEFAULT 0,
    removed integer NOT NULL DEFAULT 0,
    payload jsonb NOT NULL DEFAULT '{}',
    notify_status character varying(16) NOT NULL DEFAULT 'pending',
    accepted_by character varying(64),
    accepted_at timestamptz
);

CREATE TABLE IF NOT EXISTS public.peering_device_push (
    id bigserial PRIMARY KEY,
    created_at timestamptz,
    updated_at timestamptz,
    device_id bigint NOT NULL REFERENCES public.devices (id) ON DELETE RESTRICT,
    object_kind character varying(16) NOT NULL,
    object_id bigint NOT NULL,
    change_id bigint,
    state character varying(16) NOT NULL,
    pushed_at timestamptz,
    last_error text NOT NULL DEFAULT ''
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_peering_device_push_canon
    ON public.peering_device_push (device_id, object_kind, object_id, COALESCE(change_id, 0));

CREATE TABLE IF NOT EXISTS public.peering_fetch_request (
    id bigserial PRIMARY KEY,
    created_at timestamptz,
    updated_at timestamptz,
    list_id bigint REFERENCES public.peering_prefix_list (id) ON DELETE CASCADE,
    state character varying(16) NOT NULL
);

CREATE TABLE IF NOT EXISTS public.peering_candidate (
    id bigserial PRIMARY KEY,
    created_at timestamptz,
    updated_at timestamptz,
    netixlan_id bigint NOT NULL,
    asn bigint NOT NULL,
    ix_id bigint REFERENCES public.peering_ix (id) ON DELETE SET NULL,
    ixlan_id bigint,
    ipaddr4 text NOT NULL DEFAULT '',
    ipaddr6 text NOT NULL DEFAULT '',
    speed integer NOT NULL DEFAULT 0,
    operational boolean NOT NULL DEFAULT false,
    state character varying(16) NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_peering_candidate_netixlan
    ON public.peering_candidate (netixlan_id);

-- +goose Down

DROP TABLE IF EXISTS public.peering_candidate;
DROP TABLE IF EXISTS public.peering_fetch_request;
DROP TABLE IF EXISTS public.peering_device_push;
DROP TABLE IF EXISTS public.peering_list_change;
DROP TABLE IF EXISTS public.peering_fetch_run;
DROP TABLE IF EXISTS public.peering_fetch_source;
DROP TABLE IF EXISTS public.peering_spoof_acl;
DROP TABLE IF EXISTS public.peering_relationship_policy;
DROP TABLE IF EXISTS public.peering_session;
DROP TABLE IF EXISTS public.peering_group;
DROP TABLE IF EXISTS public.peering_pni;
DROP TABLE IF EXISTS public.peering_ix_attachment;
DROP TABLE IF EXISTS public.peering_ix_lan;
DROP TABLE IF EXISTS public.peering_ix;
DROP TABLE IF EXISTS public.peering_route_map_clause;
DROP TABLE IF EXISTS public.peering_route_map;
DROP TABLE IF EXISTS public.peering_prefix_entry;
DROP TABLE IF EXISTS public.peering_prefix_list;
DROP TABLE IF EXISTS public.peering_table;
DROP TABLE IF EXISTS public.peering_router;
DROP TABLE IF EXISTS public.peering_local_as;

ALTER TABLE public.settings DROP COLUMN IF EXISTS peering_notify_to;
ALTER TABLE public.settings DROP COLUMN IF EXISTS peeringdb_api_key;
