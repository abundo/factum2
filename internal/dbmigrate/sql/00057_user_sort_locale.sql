-- Per-user browser sort language. Empty follows the browser language.
--
-- +goose Up

ALTER TABLE public.users
    ADD COLUMN IF NOT EXISTS sort_locale character varying(16) NOT NULL DEFAULT '';

-- +goose Down

ALTER TABLE public.users DROP COLUMN IF EXISTS sort_locale;
