---
title: Software
order: 55
---

# Software

**Tools → Software** is the repository of router and switch images.

Turn it on under Admin → Settings → Factum → Software.

## Where files live

Files are not in the database.

- `factum2-storage start` keeps them in the directory named by `worker.paths.storage_root`.
- That host is the primary, or a worker that already runs `factum2-worker`.
- Settings stores the key, not the path.
- The GUI reaches the host through the worker hub, or a unix socket when storage is on the same machine.
- Devices pull HTTP, TFTP, and SFTP from the storage host.

## Files and folders

- Click **+** or **−** to expand or collapse a folder.
- Right-click a folder: **New folder**, **Rename folder**, **Delete folder**, **Upload file**.
- Right-click a file: **View/edit file**, **Rename file**, **Delete file**, **Download file**.
- Double-click a file to open it.
- Text opens in an editor. `.md` uses the markdown editor. **Save** writes it back.
- Files that are not text, or larger than 2 MB, are download-only.
- Delete asks for confirmation. A folder must be empty.

## Copy to a device

Pick a file, then copy.

| Protocol   | Direction      | What happens                                                                                                        |
| ---------- | -------------- | ------------------------------------------------------------------------------------------------------------------- |
| HTTP       | Device pulls   | Factum SSHes to the device and runs `copy http://…`. Set **HTTP URL (devices)** to an address the device can reach. |
| TFTP       | Device pulls   | Same, with `tftp://`. Set **TFTP host**.                                                                            |
| SCP / SFTP | Storage pushes | The storage host SSHes to the device and writes the path you enter. Login is the device-sync credential.            |

- Progress is in the log panel.
- The worker needs a `worker.commands.storage` entry that runs `factum2-storage`.
- The on-device path depends on the platform (`flash:EOS.swi`, `cf3:/image`, `/mnt/flash/EOS.swi`).

## Related

- [Admin settings](settings.md)
- [Worker nodes](../install/workers.md)
- [Software storage daemon](../install/storage.md)
