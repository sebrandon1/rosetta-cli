package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/sebrandon1/rosetta"
)

// streamResult writes one JSON record per line as the stream yields outcomes,
// then the summary on the separate writer. stdout stays machine-readable.
func streamResult(ctx context.Context, w, summary io.Writer, eng *rosetta.Engine, req rosetta.Request) error {
	enc := json.NewEncoder(w)
	var res rosetta.Result
	for o, err := range eng.EvaluateStream(ctx, req) {
		if err != nil {
			return err
		}
		for _, rec := range o.Records {
			if err := enc.Encode(rec); err != nil {
				return fmt.Errorf("write record: %w", err)
			}
		}
		res.Records = append(res.Records, o.Records...)
		res.Rejections = append(res.Rejections, o.Rejections...)
		res.Diagnostics = append(res.Diagnostics, o.Diagnostics...)
	}
	return printSummary(summary, res)
}
