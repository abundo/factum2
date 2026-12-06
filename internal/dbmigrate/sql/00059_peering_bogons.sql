-- Manual bogon prefix-lists. Not attached to a session.
-- Ranges follow the IANA special-purpose registries (RFC 6890 style).
-- Deprecated 2001:10::/28 is omitted. 0/0 and ::/0 are omitted.
-- accepted_hash stays empty here. EnsureBogons fills it when the
-- rows still match this set, and leaves an operator edit alone.
--
-- +goose Up

INSERT INTO public.peering_prefix_list (
    created_at, updated_at, name, family, origin, as_set, max_len, accepted_hash, accepted_count
)
SELECT now(), now(), 'bogon-v4', 'ipv4', 'manual', '', 32, '', 14
WHERE NOT EXISTS (
    SELECT 1 FROM public.peering_prefix_list WHERE name = 'bogon-v4'
);

INSERT INTO public.peering_prefix_entry (created_at, updated_at, list_id, prefix, ge, le, seq, source)
SELECT now(), now(), l.id, v.prefix, NULL, NULL, v.seq, 'manual'
FROM public.peering_prefix_list l
JOIN (VALUES
    ('0.0.0.0/8'::text, 10),
    ('10.0.0.0/8'::text, 20),
    ('100.64.0.0/10'::text, 30),
    ('127.0.0.0/8'::text, 40),
    ('169.254.0.0/16'::text, 50),
    ('172.16.0.0/12'::text, 60),
    ('192.0.0.0/24'::text, 70),
    ('192.0.2.0/24'::text, 80),
    ('192.168.0.0/16'::text, 90),
    ('198.18.0.0/15'::text, 100),
    ('198.51.100.0/24'::text, 110),
    ('203.0.113.0/24'::text, 120),
    ('224.0.0.0/4'::text, 130),
    ('240.0.0.0/4'::text, 140)
) AS v(prefix, seq) ON true
WHERE l.name = 'bogon-v4'
  AND NOT EXISTS (
    SELECT 1 FROM public.peering_prefix_entry e WHERE e.list_id = l.id
  );

INSERT INTO public.peering_prefix_list (
    created_at, updated_at, name, family, origin, as_set, max_len, accepted_hash, accepted_count
)
SELECT now(), now(), 'bogon-v6', 'ipv6', 'manual', '', 128, '', 13
WHERE NOT EXISTS (
    SELECT 1 FROM public.peering_prefix_list WHERE name = 'bogon-v6'
);

INSERT INTO public.peering_prefix_entry (created_at, updated_at, list_id, prefix, ge, le, seq, source)
SELECT now(), now(), l.id, v.prefix, NULL, NULL, v.seq, 'manual'
FROM public.peering_prefix_list l
JOIN (VALUES
    ('::/128'::text, 10),
    ('::1/128'::text, 20),
    ('::ffff:0.0.0.0/96'::text, 30),
    ('64:ff9b::/96'::text, 40),
    ('64:ff9b:1::/48'::text, 50),
    ('100::/64'::text, 60),
    ('2001::/32'::text, 70),
    ('2001:2::/48'::text, 80),
    ('2001:db8::/32'::text, 90),
    ('2002::/16'::text, 100),
    ('fc00::/7'::text, 110),
    ('fe80::/10'::text, 120),
    ('ff00::/8'::text, 130)
) AS v(prefix, seq) ON true
WHERE l.name = 'bogon-v6'
  AND NOT EXISTS (
    SELECT 1 FROM public.peering_prefix_entry e WHERE e.list_id = l.id
  );

-- +goose Down

DELETE FROM public.peering_prefix_entry
WHERE list_id IN (
    SELECT id FROM public.peering_prefix_list WHERE name IN ('bogon-v4', 'bogon-v6')
);

DELETE FROM public.peering_prefix_list WHERE name IN ('bogon-v4', 'bogon-v6');
