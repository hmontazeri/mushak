# <img src="docs/public/logo-mushak.svg" width="150" align="center" /> Mushak

**Zero-Config, Zero-Downtime deployments to your Linux server**

Mushak is a CLI tool that brings PaaS-like deployment experience to your own Linux VPS. Deploy your Docker-based applications with a simple `git push`, complete with automatic builds, health checks, and zero-downtime switching.

If your project has a Dockerfile or docker-compose.yml, it should just work.

## Demo

[![Watch the demo](https://cdn.loom.com/sessions/thumbnails/4af167fe9d9743dd97a5fec7778e05bf-2d99c1237d8388e8-full-play.gif)](https://github.com/hmontazeri/mushak/raw/main/mushak-demo.mp4)

> [!TIP]
> Click the image above to watch the full demo video.

## Why Mushak?

I absolutly love Docker and Docker Compose. I just wish it was easy to deploy it to a remote server. But there are 2 issues when it comes to remote deployment:

1. You need script or some kind of automation to get docker compose up and running on a remote server and then configure env. etc. 
2. You will face downtime when redeployen a new version of your app. 

These 2 isses is why Mushak exists. It is a zero-config, zero-downtime alternative to self hosted PaaS you find on the market. 

So its basically GIT + Caddy + Docker (Compose) = Mushak.

## Features

- **Zero Configuration**: Works out-of-the-box with `Dockerfile` or `docker-compose.yml`
- **Zero Downtime**: Uses Caddy reverse proxy for atomic traffic switching
- **Multi-App Support**: Deploy multiple apps on the same server
- **Smart Builds**: Automatically detects and handles both Dockerfile and Docker Compose projects
- **Health Checks**: Ensures new deployments are healthy before switching traffic
- **Automatic Cleanup**: Manages old containers and deployment artifacts
- **Branch Control**: Configure which Git branch triggers deployments
- **Self-Updating**: Built-in update mechanism

## Prerequisites

- **Local Machine**: Git installed
- **Server**: Fresh Linux server (Ubuntu strongly recommended) with SSH access
- **Domain**: DNS pointing to your server (for HTTPS via Caddy)
- **Project**: Application with `Dockerfile` or `docker-compose.yml`

## Installation

### Quick Install (macOS & Linux)

```bash
# Install via curl
curl -sL https://raw.githubusercontent.com/hmontazeri/mushak/main/install.sh | sh
```

### From Source

```bash
git clone https://github.com/hmontazeri/mushak.git
cd mushak
go build -o mushak ./cmd/mushak
sudo mv mushak /usr/local/bin/
```

### Binary Download

Download the latest binary from [GitHub Releases](https://github.com/hmontazeri/mushak/releases)

## Quick Start

### 1. Initialize

In your project directory:

```bash
mushak init root@your-server.com
```

Mushak will prompt you for:
- **Domain**: Your app's domain (e.g., `app.example.com`)
- **App name**: Defaults to your directory name (press Enter to use default)

This will:
- Install Docker, Git, and Caddy on your server
- Set up a Git repository
- Configure deployment hooks
- Add a Git remote named `mushak`

### 2. Deploy

```bash
mushak deploy
```

Your app will be built, health-checked, and deployed with zero downtime!

### 3. Access Your App

Visit `https://app.example.com` (make sure DNS is configured)

## How It Works

1. **Git Push**: `mushak deploy` pushes your code to the server's bare Git repository
2. **Hook Triggered**: A post-receive hook on the server starts the deployment process
3. **Build**: Detects Dockerfile or docker-compose.yml and builds your app
4. **Port Assignment**: Finds a free port (8000-9000) for the new container
5. **Health Check**: Polls the health endpoint (default: `/`) for up to 30 seconds
6. **Traffic Switch**: Updates Caddy configuration to point to the new container
7. **Cleanup**: Stops and removes old containers

## Configuration

### Optional `mushak.yaml` in Your Project

```yaml
# mushak.yaml

# Port your app listens on inside the container (also auto-detected from Dockerfile EXPOSE)
internal_port: 3000

# Health check endpoint
health_path: /api/health

# Health check timeout in seconds
health_timeout: 60

# Optional: docker-compose service to expose (defaults to a service containing "web")
# service_name: web

# Optional: extra services to keep running across deployments
# persistent_services:
#   - postgres

# Build cache limit: duration (e.g. 24h) or storage size (e.g. 10GB)
# cache_limit: 24h
```

Mushak remembers the SSH port and key path from `mushak init` in `.mushak/mushak.yaml`, so later commands (`deploy`, `redeploy`, `env`, `rollback`, `logs`, `shell`, `containers`, `destroy`) reconnect to the same server automatically.

## Commands

### `mushak init`

Initialize a new app on the server.

```bash
mushak init user@server.com
```

Mushak will interactively prompt for domain and app name. It checks DNS before
connecting and asks before reconfiguring an existing app. You can also provide
the required values as flags:

```bash
mushak init user@server.com --domain app.com --app myapp --branch main
```

**Flags:**
- `--host`: Server address (user@hostname)
- `--domain`: Domain name for the app (required)
- `--app`: App name (default: current directory name)
- `--branch`: Git branch to deploy (default: main)
- `--key`: SSH key path (default: ~/.ssh/id_rsa)
- `--port`: SSH port (default: 22)

### `mushak deploy`

Deploy the current branch to the server. Before pushing, Mushak shows a preflight
summary (commit, branch, working tree) and asks for confirmation if you are on a
different branch or have uncommitted changes.

```bash
mushak deploy
```

**Flags:**
- `-f, --force`: Force push to server
- `--no-cache`: Build without Docker build cache
- `--dry-run`: Show the deployment preflight without deploying
- `-y, --yes`: Skip confirmation prompts (non-interactive/CI)

### `mushak status`

Show the current deployment status: deployed commit, last deployment, running
containers, env file, Caddy service/domain.

```bash
mushak status
mushak status --json
```

### `mushak info`

Show local Mushak configuration (`.mushak/mushak.yaml`), `mushak.yaml` project
config and local environment file without connecting to the server.

```bash
mushak info
mushak info --json
```

### `mushak open`

Open the app URL in your default browser, or only print it with `--print`.

```bash
mushak open
mushak open /admin
mushak open --print
```

### `mushak doctor`

Run local, DNS and server diagnostics (config, git remote, Docker/Compose, Caddy,
deploy hook, containers, env file, disk usage).

```bash
mushak doctor
```

### `mushak releases`

List the deployment history with commit subjects, timestamps, build methods and
cached rollback image availability.

```bash
mushak releases
mushak releases --json
mushak releases --limit 10
```

### `mushak apps`

List all Mushak applications on a server with domain, deployed commit and running
containers. Uses `.mushak/mushak.yaml` if present or accepts `USER@HOST`.

```bash
mushak apps
mushak apps root@your-server.com
```

### `mushak destroy`

Remove an app from the server.

```bash
mushak destroy
```

**Flags:**
- `--host`: Server address (optional if config exists)
- `--user`: SSH username (optional if config exists)
- `--app`: App name (optional if config exists)
- `--force`: Skip confirmation prompt
- `--dry-run`: Preview which containers, volumes, images and paths would be removed
- `--keep-volumes` / `--keep-data`: Preserve Docker volumes

### `mushak upgrade` (alias: `mushak update`)

Update mushak to the latest version.

```bash
mushak upgrade
```

**Flags:**
- `--check`: Check for updates without installing

### `mushak version`

Show the current version.

```bash
mushak version
```

### `mushak redeploy`

Trigger a redeployment of the current version.

```bash
mushak redeploy
```

### `mushak containers`

List running containers for the application.

```bash
mushak containers
```

### `mushak logs`

Show logs from your application. By default prints the last lines and exits; use
`--follow` to stream live logs.

```bash
mushak logs
mushak logs -f
```

**Flags:**
- `-f, --follow`: Follow log output (default: false)
- `-n, --tail`: Number of lines to show (default: 100)
- `-c, --container`: Filter logs by container name
- `--service`: Select a service by name (alias for `--container`)
- `--since`: Show logs since a timestamp or duration (e.g. `10m`)
- `--timestamps`: Show timestamps in log output

### `mushak shell` (alias: `mushak exec`)

Open an interactive shell in your application container.

```bash
mushak shell
```

**Global flags:**
- `-y, --yes`: Automatically confirm prompts (non-interactive/CI)
- `--no-input`: Disable interactive prompts (requires flags/SHA arguments or `--yes`)
- `-q, --quiet`: Suppress non-essential progress output
- `--no-color`: Disable colored output

### Environment Variable Management

Mushak provides several commands to manage environment variables:

**Priority system:**
1. First checks for `.env.prod` on the server
2. Falls back to `.env` if `.env.prod` doesn't exist
3. Creates `.env.prod` by default if neither exists
4. During deployment, copies the environment file to each release

**Commands:**

```bash
# Set individual variables and redeploy
mushak env set DATABASE_PASSWORD=secret RAILS_MASTER_KEY=abc123

# Upload entire .env file
mushak env push              # Auto-detects .env.prod, .env.production, or .env
mushak env push .env.prod    # Upload specific file
mushak env push --deploy     # Upload and immediately redeploy

# Download from server
mushak env pull              # Downloads to local .env.prod (backs up existing to .env.prod.bak)

# Compare local vs server
mushak env diff              # Shows differences (keys only)
mushak env diff --reveal     # Also shows differing values

# Inspect and manage variables on the server
mushak env list              # Values masked
mushak env list --reveal
mushak env list --json
mushak env get DATABASE_PASSWORD
mushak env unset OLD_VAR     # Removes variable and redeploys
mushak env edit              # Opens server env in $EDITOR, uploads and redeploys
```


## Examples

### Node.js App with Dockerfile

```dockerfile
FROM node:18-alpine
WORKDIR /app
COPY package*.json ./
RUN npm install
COPY . .
EXPOSE 3000
CMD ["npm", "start"]
```

```yaml
# mushak.yaml
internal_port: 3000
health_path: /health
```

### Multi-Service App with Docker Compose

This example shows a complete setup with web server, background worker, and database using environment variables.

```yaml
# docker-compose.yml
services:
  postgres:
    image: postgres:16
    volumes:
      - postgres_data:/var/lib/postgresql/data
    environment:
      POSTGRES_USER: ${DATABASE_USERNAME:-postgres}
      POSTGRES_PASSWORD: ${DATABASE_PASSWORD}
      POSTGRES_DB: myapp_production
    # Don't expose ports externally - services communicate internally
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U postgres"]
      interval: 10s
      timeout: 5s
      retries: 5

  web:
    build: .
    depends_on:
      postgres:
        condition: service_healthy
    env_file:
      - .env.prod
    environment:
      DATABASE_HOST: postgres
      DATABASE_PORT: 5432
      RAILS_ENV: production
    # Don't specify ports - Mushak handles this dynamically
    volumes:
      - app_storage:/app/storage
    healthcheck:
      test: ["CMD-SHELL", "curl -f http://localhost:3000/health || exit 1"]
      interval: 30s
      timeout: 10s
      retries: 3

  worker:
    build: .
    command: bundle exec sidekiq
    depends_on:
      postgres:
        condition: service_healthy
    env_file:
      - .env.prod
    environment:
      DATABASE_HOST: postgres
      DATABASE_PORT: 5432
      RAILS_ENV: production
    volumes:
      - app_storage:/app/storage

volumes:
  postgres_data:
  app_storage:
```

```yaml
# mushak.yaml
internal_port: 3000
health_path: /health
health_timeout: 60
```

```bash
# .env.prod (gitignored)
DATABASE_PASSWORD=your-secure-password
DATABASE_USERNAME=postgres
RAILS_MASTER_KEY=your-master-key
SECRET_KEY_BASE=your-secret-key
```

**How Mushak handles this setup:**

1. **Service Detection**: Mushak automatically detects the `web` service for routing (ignores `postgres` and `worker`)
2. **Port Mapping**: Creates a dynamic port mapping (e.g., 8000:3000) only for the `web` service
3. **Environment Files**:
   - During `mushak init`, prompts to upload your local `.env.prod`
   - During deployment, copies `/var/www/myapp/.env.prod` to each release directory
   - All services can access the variables via `env_file: .env.prod`
4. **Service Startup Order**:
   - `postgres` starts first, waits for health check
   - `web` and `worker` start after postgres is healthy
   - Only `web` is exposed via Caddy reverse proxy
5. **Internal Communication**: Services communicate via internal Docker network (no exposed ports needed)
6. **Smart Redeployments**:
   - **Infrastructure services** (`postgres`) are automatically detected and kept running
   - **Application services** (`web`, `worker`) are rebuilt and restarted
   - Database stays up, no connection drops, no data loss

**Deployment flow:**

```bash
# Initialize (auto-uploads .env.prod if exists)
mushak init root@1.2.3.4
# Domain: myapp.com
# App name [myapp]:
# ✓ Found local .env.prod with 4 variables (DATABASE_PASSWORD, RAILS_MASTER_KEY, +2 more)
# → Upload to server? [Y/n]: y
# ✓ Uploaded .env.prod to server

# First Deploy
mushak deploy
# → Environment file: .env.prod ✓
# → Detecting build method...
#   Service name: web (detected web service)
#   Infrastructure services: postgres
#   Application services: web worker
# → Building and starting containers...
#   postgres: started ✓
#   web: building... healthy ✓
#   worker: building... running ✓

# Second Deploy (after code changes)
mushak deploy
# → Environment file: .env.prod ✓
#   Infrastructure services: postgres
#   Application services: web worker
# → Ensuring infrastructure services are running...
#   postgres: already running ✓ (not restarted)
# → Building and deploying application services...
#   web: building... healthy ✓
#   worker: building... running ✓
```

**Managing environment variables:**

```bash
# Update variables and redeploy
mushak env set DATABASE_PASSWORD=new-password

# Upload entire .env.prod file
mushak env push

# Download from server (for team sync)
mushak env pull

# Compare local vs server
mushak env diff
```

**Important notes:**

- **No port conflicts**: Don't specify `ports:` in your docker-compose.yml for the web service. Mushak dynamically assigns ports (8000-9000 range) to avoid conflicts between deployments.
- **Service naming**: Services with "web" in the name are automatically detected. If you use a different name, create a `mushak.yaml` with `service_name: your-service`.
- **Container naming**: Avoid setting `container_name:` in docker-compose.yml. Let Mushak manage naming for proper isolation between deployments. If you must use custom names, `mushak logs` and `mushak shell` will still work.
- **Volume persistence**: Docker volumes are **ALWAYS preserved** across deployments. Mushak never uses `docker compose down -v`, so database data, uploaded files, and other persistent storage remain intact even after multiple deployments.
- **Zero-downtime**: Old containers keep running until new ones pass health checks, then Mushak switches traffic and cleans up old containers (but keeps volumes).

## Multi-App Deployment

Deploy multiple apps on the same server:

```bash
# App 1
cd ~/projects/app1
mushak init user@server.com --domain app1.com

# App 2
cd ~/projects/app2
mushak init user@server.com --domain app2.com
```

Each app gets its own:
- Git repository
- Deployment directory
- Caddy configuration
- Port assignment

## Server Structure

```
/var/repo/
  ├── app1.git/          # Bare Git repo
  ├── app2.git/

/var/www/
  ├── app1/
  │   ├── abc123/        # Deployment by commit SHA
  │   └── def456/
  ├── app2/

/etc/caddy/
  ├── Caddyfile          # Main config (imports apps)
  └── apps/
      ├── app1.caddy     # Per-app reverse proxy config
      └── app2.caddy
```

## Troubleshooting

### Deployment Failed

Check the output from `mushak deploy`. Common issues:
- Health check timeout (increase in `mushak.yaml`)
- Port already in use (mushak will find another)
- Build errors (fix Dockerfile/docker-compose.yml)

### SSH Connection Failed

- Verify SSH access: `ssh user@server.com`
- Check SSH key path: `--key ~/.ssh/id_rsa`
- Ensure server allows SSH connections

### Domain Not Working

- Verify DNS points to your server: `dig app.example.com`
- Check Caddy is running: `ssh user@server.com sudo systemctl status caddy`
- View Caddy logs: `ssh user@server.com sudo journalctl -u caddy -f`

## Security Considerations

- Uses SSH key-based authentication
- Server requires passwordless sudo for Docker and Caddy operations
- HTTPS automatically configured by Caddy
- Containers run in isolated Docker networks

## Roadmap

- [ ] GitHub Actions integration
- [x] Rollback to previous deployment
- [x] Log viewing (`mushak logs`)
- [x] SSH access (`mushak exec`)
- [x] Environment variable management (`mushak env set`)
- [ ] Database migrations support
- [ ] Custom health check commands

## Contributing

Contributions are welcome! Please open an issue or submit a pull request.

## License

MIT License - see LICENSE file for details

## Credits

Built with:
- [Cobra](https://github.com/spf13/cobra) - CLI framework
- [Caddy](https://caddyserver.com/) - Reverse proxy
- [Docker](https://www.docker.com/) - Containerization
- [go-github-selfupdate](https://github.com/rhysd/go-github-selfupdate) - Self-update

## Support

- GitHub Issues: [github.com/hmontazeri/mushak/issues](https://github.com/hmontazeri/mushak/issues)
- Documentation: [hmontazeri.github.io/mushak](https://hmontazeri.github.io/mushak/)

