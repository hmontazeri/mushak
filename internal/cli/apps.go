package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/hmontazeri/mushak/internal/config"
	"github.com/hmontazeri/mushak/internal/ssh"
	"github.com/hmontazeri/mushak/internal/ui"
	"github.com/spf13/cobra"
)

var (
	appsHost string
	appsUser string
	appsPort string
	appsKey  string
	appsJSON bool
)

var appsCmd = &cobra.Command{
	Use:   "apps [USER@HOST]",
	Short: "List all Mushak apps on the server",
	Long: `List all Mushak applications found on the server (/var/repo/*.git),
including their active domain, deployed commit and running container counts.

Connection details are taken from .mushak/mushak.yaml when present, or can be
passed via USER@HOST or --host/--user flags.`,
	RunE: withTimer(runApps),
}

func init() {
	rootCmd.AddCommand(appsCmd)
	appsCmd.Flags().StringVar(&appsHost, "host", "", "Server hostname or IP")
	appsCmd.Flags().StringVar(&appsUser, "user", "", "SSH username")
	appsCmd.Flags().StringVar(&appsPort, "port", "22", "SSH port")
	appsCmd.Flags().StringVar(&appsKey, "key", "", "SSH key path")
	appsCmd.Flags().BoolVar(&appsJSON, "json", false, "Output apps as JSON")
}

type appListRow struct {
	App     string `json:"app"`
	Domain  string `json:"domain,omitempty"`
	SHA     string `json:"sha,omitempty"`
	Running int    `json:"running"`
	Total   int    `json:"total"`
}

type appsOutput struct {
	Server string       `json:"server"`
	Apps   []appListRow `json:"apps"`
}

func runApps(cmd *cobra.Command, args []string) error {
	var cfg *config.DeployConfig
	if loaded, err := config.LoadDeployConfig(); err == nil {
		cfg = loaded
	}

	if len(args) > 0 {
		parts := splitUserHost(args[0])
		if parts == nil {
			return fmt.Errorf("invalid format. Expected USER@HOST (e.g., root@192.168.1.100)")
		}
		if appsUser == "" {
			appsUser = parts[0]
		}
		if appsHost == "" {
			appsHost = parts[1]
		}
	}

	if cfg != nil {
		if appsHost == "" {
			appsHost = cfg.Host
		}
		if appsUser == "" {
			appsUser = cfg.User
		}
		if !cmd.Flags().Changed("port") && cfg.Port != "" {
			appsPort = cfg.Port
		}
		if appsKey == "" {
			appsKey = cfg.KeyPath
		}
	}

	if appsHost == "" || appsUser == "" {
		return fmt.Errorf("server details are required. Usage: mushak apps USER@HOST (or run inside a configured app directory)")
	}
	if appsKey != "" {
		if expanded, err := expandPath(appsKey); err == nil {
			appsKey = expanded
		}
	}

	client, err := ssh.NewClient(ssh.Config{
		Host:    appsHost,
		User:    appsUser,
		Port:    appsPort,
		KeyPath: appsKey,
	})
	if err != nil {
		return fmt.Errorf("failed to create SSH client: %w", err)
	}
	if err := client.Connect(); err != nil {
		return fmt.Errorf("failed to connect to server: %w", err)
	}
	defer client.Close()

	executor := ssh.NewExecutor(client)

	script := `for repo in /var/repo/*.git; do
  [ -d "$repo" ] || continue
  app=$(basename "$repo" .git)
  current=""
  if [ -L "/var/www/$app/current" ]; then
    current=$(readlink -f "/var/www/$app/current" | xargs -r basename)
  fi
  domain=$(grep -m1 -E '^[^#[:space:]].*\{' "/etc/caddy/apps/$app.caddy" 2>/dev/null | sed 's/[[:space:]]*{.*//')
  running=$(docker ps --format '{{.Names}}' 2>/dev/null | grep -E "^mushak-${app}-|^${app}_" | wc -l | tr -d ' ')
  total=$(docker ps -a --format '{{.Names}}' 2>/dev/null | grep -E "^mushak-${app}-|^${app}_" | wc -l | tr -d ' ')
  echo "${app}|${domain}|${current}|${running}|${total}"
done`

	out, err := executor.Run(script)
	if err != nil {
		return fmt.Errorf("failed to list apps: %w", err)
	}

	var rows []appListRow
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) < 5 {
			continue
		}
		row := appListRow{App: parts[0], Domain: parts[1], SHA: parts[2]}
		fmt.Sscanf(parts[3], "%d", &row.Running)
		fmt.Sscanf(parts[4], "%d", &row.Total)
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].App < rows[j].App })
	if rows == nil {
		rows = []appListRow{}
	}

	if appsJSON {
		encoded, err := json.MarshalIndent(appsOutput{Server: fmt.Sprintf("%s@%s", appsUser, appsHost), Apps: rows}, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(encoded))
		return nil
	}

	ui.PrintHeader("Mushak Apps")
	ui.PrintKeyValue("Server", fmt.Sprintf("%s@%s", appsUser, appsHost))
	println()

	if len(rows) == 0 {
		ui.PrintWarning("No Mushak apps found on this server")
		return nil
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(w, "APP\tDOMAIN\tCOMMIT\tCONTAINERS")
	for _, row := range rows {
		domain := row.Domain
		if domain == "" {
			domain = "-"
		}
		sha := row.SHA
		if sha == "" {
			sha = "-"
		}
		status := "not deployed"
		if row.SHA != "" {
			if row.Running == 0 {
				status = fmt.Sprintf("stopped (%d/%d)", row.Running, row.Total)
			} else {
				status = fmt.Sprintf("%d/%d running", row.Running, row.Total)
			}
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", row.App, domain, sha, status)
	}
	w.Flush()
	println()
	return nil
}
