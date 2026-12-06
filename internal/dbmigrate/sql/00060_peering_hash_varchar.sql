-- character(64) blank-pads an empty accepted_hash, so Go reads spaces
-- and cannot tell "no accepted set" from a real hash.
--
-- +goose Up

ALTER TABLE public.peering_prefix_list
    ALTER COLUMN accepted_hash TYPE character varying(64);

-- +goose Down

ALTER TABLE public.peering_prefix_list
    ALTER COLUMN accepted_hash TYPE character(64);
