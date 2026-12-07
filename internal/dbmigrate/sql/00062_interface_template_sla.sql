-- Per-port default for the alarm_timeperiod custom field. NetBox interface
-- templates cannot store custom fields, so the default lives on Factum's
-- template and is copied when an interface is created.
--
-- +goose Up

ALTER TABLE public.interface_templates
    ADD COLUMN IF NOT EXISTS alarm_timeperiod character varying(255);

ALTER TABLE public.interfaces
    ADD COLUMN IF NOT EXISTS cf_alarm_timeperiod character varying(255);

-- +goose Down

ALTER TABLE public.interfaces
    DROP COLUMN IF EXISTS cf_alarm_timeperiod;

ALTER TABLE public.interface_templates
    DROP COLUMN IF EXISTS alarm_timeperiod;
