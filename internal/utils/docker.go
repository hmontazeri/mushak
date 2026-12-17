package utils

import (
	"bufio"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

var (
	dockerfileExposeRe = regexp.MustCompile(`(?i)^\s*EXPOSE\s+(.+)$`)
)

// DetectInternalPort attempts to find the port the application listens on
func DetectInternalPort() int {
	// 1. Check Dockerfile
	if port := detectFromDockerfile(); port > 0 {
		return port
	}

	// 2. Check docker-compose.yml
	if port := detectFromCompose(); port > 0 {
		return port
	}

	return 0
}

func detectFromDockerfile() int {
	f, err := os.Open("Dockerfile")
	if err != nil {
		return 0
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		matches := dockerfileExposeRe.FindStringSubmatch(line)
		if len(matches) < 2 {
			continue
		}
		// EXPOSE can list multiple ports and may include /tcp or /udp.
		for _, field := range strings.Fields(matches[1]) {
			field = strings.SplitN(field, "/", 2)[0]
			if port, err := strconv.Atoi(field); err == nil && port > 0 && port <= 65535 {
				return port
			}
		}
	}
	return 0
}

func detectFromCompose() int {
	filename := ""
	for _, candidate := range []string{"docker-compose.yml", "docker-compose.yaml", "compose.yml", "compose.yaml"} {
		if _, err := os.Stat(candidate); err == nil {
			filename = candidate
			break
		}
	}
	if filename == "" {
		return 0
	}

	data, err := os.ReadFile(filename)
	if err != nil {
		return 0
	}

	var config struct {
		Services map[string]struct {
			Ports  []yaml.Node `yaml:"ports"`
			Expose []string    `yaml:"expose"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(data, &config); err != nil || len(config.Services) == 0 {
		return 0
	}

	// Deterministic order: prefer a service with "web" in its name, otherwise
	// use the first service alphabetically.
	names := make([]string, 0, len(config.Services))
	for name := range config.Services {
		names = append(names, name)
	}
	sort.Strings(names)

	ordered := make([]string, 0, len(names))
	for _, name := range names {
		if strings.Contains(strings.ToLower(name), "web") {
			ordered = append(ordered, name)
		}
	}
	for _, name := range names {
		if !strings.Contains(strings.ToLower(name), "web") {
			ordered = append(ordered, name)
		}
	}

	for _, name := range ordered {
		svc := config.Services[name]
		for i := range svc.Ports {
			if port := portFromYAMLNode(&svc.Ports[i]); port > 0 {
				return port
			}
		}
		for _, expose := range svc.Expose {
			if port := parsePortString(expose); port > 0 {
				return port
			}
		}
	}

	return 0
}

// portFromYAMLNode extracts the container port from a compose ports entry.
// Supported forms: "8080:80", "127.0.0.1:8080:80", "80", 80,
// "80/tcp" and the long syntax {target: 80, published: 8080}.
func portFromYAMLNode(node *yaml.Node) int {
	if node == nil {
		return 0
	}
	switch node.Kind {
	case yaml.ScalarNode:
		return parsePortString(node.Value)
	case yaml.MappingNode:
		var entry struct {
			Target    yaml.Node `yaml:"target"`
			Published yaml.Node `yaml:"published"`
		}
		if err := node.Decode(&entry); err != nil {
			return 0
		}
		if port := portFromYAMLNode(&entry.Target); port > 0 {
			return port
		}
		return portFromYAMLNode(&entry.Published)
	}
	return 0
}

func parsePortString(value string) int {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}

	// The container port is the last colon-separated segment:
	// "127.0.0.1:8080:80" -> "80", "8080:80" -> "80", "80" -> "80"
	parts := strings.Split(value, ":")
	last := strings.TrimSpace(parts[len(parts)-1])

	// Strip protocol suffix ("80/tcp") and port ranges ("8000-8005")
	last = strings.SplitN(last, "/", 2)[0]
	last = strings.SplitN(last, "-", 2)[0]

	port, err := strconv.Atoi(strings.TrimSpace(last))
	if err != nil || port <= 0 || port > 65535 {
		return 0
	}
	return port
}
