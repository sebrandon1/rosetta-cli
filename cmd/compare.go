package cmd

import (
	"context"
	"fmt"
	"io"
	"reflect"
	"strconv"
	"time"

	"github.com/sebrandon1/go-toolbox/cliout"
	"github.com/sebrandon1/rosetta"
	"github.com/sebrandon1/rosetta/catalog"
	"github.com/sebrandon1/rosetta/render"
	"github.com/sebrandon1/rosetta/scope"
	"github.com/sebrandon1/rosetta/thanos"
)

// slowQuerier adds a fixed delay to every query, standing in for the network
// round trip a live Thanos costs. Spoofed fixtures answer instantly, and a
// demo with no latency would show no difference between the two runs.
type slowQuerier struct {
	inner thanos.Querier
	delay time.Duration
}

func (q slowQuerier) Query(ctx context.Context, promql string, at time.Time) (thanos.Result, error) {
	if q.delay > 0 {
		select {
		case <-time.After(q.delay):
		case <-ctx.Done():
			return thanos.Result{}, ctx.Err()
		}
	}
	return q.inner.Query(ctx, promql, at)
}

// runCompare evaluates the same request twice, sequentially and concurrently,
// and prints both timings, the record counts and the unique-query count.
func runCompare(ctx context.Context, w io.Writer, c *catalog.Catalog, fx thanos.Querier, ropts render.Options,
	ms []*catalog.Mapping, cl scope.Cluster, parallel int, latency time.Duration) error {

	if parallel < 2 {
		return fmt.Errorf("--concurrency must be at least 2 for --compare, got %d", parallel)
	}
	querier := slowQuerier{inner: fx, delay: latency}
	req := newRequest(ms, []scope.Cluster{cl})

	run := func(n int) (rosetta.Result, time.Duration, error) {
		eng := newEngine(c, querier, ropts)
		eng.Concurrency = n
		start := time.Now()
		res, err := eng.Evaluate(ctx, req)
		return res, time.Since(start), err
	}

	sequential, seqTook, err := run(1)
	if err != nil {
		return err
	}
	concurrent, concTook, err := run(parallel)
	if err != nil {
		return err
	}

	unique, total := uniqueQueries(ms, cl, ropts)
	speedup := 0.0
	if concTook > 0 {
		speedup = float64(seqTook) / float64(concTook)
	}
	rows := [][]string{
		{"sequential", "1", seqTook.Round(time.Millisecond).String(), strconv.Itoa(len(sequential.Records)), strconv.Itoa(unique) + " of " + strconv.Itoa(total)},
		{"concurrent", strconv.Itoa(parallel), concTook.Round(time.Millisecond).String(), strconv.Itoa(len(concurrent.Records)), strconv.Itoa(unique) + " of " + strconv.Itoa(total)},
	}
	if err := cliout.PrintTable(w, []string{"PASS", "CONCURRENCY", "WALL", "RECORDS", "QUERIES"}, rows); err != nil {
		return err
	}

	same := reflect.DeepEqual(sequential, concurrent)
	if _, err := fmt.Fprintf(w, "\nidentical output: %s\n", yesNo(same)); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "simulated latency per query: %s\n", latency); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "speedup: %.1fx\n", speedup); err != nil {
		return err
	}
	if !same {
		return fmt.Errorf("concurrent output differs from sequential")
	}
	return nil
}

// uniqueQueries counts the distinct rendered queries behind the selection and
// the total number of (mapping, cluster) steps that render at all.
func uniqueQueries(ms []*catalog.Mapping, cl scope.Cluster, ropts render.Options) (int, int) {
	seen := map[string]struct{}{}
	total := 0
	for _, m := range ms {
		q, err := render.Render(m, cl, ropts)
		if err != nil {
			continue
		}
		total++
		seen[q] = struct{}{}
	}
	return len(seen), total
}
