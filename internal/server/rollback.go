package server

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"github.com/hmontazeri/mushak/internal/config"
	"github.com/hmontazeri/mushak/internal/ssh"
	"github.com/hmontazeri/mushak/internal/ui"
)

// DeploymentVersion represents a deployed version available for rollback
type DeploymentVersion struct {
	SHA       string
	Timestamp string
	Port      string
	Method    string
	HasImage  bool
	HasDir    bool
	IsCurrent bool
}

// ListVersions lists available versions for rollback
func ListVersions(executor *ssh.Executor, appName string) ([]DeploymentVersion, error) {
	// Get current deployment SHA
	currentSHA, err := getCurrentSHA(executor, appName)
	if err != nil {
		currentSHA = ""
	}

	// Read deployment manifest
	manifestCmd := fmt.Sprintf("cat /var/www/%s/.deployments 2>/dev/null || echo ''", appName)
	manifest, _ := executor.Run(manifestCmd)

	// Get available tagged images
	imageCmd := fmt.Sprintf("docker images mushak-%s --format '{{.Tag}}' 2>/dev/null | grep -v latest || echo ''", appName)
	imagesOutput, _ := executor.Run(imageCmd)
	availableImages := make(map[string]bool)
	for _, tag := range strings.Split(strings.TrimSpace(imagesOutput), "\n") {
		if tag != "" {
			availableImages[tag] = true
		}
	}

	// Get available deployment directories
	dirCmd := fmt.Sprintf("ls -d /var/www/%s/*/ 2>/dev/null | xargs -I {} basename {} | grep -v current || echo ''", appName)
	dirsOutput, _ := executor.Run(dirCmd)
	availableDirs := make(map[string]bool)
	for _, dir := range strings.Split(strings.TrimSpace(dirsOutput), "\n") {
		if dir != "" && dir != "current" {
			availableDirs[dir] = true
		}
	}

	// Parse manifest and build version list
	var versions []DeploymentVersion
	indexBySHA := make(map[string]int)

	scanner := bufio.NewScanner(strings.NewReader(manifest))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		parts := strings.Fields(line)
		if len(parts) < 2 {
			continue
		}

		sha := parts[0]
		timestamp := parts[1]
		port := ""
		method := ""
		if len(parts) >= 3 {
			port = parts[2]
		}
		if len(parts) >= 4 {
			method = parts[3]
		}

		if idx, exists := indexBySHA[sha]; exists {
			// Keep the latest entry for redeployments of the same SHA
			versions[idx].Timestamp = timestamp
			versions[idx].Port = port
			versions[idx].Method = method
			continue
		}

		version := DeploymentVersion{
			SHA:       sha,
			Timestamp: timestamp,
			Port:      port,
			Method:    method,
			HasImage:  availableImages[sha],
			HasDir:    availableDirs[sha],
			IsCurrent: sha == currentSHA,
		}

		// Only include versions that have an image (can be rolled back to)
		if version.HasImage {
			indexBySHA[sha] = len(versions)
			versions = append(versions, version)
		}
	}

	// Reverse to show newest first
	for i, j := 0, len(versions)-1; i < j; i, j = i+1, j-1 {
		versions[i], versions[j] = versions[j], versions[i]
	}

	return versions, nil
}

// getCurrentSHA gets the SHA of the currently deployed version
func getCurrentSHA(executor *ssh.Executor, appName string) (string, error) {
	// Try to get from running container
	cmd := fmt.Sprintf("docker ps --filter 'name=mushak-%s-' --format '{{.Names}}' | head -1 | sed 's/mushak-%s-//' | cut -d'-' -f1", appName, appName)
	sha, err := executor.Run(cmd)
	if err == nil && strings.TrimSpace(sha) != "" {
		return strings.TrimSpace(sha), nil
	}

	// Fallback: check the current symlink
	cmd = fmt.Sprintf("readlink /var/www/%s/current 2>/dev/null | xargs basename", appName)
	sha, err = executor.Run(cmd)
	if err == nil && strings.TrimSpace(sha) != "" {
		return strings.TrimSpace(sha), nil
	}

	return "", fmt.Errorf("could not determine current deployment")
}

// ExecuteRollback performs a rollback to the specified SHA
func ExecuteRollback(executor *ssh.Executor, cfg *config.DeployConfig, targetSHA string) error {
	appName := cfg.AppName
	domain := cfg.Domain

	ui.PrintInfo(fmt.Sprintf("Rolling back to version %s...", targetSHA))

	// Verify the target image exists
	checkCmd := fmt.Sprintf("docker images mushak-%s:%s -q", appName, targetSHA)
	imageID, err := executor.Run(checkCmd)
	if err != nil || strings.TrimSpace(imageID) == "" {
		return fmt.Errorf("image not found for SHA %s. Cannot rollback", targetSHA)
	}

	// Check if deployment directory exists
	deployDir := fmt.Sprintf("/var/www/%s/%s", appName, targetSHA)
	dirCheckCmd := fmt.Sprintf("test -d %s && echo 'exists'", deployDir)
	dirExists, _ := executor.Run(dirCheckCmd)

	if strings.TrimSpace(dirExists) != "exists" {
		return fmt.Errorf("deployment directory not found for SHA %s. Cannot rollback", targetSHA)
	}

	// Execute rollback script on server
	rollbackScript := generateRollbackScript(appName, domain, targetSHA)

	fmt.Println("----------------------------------------")
	if err := executor.StreamRun(rollbackScript, os.Stdout, os.Stderr); err != nil {
		return fmt.Errorf("rollback failed: %w", err)
	}
	fmt.Println("----------------------------------------")

	return nil
}

// generateRollbackScript generates a bash script to perform the rollback
func generateRollbackScript(appName, domain, targetSHA string) string {
	return fmt.Sprintf(`#!/bin/bash
set -e

APP_NAME="%s"
DOMAIN="%s"
TARGET_SHA="%s"
DEPLOY_DIR="/var/www/$APP_NAME/$TARGET_SHA"
CURRENT_LINK="/var/www/$APP_NAME/current"
PROJECT_NAME="mushak-$APP_NAME-$TARGET_SHA"
IMAGE_REPO="mushak-$APP_NAME"
NETWORK_NAME="mushak-${APP_NAME}-net"
INFRA_PROJECT_NAME="mushak-${APP_NAME}-infra"

# Rollback state for failure cleanup
ROLLBACK_ACTIVE=0
ROLLBACK_SUCCEEDED=0
ROLLBACK_CLEANED=0
BUILD_METHOD=""
CONTAINER_NAME=""

cleanup_failed_rollback() {
    if [ "$ROLLBACK_ACTIVE" != "1" ] || [ "$ROLLBACK_SUCCEEDED" = "1" ] || [ "$ROLLBACK_CLEANED" = "1" ]; then
        return 0
    fi
    ROLLBACK_CLEANED=1
    echo "Rolling back failed attempt..."
    if [ "$BUILD_METHOD" = "compose" ]; then
        docker compose -p $PROJECT_NAME down 2>/dev/null || true
    elif [ -n "$CONTAINER_NAME" ]; then
        docker stop "$CONTAINER_NAME" 2>/dev/null || true
        docker rm "$CONTAINER_NAME" 2>/dev/null || true
    fi
}

trap cleanup_failed_rollback EXIT

echo "========================================="
echo "Mushak Rollback Started"
echo "========================================="
echo "App: $APP_NAME"
echo "Target: $TARGET_SHA"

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

cd "$DEPLOY_DIR"

# Ensure network exists
docker network create $NETWORK_NAME 2>/dev/null || true

echo ""
echo "→ Reading configuration..."

INTERNAL_PORT=80
HEALTH_PATH="/"
HEALTH_TIMEOUT=30
CACHE_LIMIT="24h"
CONFIG_SERVICE_NAME=""
CUSTOM_PERSISTENT_SERVICES=""

if [ -f "mushak.yaml" ]; then
    CONFIG_INTERNAL_PORT=$(grep -E "^[[:space:]]*internal_port:" mushak.yaml | head -1 | awk '{print $2}' | tr -dc '0-9')
    CONFIG_HEALTH_PATH=$(grep -E "^[[:space:]]*health_path:" mushak.yaml | head -1 | sed -E 's/^[^:]+:[[:space:]]*//; s/[[:space:]]*$//' | tr -d "\"'")
    CONFIG_HEALTH_TIMEOUT=$(grep -E "^[[:space:]]*health_timeout:" mushak.yaml | head -1 | awk '{print $2}' | tr -dc '0-9')
    CONFIG_SERVICE_NAME=$(grep -E "^[[:space:]]*service_name:" mushak.yaml | head -1 | awk '{print $2}' | tr -d "\"'")
    if grep -q "persistent_services:" mushak.yaml; then
        CUSTOM_PERSISTENT_SERVICES=$(grep -A 10 "persistent_services:" mushak.yaml | grep "^[[:space:]]*- " | sed -E 's/^[[:space:]]*-[[:space:]]*//' | tr '\n' ' ')
    fi
    if [ -n "$CONFIG_INTERNAL_PORT" ] && [ "$CONFIG_INTERNAL_PORT" -gt 0 ]; then
        INTERNAL_PORT=$CONFIG_INTERNAL_PORT
    fi
    if [ -n "$CONFIG_HEALTH_PATH" ]; then
        HEALTH_PATH=$CONFIG_HEALTH_PATH
    fi
    if [ -n "$CONFIG_HEALTH_TIMEOUT" ] && [ "$CONFIG_HEALTH_TIMEOUT" -gt 0 ]; then
        HEALTH_TIMEOUT=$CONFIG_HEALTH_TIMEOUT
    fi
fi

case "$HEALTH_PATH" in
    /*) ;;
    *) HEALTH_PATH="/$HEALTH_PATH" ;;
esac

echo ""
echo "→ Detecting deployment method..."

CONTAINER_NAME=""
ROLLBACK_SERVICES=""

if [ -f "docker-compose.yml" ] || [ -f "docker-compose.yaml" ]; then
    BUILD_METHOD="compose"
    COMPOSE_FILE="docker-compose.yml"
    [ -f "docker-compose.yaml" ] && COMPOSE_FILE="docker-compose.yaml"

    if [ -n "$CONFIG_SERVICE_NAME" ]; then
        SERVICE_NAME=$CONFIG_SERVICE_NAME
    else
        WEB_SERVICE=$(grep -E "^  [a-zA-Z0-9_-]*web[a-zA-Z0-9_-]*:" $COMPOSE_FILE | head -1 | sed 's/://g' | tr -d ' ')
        if [ -n "$WEB_SERVICE" ]; then
            SERVICE_NAME=$WEB_SERVICE
        else
            SERVICE_NAME=$(grep -E "^  [a-zA-Z0-9_-]+:" $COMPOSE_FILE | head -1 | sed 's/://g' | tr -d ' ')
        fi
    fi
    echo "  Method: docker-compose"
    echo "  Service: $SERVICE_NAME"

    INFRASTRUCTURE_IMAGES="postgres|mysql|mariadb|mongodb|mongo|redis|memcached|rabbitmq|elasticsearch|timescale"
    ALL_SERVICES=$(docker compose -p $PROJECT_NAME config --services 2>/dev/null || grep -E "^  [a-zA-Z0-9_-]+:" $COMPOSE_FILE | sed 's/://g' | tr -d ' ')

    INFRA_SERVICES=""
    APP_SERVICES=""
    for service in $ALL_SERVICES; do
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

    # Generate override matching the hook's convention: tagged images for app
    # services, static infra names/links, shared network and stable volumes.
    cat > docker-compose.override.yml <<EOF
version: '3'
networks:
  default:
    external: true
    name: $NETWORK_NAME
services:
EOF

    for app_svc in $APP_SERVICES; do
        SVC_IMG="${IMAGE_REPO}:${TARGET_SHA}-${app_svc}"
        if ! docker image inspect "$SVC_IMG" >/dev/null 2>&1; then
            if [ "$app_svc" = "$SERVICE_NAME" ] && docker image inspect "${IMAGE_REPO}:${TARGET_SHA}" >/dev/null 2>&1; then
                SVC_IMG="${IMAGE_REPO}:${TARGET_SHA}"
            else
                echo "  WARN: no cached rollback image for service '$app_svc', skipping" >&2
                continue
            fi
        fi
        ROLLBACK_SERVICES="$ROLLBACK_SERVICES $app_svc"

        cat >> docker-compose.override.yml <<EOF
  $app_svc:
    image: $SVC_IMG
    container_name: ${PROJECT_NAME}-${app_svc}
    restart: unless-stopped
EOF
        if [ "$app_svc" = "$SERVICE_NAME" ]; then
            cat >> docker-compose.override.yml <<EOF
    ports:
      - "$HOST_PORT:$INTERNAL_PORT"
EOF
        fi
        if [ -n "$INFRA_SERVICES" ]; then
            echo "    external_links:" >> docker-compose.override.yml
            for infra_svc in $INFRA_SERVICES; do
                echo "      - ${APP_NAME}_${infra_svc}:${infra_svc}" >> docker-compose.override.yml
            done
        fi
    done

    for infra_svc in $INFRA_SERVICES; do
        cat >> docker-compose.override.yml <<EOF
  $infra_svc:
    container_name: ${APP_NAME}_${infra_svc}
    restart: unless-stopped
EOF
    done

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

    # Ensure infrastructure services are running (under the persistent project)
    for infra_svc in $INFRA_SERVICES; do
        docker compose --project-directory "$DEPLOY_DIR" -p $INFRA_PROJECT_NAME -f $COMPOSE_FILE -f docker-compose.override.yml up -d --remove-orphans $infra_svc
    done

    # Start the application services from the cached rollback images
    if [ -z "$ROLLBACK_SERVICES" ]; then
        echo "ERROR: no startable services found for rollback (missing cached images)" >&2
        exit 1
    fi
    ROLLBACK_ACTIVE=1
    docker compose -p $PROJECT_NAME down 2>/dev/null || true
    docker compose -p $PROJECT_NAME up -d --no-deps --no-build $ROLLBACK_SERVICES
    CONTAINER_NAME="${PROJECT_NAME}-${SERVICE_NAME}"
else
    BUILD_METHOD="dockerfile"
    if ! docker image inspect "${IMAGE_REPO}:${TARGET_SHA}" >/dev/null 2>&1; then
        echo "ERROR: image not found for SHA $TARGET_SHA. Cannot rollback" >&2
        exit 1
    fi
    ROLLBACK_ACTIVE=1
    CONTAINER_NAME="$PROJECT_NAME"
    echo "  Method: Dockerfile"

    ENV_OPTS=""
    if [ -f ".env" ]; then
        ENV_OPTS="--env-file .env"
    fi

    docker rm -f "$CONTAINER_NAME" 2>/dev/null || true
    docker run -d --name "$CONTAINER_NAME" --restart unless-stopped --network "$NETWORK_NAME" $ENV_OPTS -p "$HOST_PORT:$INTERNAL_PORT" "${IMAGE_REPO}:${TARGET_SHA}"
fi

echo "  Container started: $CONTAINER_NAME"

echo ""
echo "→ Waiting for service to be healthy..."

RETRY_COUNT=0
until curl -sf "http://localhost:$HOST_PORT$HEALTH_PATH" > /dev/null 2>&1; do
    if [ "$BUILD_METHOD" = "dockerfile" ] && ! docker ps --format '{{.Names}}' | grep -qx "$CONTAINER_NAME"; then
        echo ""
        echo "ERROR: Container exited before becoming healthy" >&2
        cleanup_failed_rollback
        exit 1
    fi

    RETRY_COUNT=$((RETRY_COUNT + 1))

    if [ $RETRY_COUNT -ge $HEALTH_TIMEOUT ]; then
        echo ""
        echo "ERROR: Health check failed after $HEALTH_TIMEOUT seconds" >&2
        cleanup_failed_rollback
        exit 1
    fi

    echo -n "."
    sleep 1
done

echo ""
echo "  Service is healthy!"

echo ""
echo "→ Updating Caddy configuration..."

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
    cleanup_failed_rollback
    exit 1
fi
if [ "$CADDY_BACKUP_EXISTS" -eq 1 ]; then
    sudo rm -f "${CADDY_CONFIG}.mushak-backup"
fi

# Reload Caddy
sudo systemctl reload caddy

# Traffic has switched; cleanup errors must not roll back a live deployment.
ROLLBACK_SUCCEEDED=1

echo "  Caddy updated and reloaded"

# Update current symlink
ln -snf "$DEPLOY_DIR" "$CURRENT_LINK"

echo ""
echo "→ Stopping old containers..."

# Stop old containers (exclude the rollback target)
DOWNED_PROJECTS=""
for container in $(docker ps -a --format "{{.Names}}" | grep "^mushak-$APP_NAME-" | grep -v "$TARGET_SHA"); do
    PROJECT=$(docker inspect -f '{{index .Config.Labels "com.docker.compose.project"}}' "$container" 2>/dev/null || true)
    if [ -n "$PROJECT" ] && [ "$PROJECT" != "<no value>" ]; then
        if ! echo " $DOWNED_PROJECTS " | grep -q " $PROJECT "; then
            docker compose -p "$PROJECT" down 2>/dev/null || true
            DOWNED_PROJECTS="$DOWNED_PROJECTS $PROJECT"
        fi
    else
        echo "  Stopping $container"
        docker stop "$container" 2>/dev/null || true
        docker rm "$container" 2>/dev/null || true
    fi
done

# Record rollback in deployment manifest
DEPLOYMENTS_FILE="/var/www/$APP_NAME/.deployments"
echo "${TARGET_SHA} $(date -u +%%Y-%%m-%%dT%%H:%%M:%%SZ) ${HOST_PORT} rollback" >> "$DEPLOYMENTS_FILE"

echo ""
echo "========================================="
echo "✓ Rollback Successful!"
echo "========================================="
echo "App: $APP_NAME"
echo "SHA: $TARGET_SHA"
echo "Port: $HOST_PORT"
echo "URL: https://$DOMAIN"
echo "========================================="
`, appName, domain, targetSHA)
}
