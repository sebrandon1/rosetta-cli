package cmd

import (
	"strings"

	"github.com/sebrandon1/go-toolbox/cliout"
	"github.com/sebrandon1/rosetta/overrides"
	"github.com/spf13/cobra"
)

func newOverridesCommand(opts *options) *cobra.Command {
	return &cobra.Command{
		Use:   "overrides",
		Short: "List rosetta's changes to the oran-o2ims#5313 catalog, with evidence",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ov, err := overrides.Default()
			if err != nil {
				return err
			}
			if opts.output == cliout.FormatJSON {
				return cliout.PrintJSON(cmd.OutOrStdout(), ov)
			}
			rows := make([][]string, len(ov))
			for i, o := range ov {
				change := "disable"
				if len(o.SumBy) > 0 {
					change = "sum by (" + strings.Join(o.SumBy, ", ") + ")"
				}
				rows[i] = []string{o.Class, o.Name, change, o.Evidence}
			}
			return cliout.PrintTable(cmd.OutOrStdout(), []string{"CLASS", "NAME", "CHANGE", "EVIDENCE"}, rows)
		},
	}
}
