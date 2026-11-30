-- NetBox prefix status, role, pool flag, tenant, and comment.
-- The tenant is stored as the Factum customer.
--
-- +goose Up

ALTER TABLE public.ipam_prefixes
    ADD COLUMN IF NOT EXISTS status character varying(64),
    ADD COLUMN IF NOT EXISTS role character varying(255),
    ADD COLUMN IF NOT EXISTS is_pool boolean NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS customer_id bigint,
    ADD COLUMN IF NOT EXISTS comment text;

CREATE INDEX IF NOT EXISTS idx_ipam_prefixes_customer_id ON public.ipam_prefixes (customer_id);

-- +goose Down

DROP INDEX IF EXISTS public.idx_ipam_prefixes_customer_id;
ALTER TABLE public.ipam_prefixes
    DROP COLUMN IF EXISTS status,
    DROP COLUMN IF EXISTS role,
    DROP COLUMN IF EXISTS is_pool,
    DROP COLUMN IF EXISTS customer_id,
    DROP COLUMN IF EXISTS comment;
