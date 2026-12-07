-- One session and one PNI can carry IPv4 and IPv6. A route-map is not an
-- address family. Local-as is a neighbor knob, stored on the group and
-- the session.
--
-- +goose Up

ALTER TABLE public.peering_pni ADD COLUMN local_ip4 text;
ALTER TABLE public.peering_pni ADD COLUMN peer_ip4 text;
ALTER TABLE public.peering_pni ADD COLUMN local_ip6 text;
ALTER TABLE public.peering_pni ADD COLUMN peer_ip6 text;

UPDATE public.peering_pni
SET local_ip4 = local_ip, peer_ip4 = peer_ip
WHERE family = 'ipv4';

UPDATE public.peering_pni
SET local_ip6 = local_ip, peer_ip6 = peer_ip
WHERE family = 'ipv6';

ALTER TABLE public.peering_pni DROP COLUMN local_ip;
ALTER TABLE public.peering_pni DROP COLUMN peer_ip;
ALTER TABLE public.peering_pni DROP COLUMN family;

ALTER TABLE public.peering_session ADD COLUMN peer_ip4 text NOT NULL DEFAULT '';
ALTER TABLE public.peering_session ADD COLUMN peer_ip6 text NOT NULL DEFAULT '';
ALTER TABLE public.peering_session ADD COLUMN import4_kind character varying(16);
ALTER TABLE public.peering_session ADD COLUMN import4_id bigint;
ALTER TABLE public.peering_session ADD COLUMN export4_kind character varying(16);
ALTER TABLE public.peering_session ADD COLUMN export4_id bigint;
ALTER TABLE public.peering_session ADD COLUMN import6_kind character varying(16);
ALTER TABLE public.peering_session ADD COLUMN import6_id bigint;
ALTER TABLE public.peering_session ADD COLUMN export6_kind character varying(16);
ALTER TABLE public.peering_session ADD COLUMN export6_id bigint;
ALTER TABLE public.peering_session ADD COLUMN local_as_id bigint REFERENCES public.peering_local_as (id) ON DELETE RESTRICT;

UPDATE public.peering_session
SET peer_ip4 = peer_ip,
    import4_kind = import_policy_kind,
    import4_id = import_policy_id,
    export4_kind = export_policy_kind,
    export4_id = export_policy_id
WHERE family = 'ipv4';

UPDATE public.peering_session
SET peer_ip6 = peer_ip,
    import6_kind = import_policy_kind,
    import6_id = import_policy_id,
    export6_kind = export_policy_kind,
    export6_id = export_policy_id
WHERE family = 'ipv6';

UPDATE public.peering_session AS s
SET local_as_id = t.local_as_id
FROM public.peering_table AS t
WHERE s.table_id = t.id AND t.local_as_id IS NOT NULL AND s.group_id IS NULL;

ALTER TABLE public.peering_group ADD COLUMN local_as_id bigint REFERENCES public.peering_local_as (id) ON DELETE RESTRICT;

UPDATE public.peering_group AS g
SET local_as_id = t.local_as_id
FROM public.peering_table AS t
WHERE g.table_id = t.id AND t.local_as_id IS NOT NULL;

DROP INDEX IF EXISTS public.idx_peering_session_table_peer;

ALTER TABLE public.peering_session DROP COLUMN family;
ALTER TABLE public.peering_session DROP COLUMN peer_ip;
ALTER TABLE public.peering_session DROP COLUMN import_policy_kind;
ALTER TABLE public.peering_session DROP COLUMN import_policy_id;
ALTER TABLE public.peering_session DROP COLUMN export_policy_kind;
ALTER TABLE public.peering_session DROP COLUMN export_policy_id;

CREATE UNIQUE INDEX idx_peering_session_table_peer4
    ON public.peering_session (table_id, peer_ip4) WHERE peer_ip4 <> '';

CREATE UNIQUE INDEX idx_peering_session_table_peer6
    ON public.peering_session (table_id, peer_ip6) WHERE peer_ip6 <> '';

ALTER TABLE public.peering_table DROP COLUMN local_as_id;

ALTER TABLE public.peering_route_map DROP COLUMN family;

DROP INDEX IF EXISTS public.idx_peering_spoof_acl_pni;

CREATE UNIQUE INDEX idx_peering_spoof_acl_pni_family
    ON public.peering_spoof_acl (pni_id, family);

-- +goose Down

DROP INDEX IF EXISTS public.idx_peering_spoof_acl_pni_family;
CREATE UNIQUE INDEX idx_peering_spoof_acl_pni ON public.peering_spoof_acl (pni_id);

ALTER TABLE public.peering_route_map ADD COLUMN family character varying(4) NOT NULL DEFAULT 'ipv4';
ALTER TABLE public.peering_route_map ALTER COLUMN family DROP DEFAULT;

ALTER TABLE public.peering_table ADD COLUMN local_as_id bigint REFERENCES public.peering_local_as (id) ON DELETE RESTRICT;

DROP INDEX IF EXISTS public.idx_peering_session_table_peer6;
DROP INDEX IF EXISTS public.idx_peering_session_table_peer4;

ALTER TABLE public.peering_session ADD COLUMN family character varying(4);
ALTER TABLE public.peering_session ADD COLUMN peer_ip text;
ALTER TABLE public.peering_session ADD COLUMN import_policy_kind character varying(16);
ALTER TABLE public.peering_session ADD COLUMN import_policy_id bigint;
ALTER TABLE public.peering_session ADD COLUMN export_policy_kind character varying(16);
ALTER TABLE public.peering_session ADD COLUMN export_policy_id bigint;

UPDATE public.peering_session
SET family = 'ipv4', peer_ip = peer_ip4,
    import_policy_kind = import4_kind, import_policy_id = import4_id,
    export_policy_kind = export4_kind, export_policy_id = export4_id
WHERE peer_ip4 <> '';

UPDATE public.peering_session
SET family = 'ipv6', peer_ip = peer_ip6,
    import_policy_kind = import6_kind, import_policy_id = import6_id,
    export_policy_kind = export6_kind, export_policy_id = export6_id
WHERE peer_ip4 = '' AND peer_ip6 <> '';

ALTER TABLE public.peering_session DROP COLUMN local_as_id;
ALTER TABLE public.peering_session DROP COLUMN export6_id;
ALTER TABLE public.peering_session DROP COLUMN export6_kind;
ALTER TABLE public.peering_session DROP COLUMN import6_id;
ALTER TABLE public.peering_session DROP COLUMN import6_kind;
ALTER TABLE public.peering_session DROP COLUMN export4_id;
ALTER TABLE public.peering_session DROP COLUMN export4_kind;
ALTER TABLE public.peering_session DROP COLUMN import4_id;
ALTER TABLE public.peering_session DROP COLUMN import4_kind;
ALTER TABLE public.peering_session DROP COLUMN peer_ip6;
ALTER TABLE public.peering_session DROP COLUMN peer_ip4;

ALTER TABLE public.peering_session ALTER COLUMN family SET NOT NULL;
ALTER TABLE public.peering_session ALTER COLUMN peer_ip SET NOT NULL;

CREATE UNIQUE INDEX idx_peering_session_table_peer
    ON public.peering_session (table_id, peer_ip);

ALTER TABLE public.peering_group DROP COLUMN local_as_id;

ALTER TABLE public.peering_pni ADD COLUMN local_ip text;
ALTER TABLE public.peering_pni ADD COLUMN peer_ip text;
ALTER TABLE public.peering_pni ADD COLUMN family character varying(4);

UPDATE public.peering_pni
SET local_ip = local_ip4, peer_ip = peer_ip4, family = 'ipv4'
WHERE local_ip4 IS NOT NULL AND local_ip4 <> '';

UPDATE public.peering_pni
SET local_ip = local_ip6, peer_ip = peer_ip6, family = 'ipv6'
WHERE family IS NULL AND local_ip6 IS NOT NULL AND local_ip6 <> '';

ALTER TABLE public.peering_pni DROP COLUMN peer_ip6;
ALTER TABLE public.peering_pni DROP COLUMN local_ip6;
ALTER TABLE public.peering_pni DROP COLUMN peer_ip4;
ALTER TABLE public.peering_pni DROP COLUMN local_ip4;

ALTER TABLE public.peering_pni ALTER COLUMN local_ip SET NOT NULL;
ALTER TABLE public.peering_pni ALTER COLUMN peer_ip SET NOT NULL;
ALTER TABLE public.peering_pni ALTER COLUMN family SET NOT NULL;
