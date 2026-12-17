package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNormalizeAppConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mushak.yaml")
	content := `internal_port: 0
health_path: health
health_timeout: -5
`
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if cfg.InternalPort != 80 {
		t.Errorf("InternalPort = %d, want 80", cfg.InternalPort)
	}
	if cfg.HealthPath != "/health" {
		t.Errorf("HealthPath = %q, want /health", cfg.HealthPath)
	}
	if cfg.HealthTimeout != 30 {
		t.Errorf("HealthTimeout = %d, want 30", cfg.HealthTimeout)
	}
	if cfg.CacheLimit != "24h" {
		t.Errorf("CacheLimit = %q, want 24h", cfg.CacheLimit)
	}
}

func TestValidateAppName(t *testing.T) {
	valid := []string{"myapp", "my-app", "my_app", "app2", "a"}
	for _, name := range valid {
		if err := ValidateAppName(name); err != nil {
			t.Errorf("ValidateAppName(%q) unexpectedly failed: %v", name, err)
		}
	}
	invalid := []string{"", "MyApp", "my app", "my.app", "-app", "app;rm -rf /", "app/../x"}
	for _, name := range invalid {
		if err := ValidateAppName(name); err == nil {
			t.Errorf("ValidateAppName(%q) should have failed", name)
		}
	}
}

func TestValidateDomain(t *testing.T) {
	valid := []string{"example.com", "app.example.com", "localhost:8080", "sub-domain.example.co.uk"}
	for _, domain := range valid {
		if err := ValidateDomain(domain); err != nil {
			t.Errorf("ValidateDomain(%q) unexpectedly failed: %v", domain, err)
		}
	}
	invalid := []string{"", "exa mple.com", "example.com\nfoo", "http://example.com", "example.com{", "-example.com"}
	for _, domain := range invalid {
		if err := ValidateDomain(domain); err == nil {
			t.Errorf("ValidateDomain(%q) should have failed", domain)
		}
	}
}

func TestValidateBranch(t *testing.T) {
	valid := []string{"main", "production", "feature/new-thing", "release_1.2"}
	for _, branch := range valid {
		if err := ValidateBranch(branch); err != nil {
			t.Errorf("ValidateBranch(%q) unexpectedly failed: %v", branch, err)
		}
	}
	invalid := []string{"", "feature branch", "main;rm -rf /", "a..b", "-bad", "trailing/"}
	for _, branch := range invalid {
		if err := ValidateBranch(branch); err == nil {
			t.Errorf("ValidateBranch(%q) should have failed", branch)
		}
	}
}

func TestSanitizeAppName(t *testing.T) {
	tests := map[string]string{
		"My Cool App": "my-cool-app",
		"my_app":      "my_app",
		"---":         "app",
		"Äpp":         "pp",
	}
	for in, want := range tests {
		if got := SanitizeAppName(in); got != want {
			t.Errorf("SanitizeAppName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDeployConfigPortAndKeyRoundTrip(t *testing.T) {
	dir := t.TempDir()
	orig, _ := os.Getwd()
	defer os.Chdir(orig)
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}

	in := &DeployConfig{
		AppName:    "myapp",
		Host:       "example.com",
		User:       "deploy",
		Domain:     "myapp.com",
		Branch:     "main",
		RemoteName: "mushak",
		Port:       "2222",
		KeyPath:    "/tmp/key",
	}
	if err := SaveDeployConfig(in); err != nil {
		t.Fatal(err)
	}
	out, err := LoadDeployConfig()
	if err != nil {
		t.Fatal(err)
	}
	if out.Port != "2222" {
		t.Errorf("Port = %q, want 2222", out.Port)
	}
	if out.KeyPath != "/tmp/key" {
		t.Errorf("KeyPath = %q, want /tmp/key", out.KeyPath)
	}
}
