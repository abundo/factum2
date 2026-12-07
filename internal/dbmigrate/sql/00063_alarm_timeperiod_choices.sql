-- Alarm timeperiod choices (NetBox custom field alarm_timeperiod, plus Factum-local).
--
-- +goose Up

CREATE SEQUENCE IF NOT EXISTS public.alarm_timeperiod_choices_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

CREATE TABLE IF NOT EXISTS public.alarm_timeperiod_choices (
    id bigint NOT NULL DEFAULT nextval('public.alarm_timeperiod_choices_id_seq'::regclass),
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    value character varying(255) NOT NULL,
    label character varying(255) NOT NULL,
    source character varying(32),
    sort_order integer NOT NULL DEFAULT 0,
    CONSTRAINT alarm_timeperiod_choices_pkey PRIMARY KEY (id)
);

ALTER SEQUENCE public.alarm_timeperiod_choices_id_seq OWNED BY public.alarm_timeperiod_choices.id;

CREATE UNIQUE INDEX IF NOT EXISTS idx_alarm_timeperiod_choices_value ON public.alarm_timeperiod_choices (value);

-- +goose Down

DROP TABLE IF EXISTS public.alarm_timeperiod_choices;
