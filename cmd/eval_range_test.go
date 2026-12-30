package cmd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sebrandon1/rosetta"
)

func TestEvalRange(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/v1/query_range" || q.Get("start") != "60.000" || q.Get("end") != "120.000" || q.Get("step") != "60.000" {
			t.Errorf("unexpected request: %s", r.URL)
		}
		_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"matrix","result":[{"metric":{"cluster":"spoke-1"},"values":[[60,"4"],[120,"8"]]}]}}`))
	}))
	defer srv.Close()
	args := []string{"eval", "clusterCpuCapacityCores", "--cluster", "spoke-1", "--thanos-url", srv.URL,
		"--start", "1970-01-01T01:01:00+01:00", "--end", "1970-01-01T00:02:00Z", "--step", "1m"}
	const summary = "1970-01-01T01:01:00+01:00 to 1970-01-01T00:02:00Z (step 1m0s)"
	if out := mustRun(t, args...); !strings.Contains(out, summary) || !strings.Contains(out, "2 records") {
		t.Errorf("missing range summary: %s", out)
	}
	var result rosetta.Result
	out := mustRun(t, append(args, "-o", "json")...)
	if err := json.Unmarshal([]byte(out), &result); err != nil || len(result.Records) != 2 {
		t.Fatalf("range JSON: %v: %s", err, out)
	}
	out, errOut, err := runBoth(t, append(args, "--stream")...)
	if err != nil || !strings.Contains(errOut, summary) {
		t.Fatalf("stream summary: %v: %s", err, errOut)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 2 || !json.Valid([]byte(lines[0])) || !json.Valid([]byte(lines[1])) {
		t.Fatalf("want two NDJSON records: %s", out)
	}
}

func TestEvalInvalidRange(t *testing.T) {
	const start = "2026-01-01T00:00:00Z"
	const end = "2026-01-01T02:00:00Z"
	for _, tc := range []struct {
		flags []string
		want  string
	}{
		{[]string{"--start", start}, "missing"},
		{[]string{"--end", end, "--step", "1m"}, "missing"},
		{[]string{"--start", "", "--end", end, "--step", "1m"}, "--start"},
		{[]string{"--start", start, "--end", "later", "--step", "1m"}, "--end"},
		{[]string{"--start", end, "--end", start, "--step", "1m"}, "before"},
		{[]string{"--start", start, "--end", end, "--step", "-1s"}, "positive"},
		{[]string{"--start", start, "--end", end, "--step", "0s"}, "positive"},
		{[]string{"--start", start, "--end", end, "--step", "1ns"}, "millisecond"},
		{[]string{"--start", start, "--end", end, "--step", "1ms"}, "points"},
	} {
		_, err := run(t, append([]string{"eval", "--tier0", "--cluster", "c"}, tc.flags...)...)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%v: got %v, want error containing %q", tc.flags, err, tc.want)
		}
	}
}
