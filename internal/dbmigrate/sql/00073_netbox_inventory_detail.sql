-- Inventory fields Factum copies from NetBox: unassigned addresses, IP
-- ranges, cable attributes, site and device detail, VM cluster and host,
-- journals, and image attachments. Owner and object permissions stay out.
--
-- +goose Up

ALTER TABLE public.devices
    ALTER COLUMN comments TYPE text,
    ADD COLUMN IF NOT EXISTS description text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS serial character varying(255) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS asset_tag character varying(255) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS airflow character varying(64) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS oob_ip character varying(80) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS location_name character varying(255) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS location_netbox_id bigint NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS rack_name character varying(255) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS rack_face character varying(16) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS rack_position double precision NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS cluster_netbox_id bigint NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS cluster_name character varying(255) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS cluster_type character varying(255) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS cluster_group character varying(255) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS host_netbox_id bigint NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS host_device_id bigint NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS host_name character varying(255) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS tenant character varying(255) NOT NULL DEFAULT '';

ALTER TABLE public.interfaces
    ADD COLUMN IF NOT EXISTS mac_address character varying(32) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS mtu integer NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS speed integer NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS duplex character varying(16) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS wwn character varying(32) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS mgmt_only boolean NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS mark_connected boolean NOT NULL DEFAULT false;

ALTER TABLE public.addresses
    ADD COLUMN IF NOT EXISTS status character varying(64) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS description character varying(255) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS comments text NOT NULL DEFAULT '';

ALTER TABLE public.connections
    ADD COLUMN IF NOT EXISTS cable_type character varying(64) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS status character varying(32) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS color character varying(16) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS length double precision NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS length_unit character varying(8) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS description character varying(255) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS comments text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS tenant character varying(255) NOT NULL DEFAULT '';

ALTER TABLE public.sites
    ADD COLUMN IF NOT EXISTS status character varying(64) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS facility character varying(255) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS time_zone character varying(64) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS description character varying(255) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS physical_address text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS shipping_address text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS comments text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS tenant character varying(255) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS asns text NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS public.ipam_ip_ranges (
    id bigint NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    start_address character varying(80) NOT NULL,
    end_address character varying(80) NOT NULL,
    size bigint NOT NULL DEFAULT 0,
    vrf character varying(255) NOT NULL DEFAULT '',
    status character varying(64) NOT NULL DEFAULT '',
    role character varying(255) NOT NULL DEFAULT '',
    description character varying(255) NOT NULL DEFAULT '',
    comments text NOT NULL DEFAULT '',
    tenant character varying(255) NOT NULL DEFAULT '',
    mark_populated boolean NOT NULL DEFAULT false,
    mark_utilized boolean NOT NULL DEFAULT false,
    source character varying(32) NOT NULL DEFAULT 'factum',
    netbox_id bigint NOT NULL DEFAULT 0
);

CREATE SEQUENCE IF NOT EXISTS public.ipam_ip_ranges_id_seq
    START WITH 1 INCREMENT BY 1 NO MINVALUE NO MAXVALUE CACHE 1;
ALTER SEQUENCE public.ipam_ip_ranges_id_seq OWNED BY public.ipam_ip_ranges.id;
ALTER TABLE ONLY public.ipam_ip_ranges ALTER COLUMN id SET DEFAULT nextval('public.ipam_ip_ranges_id_seq'::regclass);
ALTER TABLE ONLY public.ipam_ip_ranges DROP CONSTRAINT IF EXISTS ipam_ip_ranges_pkey;
ALTER TABLE ONLY public.ipam_ip_ranges ADD CONSTRAINT ipam_ip_ranges_pkey PRIMARY KEY (id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_ipam_ip_ranges_netbox_id ON public.ipam_ip_ranges (netbox_id) WHERE netbox_id <> 0;

CREATE TABLE IF NOT EXISTS public.journal_entries (
    id bigint NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    device_id bigint NOT NULL,
    netbox_id bigint NOT NULL DEFAULT 0,
    kind character varying(32) NOT NULL DEFAULT 'info',
    comments text NOT NULL DEFAULT '',
    created_by character varying(255) NOT NULL DEFAULT '',
    created timestamp with time zone
);

CREATE SEQUENCE IF NOT EXISTS public.journal_entries_id_seq
    START WITH 1 INCREMENT BY 1 NO MINVALUE NO MAXVALUE CACHE 1;
ALTER SEQUENCE public.journal_entries_id_seq OWNED BY public.journal_entries.id;
ALTER TABLE ONLY public.journal_entries ALTER COLUMN id SET DEFAULT nextval('public.journal_entries_id_seq'::regclass);
ALTER TABLE ONLY public.journal_entries DROP CONSTRAINT IF EXISTS journal_entries_pkey;
ALTER TABLE ONLY public.journal_entries ADD CONSTRAINT journal_entries_pkey PRIMARY KEY (id);
CREATE INDEX IF NOT EXISTS idx_journal_entries_device_id ON public.journal_entries (device_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_journal_entries_netbox_id ON public.journal_entries (netbox_id) WHERE netbox_id <> 0;

CREATE TABLE IF NOT EXISTS public.image_attachments (
    id bigint NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    object_kind character varying(32) NOT NULL,
    object_id bigint NOT NULL,
    netbox_id bigint NOT NULL DEFAULT 0,
    name character varying(255) NOT NULL DEFAULT '',
    image_url text NOT NULL DEFAULT '',
    image_height integer NOT NULL DEFAULT 0,
    image_width integer NOT NULL DEFAULT 0
);

CREATE SEQUENCE IF NOT EXISTS public.image_attachments_id_seq
    START WITH 1 INCREMENT BY 1 NO MINVALUE NO MAXVALUE CACHE 1;
ALTER SEQUENCE public.image_attachments_id_seq OWNED BY public.image_attachments.id;
ALTER TABLE ONLY public.image_attachments ALTER COLUMN id SET DEFAULT nextval('public.image_attachments_id_seq'::regclass);
ALTER TABLE ONLY public.image_attachments DROP CONSTRAINT IF EXISTS image_attachments_pkey;
ALTER TABLE ONLY public.image_attachments ADD CONSTRAINT image_attachments_pkey PRIMARY KEY (id);
CREATE INDEX IF NOT EXISTS idx_image_attachments_object ON public.image_attachments (object_kind, object_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_image_attachments_netbox_id ON public.image_attachments (netbox_id) WHERE netbox_id <> 0;

-- +goose Down

DROP TABLE IF EXISTS public.image_attachments;
DROP TABLE IF EXISTS public.journal_entries;
DROP TABLE IF EXISTS public.ipam_ip_ranges;

ALTER TABLE public.sites
    DROP COLUMN IF EXISTS asns,
    DROP COLUMN IF EXISTS tenant,
    DROP COLUMN IF EXISTS comments,
    DROP COLUMN IF EXISTS shipping_address,
    DROP COLUMN IF EXISTS physical_address,
    DROP COLUMN IF EXISTS description,
    DROP COLUMN IF EXISTS time_zone,
    DROP COLUMN IF EXISTS facility,
    DROP COLUMN IF EXISTS status;

ALTER TABLE public.connections
    DROP COLUMN IF EXISTS tenant,
    DROP COLUMN IF EXISTS comments,
    DROP COLUMN IF EXISTS description,
    DROP COLUMN IF EXISTS length_unit,
    DROP COLUMN IF EXISTS length,
    DROP COLUMN IF EXISTS color,
    DROP COLUMN IF EXISTS status,
    DROP COLUMN IF EXISTS cable_type;

ALTER TABLE public.addresses
    DROP COLUMN IF EXISTS comments,
    DROP COLUMN IF EXISTS description,
    DROP COLUMN IF EXISTS status;

ALTER TABLE public.interfaces
    DROP COLUMN IF EXISTS mark_connected,
    DROP COLUMN IF EXISTS mgmt_only,
    DROP COLUMN IF EXISTS wwn,
    DROP COLUMN IF EXISTS duplex,
    DROP COLUMN IF EXISTS speed,
    DROP COLUMN IF EXISTS mtu,
    DROP COLUMN IF EXISTS mac_address;

ALTER TABLE public.devices
    DROP COLUMN IF EXISTS tenant,
    DROP COLUMN IF EXISTS host_name,
    DROP COLUMN IF EXISTS host_device_id,
    DROP COLUMN IF EXISTS host_netbox_id,
    DROP COLUMN IF EXISTS cluster_group,
    DROP COLUMN IF EXISTS cluster_type,
    DROP COLUMN IF EXISTS cluster_name,
    DROP COLUMN IF EXISTS cluster_netbox_id,
    DROP COLUMN IF EXISTS rack_position,
    DROP COLUMN IF EXISTS rack_face,
    DROP COLUMN IF EXISTS rack_name,
    DROP COLUMN IF EXISTS location_netbox_id,
    DROP COLUMN IF EXISTS location_name,
    DROP COLUMN IF EXISTS oob_ip,
    DROP COLUMN IF EXISTS airflow,
    DROP COLUMN IF EXISTS asset_tag,
    DROP COLUMN IF EXISTS serial,
    DROP COLUMN IF EXISTS description;
