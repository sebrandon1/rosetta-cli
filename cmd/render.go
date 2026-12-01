package cmd

import (
	"fmt"
	"time"

	"github.com/sebrandon1/rosetta"
	"github.com/sebrandon1/rosetta/render"
	"github.com/sebrandon1/rosetta/scope"
	"github.com/spf13/cobra"
)

func newRenderCommand() *cobra.Command {
	var class, cluster string
	var nodes []string
	var interval time.Duration
	c := &cobra.Command{
		Use:   "render MEASURE",
		Short: "Print the PromQL a measure translates to",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cat, err := rosetta.NewDefaultCatalog()
			if err != nil {
				return err
			}
			m, err := lookup(cat, args[0], class)
			if err != nil {
				return err
			}
			q, err := render.Render(m, scope.Cluster{Name: cluster, Nodes: nodes}, render.Options{
				ForwardInterval: interval,
				SourceBindings:  render.LegacyCollectorBindings(),
			})
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), q)
			return err
		},
	}
	f := c.Flags()
	f.StringVar(&class, "class", "", "measure class, when the name exists in several")
	f.StringVar(&cluster, "cluster", "", "cluster name (required)")
	f.StringSliceVar(&nodes, "node", nil, "narrow node-level measures to these nodes")
	f.DurationVar(&interval, "forward-interval", render.DefaultForwardInterval, "ACM forwarding interval (sets the counter window)")
	_ = c.MarkFlagRequired("cluster")
	return c
}
