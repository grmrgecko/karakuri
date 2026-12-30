# Installing Karakuri

Karakuri ships as a single server binary with a built-in web interface. Once it
is installed and you have created an admin account, open `http://<host>:8080`.
This guide covers each installation method and how to connect Karakuri to
SQLite, PostgreSQL, or MySQL.

## Choosing a method

| Method | Best fit |
| --- | --- |
| Docker Compose | Containerized hosts. One compose file handles restarts and updates. |
| Docker Compose with PostgreSQL | Containerized hosts that need PostgreSQL instead of SQLite. |
| Release archive | Linux or macOS without containers, managed as a native service with automatic updates. |
| Unpacked archive | Windows, or running Karakuri directly from a folder without installing a service. |
| From source | Developing or modifying Karakuri. |

By default, the web interface and API listen on port 8080 and remote agents
connect on port 9443. Every install starts with SQLite unless you configure
another database.

## Docker Compose

Save [compose.yaml](https://github.com/grmrgecko/karakuri/blob/main/compose.yaml)
from the repository into an empty directory:

```yaml
services:
  karakuri:
    image: grmrgecko/karakuri:latest
    container_name: karakuri
    restart: unless-stopped
    stop_grace_period: 45s
    ports:
      - "8080:8080" # Web interface and API.
      - "9443:9443" # Remote agents connect here.
    volumes:
      - karakuri-data:/var/lib/karakuri
      - karakuri-config:/etc/karakuri

volumes:
  karakuri-data:
  karakuri-config:
```

Start the container and create the first admin account:

```sh
docker compose up -d
docker compose exec karakuri karakuri user create admin admin@example.com <password> --admin
```

On first start, Karakuri writes `/etc/karakuri/config.yaml` with fresh secrets
into the `karakuri-config` volume and stores its database and files in
`karakuri-data`. Keep both volumes backed up: stored connection credentials can
only be decrypted with the encryption key in `config.yaml`.

To update, pull the latest image and recreate the container:

```sh
docker compose pull
docker compose up -d
```

Containers do not update themselves. Once a day, the server checks GitHub
releases and posts a notice on the overview and in the event log when a newer
version is available. You can also use a tool like Watchtower to pull updates
automatically. Before changing the database schema, each new version makes a
copy of the database as described in
[Every upgrade, however it arrives](configuration.md#every-upgrade-however-it-arrives).
Enable scheduled backups if you want that pre-upgrade copy to be a full backup
archive.

Every release is also tagged by version, such as `grmrgecko/karakuri:0.1.5`, so
you can pin a specific tag in `image:` and upgrade on your own schedule. To roll
back after an upgrade, restore the backup taken before upgrading and start the
older image. An older image will refuse to start against a database that a newer
version has upgraded.

The container image supports `amd64` and `arm64`, includes Chromium for
dashboard renders, and defines a Docker healthcheck so `docker ps` reflects
server readiness. The compose files set `stop_grace_period: 45s` so active runs
have time to finish during shutdown.

## Docker Compose with PostgreSQL

Save
[compose.postgres.yaml](https://github.com/grmrgecko/karakuri/blob/main/compose.postgres.yaml)
as `compose.yaml` in an empty directory. It runs `postgres:17-alpine` alongside
Karakuri and wires them together with environment variables. Both containers
read the database password from a `.env` file in the same directory:

```sh
echo "KARAKURI_DB_PASSWORD=$(openssl rand -hex 24)" > .env
docker compose up -d
docker compose exec karakuri karakuri user create admin admin@example.com <password> --admin
```

Karakuri waits for PostgreSQL to accept connections before starting and creates
its tables on first boot. PostgreSQL stores its data in the `karakuri-postgres`
volume. Back up `.env` along with the volumes, because PostgreSQL keeps the
password it was initialized with and a regenerated `.env` will lock Karakuri out
of the database.

Use a hex password as shown above. The space-separated connection string will
break if the password contains spaces or quotes.

## docker run

To run the container without Compose:

```sh
docker run -d --name karakuri --restart unless-stopped -p 8080:8080 -p 9443:9443 \
  -v karakuri-data:/var/lib/karakuri -v karakuri-config:/etc/karakuri \
  grmrgecko/karakuri
docker exec -it karakuri karakuri user create admin admin@example.com <password> --admin
```

## Release archive on Linux or macOS

Download the server archive for your platform (`linux` or `darwin`, `amd64` or
`arm64`) from [GitHub releases](https://github.com/grmrgecko/karakuri/releases).

### Linux (system install)

Unpack the archive and run the installer as root:

```sh
tar xzf karakuri-<version>.linux-amd64.tar.gz
cd karakuri-<version>.linux-amd64
sudo ./install.sh
sudo karakuri service install
sudo karakuri service start
sudo -u karakuri karakuri user create admin admin@example.com <password> --admin
```

`install.sh` places the binary in `/usr/local/bin`, plugins and themes in
`/usr/share/karakuri`, a config file with generated secrets in `/etc/karakuri`,
and the database in `/var/lib/karakuri`. The service runs under the `karakuri`
account.

A system install registers a daily root timer that checks for new releases,
installs them, and rolls back if the new version fails to start. Run
`sudo karakuri update` to install an update immediately.

### macOS or user install on Linux

On macOS, `/usr/share` is on the read-only system volume, so `install.sh`
installs under a user account instead of system-wide. The same steps also work
on Linux if you want to install under your home directory without root:

```sh
tar xzf karakuri-<version>.darwin-arm64.tar.gz
cd karakuri-<version>.darwin-arm64
./install.sh
karakuri service install
karakuri service start
karakuri user create admin admin@example.com <password> --admin
```

If you downloaded an unsigned macOS build from a browser and macOS blocks it,
clear the quarantine attribute on the unpacked directory:

```sh
xattr -dr com.apple.quarantine karakuri-<version>.darwin-arm64
```

`karakuri service` supports `install`, `start`, `stop`, `restart`, `status`,
and `uninstall` on systemd, OpenRC, SysV, and launchd.

## Unpacked archive, without installing

On Windows (`amd64`), or to run Karakuri directly from a directory on any
platform, unpack the archive and run it in place:

```sh
mkdir etc
./karakuri config gen --env=prod > etc/config.yaml
./karakuri user create admin admin@example.com <password> --admin
./karakuri serve
```

`config gen` writes shared placeholder secrets. Before exposing the server on a
network, replace both `security.jwt_secret` and `security.encryption_key` in
`etc/config.yaml` with fresh random hex values (`openssl rand -hex 32`, run
twice). Set `encryption_key` before saving any connections, because changing it
later makes stored credentials unreadable unless you run
`karakuri config rotate-key`.

On Windows, run `karakuri service install` to register that directory with the
Windows Service Control Manager so it runs in the background.

## From source

Building from source requires Go (matching the version in `go.mod`) and Node.js
with npm. All builds run through the Makefile:

```sh
make                 # optimized build into build/
sudo make install    # runs install.sh on build/, same as a release archive
```

Run `make docker` to build the container image from your local checkout.

## Databases

Karakuri stores flows, dashboards, devices, users, and run history in a single
database configured under `database` in `config.yaml`:

| Key | Default | Description |
| --- | --- | --- |
| `type` | `sqlite` | `sqlite`, `postgres`, or `mysql`. |
| `path` | `<data directory>/karakuri.db` | Path to the SQLite file. |
| `dsn` | unset | Connection string for PostgreSQL or MySQL. |
| `max_open_conns` / `max_idle_conns` | 25 / 5 | Connection pool sizes. |
| `conn_max_lifetime` | 300 | Maximum lifetime of a pooled connection, in seconds. |

Any key can be overridden with an environment variable such as
`KARAKURI_DATABASE_TYPE` or `KARAKURI_DATABASE_DSN`. Environment variables take
precedence over `config.yaml`, which is how the PostgreSQL compose file switches
the container to PostgreSQL without editing the generated config file.
Karakuri creates and migrates its own tables on startup, so the target database
only needs to exist and be empty.

### SQLite

SQLite is the default and requires no external setup. Everything is stored in
one file in the data directory (`/var/lib/karakuri/karakuri.db` for Linux system
installs and Docker containers). For most home setups, SQLite is enough. Switch
to PostgreSQL or MySQL if you already manage and back up one, or if you want the
database on a separate host.

### PostgreSQL

Create a user and a database owned by that user:

```sql
CREATE USER karakuri WITH PASSWORD '<password>';
CREATE DATABASE karakuri OWNER karakuri;
```

Update `config.yaml` and restart Karakuri:

```yaml
database:
  type: postgres
  dsn: "host=db.example port=5432 user=karakuri password=<password> dbname=karakuri sslmode=disable"
```

URL syntax works too:
`postgres://karakuri:<password>@db.example:5432/karakuri?sslmode=disable`. Use
`sslmode=require` or `verify-full` when connecting over a network.

### MySQL and MariaDB

Create a database and grant a user full privileges on it:

```sql
CREATE DATABASE karakuri CHARACTER SET utf8mb4;
CREATE USER 'karakuri'@'%' IDENTIFIED BY '<password>';
GRANT ALL PRIVILEGES ON karakuri.* TO 'karakuri'@'%';
```

Update `config.yaml` and restart Karakuri:

```yaml
database:
  type: mysql
  dsn: "karakuri:<password>@tcp(db.example:3306)/karakuri?charset=utf8mb4&parseTime=True&loc=UTC"
```

Keep `parseTime=True` in the DSN. Without it, the MySQL driver returns
timestamps as strings and Karakuri cannot read its records.

### Moving an existing install to another database

Pointing Karakuri at an empty database starts with a blank installation. To move
your existing flows, dashboards, and devices to a different database engine:

1. Create a backup under **Settings > Backup** (or with `karakuri backup create`).
2. Update `config.yaml` to point at the new database.
3. Restore the backup into the new database.

Because backups store table rows in a portable format, an archive created on
SQLite can be restored into PostgreSQL or MySQL, and vice versa. See the
[Backup guide](backup.md) for the restore steps.

## First sign-in

Open `http://<host>:8080` and sign in with the admin account you created. If
people or wall panels reach Karakuri from other machines, set `server.base_url`
in `config.yaml` to the address they use (for example,
`http://karakuri.lan:8080`) so links and dashboard renders use the right host.
All documentation guides are available inside the app under **Help**.
