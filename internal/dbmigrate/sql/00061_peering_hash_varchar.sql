-- Same blank-padding fix as 00060, for the other hash columns.
--
-- +goose Up

ALTER TABLE public.peering_fetch_run
    ALTER COLUMN canonical_hash TYPE character varying(64);

ALTER TABLE public.peering_list_change
    ALTER COLUMN before_hash TYPE character varying(64),
    ALTER COLUMN after_hash TYPE character varying(64);

-- +goose Down

ALTER TABLE public.peering_fetch_run
    ALTER COLUMN canonical_hash TYPE character(64);

ALTER TABLE public.peering_list_change
    ALTER COLUMN before_hash TYPE character(64),
    ALTER COLUMN after_hash TYPE character(64);
