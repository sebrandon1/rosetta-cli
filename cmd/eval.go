package cmd

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/sebrandon1/go-toolbox/confkit"
	"github.com/sebrandon1/go-toolbox/httpx"
	"github.com/sebrandon1/rosetta"
	"github.com/sebrandon1/rosetta/render"
	"github.com/sebrandon1/rosetta/scope"
	"github.com/sebrandon1/rosetta/thanos"
	"github.com/spf13/cobra"
)

// Environment variables read by eval.
const (
	envThanosURL = "ROSETTA_THANOS_URL"
	envToken     = "ROSETTA_TOKEN"
)

type evalFlags struct {
	sel      selection
	clusters []string
	nodes    []string
	url      string
	caFile   string
	insecure bool
	interval time.Duration
	timeout  time.Duration
	records  bool
	parallel int
	stream   bool
}

func newEvalCommand(opts *options) *cobra.Command {
	ef := &evalFlags{}
	c := &cobra.Command{
		Use:   "eval [MEASURE...]",
		Short: "Evaluate measures against a live ACM Thanos (read-only)",
		Long: `eval runs measures against a live ACM Observability Thanos query endpoint and
prints the resulting O-RAN records. It only issues instant queries.

The bearer token comes from $` + envToken + `; the URL from --thanos-url or $` + envThanosURL + `.
Resource IDs are derived from series labels (class/cluster/node), standing in
for the O2IMS inventory lookup.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			ef.sel.names = args
			return runEval(cmd, opts, ef)
		},
	}
	f := c.Flags()
	f.BoolVar(&ef.sel.tier0, "tier0", false, "evaluate the Tier-0 measures")
	f.BoolVar(&ef.sel.all, "all", false, "evaluate every measure in the catalog")
	f.StringVar(&ef.sel.class, "class", "", "measure class, when a name exists in several")
	f.StringSliceVar(&ef.clusters, "cluster", nil, "managed cluster name (repeatable, required)")
	f.StringSliceVar(&ef.nodes, "node", nil, "narrow node-level measures to these nodes")
	f.StringVar(&ef.url, "thanos-url", confkit.EnvString(envThanosURL, ""), "Thanos query URL")
	f.StringVar(&ef.caFile, "ca-file", "", "PEM CA bundle for the Thanos endpoint")
	f.BoolVar(&ef.insecure, "insecure-skip-verify", false, "skip TLS verification (lab use only)")
	f.DurationVar(&ef.interval, "forward-interval", render.DefaultForwardInterval, "ACM forwarding interval (sets the counter window)")
	f.DurationVar(&ef.timeout, "timeout", 30*time.Second, "per-query HTTP timeout")
	f.BoolVar(&ef.records, "records", true, "list records (table output)")
	f.IntVar(&ef.parallel, "concurrency", 1, "queries to run at once")
	f.BoolVar(&ef.stream, "stream", false, "print records as NDJSON as each outcome arrives; the summary goes to stderr")
	_ = c.MarkFlagRequired("cluster")
	c.MarkFlagsMutuallyExclusive("tier0", "all")
	return c
}

func runEval(cmd *cobra.Command, opts *options, ef *evalFlags) error {
	if ef.url == "" {
		return fmt.Errorf("set --thanos-url or $%s", envThanosURL)
	}
	if ef.insecure && ef.caFile != "" {
		return errors.New("--ca-file and --insecure-skip-verify are mutually exclusive")
	}
	cat, err := rosetta.NewDefaultCatalog()
	if err != nil {
		return err
	}
	ms, err := ef.sel.resolve(cat)
	if err != nil {
		return err
	}
	tlsCfg, err := tlsConfig(ef.caFile, ef.insecure)
	if err != nil {
		return err
	}
	clusters := make([]scope.Cluster, len(ef.clusters))
	for i, name := range ef.clusters {
		clusters[i] = scope.Cluster{Name: name, Nodes: ef.nodes}
	}
	querier := thanos.NewClient(ef.url, confkit.EnvString(envToken, ""), httpx.Options{Timeout: ef.timeout, TLSConfig: tlsCfg})
	ropts := render.Options{ForwardInterval: ef.interval, SourceBindings: render.LegacyCollectorBindings()}
	eng := newEngine(cat, querier, ropts)
	eng.Concurrency = ef.parallel
	req := newRequest(ms, clusters)
	if ef.stream {
		return streamResult(cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr(), eng, req)
	}
	res, err := eng.Evaluate(cmd.Context(), req)
	if err != nil {
		return err
	}
	return printResult(cmd.OutOrStdout(), opts.output, cat, res, ef.records)
}

func tlsConfig(caFile string, insecure bool) (*tls.Config, error) {
	switch {
	case insecure:
		return &tls.Config{InsecureSkipVerify: true}, nil //nolint:gosec // explicit opt-in for labs
	case caFile == "":
		return nil, nil
	}
	pem, err := os.ReadFile(caFile)
	if err != nil {
		return nil, fmt.Errorf("read CA file: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("no certificates found in %s", caFile)
	}
	return &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}, nil
}
