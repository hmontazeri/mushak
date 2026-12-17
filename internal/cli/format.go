package cli

import "strings"

// formatTimestamp turns an ISO manifest timestamp into a readable form.
func formatTimestamp(timestamp string) string {
	timestamp = strings.TrimSpace(timestamp)
	if len(timestamp) > 19 {
		timestamp = timestamp[:19]
	}
	timestamp = strings.Replace(timestamp, "T", " ", 1)
	return timestamp
}

// truncateText shortens a string to max runes with an ellipsis.
func truncateText(s string, max int) string {
	if max <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	if max <= 3 {
		return string(runes[:max])
	}
	return string(runes[:max-3]) + "..."
}
