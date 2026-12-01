package cmd

import (
	"errors"
	"strings"

	"github.com/sebrandon1/go-toolbox/cliout"
	"github.com/sebrandon1/rosetta"
	"github.com/sebrandon1/rosetta/catalog"
	"github.com/sebrandon1/rosetta/render"
	"github.com/sebrandon1/rosetta/scope"
	"github.com/spf13/cobra"
)

// entryStatus says whether a catalog measure can run, or why not.
type entryStatus string

const (
	statusOK           entryStatus = "ok"
	statusDisabled     entryStatus = "disabled"
	statusNeedsBinding entryStatus = "needs source binding"
	statusUnsupported  entryStatus = "unsupported"
)

// catalogEntry is one row of `rosetta catalog`.
type catalogEntry struct {
	Class  string      `json:"class"`
	Name   string      `json:"name"`
	Unit   string      `json:"unit,omitempty"`
	Status entryStatus `json:"status"`
	Detail string      `json:"detail,omitempty"`
	PromQL string      `json:"promql,omitempty"`
}

func newCatalogCommand(opts *options) *cobra.Command {
	var class, search string
	c := &cobra.Command{
		Use:   "catalog",
		Short: "List the measures in the catalog and whether each can run",
		Long: `catalog lists every measure in the vendored oran-o2ims#5313 catalog, with
rosetta's overrides applied, and says whether it can run under the legacy ACM
metrics collector. STATUS is "ok" or the reason it can't run.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cat, err := rosetta.NewDefaultCatalog()
			if err != nil {
				return err
			}
			entries := catalogEntries(cat, class, search)
			if opts.output == cliout.FormatJSON {
				return cliout.PrintJSON(cmd.OutOrStdout(), entries)
			}
			rows := make([][]string, len(entries))
			for i, e := range entries {
				rows[i] = []string{e.Class, e.Name, e.Unit, string(e.Status)}
			}
			return cliout.PrintTable(cmd.OutOrStdout(), []string{"CLASS", "NAME", "UNIT", "STATUS"}, rows)
		},
	}
	c.Flags().StringVar(&class, "class", "", "only this class (NodeCluster, KubernetesNode, PhysicalServer)")
	c.Flags().StringVar(&search, "search", "", "only names containing this text (case-insensitive)")
	return c
}

func catalogEntries(cat *catalog.Catalog, class, search string) []catalogEntry {
	opts := render.Options{SourceBindings: render.LegacyCollectorBindings()}
	example := scope.Cluster{Name: "example"}
	var out []catalogEntry
	for _, m := range cat.Mappings {
		if class != "" && !strings.EqualFold(m.Class, class) {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(m.Name), strings.ToLower(search)) {
			continue
		}
		e := catalogEntry{Class: m.Class, Name: m.Name, Unit: cat.Unit(m), Status: statusOK}
		q, err := render.Render(m, example, opts)
		switch {
		case err == nil:
			e.PromQL = q
		case errors.Is(err, render.ErrDisabled):
			e.Status, e.Detail = statusDisabled, err.Error()
		case errors.Is(err, render.ErrUnresolvedSourceBinding):
			e.Status, e.Detail = statusNeedsBinding, err.Error()
		default:
			e.Status, e.Detail = statusUnsupported, err.Error()
		}
		out = append(out, e)
	}
	return out
}
