package hooks

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGeneratePostReceiveHook_Syntax(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not available")
	}

	scripts := []struct {
		name    string
		app     string
		domain  string
		branch  string
		noCache bool
		port    int
		health  string
		timeout int
	}{
		{"defaults", "myapp", "myapp.example.com", "main", false, 0, "", 0},
		{"configured", "my-app", "app.example.com", "feature/x", true, 3000, "/health", 60},
		{"empty", "", "", "", false, 0, "", 0},
	}

	for _, tt := range scripts {
		t.Run(tt.name, func(t *testing.T) {
			script := GeneratePostReceiveHook(tt.app, tt.domain, tt.branch, tt.noCache, tt.port, tt.health, tt.timeout)
			path := filepath.Join(t.TempDir(), "hook.sh")
			if err := os.WriteFile(path, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			out, err := exec.Command("bash", "-n", path).CombinedOutput()
			if err != nil {
				t.Fatalf("bash syntax check failed: %v\n%s\nscript:\n%s", err, out, script)
			}
		})
	}
}

func TestGeneratePostReceiveHook_ConfigPriorityAndServiceName(t *testing.T) {
	script := GeneratePostReceiveHook("myapp", "myapp.com", "main", false, 3000, "/health", 45)

	checks := []string{
		"CFG_INTERNAL_PORT=3000",
		`CFG_HEALTH_PATH="/health"`,
		"CFG_HEALTH_TIMEOUT=45",
		"service_name:",
		"CONFIG_SERVICE_NAME",
		"(from mushak.yaml)",
		"restart: unless-stopped",
		"COMPOSE_VOLUMES",
		"name: mushak-${APP_NAME}-infra_${vol}",
		"DEPLOY_ID",
		"PREVIOUS_DEPLOY_DIR",
		"cleanup_failed_deploy",
		"caddy validate",
	}
	for _, c := range checks {
		if !strings.Contains(script, c) {
			t.Errorf("hook missing %q", c)
		}
	}
}
