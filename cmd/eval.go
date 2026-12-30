package cmd

import (
	"fmt"
	"io"
	"time"

	"github.com/sebrandon1/go-toolbox/cliout"
	"github.com/sebrandon1/go-toolbox/confkit"
	"github.com/sebrandon1/go-toolbox/httpx"
	"github.com/sebrandon1/rosetta"
	"github.com/sebrandon1/rosetta/inventory"
	"github.com/sebrandon1/rosetta/scope"
	"github.com/spf13/cobra"
)

// Environment variables for the O2IMS inventory.
const (
	envO2IMSURL          = "ROSETTA_O2IMS_URL"
	envO2IMSInventoryURL = "ROSETTA_O2IMS_INVENTORY_URL"
	envO2IMSToken        = "ROSETTA_O2IMS_TOKEN"
)

type evalFlags struct {
	thanosFlags
	sel          selection
	clusters     []string
	nodes        []string
	o2imsURL     string
	inventoryURL string
	records      bool
	parallel     int
	stream       bool
	start        string
	end          string
	step         time.Duration
}

func newEvalCommand(opts *options) *cobra.Command {
	ef := &evalFlags{}
	c := &cobra.Command{
		Use:   "eval [MEASURE...]",
		Short: "Evaluate measures against a live ACM Thanos (read-only)",
		Long: `eval runs measures against a live ACM Observability Thanos query endpoint and
prints the resulting O-RAN records. Queries are instant by default. Supply
--start and --end (RFC3339) with --step (a duration) for a range query.

The bearer token comes from $` + envToken + `; the URL from --thanos-url or $` + envThanosURL + `.

With --o2ims-url, resource IDs come from the hub's O2IMS cluster and inventory
APIs (token from $` + envO2IMSToken + `): series that name no inventory object are
reported as UNRESOLVED_IDENTITY, and the summary shows the ACM clusterID
cross-check. Without it, resource IDs are derived from series labels
(class/cluster/node), which suits offline use.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			ef.sel.names = args
			return runEval(cmd, opts, ef)
		},
	}
	f := c.Flags()
	ef.register(f)
	f.BoolVar(&ef.sel.tier0, "tier0", false, "evaluate the Tier-0 measures")
	f.BoolVar(&ef.sel.all, "all", false, "evaluate every measure in the catalog")
	f.StringVar(&ef.sel.class, "class", "", "measure class, when a name exists in several")
	f.StringSliceVar(&ef.clusters, "cluster", nil, "managed cluster name (repeatable, required)")
	f.StringSliceVar(&ef.nodes, "node", nil, "narrow node-level measures to these nodes")
	f.StringVar(&ef.o2imsURL, "o2ims-url", confkit.EnvString(envO2IMSURL, ""), "O2IMS API root; resolves resource IDs through the inventory")
	f.StringVar(&ef.inventoryURL, "o2ims-inventory-url", confkit.EnvString(envO2IMSInventoryURL, ""), "O2IMS inventory API root, when served apart from --o2ims-url")
	f.BoolVar(&ef.records, "records", true, "list records (table output)")
	f.IntVar(&ef.parallel, "concurrency", 1, "queries to run at once")
	f.BoolVar(&ef.stream, "stream", false, "print records as NDJSON as each outcome arrives; the summary goes to stderr")
	f.StringVar(&ef.start, "start", "", "range start (RFC3339)")
	f.StringVar(&ef.end, "end", "", "range end (RFC3339, inclusive)")
	f.DurationVar(&ef.step, "step", 0, "positive range step (e.g. 5m)")
	c.MarkFlagsRequiredTogether("start", "end", "step")
	_ = c.MarkFlagRequired("cluster")
	c.MarkFlagsMutuallyExclusive("tier0", "all")
	return c
}

// The Thanos client serializes timestamps and steps to milliseconds. The
// engine materializes every point before querying, so bound the grid too.
func (ef *evalFlags) evalRange() (*rosetta.Range, error) {
	start, err := time.Parse(time.RFC3339, ef.start)
	if err != nil {
		return nil, fmt.Errorf("--start must be RFC3339: %w", err)
	}
	end, err := time.Parse(time.RFC3339, ef.end)
	if err != nil {
		return nil, fmt.Errorf("--end must be RFC3339: %w", err)
	}
	if end.Before(start) {
		return nil, fmt.Errorf("--end must not be before --start")
	}
	if ef.step <= 0 {
		return nil, fmt.Errorf("--step must be positive")
	}
	if ef.step%time.Millisecond != 0 || start.Nanosecond()%1e6 != 0 || end.Nanosecond()%1e6 != 0 {
		return nil, fmt.Errorf("--start, --end and --step must have millisecond precision or coarser")
	}
	const maxPoints = 11000
	if (end.UnixMilli()-start.UnixMilli())/ef.step.Milliseconds() >= maxPoints {
		return nil, fmt.Errorf("range exceeds %d points; increase --step", maxPoints)
	}
	return &rosetta.Range{Start: start, End: end, Step: ef.step}, nil
}

func printRange(w io.Writer, r *rosetta.Range) error {
	if r == nil {
		return nil
	}
	_, err := fmt.Fprintf(w, "Range: %s to %s (step %s)\n", r.Start.Format(time.RFC3339Nano), r.End.Format(time.RFC3339Nano), r.Step)
	return err
}

func runEval(cmd *cobra.Command, opts *options, ef *evalFlags) error {
	if ef.inventoryURL != "" && ef.o2imsURL == "" {
		return fmt.Errorf("--o2ims-inventory-url needs --o2ims-url")
	}
	var interval *rosetta.Range
	if cmd.Flags().Changed("start") {
		var err error
		interval, err = ef.evalRange()
		if err != nil {
			return err
		}
	}
	httpOpts, querier, err := ef.connect()
	if err != nil {
		return err
	}
	cat, err := rosetta.NewDefaultCatalog()
	if err != nil {
		return err
	}
	ms, err := ef.sel.resolve(cat)
	if err != nil {
		return err
	}
	eng := newEngine(cat, querier, ef.renderOptions())
	eng.Concurrency = ef.parallel
	var resolver *inventory.Resolver
	if ef.o2imsURL != "" {
		resolver = newInventoryResolver(ef.o2imsURL, ef.inventoryURL, httpOpts)
		eng.Resolver = resolver
	}
	req := newRequest(ms, clusterScope(ef.clusters, ef.nodes))
	req.Range = interval
	if ef.stream {
		if err := streamResult(cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr(), eng, req); err != nil {
			return err
		}
		if err := printRange(cmd.ErrOrStderr(), interval); err != nil {
			return err
		}
		return printResolverStats(cmd.ErrOrStderr(), resolver)
	}
	res, err := eng.Evaluate(cmd.Context(), req)
	if err != nil {
		return err
	}
	if err := printResult(cmd.OutOrStdout(), opts.output, cat, res, ef.records); err != nil {
		return err
	}
	if opts.output == cliout.FormatJSON {
		return nil
	}
	if err := printRange(cmd.OutOrStdout(), interval); err != nil {
		return err
	}
	return printResolverStats(cmd.OutOrStdout(), resolver)
}

// newInventoryResolver builds a Resolver over the O2IMS APIs, with the same
// TLS settings and timeout as the Thanos client.
func newInventoryResolver(baseURL, inventoryURL string, opts httpx.Options) *inventory.Resolver { //nolint:gocritic // copied once per run
	client := inventory.NewClient(baseURL, confkit.EnvString(envO2IMSToken, ""), opts)
	client.InventoryBaseURL = inventoryURL
	return &inventory.Resolver{Lister: client}
}

// printResolverStats reports the clusterID cross-check of an inventory
// resolver. It prints nothing without one.
func printResolverStats(w io.Writer, r *inventory.Resolver) error {
	if r == nil {
		return nil
	}
	s := r.Stats()
	_, err := fmt.Fprintf(w, "\nclusterID cross-check: %d checked, %d mismatched\n", s.ClusterIDChecked, s.ClusterIDMismatched)
	return err
}

// clusterScope builds the request scope: each named cluster, narrowed to nodes.
func clusterScope(names, nodes []string) []scope.Cluster {
	out := make([]scope.Cluster, len(names))
	for i, name := range names {
		out[i] = scope.Cluster{Name: name, Nodes: nodes}
	}
	return out
}
