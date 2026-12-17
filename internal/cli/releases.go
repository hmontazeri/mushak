package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"text/tabwriter"

	"github.com/hmontazeri/mushak/internal/config"
	"github.com/hmontazeri/mushak/internal/server"
	"github.com/hmontazeri/mushak/internal/ui"
	"github.com/spf13/cobra"
)

var (
	releasesJSON  bool
	releasesLimit int
)

var releasesCmd = &cobra.Command{
	Use:   "releases",
	Short: "List deployment history for the app",
	Long: `Releases lists the recorded deployments of the application, newest first,
including commit SHA, commit subject, deployment time, build method and whether
a rollback image is still cached.`,
	RunE: runReleases,
}

func init() {
	rootCmd.AddCommand(releasesCmd)
	releasesCmd.Flags().BoolVar(&releasesJSON, "json", false, "Output releases as JSON")
	releasesCmd.Flags().IntVarP(&releasesLimit, "limit", "n", 20, "Maximum number of deployments to show (0 = all)")
}

type releasesOutput struct {
	App      string                    `json:"app"`
	Server   string                    `json:"server"`
	Releases []server.DeploymentRecord `json:"releases"`
}

func runReleases(cmd *cobra.Command, args []string) error {
	cfg, err := config.LoadDeployConfig()
	if err != nil {
		return fmt.Errorf("failed to load config: %w\nHave you run 'mushak init'?", err)
	}

	client, executor, err := connectDeploy(cfg)
	if err != nil {
		return err
	}
	defer client.Close()

	records, err := server.ListDeploymentRecords(executor, cfg.AppName, releasesLimit)
	if err != nil {
		return fmt.Errorf("failed to load deployment history: %w", err)
	}

	output := releasesOutput{
		App:      cfg.AppName,
		Server:   fmt.Sprintf("%s@%s", cfg.User, cfg.Host),
		Releases: records,
	}

	if releasesJSON {
		encoded, err := json.MarshalIndent(output, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(encoded))
		return nil
	}

	ui.PrintHeader("Mushak Releases")
	ui.PrintKeyValue("App", cfg.AppName)
	ui.PrintKeyValue("Server", output.Server)
	println()

	if len(records) == 0 {
		ui.PrintWarning("No deployments recorded yet")
		ui.PrintInfo("Deploy with 'mushak deploy' to create the first release.")
		return nil
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(w, "SHA\tDEPLOYED\tMETHOD\tPORT\tIMAGE\tSUBJECT")
	for _, rec := range records {
		sha := rec.SHA
		if rec.IsCurrent {
			sha += "*"
		}
		method := rec.Method
		if method == "" {
			method = "-"
		}
		port := rec.Port
		if port == "" {
			port = "-"
		}
		image := "no"
		if rec.HasImage {
			image = "yes"
		}
		subject := rec.Subject
		if subject == "" {
			subject = "-"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n",
			sha,
			formatTimestamp(rec.Timestamp),
			method,
			port,
			image,
			truncateText(subject, 70),
		)
	}
	w.Flush()
	println()
	ui.PrintInfo("* = current deployment")
	println()
	return nil
}
