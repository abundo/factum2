# Software storage daemon

`factum2-storage` holds NOS images and serves them to devices. It can run on the primary or on any host that already runs `factum2-worker`.

- The GUI never opens the repository directory itself.
- File operations go through the worker hub, or a unix socket when the daemon is on the same host as `factum2-web`.
- Copy-to-device is a `worker.commands.storage` invocation. Logs stream like other worker jobs.

## 1. Enable in the GUI

Admin → Settings → Factum → Software.

1. Turn **Software repository** on.
2. **Repository directory** is a `worker.paths` key (`storage_root`), not a filesystem path. Set the directory only in the storage host's `factum2-worker.yaml`.
3. Set the device-facing HTTP, TFTP, and SFTP listen addresses.
4. **HTTP URL** and **TFTP host** are what devices put in `copy http://…` and `tftp://…`. They must be reachable from the devices.

## 2. systemd

`install.py` copies `factum2-storage.service` on the primary and on workers. It does not enable it.

```yaml
worker:
  paths:
    storage_root: /var/lib/factum2/storage
```

```sh
sudo mkdir -p /var/lib/factum2/storage
sudo systemctl enable --now factum2-storage
```

- The unit uses `/etc/factum2/factum2-worker.yaml`, the same file as `factum2-driver`.
- TFTP on port 69 needs `CAP_NET_BIND_SERVICE`. The example unit already has it.

Optional YAML:

```yaml
storage:
  socket: /run/factum2-storage/api.sock
```

Empty uses that default. `none` disables the unix API. GUI file operations then need a worker with the storage role.

## 3. Worker command

On the storage host, `worker.commands` must include `storage` so the node advertises that role and can run copy:

```yaml
worker:
  commands:
    storage:
      cmd: /opt/factum2/factum2-storage
      args: []
```

Restart `factum2-worker` after editing. The daemon (`start`) is a separate process. Do not put `factum2-storage start` in `worker.commands`.

## 4. Device access

- Allow devices to reach the storage host on the HTTP, TFTP, and SFTP ports you configured.
- Device login for copy uses Admin → Device sync credentials (exact device name, else `default`).
