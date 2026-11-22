-- NetBox bridge and LAG membership, copied onto the interface so
-- device-sync can tell a Linux bridge or bond port that is already
-- correct from one that changed.
--
-- +goose Up

ALTER TABLE public.interfaces
    ADD COLUMN IF NOT EXISTS bridge_id bigint NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS lag_id bigint NOT NULL DEFAULT 0;

-- +goose Down

ALTER TABLE public.interfaces
    DROP COLUMN IF EXISTS lag_id,
    DROP COLUMN IF EXISTS bridge_id;
