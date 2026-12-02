// Package cmd implements the rosetta command line.
package cmd

import (
	"strings"

	"github.com/sebrandon1/go-toolbox/cliout"
	"github.com/sebrandon1/go-toolbox/cobrautil"
	"github.com/spf13/cobra"
)

// options holds the flags shared by every command.
type options struct {
	output string
}

// NewRootCommand builds the command tree. It's a constructor, not a global,
// so tests get fresh flag state.
func NewRootCommand(version string) *cobra.Command {
	opts := &options{}
	root := &cobra.Command{
		Use:   "rosetta",
		Short: "Translate O-RAN O2IMS performance measures to PromQL and back",
		Long: `rosetta drives the rosetta library: it turns O-RAN O2IMS performance measures
into PromQL against ACM Observability's Thanos, and turns the results back into
O-RAN PerformanceMeasurementRecords.

Get started:
  rosetta demo                                  Tier-0 measures on spoofed data, no lab needed
  rosetta demo --all                            the whole catalog on spoofed data
  rosetta catalog --class NodeCluster           browse the mapping catalog
  rosetta render clusterCpuCapacityCores --cluster spoke-1
  rosetta eval --tier0 --cluster spoke-1 --thanos-url https://...   run against a live hub
  rosetta presence --cluster spoke-1 --thanos-url https://...       which measures have source metrics`,
		SilenceUsage: true,
		PersistentPreRunE: func(*cobra.Command, []string) error {
			if err := cliout.ValidateFormat(opts.output, cliout.FormatTable, cliout.FormatJSON); err != nil {
				return err
			}
			opts.output = strings.ToLower(opts.output)
			return nil
		},
	}
	root.PersistentFlags().StringVarP(&opts.output, "output", "o", cliout.FormatTable, "output format: table or json")
	cobrautil.SetVersion(root, version)
	root.AddCommand(
		newDemoCommand(opts),
		newCatalogCommand(opts),
		newRenderCommand(),
		newEvalCommand(opts),
		newPresenceCommand(opts),
		newOverridesCommand(opts),
		cobrautil.NewCompletionCommand(root, "rosetta"),
	)
	return root
}

// Execute runs the CLI with signal-aware cancellation.
func Execute(version string) error {
	return cobrautil.Execute(NewRootCommand(version))
}
