package cli

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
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
	for _, name := range []string{"yes", "no-color", "no-input", "quiet"} {
		if rootCmd.PersistentFlags().Lookup(name) == nil {
			t.Errorf("root should have --%s flag", name)
		}
	}
	if rootCmd.PersistentFlags().Lookup("yes").Shorthand != "y" {
		t.Error("--yes should have shorthand -y")
	}
	if rootCmd.PersistentFlags().Lookup("quiet").Shorthand != "q" {
		t.Error("--quiet should have shorthand -q")
	}
}

func TestEnvExtendedCommands(t *testing.T) {
	for _, cmd := range []*cobra.Command{envListCmd, envGetCmd, envUnsetCmd, envEditCmd} {
		if cmd == nil {
			t.Fatal("env command should not be nil")
		}
	}
	if envListCmd.Flags().Lookup("reveal") == nil {
		t.Error("env list should have --reveal")
	}
	if envListCmd.Flags().Lookup("json") == nil {
		t.Error("env list should have --json")
	}
	if envDiffCmd.Flags().Lookup("reveal") == nil {
		t.Error("env diff should have --reveal")
	}
}

func TestRemoveEnvKeys(t *testing.T) {
	content := "# comment\nA=1\nexport B=2\nC=3\n\n"
	got := removeEnvKeys(content, map[string]bool{"A": true, "B": true})
	want := "# comment\nC=3\n\n"
	if got != want {
		t.Errorf("removeEnvKeys = %q, want %q", got, want)
	}
}

func TestOpenInfoCommandsAndFlags(t *testing.T) {
	if openCmd.Use != "open [path]" {
		t.Errorf("openCmd.Use = %q", openCmd.Use)
	}
	if infoCmd.Use != "info" {
		t.Errorf("infoCmd.Use = %q", infoCmd.Use)
	}
	if openCmd.Flags().Lookup("print") == nil {
		t.Error("open should have --print")
	}
	if infoCmd.Flags().Lookup("json") == nil {
		t.Error("info should have --json")
	}
}

func TestDestroyExtendedFlags(t *testing.T) {
	for _, name := range []string{"dry-run", "keep-volumes", "keep-data"} {
		if destroyCmd.Flags().Lookup(name) == nil {
			t.Errorf("destroy should have --%s", name)
		}
	}
}

func TestShellServiceFlagAndAlias(t *testing.T) {
	if shellCmd.Flags().Lookup("service") == nil {
		t.Error("shell should have --service")
	}
	found := false
	for _, alias := range shellCmd.Aliases {
		if alias == "exec" {
			found = true
		}
	}
	if !found {
		t.Error("shell should have alias exec")
	}
}

func TestAppsJSONFlag(t *testing.T) {
	if appsCmd.Flags().Lookup("json") == nil {
		t.Error("apps should have --json")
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
