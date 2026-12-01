package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sebrandon1/rosetta"
	"github.com/sebrandon1/rosetta/project"
	"github.com/sebrandon1/rosetta/render"
	"github.com/sebrandon1/rosetta/scope"
	"github.com/sebrandon1/rosetta/spoof"
	"github.com/sebrandon1/rosetta/thanos"
)

// run executes the CLI with args and returns stdout and the error.
func run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	return runCtx(context.Background(), t, args...)
}

// runCtx is run with a caller-supplied context.
func runCtx(ctx context.Context, t *testing.T, args ...string) (string, error) {
	t.Helper()
	root := NewRootCommand("test")
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs(args)
	err := root.ExecuteContext(ctx)
	return out.String(), err
}

func mustRun(t *testing.T, args ...string) string {
	t.Helper()
	out, err := run(t, args...)
	if err != nil {
		t.Fatalf("rosetta %s: %v", strings.Join(args, " "), err)
	}
	return out
}

func TestDemoTier0(t *testing.T) {
	out := mustRun(t, "demo")
	for _, want := range []string{"clusterCpuCapacityCores", "NodeCluster/spoke-1", "KubernetesNode/spoke-1/worker-0", "RECORDS"} {
		if !strings.Contains(out, want) {
			t.Errorf("demo output missing %q", want)
		}
	}
	if strings.Contains(out, "UNSUPPORTED") || strings.Contains(out, "DATA_UNAVAILABLE") {
		t.Errorf("Tier-0 demo had refusals:\n%s", out)
	}
}

func TestDemoJSON(t *testing.T) {
	var res rosetta.Result
	if err := json.Unmarshal([]byte(mustRun(t, "demo", "-o", "json")), &res); err != nil {
		t.Fatal(err)
	}
	// 3 spoofed nodes: 11 node measures x 3, 3 per-dimension measures x 3 x 2, 6 cluster measures.
	if got, want := len(res.Records), 11*3+3*3*2+6; got != want {
		t.Errorf("records = %d, want %d", got, want)
	}
	if len(res.Rejections) != 0 {
		t.Errorf("rejections = %+v", res.Rejections)
	}
}

func TestDemoAllSummary(t *testing.T) {
	out := mustRun(t, "demo", "--all")
	for _, want := range []string{"RECORDS                    250", "DISABLED                   8", "UNRESOLVED_SOURCE_BINDING  41", "UNSUPPORTED                9"} {
		if !strings.Contains(out, want) {
			t.Errorf("summary missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "SUSPECT") {
		t.Error("--all without --records should not list records")
	}
}

func TestRender(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"render", "clusterCpuCapacityCores", "--cluster", "spoke-1"}, `sum by (cluster) (cluster:capacity_cpu_cores:sum{cluster="spoke-1"})` + "\n"},
		{[]string{"render", "cpuUtilization", "--class", "KubernetesNode", "--cluster", "c", "--node", "n1"}, `100 * instance:node_cpu_utilisation:rate1m{cluster="c",instance="n1"}` + "\n"},
		{[]string{"render", "tcpOutSegmentRate", "--cluster", "c", "--forward-interval", "1m"}, `rate(node_netstat_Tcp_OutSegs{cluster="c"}[5m])` + "\n"},
	}
	for _, tc := range cases {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			if got := mustRun(t, tc.args...); got != tc.want {
				t.Errorf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}

func TestErrors(t *testing.T) {
	cases := map[string][]string{
		"ambiguous name":                      {"render", "cpuUtilization", "--cluster", "c"},
		"unknown name":                        {"render", "nope", "--cluster", "c"},
		"wrong class":                         {"render", "cpuUtilization", "--class", "NodeCluster", "--cluster", "c"},
		"missing cluster":                     {"render", "numCpu"},
		"disabled measure":                    {"render", "legacyCapacityPods", "--cluster", "c"},
		"bad output format":                   {"demo", "-o", "yaml"},
		"eval without url":                    {"eval", "--tier0", "--cluster", "c"},
		"eval without measures":               {"eval", "--cluster", "c", "--thanos-url", "http://127.0.0.1:1"},
		"eval ca and insecure":                {"eval", "--tier0", "--cluster", "c", "--thanos-url", "http://x", "--ca-file", "f", "--insecure-skip-verify"},
		"eval missing ca file":                {"eval", "--tier0", "--cluster", "c", "--thanos-url", "http://x", "--ca-file", "/does/not/exist"},
		"eval tier0 and all":                  {"eval", "--tier0", "--all", "--cluster", "c", "--thanos-url", "http://x"},
		"demo with no nodes":                  {"demo", "--node", ""},
		"tier0 in a class lacking some names": {"eval", "--tier0", "--class", "PhysicalServer", "--cluster", "c", "--thanos-url", "http://x"},
		"eval unknown measure":                {"eval", "nope", "--cluster", "c", "--thanos-url", "http://x"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := run(t, args...); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestCatalog(t *testing.T) {
	var entries []catalogEntry
	out := mustRun(t, "catalog", "--class", "nodecluster", "--search", "CAPACITY", "-o", "json")
	if err := json.Unmarshal([]byte(out), &entries); err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatal("no entries")
	}
	for _, e := range entries {
		if e.Class != "NodeCluster" || !strings.Contains(strings.ToLower(e.Name), "capacity") {
			t.Errorf("filter leaked %+v", e)
		}
	}

	statuses := map[entryStatus]int{}
	var all []catalogEntry
	if err := json.Unmarshal([]byte(mustRun(t, "catalog", "-o", "json")), &all); err != nil {
		t.Fatal(err)
	}
	for _, e := range all {
		statuses[e.Status]++
		if e.Status == statusOK && e.PromQL == "" {
			t.Errorf("%s: ok without PromQL", e.Name)
		}
	}
	want := map[entryStatus]int{statusOK: 250, statusDisabled: 8, statusNeedsBinding: 41, statusUnsupported: 9}
	for k, v := range want {
		if statuses[k] != v {
			t.Errorf("%s = %d, want %d", k, statuses[k], v)
		}
	}
	if table := mustRun(t, "catalog", "--search", "clusterCpuCapacity"); !strings.Contains(table, "clusterCpuCapacityCores") {
		t.Errorf("table output: %s", table)
	}
}

func TestOverrides(t *testing.T) {
	var ov []map[string]any
	if err := json.Unmarshal([]byte(mustRun(t, "overrides", "-o", "json")), &ov); err != nil {
		t.Fatal(err)
	}
	if len(ov) != 10 {
		t.Errorf("overrides = %d, want 10", len(ov))
	}
	if out := mustRun(t, "overrides"); !strings.Contains(out, "sum by (cluster)") {
		t.Errorf("table output: %s", out)
	}
}

// fakeThanos serves spoofed answers for every query over TLS and records the
// Authorization header it saw.
func fakeThanos(t *testing.T) (*httptest.Server, func() string) {
	t.Helper()
	cat, err := rosetta.NewDefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	fx, err := spoof.Fixture(cat, scope.Cluster{Name: "spoke-1"}, []string{"n1"}, render.Options{SourceBindings: render.LegacyCollectorBindings()})
	if err != nil {
		t.Fatal(err)
	}
	var (
		mu   sync.Mutex
		auth string
	)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		auth = r.Header.Get("Authorization")
		mu.Unlock()
		body, ok := fx[r.URL.Query().Get("query")]
		if !ok {
			http.Error(w, `{"status":"error","errorType":"bad_data","error":"unknown query"}`, http.StatusBadRequest)
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv, func() string {
		mu.Lock()
		defer mu.Unlock()
		return auth
	}
}

func writeCA(t *testing.T, srv *httptest.Server) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ca.pem")
	data := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestEvalLive(t *testing.T) {
	srv, authHeader := fakeThanos(t)
	t.Setenv(envToken, "s3cret")
	var res rosetta.Result
	out := mustRun(t, "eval", "--tier0", "--cluster", "spoke-1", "--thanos-url", srv.URL, "--ca-file", writeCA(t, srv), "-o", "json")
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Records) == 0 || len(res.Rejections) != 0 {
		t.Fatalf("records=%d rejections=%+v", len(res.Records), res.Rejections)
	}
	if got := authHeader(); got != "Bearer s3cret" {
		t.Errorf("Authorization = %q", got)
	}
}

func TestEvalAll(t *testing.T) {
	srv, _ := fakeThanos(t)
	out := mustRun(t, "eval", "--all", "--records=false", "--cluster", "spoke-1", "--thanos-url", srv.URL, "--insecure-skip-verify")
	if !strings.Contains(out, "RECORDS                    250") || strings.Contains(out, "SUSPECT") {
		t.Errorf("output:\n%s", out)
	}
}

func TestDemoAllWithRecords(t *testing.T) {
	if out := mustRun(t, "demo", "--all", "--records"); !strings.Contains(out, "SUSPECT") || !strings.Contains(out, "uwl.") {
		t.Errorf("expected record table and summary")
	}
}

func TestEvalNamedMeasureFromEnvURL(t *testing.T) {
	srv, _ := fakeThanos(t)
	t.Setenv(envThanosURL, srv.URL)
	out := mustRun(t, "eval", "numCpu", "--class", "KubernetesNode", "--cluster", "spoke-1", "--insecure-skip-verify")
	if !strings.Contains(out, "KubernetesNode/spoke-1/n1") {
		t.Errorf("output: %s", out)
	}
}

func TestEvalUntrustedCertFailsQuery(t *testing.T) {
	srv, _ := fakeThanos(t)
	out := mustRun(t, "eval", "numCpu", "--class", "KubernetesNode", "--cluster", "spoke-1", "--thanos-url", srv.URL, "--timeout", "2s")
	if !strings.Contains(out, "QUERY_FAILED") {
		t.Errorf("expected QUERY_FAILED with an untrusted cert:\n%s", out)
	}
}

func TestEvalCAWithoutCertificates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty.pem")
	_ = os.WriteFile(path, []byte("not a cert"), 0o600)
	if _, err := run(t, "eval", "--tier0", "--cluster", "c", "--thanos-url", "http://x", "--ca-file", path); err == nil {
		t.Fatal("expected error")
	}
}

func TestSummaryShowsDiagnosticsCount(t *testing.T) {
	var buf bytes.Buffer
	res := rosetta.Result{Diagnostics: []rosetta.Diagnostic{{Code: rosetta.CodeQueryWarning}}}
	if err := printSummary(&buf, res); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "1 diagnostics") {
		t.Errorf("output: %s", buf.String())
	}
}

func TestHelpers(t *testing.T) {
	if got := examples([]string{"a", "b", "c", "d", "e"}); got != "a, b, c, +2 more" {
		t.Errorf("examples = %q", got)
	}
	if got := labels(map[string]string{"b": "2", "a": "1"}); got != "a=1,b=2" {
		t.Errorf("labels = %q", got)
	}
	if yesNo(true) != "yes" || yesNo(false) != "" {
		t.Error("yesNo")
	}
	r, ok, err := labelResolver{}.Resolve(context.Background(), "NodeCluster", map[string]string{"cluster": "c"})
	if err != nil || !ok || r.ID != "NodeCluster/c" {
		t.Errorf("resolver = %+v %v %v", r, ok, err)
	}
}

func TestCompletionAndVersion(t *testing.T) {
	if out := mustRun(t, "completion", "bash"); !strings.Contains(out, "rosetta") {
		t.Error("completion output missing command name")
	}
	if out := mustRun(t, "--version"); out != "rosetta version test\n" {
		t.Errorf("version = %q", out)
	}
}

func TestCancelledRunReturnsError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, args := range [][]string{{"demo"}, {"eval", "numCpu", "--class", "KubernetesNode", "--cluster", "c", "--thanos-url", "http://127.0.0.1:1"}} {
		if _, err := runCtx(ctx, t, args...); !errors.Is(err, context.Canceled) {
			t.Errorf("%v: err = %v, want context.Canceled", args, err)
		}
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestPrintResultWriteErrors(t *testing.T) {
	cat, err := rosetta.NewDefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	withRecords := rosetta.Result{Records: []project.Record{{ResourceID: "r"}}}
	withDiags := rosetta.Result{Diagnostics: []rosetta.Diagnostic{{Code: rosetta.CodeQueryWarning}}}
	for name, res := range map[string]rosetta.Result{"records": withRecords, "summary": {}, "diagnostics": withDiags} {
		t.Run(name, func(t *testing.T) {
			if err := printResult(failingWriter{}, "table", cat, res, true); err == nil {
				t.Fatal("expected write error")
			}
		})
	}
}

// runBoth is runCtx with both output streams.
func runBoth(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	root := NewRootCommand("test")
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs(args)
	err := root.ExecuteContext(context.Background())
	return out.String(), errOut.String(), err
}

func TestEvalStream(t *testing.T) {
	srv, _ := fakeThanos(t)
	out, errOut, err := runBoth(t, "eval", "--tier0", "--cluster", "spoke-1",
		"--thanos-url", srv.URL, "--insecure-skip-verify", "--stream")
	if err != nil {
		t.Fatal(err)
	}
	var records int
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if line == "" {
			continue
		}
		var rec project.Record
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("line is not a JSON record: %v: %s", err, line)
		}
		if rec.ResourceID == "" || rec.PerformanceMeasurementDefinitionID == "" {
			t.Errorf("incomplete record: %+v", rec)
		}
		records++
	}
	if records == 0 {
		t.Fatal("no records streamed")
	}
	if !strings.Contains(errOut, "RECORDS") {
		t.Errorf("summary missing from stderr:\n%s", errOut)
	}

	// The streamed record count matches the drained result.
	var res rosetta.Result
	if err := json.Unmarshal([]byte(mustRun(t, "eval", "--tier0", "--cluster", "spoke-1",
		"--thanos-url", srv.URL, "--insecure-skip-verify", "-o", "json")), &res); err != nil {
		t.Fatal(err)
	}
	if records != len(res.Records) {
		t.Errorf("streamed %d records, drained %d", records, len(res.Records))
	}
}

func TestEvalStreamConcurrency(t *testing.T) {
	srv, _ := fakeThanos(t)
	out, _, err := runBoth(t, "eval", "--all", "--cluster", "spoke-1", "--concurrency", "4",
		"--thanos-url", srv.URL, "--insecure-skip-verify", "--stream")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(strings.TrimSpace(out), "\n")+1 < 2 {
		t.Errorf("expected several streamed records:\n%s", out)
	}
}

func TestEvalStreamQueryFailure(t *testing.T) {
	// No URL: eval must refuse before streaming.
	if _, err := run(t, "eval", "--tier0", "--cluster", "c", "--stream"); err == nil {
		t.Fatal("expected an error without a Thanos URL")
	}
}

func TestDemoCompare(t *testing.T) {
	out := mustRun(t, "demo", "--compare", "--latency", "1ms", "--concurrency", "4")
	for _, want := range []string{"sequential", "concurrent", "identical output: yes", "speedup:", "QUERIES"} {
		if !strings.Contains(out, want) {
			t.Errorf("compare output missing %q:\n%s", want, out)
		}
	}
}

func TestDemoCompareWholeCatalog(t *testing.T) {
	out := mustRun(t, "demo", "--all", "--compare", "--latency", "0s", "--concurrency", "4")
	if !strings.Contains(out, "identical output: yes") {
		t.Errorf("compare output:\n%s", out)
	}
	// The catalog always has mappings that render to the same query, so the
	// unique count is lower than the total.
	if !strings.Contains(out, " of ") {
		t.Errorf("missing unique-of-total query count:\n%s", out)
	}
}

func TestDemoCompareNeedsConcurrency(t *testing.T) {
	if _, err := run(t, "demo", "--compare", "--concurrency", "1"); err == nil {
		t.Fatal("expected an error for --concurrency 1")
	}
}

// A cancelled context must not wait out the simulated latency.
func TestSlowQuerierHonoursCancellation(t *testing.T) {
	q := slowQuerier{inner: thanos.Fixture{}, delay: time.Hour}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	if _, err := q.Query(ctx, "up", time.Now()); err == nil {
		t.Fatal("expected an error")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("cancelled query took %s", elapsed)
	}
}
