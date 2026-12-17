package server

import (
	"bufio"
	"fmt"
	"strings"

	"github.com/hmontazeri/mushak/internal/ssh"
)

// DeploymentRecord represents one deployment event from the server manifest.
type DeploymentRecord struct {
	SHA       string `json:"sha"`
	Timestamp string `json:"timestamp"`
	Port      string `json:"port,omitempty"`
	Method    string `json:"method,omitempty"`
	Subject   string `json:"subject,omitempty"`
	IsCurrent bool   `json:"is_current"`
	HasImage  bool   `json:"has_image"`
	HasDir    bool   `json:"has_dir"`
}

// FetchCommitSubjects maps short commit SHAs to commit subjects using the
// server-side bare repository.
func FetchCommitSubjects(executor *ssh.Executor, appName string) map[string]string {
	subjects := make(map[string]string)
	cmd := fmt.Sprintf("git --git-dir=/var/repo/%s.git log --all --format='%%h|%%s' 2>/dev/null | head -n 300", appName)
	out, err := executor.Run(cmd)
	if err != nil {
		return subjects
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "|", 2)
		if len(parts) == 2 && parts[0] != "" {
			subjects[parts[0]] = parts[1]
		}
	}
	return subjects
}

func availabilityMaps(executor *ssh.Executor, appName string) (map[string]bool, map[string]bool) {
	imageCmd := fmt.Sprintf("docker images mushak-%s --format '{{.Tag}}' 2>/dev/null | grep -v latest || true", appName)
	imagesOutput, _ := executor.Run(imageCmd)
	availableImages := make(map[string]bool)
	for _, tag := range strings.Split(strings.TrimSpace(imagesOutput), "\n") {
		if tag != "" {
			availableImages[tag] = true
		}
	}

	dirCmd := fmt.Sprintf("ls -d /var/www/%s/*/ 2>/dev/null | xargs -I {} basename {} | grep -v current || true", appName)
	dirsOutput, _ := executor.Run(dirCmd)
	availableDirs := make(map[string]bool)
	for _, dir := range strings.Split(strings.TrimSpace(dirsOutput), "\n") {
		if dir != "" && dir != "current" {
			availableDirs[dir] = true
		}
	}
	return availableImages, availableDirs
}

// ListDeploymentRecords returns the deployment manifest history, newest first.
// limit <= 0 returns all entries.
func ListDeploymentRecords(executor *ssh.Executor, appName string, limit int) ([]DeploymentRecord, error) {
	manifestCmd := fmt.Sprintf("cat /var/www/%s/.deployments 2>/dev/null || true", appName)
	manifest, _ := executor.Run(manifestCmd)

	currentSHA, err := getCurrentSHA(executor, appName)
	if err != nil {
		currentSHA = ""
	}
	subjects := FetchCommitSubjects(executor, appName)
	availableImages, availableDirs := availabilityMaps(executor, appName)

	var records []DeploymentRecord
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
		rec := DeploymentRecord{
			SHA:       parts[0],
			Timestamp: parts[1],
			IsCurrent: parts[0] == currentSHA,
			HasImage:  availableImages[parts[0]],
			HasDir:    availableDirs[parts[0]],
			Subject:   subjects[parts[0]],
		}
		if len(parts) >= 3 {
			rec.Port = parts[2]
		}
		if len(parts) >= 4 {
			rec.Method = parts[3]
		}
		records = append(records, rec)
	}

	// Newest first
	for i, j := 0, len(records)-1; i < j; i, j = i+1, j-1 {
		records[i], records[j] = records[j], records[i]
	}

	if limit > 0 && len(records) > limit {
		records = records[:limit]
	}

	return records, nil
}
