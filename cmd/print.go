package cmd

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/sebrandon1/go-toolbox/cliout"
	"github.com/sebrandon1/rosetta"
	"github.com/sebrandon1/rosetta/catalog"
)

// printResult writes an evaluation result. In table form, records are
// listed only when showRecords is set; the outcome summary always is.
func printResult(w io.Writer, format string, c *catalog.Catalog, res rosetta.Result, showRecords bool) error {
	if format == cliout.FormatJSON {
		return cliout.PrintJSON(w, res)
	}
	if showRecords && len(res.Records) > 0 {
		rows := make([][]string, len(res.Records))
		for i, r := range res.Records {
			name, unit := r.PerformanceMeasurementDefinitionID, ""
			if m, ok := c.ByID(r.PerformanceMeasurementDefinitionID); ok {
				name, unit = m.Name, c.Unit(m)
			}
			rows[i] = []string{name, r.ResourceID, labels(r.MeasurementDimensions), formatValue(r.MeasurementValue), unit, yesNo(r.IsSuspect)}
		}
		if err := cliout.PrintTable(w, []string{"MEASURE", "RESOURCE", "DIMENSIONS", "VALUE", "UNIT", "SUSPECT"}, rows); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(w); err != nil {
			return err
		}
	}
	return printSummary(w, res)
}

// printSummary prints one line per outcome: how many measures produced
// records, and how many were refused, by reason.
func printSummary(w io.Writer, res rosetta.Result) error {
	measures := map[string]bool{}
	for _, r := range res.Records {
		measures[r.PerformanceMeasurementDefinitionID] = true
	}
	byCode := map[rosetta.Code][]string{}
	for _, r := range res.Rejections {
		byCode[r.Code] = append(byCode[r.Code], r.Name)
	}
	rows := [][]string{{"RECORDS", strconv.Itoa(len(measures)), fmt.Sprintf("%d records", len(res.Records))}}
	for _, code := range slices.Sorted(maps.Keys(byCode)) {
		rows = append(rows, []string{string(code), strconv.Itoa(len(byCode[code])), examples(byCode[code])})
	}
	if err := cliout.PrintTable(w, []string{"OUTCOME", "MEASURES", "DETAIL"}, rows); err != nil {
		return err
	}
	if n := len(res.Diagnostics); n > 0 {
		_, err := fmt.Fprintf(w, "\n%d diagnostics (use -o json to see them)\n", n)
		return err
	}
	return nil
}

func examples(names []string) string {
	const limit = 3
	if len(names) <= limit {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s, +%d more", strings.Join(names[:limit], ", "), len(names)-limit)
}

func labels(l map[string]string) string {
	parts := make([]string, 0, len(l))
	for _, k := range slices.Sorted(maps.Keys(l)) {
		parts = append(parts, k+"="+l[k])
	}
	return strings.Join(parts, ",")
}

func formatValue(v float64) string {
	return strconv.FormatFloat(v, 'g', 6, 64)
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return ""
}
