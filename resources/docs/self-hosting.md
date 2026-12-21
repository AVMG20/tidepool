# Self-hosting

Tidepool is one Go binary plus a `public/` and a `storage/` directory. This page covers building and running it, the settings it reads, and the admin page for registration and quotas.

## Running with Docker

The quickest way to run Tidepool is the Docker image built from the repository. Everything it stores (the control-plane database, project databases, uploads, backups and its app key) lives in one volume at `/data`.

```bash
git clone <repository> tidepool && cd tidepool
TIDEPOOL_ADMIN_EMAILS=you@example.com docker compose up -d
```

Open `http://localhost:3000` and register with the admin email. Set `APP_URL` to the public address when it isn't `http://localhost:3000`; it is used in API URLs, snippets, invite links and the OAuth callback.

Without Compose:

```bash
docker build -t tidepool .
docker run -d --name tidepool -p 3000:3000 \
  -e APP_URL=https://tidepool.example.com \
  -e TIDEPOOL_ADMIN_EMAILS=you@example.com \
  -v tidepool-data:/data \
  tidepool
```

On start the container runs migrations (set `TIDEPOOL_MIGRATE=false` if your deploy runs `./app migrate --force` itself) and, when `APP_KEY` is empty, generates one and keeps it in `/data/app_key`. That key encrypts sessions, OAuth client secrets and values from `ctx.Encrypt`, so back it up with the volume, or pass your own `APP_KEY`. The container runs as user 1000: a bind mount instead of a named volume must be writable by it (`chown -R 1000:1000 ./data`). It has a health check on `/up`; put it behind a TLS proxy as described [below](#putting-it-behind-a-proxy).

To upgrade, pull the new code and run `docker compose up -d --build`; migrations run on start.

## Building

Build the frontend, then the binary.

```bash
npm ci
npm run build
go build -o tidepool .
```

`npm run build` also writes the JS client to `public/sdk/tidepool.js`.

## Configuring

Copy `.env.example` to `.env` next to the binary and set at least these:

```ini
APP_URL=https://tidepool.example.com
APP_ENV=production
APP_DEBUG=false
APP_KEY=
TIDEPOOL_ADMIN_EMAILS=you@example.com
```

Generate the app key with `./tidepool key:generate --show`. `APP_URL` is used in API URLs, snippets and invite links, so set it to the public address.

## Settings

| Variable | Default | |
| --- | --- | --- |
| `APP_URL` | `http://localhost:8000` | public base URL |
| `DATABASE_URL` | `sqlite:storage/tidepool.sqlite` | the control-plane database (users, projects, keys) |
| `TIDEPOOL_DATA_DIR` | `storage/projects` | project databases, one `<ref>.db` per project |
| `TIDEPOOL_STORAGE_DIR` | `storage` | uploaded files (`objects/`), image renders (`cache/images/`) and database backups (`backups/`) |
| `TIDEPOOL_IMAGE_CACHE_BYTES` | `1073741824` (1 GB) | size cap of the render cache |
| `TIDEPOOL_MAX_UPLOAD_BYTES` | `536870912` (512 MB) | largest file any bucket accepts |
| `TIDEPOOL_ADMIN_EMAILS` | | comma-separated admin emails |
| `TIDEPOOL_DEFAULT_QUOTA_BYTES` | `5368709120` (5 GB) | default storage cap per user |
| `TIDEPOOL_DEFAULT_MAX_PROJECTS` | `100` | default project cap per user |
| `TIDEPOOL_ALLOW_PRIVATE_NETWORK` | `false` | let functions and webhooks call private and loopback addresses |
| `TRUSTED_PROXIES` | | comma-separated proxy addresses whose `X-Forwarded-*` headers count, or `*` for any (the Docker image's default) |
| `SERVER_HOST`, `SERVER_PORT` | `127.0.0.1`, `8000` | where the server listens |

## Running

Run migrations, then start the server from the directory that holds `public/` and `storage/`.

```bash
./tidepool migrate --force
SERVER_HOST=0.0.0.0 ./tidepool
```

Run it under a process manager such as systemd so it restarts on failure. `on_*` hooks and webhook deliveries run inside the server process, so there is no separate worker to start.

## Putting it behind a proxy

Terminate TLS in a reverse proxy and forward everything, including WebSocket upgrades for `/realtime/v1/`.

```
tidepool.example.com {
	reverse_proxy 127.0.0.1:8000
}
```

That is a complete Caddy config; Caddy handles certificates and WebSockets for you.

Set `TRUSTED_PROXIES` to the proxy's address, `127.0.0.1` here, so rate limits and logs see the client's IP instead of the proxy's. Use `*` only when nothing but the proxy can reach the port, because anyone who can may then fake their IP. The Docker image defaults to `*`; `compose.yaml` publishes the port and clears it, so set it there once a proxy is in front.

## Becoming an admin

Admins are the users whose email is in `TIDEPOOL_ADMIN_EMAILS`. They can always register, even when registration is closed, and they see **Admin** in the user menu.

```ini
TIDEPOOL_ADMIN_EMAILS=you@example.com,ops@example.com
```

Register these addresses right away: emails aren't confirmed, so whoever signs up first with a listed address becomes the admin.

## Registration modes

The admin page sets who may create an account.

| Mode | Who can register |
| --- | --- |
| `invite` (default) | people with a valid invite link |
| `open` | anyone |
| `closed` | nobody except admins |

When registration isn't allowed, the sign-up form shows the reason on the email field.

## Inviting people

Create invites on the admin page. An invite can be locked to one email, limited to a number of uses, and set to expire after some days.

```
https://tidepool.example.com/register?invite=<token>
```

Send the link; the registration form picks up the invite. Delete an invite to revoke it.

## Quotas

Each user has a storage cap over their project databases plus uploaded files, and a cap on the number of projects. Admins can override both per user on the admin page.

Past the storage cap, uploads and REST inserts and updates fail with `507`:

```json
{ "error": { "code": "quota_exceeded", "message": "storage quota exceeded: 5368709120 of 5368709120 bytes used" } }
```

Past the project cap, creating a project fails: `403 quota_exceeded` from the API, a form error in the dashboard. Usage is measured at most every 30 seconds, so it can lag slightly behind.

## The admin page

`/admin` lists every user with their projects, storage use and limits, the invites, the registration mode and the [automatic backup](/docs/backups) schedule. From there you can change a user's quota (in GB) and project cap, or delete a user with all their projects.

## Backing up

Everything lives under `storage/` by default: the control-plane database, one Turso file per project (`<ref>.db` with its side files) and uploaded files. Stop the server and copy the directory.

```bash
systemctl stop tidepool
tar czf tidepool-$(date +%F).tar.gz storage/tidepool.sqlite storage/projects storage/objects storage/backups .env
systemctl start tidepool
```

`.env` holds the `APP_KEY`; without it, OAuth client secrets and other encrypted values can't be read. The render cache (`storage/cache`) can be skipped; it is rebuilt on demand. To restore, put the files back in place before starting the server.

Tidepool can also snapshot each project database while it runs: see [Backups](/docs/backups).

## Upgrading

Build the new version, replace the binary and `public/build`, run migrations, then restart.

```bash
./tidepool migrate --force
systemctl restart tidepool
```
