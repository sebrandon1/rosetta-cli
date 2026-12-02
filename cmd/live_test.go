package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/sebrandon1/rosetta"
	"github.com/sebrandon1/rosetta/thanos"
)

// spoofClusterID is the ACM clusterID label the spoofed series carry.
const spoofClusterID = "00000000-0000-4000-8000-000000000001"

// fakeO2IMS serves one NodeCluster (spoke-1, nodeClusterId ncID) whose only
// ClusterResource is the node n1 (cr-1), and records the Authorization header.
func fakeO2IMS(t *testing.T, ncID string) (*httptest.Server, func() string) {
	t.Helper()
	var (
		mu   sync.Mutex
		auth string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		auth = r.Header.Get("Authorization")
		mu.Unlock()
		switch r.URL.Path {
		case "/O2ims_infrastructureCluster/v1/nodeClusters":
			_, _ = fmt.Fprintf(w, `[{"nodeClusterId":%q,"name":"spoke-1","nodeClusterTypeId":"nct","clusterResourceIds":["cr-1"]}]`, ncID)
		case "/O2ims_infrastructureCluster/v1/clusterResources":
			_, _ = w.Write([]byte(`[{"clusterResourceId":"cr-1","name":"n1","clusterResourceTypeId":"crt"}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, func() string {
		mu.Lock()
		defer mu.Unlock()
		return auth
	}
}

func TestEvalWithInventoryResolver(t *testing.T) {
	thanosSrv, _ := fakeThanos(t)
	o2ims, authHeader := fakeO2IMS(t, spoofClusterID)
	t.Setenv(envO2IMSToken, "o2ims-token")
	var res rosetta.Result
	out := mustRun(t, "eval", "--tier0", "--cluster", "spoke-1", "--thanos-url", thanosSrv.URL, "--insecure-skip-verify",
		"--o2ims-url", o2ims.URL, "-o", "json")
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, r := range res.Records {
		ids[r.ResourceID] = true
	}
	if !ids[spoofClusterID] || !ids["cr-1"] || len(ids) != 2 {
		t.Errorf("resource IDs = %v, want the NodeCluster and cr-1 only", ids)
	}
	if len(res.Diagnostics) != 0 || len(res.Rejections) != 0 {
		t.Errorf("diagnostics=%v rejections=%v", res.Diagnostics, res.Rejections)
	}
	if got := authHeader(); got != "Bearer o2ims-token" {
		t.Errorf("O2IMS Authorization = %q", got)
	}
	if strings.Contains(out, "cross-check") {
		t.Error("JSON output must stay machine-readable")
	}
}

func TestEvalInventoryClusterIDMismatch(t *testing.T) {
	thanosSrv, _ := fakeThanos(t)
	o2ims, _ := fakeO2IMS(t, "some-other-id")
	out := mustRun(t, "eval", "numCpu", "--class", "KubernetesNode", "--cluster", "spoke-1", "--thanos-url", thanosSrv.URL,
		"--insecure-skip-verify", "--o2ims-url", o2ims.URL)
	for _, want := range []string{"diagnostics", "clusterID cross-check: 1 checked, 1 mismatched"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestEvalInventoryUnreachable(t *testing.T) {
	thanosSrv, _ := fakeThanos(t)
	o2ims, _ := fakeO2IMS(t, spoofClusterID)
	out := mustRun(t, "eval", "numCpu", "--class", "KubernetesNode", "--cluster", "spoke-1", "--thanos-url", thanosSrv.URL,
		"--insecure-skip-verify", "--o2ims-url", o2ims.URL+"/nowhere", "--o2ims-inventory-url", o2ims.URL)
	for _, want := range []string{"RESOLVER_FAILED", "clusterID cross-check: 0 checked, 0 mismatched"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestEvalInventoryURLNeedsO2IMSURL(t *testing.T) {
	_, err := run(t, "eval", "--tier0", "--cluster", "c", "--thanos-url", "http://x", "--o2ims-inventory-url", "http://y")
	if err == nil || !strings.Contains(err.Error(), "--o2ims-url") {
		t.Fatalf("err = %v", err)
	}
}

func TestEvalStreamPrintsResolverStats(t *testing.T) {
	thanosSrv, _ := fakeThanos(t)
	o2ims, _ := fakeO2IMS(t, spoofClusterID)
	_, errOut, err := runBoth(t, "eval", "--tier0", "--cluster", "spoke-1", "--thanos-url", thanosSrv.URL,
		"--insecure-skip-verify", "--o2ims-url", o2ims.URL, "--stream")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(errOut, "clusterID cross-check") {
		t.Errorf("stderr:\n%s", errOut)
	}
}

// fakePresenceThanos answers every presence query with one series on
// spoke-1, and records the Thanos query options it was sent.
func fakePresenceThanos(t *testing.T) (*httptest.Server, func() (string, string)) {
	t.Helper()
	var (
		mu             sync.Mutex
		resolution, pr string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		mu.Lock()
		resolution, pr = q.Get("max_source_resolution"), q.Get("partial_response")
		mu.Unlock()
		if !strings.HasPrefix(q.Get("query"), "count by (cluster)") {
			http.Error(w, `{"status":"error","errorType":"bad_data","error":"unexpected query"}`, http.StatusBadRequest)
			return
		}
		_, _ = fmt.Fprint(w, `{"status":"success","data":{"resultType":"vector","result":[{"metric":{"cluster":"spoke-1"},"value":[1700000000,"1"]}]}}`)
	}))
	t.Cleanup(srv.Close)
	return srv, func() (string, string) {
		mu.Lock()
		defer mu.Unlock()
		return resolution, pr
	}
}

func TestPresence(t *testing.T) {
	srv, sent := fakePresenceThanos(t)
	out := mustRun(t, "presence", "--cluster", "spoke-1", "--thanos-url", srv.URL,
		"--max-source-resolution", "auto", "--partial-response", "--lookback", "10m")
	for _, want := range []string{"STATUS", "PRESENT", "lookback 10m0s"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if res, pr := sent(); res != "auto" || pr != "true" {
		t.Errorf("max_source_resolution=%q partial_response=%q", res, pr)
	}
}

func TestPresenceJSON(t *testing.T) {
	srv, _ := fakePresenceThanos(t)
	var rep rosetta.PresenceReport
	if err := json.Unmarshal([]byte(mustRun(t, "presence", "--cluster", "spoke-1", "--thanos-url", srv.URL, "-o", "json")), &rep); err != nil {
		t.Fatal(err)
	}
	counts := rep.Counts()
	if counts[rosetta.PresencePresent] == 0 || counts[rosetta.PresenceAbsent] != 0 || counts[rosetta.PresenceQueryFailed] != 0 {
		t.Errorf("counts = %v", counts)
	}
	if rep.Lookback != rosetta.DefaultPresenceLookback((&thanosFlags{interval: 0}).renderOptions()) {
		t.Errorf("lookback = %s", rep.Lookback)
	}
}

func TestPresenceListsOnlyProblemsByDefault(t *testing.T) {
	srv, _ := fakePresenceThanos(t)
	out := mustRun(t, "presence", "--cluster", "other", "--thanos-url", srv.URL)
	if !strings.Contains(out, "ABSENT") || !strings.Contains(out, "missing ") {
		t.Errorf("expected ABSENT rows naming missing sources:\n%s", out)
	}
	all := mustRun(t, "presence", "--cluster", "spoke-1", "--thanos-url", srv.URL, "--all")
	if !strings.Contains(all, "CLASS") {
		t.Errorf("--all should list measures:\n%s", all)
	}
}

func TestPresenceErrors(t *testing.T) {
	for name, args := range map[string][]string{
		"no cluster":     {"presence", "--thanos-url", "http://x"},
		"no url":         {"presence", "--cluster", "c"},
		"bad resolution": {"presence", "--cluster", "c", "--thanos-url", "http://x", "--max-source-resolution", "1d"},
		"negative":       {"presence", "--cluster", "c", "--thanos-url", "http://x", "--max-source-resolution", "-5m"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := run(t, args...); err == nil {
				t.Fatal("expected error")
			}
		})
	}
	if _, err := run(t, "presence", "--cluster", "c", "--thanos-url", "http://x", "--max-source-resolution", "1d"); !errors.Is(err, thanos.ErrInvalidResolution) {
		t.Errorf("err = %v, want ErrInvalidResolution", err)
	}
}

func TestPresenceDetail(t *testing.T) {
	m := rosetta.MeasurePresence{Reason: rosetta.CodeUnsupported, MissingSources: []string{"a", "b"}, Detail: "why"}
	if got := presenceDetail(m); got != "UNSUPPORTED: missing a, b: why" {
		t.Errorf("presenceDetail = %q", got)
	}
}
