package cmd

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/sebrandon1/rosetta"
	"github.com/sebrandon1/rosetta/catalog"
	"github.com/sebrandon1/rosetta/render"
	"github.com/sebrandon1/rosetta/scope"
	"github.com/sebrandon1/rosetta/thanos"
)

// tier0 is the Tier-0 golden set from the Performance API proposal (section
// 9.6) that the catalog maps.
var tier0 = []string{
	"cpuUtilization", "numCpu", "load1PerCpu", "memoryUtilization", "memoryAvailableBytes",
	"memoryTotalBytes", "filesystemUtilization", "filesystemAvailBytes", "networkReceiveThroughput",
	"networkTransmitThroughput", "networkReceiveDrops", "networkTransmitDrops", "majorPageFaults",
	"diskIoUtilization", "clusterCpuUtilization", "clusterCpuUsageCores", "clusterCpuCapacityCores",
	"clusterMemoryUtilization", "clusterMemoryUsageBytes", "clusterMemoryCapacityBytes",
}

// tier0Classes are the classes the Tier-0 names belong to; the same names
// also exist as PhysicalServer measures reusing node metrics.
var tier0Classes = []string{catalog.ClassKubernetesNode, catalog.ClassNodeCluster}

// selection says which measures a command should evaluate.
type selection struct {
	names []string
	class string
	tier0 bool
	all   bool
}

// resolve returns the mappings the selection names, in a stable order.
func (s selection) resolve(c *catalog.Catalog) ([]*catalog.Mapping, error) {
	switch {
	case s.all:
		return c.Mappings, nil
	case s.tier0:
		var out []*catalog.Mapping
		for _, n := range tier0 {
			m, err := lookup(c, n, s.class, tier0Classes...)
			if err != nil {
				return nil, err
			}
			out = append(out, m)
		}
		return out, nil
	case len(s.names) == 0:
		return nil, fmt.Errorf("name one or more measures, or use --tier0 or --all")
	}
	out := make([]*catalog.Mapping, 0, len(s.names))
	for _, n := range s.names {
		m, err := lookup(c, n, s.class)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// lookup finds a mapping by measurement name. class narrows it; when class is
// empty and the name exists in several classes, prefer lists the classes to
// try in order, and an error lists the choices otherwise.
func lookup(c *catalog.Catalog, name, class string, prefer ...string) (*catalog.Mapping, error) {
	if class != "" {
		if m, ok := c.ByName(class, name); ok {
			return m, nil
		}
		return nil, fmt.Errorf("no measure %q in class %s", name, class)
	}
	var matches []*catalog.Mapping
	for _, m := range c.Mappings {
		if m.Name == name {
			matches = append(matches, m)
		}
	}
	for _, p := range prefer {
		if i := slices.IndexFunc(matches, func(m *catalog.Mapping) bool { return m.Class == p }); i >= 0 {
			return matches[i], nil
		}
	}
	switch len(matches) {
	case 0:
		return nil, fmt.Errorf("no measure named %q (try: rosetta catalog --search %s)", name, name)
	case 1:
		return matches[0], nil
	}
	classes := make([]string, len(matches))
	for i, m := range matches {
		classes[i] = m.Class
	}
	return nil, fmt.Errorf("measure %q exists in several classes (%s); pick one with --class", name, strings.Join(classes, ", "))
}

// evaluate runs the mappings ms over clusters, answering queries with q and
// resolving resources from series labels.
func evaluate(ctx context.Context, c *catalog.Catalog, q thanos.Querier, ropts render.Options, ms []*catalog.Mapping, clusters []scope.Cluster) (rosetta.Result, error) {
	return newEngine(c, q, ropts).Evaluate(ctx, newRequest(ms, clusters))
}

// newEngine builds an engine that resolves resources from series labels.
func newEngine(c *catalog.Catalog, q thanos.Querier, ropts render.Options) *rosetta.Engine {
	return &rosetta.Engine{Catalog: c, Querier: q, Resolver: labelResolver{}, Render: ropts}
}

// newRequest turns the selected mappings and clusters into one evaluation.
func newRequest(ms []*catalog.Mapping, clusters []scope.Cluster) rosetta.Request {
	ids := make([]string, len(ms))
	for i, m := range ms {
		ids[i] = m.DefinitionID
	}
	return rosetta.Request{JobID: "rosetta-cli", DefinitionIDs: ids, Clusters: clusters, At: time.Now()}
}
