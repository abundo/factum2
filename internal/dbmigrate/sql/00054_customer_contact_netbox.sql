-- Customers and contacts can stay in Factum or also live in NetBox.
-- Existing rows were already pushed by full sync, so they stay marked.
--
-- +goose Up

ALTER TABLE public.customers
    ADD COLUMN IF NOT EXISTS netbox boolean NOT NULL DEFAULT false;

UPDATE public.customers SET netbox = true;

ALTER TABLE public.contacts
    ADD COLUMN IF NOT EXISTS netbox boolean NOT NULL DEFAULT false;

UPDATE public.contacts SET netbox = true;

-- +goose Down

ALTER TABLE public.customers DROP COLUMN IF EXISTS netbox;
ALTER TABLE public.contacts DROP COLUMN IF EXISTS netbox;
