package cmd

import (
	"time"

	"github.com/sebrandon1/rosetta"
	"github.com/sebrandon1/rosetta/render"
	"github.com/sebrandon1/rosetta/scope"
	"github.com/sebrandon1/rosetta/spoof"
	"github.com/spf13/cobra"
)

func newDemoCommand(opts *options) *cobra.Command {
	var all, records, compare bool
	var nodes []string
	var parallel int
	var latency time.Duration
	cluster := "spoke-1"
	c := &cobra.Command{
		Use:   "demo",
		Short: "Run measures through the engine against spoofed Thanos data (no lab needed)",
		Long: `demo renders each measure, answers the query from spoofed but realistic Thanos
data, validates the result and projects it into O-RAN records, exactly as a
live run would. By default it runs the Tier-0 measures and lists the records;
--all runs the whole catalog and prints the outcome summary.

--compare runs the same request sequentially and concurrently and prints both
timings, the identical record count and how many queries the request collapses
to. Spoofed queries answer instantly, so --latency stands in for the round trip
a live Thanos costs.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cat, err := rosetta.NewDefaultCatalog()
			if err != nil {
				return err
			}
			sel := selection{tier0: !all, all: all}
			ms, err := sel.resolve(cat)
			if err != nil {
				return err
			}
			cl := scope.Cluster{Name: cluster}
			ropts := render.Options{SourceBindings: render.LegacyCollectorBindings()}
			fx, err := spoof.Fixture(cat, cl, nodes, ropts)
			if err != nil {
				return err
			}
			if compare {
				return runCompare(cmd.Context(), cmd.OutOrStdout(), cat, fx, ropts, ms, cl, parallel, latency)
			}
			res, err := evaluate(cmd.Context(), cat, fx, ropts, ms, []scope.Cluster{cl})
			if err != nil {
				return err
			}
			return printResult(cmd.OutOrStdout(), opts.output, cat, res, records || !all)
		},
	}
	f := c.Flags()
	f.BoolVar(&all, "all", false, "run every measure in the catalog")
	f.BoolVar(&records, "records", false, "with --all, also list every record")
	f.StringVar(&cluster, "cluster", cluster, "spoofed cluster name")
	f.StringSliceVar(&nodes, "node", []string{"master-0", "master-1", "worker-0"}, "spoofed node names")
	f.BoolVar(&compare, "compare", false, "compare sequential and concurrent evaluation of the same request")
	f.IntVar(&parallel, "concurrency", 8, "with --compare, queries to run at once")
	f.DurationVar(&latency, "latency", 10*time.Millisecond, "with --compare, simulated latency per query")
	return c
}
