package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenerateRollbackScript_SyntaxAndContents(t *testing.T) {
	script := generateRollbackScript("myapp", "myapp.example.com", "abc1234")

	required := []string{
		"APP_NAME=\"myapp\"",
		"DOMAIN=\"myapp.example.com\"",
		"TARGET_SHA=\"abc1234\"",
		"cleanup_failed_rollback",
		"mushak-${APP_NAME}-infra",
		"mushak-${APP_NAME}-infra_${vol}",
		"${IMAGE_REPO}:${TARGET_SHA}-${app_svc}",
		"--no-deps --no-build",
		"caddy validate",
		"Caddy configuration validation failed",
	}
	for _, want := range required {
		if !strings.Contains(script, want) {
			t.Errorf("rollback script missing %q", want)
		}
	}

	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not available")
	}
	path := filepath.Join(t.TempDir(), "rollback.sh")
	if err := os.WriteFile(path, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("bash", "-n", path).CombinedOutput(); err != nil {
		t.Fatalf("bash syntax check failed: %v\n%s", err, out)
	}
}
