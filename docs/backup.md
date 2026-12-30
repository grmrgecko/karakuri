# Backup

A Karakuri backup is a single encrypted archive containing everything needed to
restore an installation on the same host or move it to a new one. Because the
archive includes the server's encryption key, stored connection credentials, and
the agent CA, it is always encrypted with a passphrase. Backups run online while
the server is running; restores run from the command line while the server is
stopped.

You can manage backups in the web interface under **Settings > Backup**, from
the command line with `karakuri backup`, or through the REST API and MCP tools
listed at the end of this guide.

## What an archive holds

| Component | Contents |
| --- | --- |
| Database | A consistent snapshot of every table, including retained soft-deleted rows. |
| Server secrets | `security.encryption_key` and `security.jwt_secret` from `config.yaml`. Other config settings stay local to each host. |
| Agent server identity | `agents/server.pem` and `agents/server-key.pem` (the agent CA itself is stored in the database). |
| Widget uploads | `uploads/`. |
| Flow SQLite databases | `sql/`, copied cleanly even while flows are writing to them. |
| Flow files | Any `storage.roots` directories located inside the data directory (`files/` by default). |
| Undelivered history | `history-spool/`, containing buffered time-series points waiting to be written. |

Each archive's `manifest.json` records what was excluded: rendered dashboard
images, editor assistant traces, log files, the script runtime cache,
`storage.roots` directories outside the data directory, and external plugin
binaries. Because external plugins are platform-specific executables, the
manifest lists their names and versions so a restore can warn you if any are
missing on the new machine. Plugin settings are stored in the database and are
included automatically.

If a backed-up directory (such as `uploads/`) is a symbolic link to another disk,
Karakuri follows the top-level link and archives its files. Symlinks inside a
backed-up directory are skipped. During a restore, an existing top-level symlink
is moved aside and replaced with a regular directory.

Each component is captured consistently on its own, though the main database and
the per-flow SQLite files under `sql/` are not frozen at the exact same instant.
If a flow writes to both during a backup, the archive can capture one write
without the other.

## Archive format

Archives are named `karakuri-<host>-<YYYYMMDDTHHMMSSZ>.tar.zst.age`: a tar
archive compressed with zstd and encrypted with
[age](https://age-encryption.org) using your passphrase. Karakuri rejects any
archive with a modified byte, truncated data, or wrong passphrase. If Karakuri
cannot start, you can decrypt and unpack an archive with standard CLI tools:

```sh
age -d karakuri-lab-20261106T030000Z.tar.zst.age | zstd -d | tar -x
```

The last entry in the tar stream is `manifest.json`, which records the Karakuri
version, timestamp, database engine, table row counts, per-part sizes and
SHA-256 digests, installed plugins, and excluded paths.

Passphrases must be at least 12 characters long. **A lost passphrase cannot be
recovered**, and the archive cannot be opened without it. Store a copy of the
passphrase off the server.

## Command line

Commands that need the passphrase (`create`, `verify`, and `restore`) read it
from `--passphrase-file`, the `KARAKURI_BACKUP_PASSPHRASE` environment
variable, or an interactive prompt. The passphrase is never accepted as a
command-line flag because command arguments are visible to other local users.

| Command | Action |
| --- | --- |
| `karakuri backup create [--output DIR]` | Creates and verifies an archive (works whether the server is running or stopped). Defaults to the scheduled backup directory. |
| `karakuri backup verify ARCHIVE` | Decrypts and verifies the entire archive, printing its manifest or the first mismatched component. |
| `karakuri backup list [--dir DIR]` | Lists archives with their size, timestamp, and verification state. Does not require a passphrase. |
| `karakuri backup restore ARCHIVE [--replace]` | Restores an archive into the current installation. |

## Restoring

1. Stop Karakuri. Restore refuses to run while `<data>/karakuri.lock` is held.
2. On a fresh host, install Karakuri and create its `config.yaml` first. Restore
   preserves the target machine's network addresses, ports, paths, and database
   configuration.
3. Run `karakuri backup restore ARCHIVE`. If the target database already has
   users, pass `--replace`; Karakuri will first save a safety backup of the
   existing installation beside the archive using the same passphrase.
4. Start Karakuri. If the archive came from an older release, Karakuri upgrades
   the database schema automatically on startup. Enrolled remote agents
   reconnect without re-enrolling as long as the server answers at the same
   address.

Restore unpacks and verifies the complete archive before modifying anything on
disk, and rolls back if any later step fails. Replaced files are kept alongside
the restored ones with a `.pre-restore-<stamp>` suffix (including the replaced
database, directories, and `config.yaml`, which holds the old encryption key for
that old data).

Karakuri refuses archives created by a newer release, so upgrade the server
before restoring. Archives from development builds carry no release ordering and
restore with a warning.

### Moving between database engines

Because backups store rows in an engine-independent format, you can restore a
SQLite backup into PostgreSQL or MySQL, and vice versa. Configure `config.yaml`
on the target host for the new database engine and run `karakuri backup restore`.
PostgreSQL imports in a single transaction. Because MySQL commits schema changes
as they run, a failed MySQL restore drops the partial database and reloads the
safety backup.

The local lock file (`karakuri.lock`) does not guard a remote PostgreSQL or
MySQL server accessed by another Karakuri instance. Make sure that instance is
stopped before restoring.

## Pre-upgrade backups

When a passphrase is saved for scheduled backups, a newly installed release
writes a backup archive to the backup directory before running database
migrations. The archive is stamped with the version being replaced, appears in
the backup list alongside scheduled backups, and counts toward retention. You
can restore it with either the old or new release to roll back an upgrade. See
[Every upgrade, however it arrives](configuration.md#every-upgrade-however-it-arrives).

## Scheduled backups

Configure automatic backups under **Settings > Backup**:

| Setting | Description |
| --- | --- |
| Schedule | Cron expression in the server's time zone (default `0 3 * * *`). |
| Directory | Absolute path where archives are stored (default `<data>/backups`). Storing backups on a separate disk or mount protects against local disk failure. |
| Keep | Number of archives to retain, from 1 to 365 (default `14`). |
| Passphrase | Sealed with `security.encryption_key` so scheduled backups can run unattended. Required to enable the schedule. |

Saving the schedule creates the backup directory if needed and writes a test
file to verify permissions immediately. After each scheduled backup passes
verification, Karakuri deletes the oldest archives belonging to this
installation past the retention count. Archives from other hosts and unrelated
files in the same directory are left alone, and a failed backup never triggers
pruning.

If the server was offline during a scheduled backup window, it runs one catch-up
backup two minutes after startup. If the server stopped mid-backup, the
interrupted run is marked failed and its partial file is cleaned up on the next
start.

Backups run one at a time, and concurrent requests wait in line. Karakuri writes
to a hidden `.partial` file, renames it on completion, and then reads the whole
archive back to verify it. If verification fails, the archive is deleted and the
run fails.

## Flows

**Back up** (`backup-create`) creates a verified archive using the stored
schedule passphrase (into the schedule's directory or a custom one) and outputs
`archive`, `path`, `size`, `duration_ms`, `counts`, and `verified`. If no
passphrase is stored, the node fails without retrying. Transient disk errors can
be retried. Retention pruning applies only to scheduled backups, not manual or
flow-triggered ones.

**Backup finished** (`backup-result`) triggers when any backup fails (the
default), succeeds, or either. Its payload contains `status`, `trigger`,
`archive`, `size`, `error`, `started_at`, and `finished_at`. Wire it to a
notification node to get alerted when a nightly backup fails.

## Permissions, REST, and MCP

| Permission | Allows |
| --- | --- |
| `api:backups:read` | Listing archives, viewing run history, and reading schedule settings. |
| `api:backups:write` | Creating, verifying, and deleting archives, and updating the schedule. |
| `api:backups:download` | Downloading an archive. Kept separate because an archive plus its passphrase exposes all server credentials. Every download is logged with the acting user. |

Administrators have all three permissions by default.

| Route | Permission |
| --- | --- |
| `GET /api/backups`, `GET /api/backups/runs`, `GET /api/backups/schedule` | `api:backups:read` |
| `POST /api/backups`, `POST /api/backups/{name}/verify`, `DELETE /api/backups/{name}`, `PUT /api/backups/schedule` | `api:backups:write` |
| `GET /api/backups/{name}/download` | `api:backups:download` |

All `{name}` routes accept bare archive filenames only; any path separators or
traversal return 404. Over MCP, Karakuri provides `list_backups`,
`get_backup_schedule`, `create_backup`, `verify_backup`, `delete_backup`, and
`save_backup_schedule`. Restoring is CLI-only and has no remote endpoint.
