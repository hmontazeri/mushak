package hooks

import (
	"fmt"
	"strings"
)

// escapeShellDoubleQuoted makes a value safe to embed inside a double-quoted
// bash string in the generated hook script.
func escapeShellDoubleQuoted(value string) string {
	replacer := strings.NewReplacer(
		`\`, `\\`,
		`"`, `\"`,
		`$`, `\$`,
		"`", "\\`",
	)
	return replacer.Replace(value)
}

// GeneratePostReceiveHook generates the post-receive hook script
func GeneratePostReceiveHook(appName, domain, branch string, noCache bool, internalPort int, healthPath string, healthTimeout int) string {
	buildOpts := ""
	if noCache {
		buildOpts = "--no-cache"
	}

	healthPath = strings.TrimSpace(healthPath)
	if healthPath != "" && !strings.HasPrefix(healthPath, "/") {
		healthPath = "/" + healthPath
	}

	appName = escapeShellDoubleQuoted(appName)
	domain = escapeShellDoubleQuoted(domain)
	branch = escapeShellDoubleQuoted(branch)
	buildOpts = escapeShellDoubleQuoted(buildOpts)
	healthPath = escapeShellDoubleQuoted(healthPath)

	return fmt.Sprintf(`#!/bin/bash
set -e

# Configuration
APP_NAME="%s"
DOMAIN="%s"
DEPLOY_BRANCH="%s"
BUILD_OPTS="%s"

# Configured overrides from mushak init/deploy (highest priority when set)
CFG_INTERNAL_PORT=%d
CFG_HEALTH_PATH="%s"
CFG_HEALTH_TIMEOUT=%d

# Default values if not specified anywhere
INTERNAL_PORT=80
HEALTH_PATH="/"
HEALTH_TIMEOUT=30

# Deployment state for failure cleanup
DEPLOY_ACTIVE=0
DEPLOY_SUCCEEDED=0
CLEANUP_DONE=0
BUILD_METHOD=""
CONTAINER_NAME=""
PROJECT_NAME=""

cleanup_failed_deploy() {
    if [ "$DEPLOY_ACTIVE" != "1" ] || [ "$DEPLOY_SUCCEEDED" = "1" ] || [ "$CLEANUP_DONE" = "1" ]; then
        return 0
    fi
    CLEANUP_DONE=1
    echo "Rolling back..."
    # Stop and remove the new container(s)
    if [ "$BUILD_METHOD" = "compose" ]; then
        docker compose -p $PROJECT_NAME down 2>/dev/null || true
    elif [ -n "$CONTAINER_NAME" ]; then
        docker stop $CONTAINER_NAME 2>/dev/null || true
        docker rm $CONTAINER_NAME 2>/dev/null || true
    fi

    # Restore the current symlink and remove only a newly created release dir
    if [ -n "$PREVIOUS_DEPLOY_DIR" ] && [ "$PREVIOUS_DEPLOY_DIR" != "$DEPLOY_DIR" ]; then
        ln -snf "$PREVIOUS_DEPLOY_DIR" "$CURRENT_LINK" 2>/dev/null || true
    elif [ -z "$PREVIOUS_DEPLOY_DIR" ]; then
        rm -f "$CURRENT_LINK" 2>/dev/null || true
    fi
    if [ "$PREVIOUS_DEPLOY_DIR" != "$DEPLOY_DIR" ]; then
        rm -rf "$DEPLOY_DIR" 2>/dev/null || true
    fi
}

trap cleanup_failed_deploy EXIT

echo "========================================="
echo "Mushak Deployment Started"
echo "========================================="

while read oldrev newrev refname; do
    # Get the branch name
    BRANCH=$(git rev-parse --symbolic --abbrev-ref $refname)

    echo "Branch: $BRANCH"

    # Only deploy configured branch
    if [ "$BRANCH" != "$DEPLOY_BRANCH" ]; then
        echo "⚠ Skipping deployment for branch: $BRANCH (configured: $DEPLOY_BRANCH)"
        exit 0
    fi

    # Get short commit SHA
    SHA=$(git rev-parse --short $newrev)
    echo "Commit: $SHA"

    # Paths
    DEPLOY_DIR="/var/www/$APP_NAME/$SHA"
    CURRENT_LINK="/var/www/$APP_NAME/current"
    PREVIOUS_DEPLOY_DIR=$(readlink -f "$CURRENT_LINK" 2>/dev/null || true)

    # Use a unique deployment id for containers so redeploying the same commit
    # (mushak redeploy / env set) never collides with the running container.
    DEPLOY_ID="$SHA"
    if docker ps -a --format "{{.Names}}" | grep -q "^mushak-$APP_NAME-$DEPLOY_ID"; then
        DEPLOY_ID="${SHA}-$(date -u +%%Y%%m%%d%%H%%M%%S)"
        echo "  Existing deployment for $SHA detected, using deployment id: $DEPLOY_ID"
    fi

    PROJECT_NAME="mushak-$APP_NAME-$DEPLOY_ID"

    # Function to sanitize docker-compose.yml (remove hardcoded ports)
    sanitize_docker_compose() {
        local file=$1
        if [ -f "$file" ]; then
            # Check if ports are defined
            if grep -q "^[[:space:]]*ports:" "$file"; then
                echo "→ WARN: Removing hardcoded 'ports' from $file to prevent conflicts..."
                cp "$file" "${file}.bak"
                
                # awk script to comment out ports section
                awk '
                /^[[:space:]]*ports:/ {
                    # Capture indentation length
                    match($0, /^[[:space:]]*/)
                    current_indent = RLENGTH
                    in_ports = 1
                    print "# " $0 " (commented by Mushak)"
                    next
                }
                in_ports {
                    # Pass through empty lines
                    if ($0 ~ /^[[:space:]]*$/) {
                        print
                        next
                    }
                    
                    # Check indentation
                    match($0, /^[[:space:]]*/)
                    this_indent = RLENGTH
                    
                    if (this_indent > current_indent) {
                        print "# " $0
                        next
                    } else {
                        in_ports = 0
                    }
                }
                { print }
                ' "${file}.bak" > "$file"
            fi
        fi
    }

    echo ""
    echo "→ Finding available port..."

    # Find a free port (8000-9000)
    find_free_port() {
        local used_ports
        used_ports=$(ss -tuln 2>/dev/null || netstat -tuln 2>/dev/null || true)
        for port in {8000..9000}; do
            if ! echo "$used_ports" | grep -q ":$port "; then
                echo $port
                return 0
            fi
        done
        echo "ERROR: No free ports available in range 8000-9000" >&2
        exit 1
    }

    HOST_PORT=$(find_free_port)
    echo "  Using port: $HOST_PORT"

    echo ""
    echo "→ Checking out code to $DEPLOY_DIR..."

    DEPLOY_ACTIVE=1

    # Create deployment directory
    mkdir -p $DEPLOY_DIR

    # Checkout the code
    GIT_WORK_TREE=$DEPLOY_DIR git checkout -f $newrev

    cd $DEPLOY_DIR

    # Update stable symlink (used for infrastructure services consistency).
    # It is restored to the previous deployment if this deploy fails.
    ln -snf "$DEPLOY_DIR" "$CURRENT_LINK"

    # Copy environment file (try .env.prod first, then .env)
    if [ -f "/var/www/$APP_NAME/.env.prod" ]; then
        echo "→ Loading environment variables from .env.prod..."
        cp "/var/www/$APP_NAME/.env.prod" .env.prod
        # Also copy to .env for compatibility
        cp "/var/www/$APP_NAME/.env.prod" .env
    elif [ -f "/var/www/$APP_NAME/.env" ]; then
        echo "→ Loading environment variables from .env..."
        cp "/var/www/$APP_NAME/.env" .env
    else
        echo "⚠ No .env.prod or .env file found. Use 'mushak env set' to configure environment variables."
    fi

    # 1. Try to detect internal port from the project files as a fallback.
    DETECTED_PORT=0
    if [ -f "docker-compose.yml" ] || [ -f "docker-compose.yaml" ]; then
        DETECT_COMPOSE="docker-compose.yml"
        [ -f "docker-compose.yaml" ] && DETECT_COMPOSE="docker-compose.yaml"
        DETECTED_PORT=$(awk '
            BEGIN { in_web=0; in_ports=0 }
            /^  [a-zA-Z0-9_-]+:/ {
                svc=$1; sub(/:$/, "", svc)
                in_web = (svc ~ /web/) ? 1 : 0
                in_ports = 0
                next
            }
            in_web && /^[[:space:]]*ports:/ { in_ports=1; next }
            in_web && in_ports && /^[[:space:]]*-[[:space:]]*/ {
                val=$0
                sub(/^[[:space:]]*-[[:space:]]*/, "", val)
                gsub(/"/, "", val)
                n=split(val, parts, ":")
                port=parts[n]
                sub(/\/.*/, "", port)
                if (port ~ /^[0-9]+$/) { print port; exit }
            }
            in_web && in_ports && /^  [a-zA-Z0-9_-]+:/ { in_ports=0 }
        ' "$DETECT_COMPOSE" 2>/dev/null | tr -d "'" || echo 0)
    fi

    if [ "$DETECTED_PORT" -eq 0 ] && [ -f "Dockerfile" ]; then
        DETECTED_PORT=$(grep -i "^[[:space:]]*EXPOSE" Dockerfile | head -1 | awk '{print $2}' | cut -d'/' -f1 | tr -dc '0-9')
    fi
    case "$DETECTED_PORT" in
        ''|*[!0-9]*) DETECTED_PORT=0 ;;
    esac

    # 2. Sanitize files to remove hardcoded ports
    sanitize_docker_compose "docker-compose.yml"
    sanitize_docker_compose "docker-compose.yaml"

    echo ""
    echo "→ Reading configuration..."

    # Apply configuration hierarchy:
    # 1. Defaults (80, /, 30)
    # 2. Auto-detected port from compose/Dockerfile
    # 3. mushak.yaml (committed repo config)
    # 4. CFG_* values (explicit overrides from mushak deploy/redeploy/env)

    CUSTOM_PERSISTENT_SERVICES=""
    CACHE_LIMIT="24h"
    CONFIG_INTERNAL_PORT=""
    CONFIG_HEALTH_PATH=""
    CONFIG_HEALTH_TIMEOUT=""
    CONFIG_SERVICE_NAME=""

    if [ -f "mushak.yaml" ]; then
        echo "  Found mushak.yaml"

        CONFIG_INTERNAL_PORT=$(grep -E "^[[:space:]]*internal_port:" mushak.yaml | head -1 | awk '{print $2}' | tr -dc '0-9')
        CONFIG_HEALTH_PATH=$(grep -E "^[[:space:]]*health_path:" mushak.yaml | head -1 | sed -E 's/^[^:]+:[[:space:]]*//; s/[[:space:]]*$//' | tr -d "\"'")
        CONFIG_HEALTH_TIMEOUT=$(grep -E "^[[:space:]]*health_timeout:" mushak.yaml | head -1 | awk '{print $2}' | tr -dc '0-9')
        CONFIG_SERVICE_NAME=$(grep -E "^[[:space:]]*service_name:" mushak.yaml | head -1 | awk '{print $2}' | tr -d "\"'")
        CACHE_LIMIT=$(grep -E "^[[:space:]]*cache_limit:" mushak.yaml | head -1 | awk '{print $2}' | tr -d "\"'")

        if [ -n "$CONFIG_INTERNAL_PORT" ] && [ "$CONFIG_INTERNAL_PORT" -gt 0 ]; then
            INTERNAL_PORT=$CONFIG_INTERNAL_PORT
            echo "  Internal port (from mushak.yaml): $INTERNAL_PORT"
        fi
        if [ -n "$CONFIG_HEALTH_PATH" ]; then
            HEALTH_PATH="$CONFIG_HEALTH_PATH"
            echo "  Health path: $HEALTH_PATH"
        fi
        if [ -n "$CONFIG_HEALTH_TIMEOUT" ] && [ "$CONFIG_HEALTH_TIMEOUT" -gt 0 ]; then
            HEALTH_TIMEOUT=$CONFIG_HEALTH_TIMEOUT
            echo "  Health timeout: $HEALTH_TIMEOUT"
        fi
        if [ -n "$CONFIG_SERVICE_NAME" ]; then
            echo "  Service name: $CONFIG_SERVICE_NAME"
        fi
        if [ -n "$CACHE_LIMIT" ]; then
            echo "  Cache limit: $CACHE_LIMIT"
        else
            CACHE_LIMIT="24h"
        fi

        # Read persistent_services array (simple parsing)
        if grep -q "persistent_services:" mushak.yaml; then
            CUSTOM_PERSISTENT_SERVICES=$(grep -A 10 "persistent_services:" mushak.yaml | grep "^[[:space:]]*- " | sed -E 's/^[[:space:]]*-[[:space:]]*//' | tr '\n' ' ')
            echo "  Persistent services: $CUSTOM_PERSISTENT_SERVICES"
        fi
    else
        echo "  Using current config (internal_port=$INTERNAL_PORT, health_path=$HEALTH_PATH, timeout=$HEALTH_TIMEOUT, cache=$CACHE_LIMIT)"
    fi

    # Use auto-detected port if neither mushak.yaml nor an override set one
    if [ -z "$CONFIG_INTERNAL_PORT" ] && [ "$INTERNAL_PORT" -eq 80 ] && [ "$DETECTED_PORT" -gt 0 ]; then
        INTERNAL_PORT=$DETECTED_PORT
        echo "  Automatically detected port: $INTERNAL_PORT"
    fi

    # Explicit deploy/redeploy overrides have the highest priority
    if [ "$CFG_INTERNAL_PORT" -gt 0 ]; then
        INTERNAL_PORT=$CFG_INTERNAL_PORT
        echo "  Internal port (override): $INTERNAL_PORT"
    fi
    if [ -n "$CFG_HEALTH_PATH" ]; then
        HEALTH_PATH="$CFG_HEALTH_PATH"
        echo "  Health path (override): $HEALTH_PATH"
    fi
    if [ "$CFG_HEALTH_TIMEOUT" -gt 0 ]; then
        HEALTH_TIMEOUT=$CFG_HEALTH_TIMEOUT
        echo "  Health timeout (override): $HEALTH_TIMEOUT"
    fi

    # Normalize health path (must start with /)
    case "$HEALTH_PATH" in
        /*) ;;
        *) HEALTH_PATH="/$HEALTH_PATH" ;;
    esac

    echo ""
    echo "→ Detecting build method..."

    NETWORK_NAME="mushak-${APP_NAME}-net"
    docker network create $NETWORK_NAME 2>/dev/null || true

    # Detect docker-compose.yml or Dockerfile
    if [ -f "docker-compose.yml" ] || [ -f "docker-compose.yaml" ]; then
        echo "  Found docker-compose.yml"
        BUILD_METHOD="compose"

        COMPOSE_FILE="docker-compose.yml"
        [ -f "docker-compose.yaml" ] && COMPOSE_FILE="docker-compose.yaml"

        # Get the service name - use mushak.yaml override, else prefer one with 'web' in the name, otherwise use first
        if [ -n "$CONFIG_SERVICE_NAME" ]; then
            SERVICE_NAME=$CONFIG_SERVICE_NAME
            echo "  Service name: $SERVICE_NAME (from mushak.yaml)"
        else
            WEB_SERVICE=$(grep -E "^  [a-zA-Z0-9_-]*web[a-zA-Z0-9_-]*:" $COMPOSE_FILE | head -1 | sed 's/://g' | tr -d ' ')

            if [ -n "$WEB_SERVICE" ]; then
                SERVICE_NAME=$WEB_SERVICE
                echo "  Service name: $SERVICE_NAME (detected web service)"
            else
                SERVICE_NAME=$(grep -E "^  [a-zA-Z0-9_-]+:" $COMPOSE_FILE | head -1 | sed 's/://g' | tr -d ' ')
                echo "  Service name: $SERVICE_NAME (using first service - no 'web' service found)"
            fi
        fi

        # Detect infrastructure services (databases, caches, etc.) that should persist
        # These services won't be restarted on redeployments
        INFRASTRUCTURE_IMAGES="postgres|mysql|mariadb|mongodb|mongo|redis|memcached|rabbitmq|elasticsearch|timescale"

        # Get list of all services
        ALL_SERVICES=$(docker compose -p $PROJECT_NAME config --services 2>/dev/null || grep -E "^  [a-zA-Z0-9_-]+:" $COMPOSE_FILE | sed 's/://g' | tr -d ' ')

        # Identify infrastructure vs application services
        INFRA_SERVICES=""
        APP_SERVICES=""

        for service in $ALL_SERVICES; do
            # Check if service is in custom persistent list
            IS_CUSTOM_PERSISTENT=0
            for custom_svc in $CUSTOM_PERSISTENT_SERVICES; do
                if [ "$service" = "$custom_svc" ]; then
                    IS_CUSTOM_PERSISTENT=1
                    break
                fi
            done

            if [ $IS_CUSTOM_PERSISTENT -eq 1 ]; then
                INFRA_SERVICES="$INFRA_SERVICES $service"
            else
                # Check if service uses an infrastructure image
                IMAGE=$(awk -v svc="$service" '
                    $0 ~ "^  " svc ":" { in_svc=1; next }
                    in_svc && /^  [a-zA-Z0-9_-]+:/ { exit }
                    in_svc && /^[[:space:]]+image:/ { val=$2; gsub(/"/, "", val); print val; exit }
                ' "$COMPOSE_FILE" | cut -d: -f1)

                if echo "$IMAGE" | grep -qE "$INFRASTRUCTURE_IMAGES"; then
                    INFRA_SERVICES="$INFRA_SERVICES $service"
                else
                    APP_SERVICES="$APP_SERVICES $service"
                fi
            fi
        done

        # Create override file with port mapping and container name overrides
        # Override container_name for ALL services to enable zero-downtime deployments
        # Infrastructure services get static names, app services get versioned names

        CONTAINER_NAME="${PROJECT_NAME}-${SERVICE_NAME}-1"
        INFRA_PROJECT_NAME="mushak-${APP_NAME}-infra"

        # Create override file with port mapping, container name overrides, and network configuration
        cat > docker-compose.override.yml <<EOF
version: '3'
networks:
  default:
    external: true
    name: $NETWORK_NAME
services:
EOF

        # Generate configuration for all application services
        for app_svc in $APP_SERVICES; do
            cat >> docker-compose.override.yml <<EOF
  $app_svc:
    container_name: ${PROJECT_NAME}-${app_svc}
    restart: unless-stopped
EOF

            # Add port mapping for the main web service
            if [ "$app_svc" = "$SERVICE_NAME" ]; then
                cat >> docker-compose.override.yml <<EOF
    ports:
      - "$HOST_PORT:$INTERNAL_PORT"
EOF
            fi

            # Configure external_links for application services to reach infrastructure services
            # This allows app services to find infra services by their service name (hostname aliasing)
            if [ -n "$INFRA_SERVICES" ]; then
                echo "    external_links:" >> docker-compose.override.yml
                for infra_svc in $INFRA_SERVICES; do
                    # Map static container name to service name
                    echo "      - ${APP_NAME}_${infra_svc}:${infra_svc}" >> docker-compose.override.yml
                done
            fi
        done

        # Keep infrastructure services with static names (app-specific, not versioned)
        for infra_svc in $INFRA_SERVICES; do
            cat >> docker-compose.override.yml <<EOF
  $infra_svc:
    container_name: ${APP_NAME}_${infra_svc}
    restart: unless-stopped
EOF
        done

        # Keep named volumes stable across deployments by giving them an
        # explicit name (matches the infra project's historical volume prefix
        # so existing database volumes are preserved).
        COMPOSE_VOLUMES=$(awk '
            /^volumes:[[:space:]]*$/ { in_volumes=1; next }
            /^[^[:space:]#]/ { in_volumes=0 }
            in_volumes && /^  [a-zA-Z0-9_.-]+:[[:space:]]*$/ {
                key=$1; sub(/:$/, "", key); print key
            }
        ' "$COMPOSE_FILE")
        if [ -n "$COMPOSE_VOLUMES" ]; then
            echo "volumes:" >> docker-compose.override.yml
            for vol in $COMPOSE_VOLUMES; do
                echo "  $vol:" >> docker-compose.override.yml
                echo "    name: mushak-${APP_NAME}-infra_${vol}" >> docker-compose.override.yml
            done
        fi

        CONTAINER_NAME="${PROJECT_NAME}-${SERVICE_NAME}"
        echo "  Created docker-compose.override.yml"
        echo "    - Overriding container names for zero-downtime deployments"
        echo "    - Configuring shared network: $NETWORK_NAME"
        if [ -n "$INFRA_SERVICES" ]; then
            echo "    - Configuring external links for infrastructure services"
        fi

    elif [ -f "Dockerfile" ]; then
        echo "  Found Dockerfile"
        BUILD_METHOD="dockerfile"
    else
        echo "ERROR: No Dockerfile or docker-compose.yml found" >&2
        exit 1
    fi

    echo ""
    echo "→ Building and starting containers..."

    CONTAINER_NAME="mushak-$APP_NAME-$DEPLOY_ID"
    if [ "$BUILD_METHOD" = "compose" ]; then
        CONTAINER_NAME="${PROJECT_NAME}-${SERVICE_NAME}"
    fi

    if [ "$BUILD_METHOD" = "compose" ]; then
        echo "  Infrastructure services: ${INFRA_SERVICES:-none}"
        echo "  Application services: ${APP_SERVICES:-all}"

        # Note: Mushak automatically overrides container_name in docker-compose.override.yml
        # This enables zero-downtime deployments even if you have custom names

        # Start infrastructure services first if not running
        # We use a SEPARATE persistent project for infrastructure to avoid conflicts with versioned app deployments
        if [ -n "$INFRA_SERVICES" ]; then
            echo "  Ensuring infrastructure services are running..."

            # Deploy infra services using the INFRA project name
            # This ensures they persist across deployments and don't get recreated unless changed
            # We use --project-directory with a stable symlink to prevent recreation when the SHA directory changes
            for infra_svc in $INFRA_SERVICES; do
                 docker compose --project-directory "$CURRENT_LINK" -p $INFRA_PROJECT_NAME -f $COMPOSE_FILE -f docker-compose.override.yml up -d --remove-orphans $infra_svc
            done
        fi

        # Build and deploy application services only
        # We use the SHA-versioned project name for zero-downtime updates
        if [ -n "$APP_SERVICES" ]; then
            echo "  Building and deploying application services..."
            # Use --no-deps to prevent Docker from trying to interact with the infra services in THIS project scope
            # (since they are now managed by the infra project)
            # Explicitly build first if build opts are present (e.g. --no-cache)
            # 'up --build' doesn't support --no-cache so we handle it separately
            if [[ "$BUILD_OPTS" == *"--no-cache"* ]]; then
                docker compose -p $PROJECT_NAME build $BUILD_OPTS $APP_SERVICES
                docker compose -p $PROJECT_NAME up -d --no-deps $APP_SERVICES
            else
                docker compose -p $PROJECT_NAME up -d --build $BUILD_OPTS --no-deps $APP_SERVICES
            fi
        else
            # Fallback: deploy everything if we couldn't categorize
            if [[ "$BUILD_OPTS" == *"--no-cache"* ]]; then
                docker compose -p $PROJECT_NAME build $BUILD_OPTS
                docker compose -p $PROJECT_NAME up -d
            else
                docker compose -p $PROJECT_NAME up -d --build $BUILD_OPTS
            fi
        fi
    else
        # Dockerfile
        docker build $BUILD_OPTS -t $PROJECT_NAME .

        ENV_OPTS=""
        if [ -f ".env" ]; then
            ENV_OPTS="--env-file .env"
        fi

        docker rm -f $PROJECT_NAME 2>/dev/null || true
        docker run -d --name $PROJECT_NAME --restart unless-stopped --network $NETWORK_NAME $ENV_OPTS -p $HOST_PORT:$INTERNAL_PORT $PROJECT_NAME
        CONTAINER_NAME=$PROJECT_NAME
    fi

    echo "  Container started: $CONTAINER_NAME"

    echo ""
    echo "→ Waiting for service to be healthy..."

    # Health check with retry
    RETRY_COUNT=0
    until curl -sf http://localhost:$HOST_PORT$HEALTH_PATH > /dev/null 2>&1; do
        # Fail fast if the new container already exited (e.g. bad start command)
        if [ "$BUILD_METHOD" = "dockerfile" ] && ! docker ps --format '{{.Names}}' | grep -qx "$CONTAINER_NAME"; then
            echo ""
            echo "ERROR: Container exited before becoming healthy" >&2
            cleanup_failed_deploy
            exit 1
        fi

        RETRY_COUNT=$((RETRY_COUNT + 1))

        if [ $RETRY_COUNT -ge $HEALTH_TIMEOUT ]; then
            echo ""
            echo "ERROR: Health check failed after $HEALTH_TIMEOUT seconds" >&2
            cleanup_failed_deploy
            exit 1
        fi

        echo -n "."
        sleep 1
    done

    echo ""
    echo "  Service is healthy!"

    echo ""
    echo "→ Updating Caddy configuration..."

    # Update Caddy config (backup + validate before reload)
    CADDY_CONFIG="/etc/caddy/apps/$APP_NAME.caddy"
    CADDY_BACKUP_EXISTS=0
    if sudo test -f "$CADDY_CONFIG"; then
        sudo cp "$CADDY_CONFIG" "${CADDY_CONFIG}.mushak-backup"
        CADDY_BACKUP_EXISTS=1
    fi

    sudo tee "$CADDY_CONFIG" > /dev/null <<EOF
$DOMAIN {
	reverse_proxy localhost:$HOST_PORT
}
EOF

    if command -v caddy >/dev/null 2>&1 && ! sudo caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile >/dev/null 2>&1; then
        echo "ERROR: Caddy configuration validation failed, restoring previous config" >&2
        if [ "$CADDY_BACKUP_EXISTS" -eq 1 ]; then
            sudo mv "${CADDY_CONFIG}.mushak-backup" "$CADDY_CONFIG"
        else
            sudo rm -f "$CADDY_CONFIG"
        fi
        cleanup_failed_deploy
        exit 1
    fi
    if [ "$CADDY_BACKUP_EXISTS" -eq 1 ]; then
        sudo rm -f "${CADDY_CONFIG}.mushak-backup"
    fi

    # Reload Caddy
    sudo systemctl reload caddy

    # Traffic has switched to the new deployment; later cleanup errors must
    # not roll back a working deployment.
    DEPLOY_SUCCEEDED=1

    echo "  Caddy updated and reloaded"

    echo ""
    echo "→ Cleaning up old containers..."

    # Stop and remove old containers (exclude current deployment id)
    # IMPORTANT: We use 'docker compose down' WITHOUT -v flag to preserve volumes
    # This ensures database data and other persistent storage is NOT deleted
    if [ "$BUILD_METHOD" = "compose" ]; then
        DOWNED_PROJECTS=""
        for container in $(docker ps -a --format "{{.Names}}" | grep "^mushak-$APP_NAME-" | grep -v "$DEPLOY_ID"); do
            PROJECT=$(docker inspect -f '{{index .Config.Labels "com.docker.compose.project"}}' "$container" 2>/dev/null || true)
            if [ -n "$PROJECT" ] && [ "$PROJECT" != "<no value>" ]; then
                if ! echo " $DOWNED_PROJECTS " | grep -q " $PROJECT "; then
                    echo "  Stopping old project: $PROJECT"
                    # Note: No -v flag = volumes are preserved
                    docker compose -p "$PROJECT" down 2>/dev/null || true
                    DOWNED_PROJECTS="$DOWNED_PROJECTS $PROJECT"
                fi
            else
                echo "  Stopping $container"
                docker stop "$container" 2>/dev/null || true
                docker rm "$container" 2>/dev/null || true
            fi
        done
        echo "  (Volumes preserved)"
    else
        # Find old containers for this app
        docker ps -a --format "{{.Names}}" | grep "^mushak-$APP_NAME-" | grep -v "$DEPLOY_ID" | while read container; do
            echo "  Stopping $container"
            docker stop "$container" 2>/dev/null || true
            docker rm "$container" 2>/dev/null || true
        done
    fi

    # Cleanup old deployment directories (keep last 3)
    cd /var/www/$APP_NAME
    ls -t -d */ 2>/dev/null | grep -v "current" | tail -n +4 | xargs -r rm -rf

    echo ""
    echo "→ Tagging images for rollback..."

    # Image tagging and cleanup for rollback support
    # We tag images with the app name and SHA for easy identification
    IMAGE_REPO="mushak-${APP_NAME}"
    DEPLOYMENTS_FILE="/var/www/$APP_NAME/.deployments"
    KEEP_IMAGES=3

    if [ "$BUILD_METHOD" = "compose" ]; then
        # For compose, tag the built image of every application service so
        # that rollbacks can start all app services from cached images.
        if [ -n "$APP_SERVICES" ]; then
            for app_svc in $APP_SERVICES; do
                SVC_IMAGE=$(docker compose -p $PROJECT_NAME images -q $app_svc 2>/dev/null | head -1)
                if [ -n "$SVC_IMAGE" ]; then
                    docker tag "$SVC_IMAGE" "${IMAGE_REPO}:${SHA}-${app_svc}" 2>/dev/null || true
                fi
            done
        fi
        # Also tag the main web service image for rollback listings
        BUILT_IMAGE=$(docker compose -p $PROJECT_NAME images -q $SERVICE_NAME 2>/dev/null | head -1)
        if [ -n "$BUILT_IMAGE" ]; then
            docker tag "$BUILT_IMAGE" "${IMAGE_REPO}:${SHA}" 2>/dev/null || true
            docker tag "$BUILT_IMAGE" "${IMAGE_REPO}:latest" 2>/dev/null || true
            echo "  Tagged image: ${IMAGE_REPO}:${SHA}"
        fi
    else
        # For Dockerfile, tag the built image
        docker tag "$PROJECT_NAME" "${IMAGE_REPO}:${SHA}" 2>/dev/null || true
        docker tag "$PROJECT_NAME" "${IMAGE_REPO}:latest" 2>/dev/null || true
        echo "  Tagged image: ${IMAGE_REPO}:${SHA}"
    fi

    # Record deployment to manifest file (for rollback listing)
    # Format: SHA TIMESTAMP PORT BUILD_METHOD
    echo "${SHA} $(date -u +%%Y-%%m-%%dT%%H:%%M:%%SZ) ${HOST_PORT} ${BUILD_METHOD}" >> "$DEPLOYMENTS_FILE"
    echo "  Recorded deployment to manifest"

    echo ""
    echo "→ Cleaning up old images (keeping last $KEEP_IMAGES)..."

    # Remove all tags belonging to images older than the last KEEP_IMAGES
    # distinct image versions (a version can have several service tags).
    OLD_IMAGE_IDS=$(docker images "${IMAGE_REPO}" --format "{{.ID}} {{.CreatedAt}}" --filter "dangling=false" 2>/dev/null | \
        sort -k2 -r | \
        awk '!seen[$1]++ {print $1}' | \
        tail -n +$((KEEP_IMAGES + 1)))

    for image_id in $OLD_IMAGE_IDS; do
        if docker images "${IMAGE_REPO}" --format "{{.Tag}}" | grep -qx "latest"; then
            # If this happens to be the latest image, never remove its tags
            if docker inspect --format '{{.Id}}' "${IMAGE_REPO}:latest" 2>/dev/null | grep -q "$image_id"; then
                continue
            fi
        fi
        TAGS=$(docker images "${IMAGE_REPO}" --format "{{.ID}} {{.Tag}}" 2>/dev/null | awk -v id="$image_id" '$1==id && $2!="latest" {print $2}')
        for tag in $TAGS; do
            echo "  Removing old image: ${IMAGE_REPO}:${tag}"
            docker rmi "${IMAGE_REPO}:${tag}" 2>/dev/null || true
        done
    done

    # Also cleanup old project-specific images that are no longer tagged
    # These are images like mushak-myapp-abc123f that we can safely remove
    docker images --format "{{.Repository}}:{{.Tag}}" | grep "^mushak-${APP_NAME}-" | grep -v "$DEPLOY_ID" | while read old_image; do
        echo "  Removing old build image: $old_image"
        docker rmi "$old_image" 2>/dev/null || true
    done

    # Prune dangling images and build cache to free up space
    docker image prune -f > /dev/null 2>&1 || true

    # Use CACHE_LIMIT for builder prune.
    # A storage size (e.g. 10GB) keeps that much cache; a duration (e.g. 24h)
    # prunes cache older than that.
    if [[ "$CACHE_LIMIT" =~ ^[0-9]+([.][0-9]+)?(kB|MB|GB|TB|KiB|MiB|GiB|TiB|B)$ ]]; then
        docker builder prune -f --keep-storage "$CACHE_LIMIT" > /dev/null 2>&1 || true
    elif [[ "$CACHE_LIMIT" =~ ^[0-9]+[hms]$ ]]; then
        docker builder prune -f --filter "until=$CACHE_LIMIT" > /dev/null 2>&1 || true
    else
        docker builder prune -f > /dev/null 2>&1 || true
    fi
    echo "  Pruned dangling images and build cache (limit: $CACHE_LIMIT)"

    echo ""
    echo "========================================="
    echo "✓ Deployment Successful!"
    echo "========================================="
    echo "App: $APP_NAME"
    echo "SHA: $SHA"
    echo "Port: $HOST_PORT"
    echo "URL: https://$DOMAIN"
    echo "========================================="
done
`, appName, domain, branch, buildOpts, internalPort, healthPath, healthTimeout)
}
