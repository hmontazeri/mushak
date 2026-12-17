package utils

import (
	"os"
	"testing"
)

func TestParsePortString(t *testing.T) {
	tests := []struct {
		in   string
		want int
	}{
		{"80", 80},
		{"8080:80", 80},
		{"127.0.0.1:8080:3000", 3000},
		{"80/tcp", 80},
		{"8080:80/udp", 80},
		{"8000-8005:9000-9005", 9000},
		{"abc", 0},
		{"", 0},
		{"99999", 0},
	}
	for _, tt := range tests {
		if got := parsePortString(tt.in); got != tt.want {
			t.Errorf("parsePortString(%q) = %d, want %d", tt.in, got, tt.want)
		}
	}
}

func TestDetectInternalPort_Dockerfile(t *testing.T) {
	dir := t.TempDir()
	orig, _ := os.Getwd()
	defer os.Chdir(orig)
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile("Dockerfile", []byte("FROM node:20\n# EXPOSE 9999\nEXPOSE 3000/tcp\n"), 0644); err != nil {
		t.Fatal(err)
	}

	if got := DetectInternalPort(); got != 3000 {
		t.Errorf("DetectInternalPort() = %d, want 3000", got)
	}
}

func TestDetectInternalPort_ComposePrefersWeb(t *testing.T) {
	dir := t.TempDir()
	orig, _ := os.Getwd()
	defer os.Chdir(orig)
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}

	compose := `services:
  db:
    image: postgres:16
    ports:
      - "5432:5432"
  web:
    build: .
    ports:
      - target: 3000
        published: 8000
`
	if err := os.WriteFile("docker-compose.yml", []byte(compose), 0644); err != nil {
		t.Fatal(err)
	}

	if got := DetectInternalPort(); got != 3000 {
		t.Errorf("DetectInternalPort() = %d, want 3000", got)
	}
}

func TestDetectInternalPort_ComposeExpose(t *testing.T) {
	dir := t.TempDir()
	orig, _ := os.Getwd()
	defer os.Chdir(orig)
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}

	compose := `services:
  app:
    image: nginx
    expose:
      - "8080"
`
	if err := os.WriteFile("compose.yaml", []byte(compose), 0644); err != nil {
		t.Fatal(err)
	}

	if got := DetectInternalPort(); got != 8080 {
		t.Errorf("DetectInternalPort() = %d, want 8080", got)
	}
}
