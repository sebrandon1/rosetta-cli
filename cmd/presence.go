package cmd

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sebrandon1/go-toolbox/cliout"
	"github.com/sebrandon1/rosetta"
	"github.com/spf13/cobra"
)

type presenceFlags struct {
	thanosFlags
	clusters []string
	lookback time.Duration
	parallel int
	all      bool
}

func newPresenceCommand(opts *options) *cobra.Command {
	pf := &presenceFlags{}
	c := &cobra.Command{
		Use:   "presence",
		Short: "Check which catalog measures have source metrics on a live hub (read-only)",
		Long: `presence asks a live ACM Observability Thanos whether the source metrics of
every catalog measure have series on the given clusters. It queries source
metrics, not the rendered expressions, so an ABSENT measure names the metric
that is missing.

Statuses: PRESENT, ABSENT, NOT_RUNNABLE (the mapping is refused before any
query, with its code) and QUERY_FAILED. By default only measures that are not
PRESENT are listed; --all lists every measure.

The lookback defaults to three forwarding intervals.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runPresence(cmd, opts, pf)
		},
	}
	f := c.Flags()
	pf.register(f)
	f.StringSliceVar(&pf.clusters, "cluster", nil, "managed cluster name (repeatable, required)")
	f.DurationVar(&pf.lookback, "lookback", 0, "how far back a series counts as present (default 3x --forward-interval)")
	f.IntVar(&pf.parallel, "concurrency", 8, "queries to run at once")
	f.BoolVar(&pf.all, "all", false, "list every measure, not only those that are not PRESENT")
	_ = c.MarkFlagRequired("cluster")
	return c
}

func runPresence(cmd *cobra.Command, opts *options, pf *presenceFlags) error {
	_, querier, err := pf.connect()
	if err != nil {
		return err
	}
	cat, err := rosetta.NewDefaultCatalog()
	if err != nil {
		return err
	}
	eng := newEngine(cat, querier, pf.renderOptions())
	eng.Concurrency = pf.parallel
	rep, err := eng.CheckPresence(cmd.Context(), clusterScope(pf.clusters, nil), time.Now(), pf.lookback)
	if err != nil {
		return err
	}
	if opts.output == cliout.FormatJSON {
		return cliout.PrintJSON(cmd.OutOrStdout(), rep)
	}
	return printPresence(cmd.OutOrStdout(), rep, pf.all)
}

// printPresence lists the measures (all, or only those not PRESENT), then
// the count per status.
func printPresence(w io.Writer, rep rosetta.PresenceReport, all bool) error {
	var rows [][]string
	for _, m := range rep.Measures {
		if !all && m.Status == rosetta.PresencePresent {
			continue
		}
		rows = append(rows, []string{m.Class, m.Name, string(m.Status), presenceDetail(m)})
	}
	if len(rows) > 0 {
		if err := cliout.PrintTable(w, []string{"CLASS", "MEASURE", "STATUS", "DETAIL"}, rows); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(w); err != nil {
			return err
		}
	}
	counts := rep.Counts()
	summary := make([][]string, 0, len(counts))
	for _, s := range slices.Sorted(maps.Keys(counts)) {
		summary = append(summary, []string{string(s), strconv.Itoa(counts[s])})
	}
	if err := cliout.PrintTable(w, []string{"STATUS", "MEASURES"}, summary); err != nil {
		return err
	}
	_, err := fmt.Fprintf(w, "\n%d measures, lookback %s\n", len(rep.Measures), rep.Lookback)
	return err
}

// presenceDetail explains a status: the missing sources, the refusal code or
// the error.
func presenceDetail(m rosetta.MeasurePresence) string {
	var parts []string
	if m.Reason != "" {
		parts = append(parts, string(m.Reason))
	}
	if len(m.MissingSources) > 0 {
		parts = append(parts, "missing "+strings.Join(m.MissingSources, ", "))
	}
	if m.Detail != "" {
		parts = append(parts, m.Detail)
	}
	return strings.Join(parts, ": ")
}
