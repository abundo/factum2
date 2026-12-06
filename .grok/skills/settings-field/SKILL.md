---
name: settings-field
description: >
  Add or rename a factum2 Settings column: goose migration, GORM field, admin
  form, and the config API a remote CLI reads. Use when the user adds a
  setting, an admin option, a Settings column, or runs /settings-field.
---

# Settings field

Schema changes are goose files. GORM does not migrate. `factum2-web start`,
`createadmin`, and sync only connect. Do not edit `00001_baseline.sql`.

Copy the nearest existing field of the same kind through every layer. Do
not invent a second settings DTO. `models.Settings` is the JSON shape
(`json` and `form` tags). Feature flags are `*bool`. Empty string is the
usual text default.

## Files

1. Next number in `internal/dbmigrate/sql/`. New file
   `000NN_short_name.sql` with `-- +goose Up` and `-- +goose Down`.
   `ADD COLUMN IF NOT EXISTS` / `DROP COLUMN IF EXISTS` on
   `public.settings` (or the table the field actually lives on).
2. The field on `models.Settings` in `models/models.go`, with `gorm`,
   `form`, and `json` tags matching the column name.
3. The admin page that owns the tab, under
   `web/frontend/src/views/admin/`. Long copy is `help` on `UFormField`,
   not `hint`. Page Save goes through `SettingsFormPage` / `PageFormBar`.
   Follow the GUI rules in `AGENTS.md`.
4. When a CLI on another host must read the value, add it to the existing
   `GET /api/<service>-config` handler and that tool's runtime config.
   Do not add a YAML key under `util.ConfigRoot` for a Settings value.
5. Operator-visible behavior goes in `docs/user/settings.md`.

## Migrate

Run migrate only against the database you mean to change. The database
named `factum2` on port `:8090` is the live instance. The lab and
`run-factum2-web` have their own databases.

```sh
go run ./cmd/web migrate -f <dev-config>
```

Do not call `AutoMigrate` from production code.
