package cli

import (
	"strings"
	"testing"
)

func TestNewUXCommandsRegistered(t *testing.T) {
	if statusCmd.Use != "status" {
		t.Errorf("statusCmd.Use = %q", statusCmd.Use)
	}
	if doctorCmd.Use != "doctor" {
		t.Errorf("doctorCmd.Use = %q", doctorCmd.Use)
	}
	if releasesCmd.Use != "releases" {
		t.Errorf("releasesCmd.Use = %q", releasesCmd.Use)
	}
	if appsCmd.Use != "apps [USER@HOST]" {
		t.Errorf("appsCmd.Use = %q", appsCmd.Use)
	}

	if statusCmd.Flags().Lookup("json") == nil {
		t.Error("status should have --json flag")
	}
	if releasesCmd.Flags().Lookup("json") == nil {
		t.Error("releases should have --json flag")
	}
	if releasesCmd.Flags().Lookup("limit") == nil {
		t.Error("releases should have --limit flag")
	}
	for _, name := range []string{"host", "user", "port", "key"} {
		if appsCmd.Flags().Lookup(name) == nil {
			t.Errorf("apps should have --%s flag", name)
		}
	}
}

func TestGlobalFlags(t *testing.T) {
	if rootCmd.PersistentFlags().Lookup("yes") == nil {
		t.Error("root should have --yes flag")
	}
	if rootCmd.PersistentFlags().Lookup("no-color") == nil {
		t.Error("root should have --no-color flag")
	}
	if rootCmd.PersistentFlags().Lookup("yes").Shorthand != "y" {
		t.Error("--yes should have shorthand -y")
	}
}

func TestLogsExtraFlags(t *testing.T) {
	for _, name := range []string{"service", "since", "timestamps"} {
		if logsCmd.Flags().Lookup(name) == nil {
			t.Errorf("logs should have --%s flag", name)
		}
	}
}

func TestDeployExtendedFlags(t *testing.T) {
	if deployCmd.Flags().Lookup("dry-run") == nil {
		t.Error("deploy should have --dry-run flag")
	}
}

func TestFormatHelpers(t *testing.T) {
	if got := formatTimestamp("2026-12-17T15:10:25Z"); got != "2026-12-17 15:10:25" {
		t.Errorf("formatTimestamp = %q", got)
	}
	if got := truncateText("hello world", 8); got != "hello..." {
		t.Errorf("truncateText = %q", got)
	}
	if got := truncateText("short", 10); got != "short" {
		t.Errorf("truncateText short = %q", got)
	}
}

func TestDomainHost(t *testing.T) {
	tests := map[string]string{
		"example.com":      "example.com",
		"example.com:8080": "example.com",
		"localhost:3000":   "localhost",
	}
	for in, want := range tests {
		if got := domainHost(in); got != want {
			t.Errorf("domainHost(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLogsDescriptionMentionsStreams(t *testing.T) {
	if !strings.Contains(logsCmd.Long, "streams") {
		t.Error("logs long description should mention streams")
	}
}
