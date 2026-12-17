# Mushak - Project Status

Mushak is a working CLI for zero-config, zero-downtime Git-push deployments to
your own Linux server (Docker/Docker Compose + Caddy).

## Commands

| Command | Description |
| --- | --- |
| `mushak init USER@HOST` | Install Docker/Git/Caddy, create bare repo, install deploy hook, configure Caddy multi-app, add local git remote |
| `mushak deploy` | Push current commit to the configured branch and deploy (preflight, `--dry-run`, `--yes`) |
| `mushak status` | Show deployed commit, containers, env, Caddy and domain status (`--json`) |
| `mushak info` | Show local config, mushak.yaml and env file details (`--json`) |
| `mushak open` | Open the app URL in the browser (`--print` to only print) |
| `mushak doctor` | Run local, DNS and server diagnostics |
| `mushak releases` | List deployment history with commit subjects and cached images (`--json`) |
| `mushak apps` | List all Mushak apps on a server (`--json`) |
| `mushak redeploy` | Redeploy the current server commit (also used after env/config changes) |
| `mushak rollback [sha]` | List (interactive picker) or roll back to a previous deployment |
| `mushak env set/push/pull/diff/list/get/unset/edit` | Manage `.env.prod`/`.env` on the server |
| `mushak domain NEW_DOMAIN` | Update Caddy + deploy hook + local config (with DNS preflight) |
| `mushak logs` / `mushak shell` (alias `exec`) / `mushak containers` | Inspect the running app |
| `mushak destroy` | Remove app containers, volumes, images, network, repo, files and Caddy config |
| `mushak upgrade` (alias `update`) | Self-update from GitHub releases |
| `mushak version` | Print version |

## Configuration

`.mushak/mushak.yaml` (local, created by `init`): app name, host/user, SSH port
and key path, domain, branch, remote name, optional overrides.

`mushak.yaml` (committed in app repo): `internal_port`, `health_path`,
`health_timeout`, `service_name`, `persistent_services`, `cache_limit`.

Priority for deploy settings: explicit deploy overrides > `mushak.yaml` >
auto-detection > defaults.

## Deployment features

- Zero-downtime switching via a free port per deployment and Caddy reload
- Unique deployment IDs so redeploying the same SHA never collides with the
  running container
- Automatic health check with rollback of failed deployments (containers,
  release dir and `current` symlink restored)
- Dockerfile and Docker Compose support, including persistent infrastructure
  services and stable named volumes across deployments
- Rollback uses cached tagged images per app service, preserves volumes, and
  validates/restores Caddy config on errors
- Cleanup of old containers, release directories, rollback images and build
  cache
- `restart: unless-stopped` for deployed containers

## Verification

```bash
make check    # go fmt, go vet, go test ./...
make build    # build ./mushak
```
