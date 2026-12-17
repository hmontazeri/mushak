package config

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	// App names end up in file paths, Docker container names, compose project
	// names and shell scripts. Keep them to a safe, lowercase subset.
	appNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

	// Domain names (optionally with a port) are embedded in the generated
	// Caddy config and post-receive hook.
	domainRe = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9.-]*[a-zA-Z0-9])?(:[0-9]{1,5})?$`)

	// Git branch names end up in refspecs and the hook's branch filter.
	branchRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._/-]*$`)
)

// ValidateAppName checks that an app name is safe to use in paths, container
// names and shell scripts.
func ValidateAppName(name string) error {
	if name == "" {
		return fmt.Errorf("app name is required")
	}
	if len(name) > 50 {
		return fmt.Errorf("app name must be at most 50 characters long")
	}
	if !appNameRe.MatchString(name) {
		return fmt.Errorf("invalid app name %q: use only lowercase letters, digits, '-' and '_', starting with a letter or digit", name)
	}
	return nil
}

// ValidateDomain checks that a domain is a valid hostname (optionally with a
// port) and safe to embed in a Caddy site block.
func ValidateDomain(domain string) error {
	if domain == "" {
		return fmt.Errorf("domain is required")
	}
	if len(domain) > 253 {
		return fmt.Errorf("domain must be at most 253 characters long")
	}
	if !domainRe.MatchString(domain) {
		return fmt.Errorf("invalid domain %q", domain)
	}
	return nil
}

// ValidateBranch checks that a Git branch name is safe for refspecs and the
// generated hook.
func ValidateBranch(branch string) error {
	if branch == "" {
		return fmt.Errorf("branch is required")
	}
	if strings.Contains(branch, "..") || strings.HasSuffix(branch, "/") || strings.HasSuffix(branch, ".lock") {
		return fmt.Errorf("invalid branch name %q", branch)
	}
	if !branchRe.MatchString(branch) {
		return fmt.Errorf("invalid branch name %q", branch)
	}
	return nil
}

// SanitizeAppName turns an arbitrary directory name into a valid app name,
// e.g. "My Cool App" -> "my-cool-app".
func SanitizeAppName(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	var b strings.Builder
	lastDash := false
	for _, r := range name {
		valid := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-'
		if valid {
			b.WriteRune(r)
			lastDash = r == '-'
			continue
		}
		if !lastDash {
			b.WriteRune('-')
			lastDash = true
		}
	}
	result := strings.Trim(b.String(), "-_")
	if len(result) > 50 {
		result = result[:50]
	}
	if result == "" {
		result = "app"
	}
	return result
}
