package audit

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func load(t *testing.T, dir string) *Inventory {
	t.Helper()
	inv, err := Load(filepath.Join("..", "..", "testdata", dir))
	if err != nil {
		t.Fatalf("Load(%s): %v", dir, err)
	}
	return inv
}

func runDir(t *testing.T, dir string) Result {
	t.Helper()
	return Run(load(t, dir), Options{})
}

// findingFor returns the finding with the given check id, or nil.
func findingFor(res Result, check string) *Finding {
	for i := range res.Findings {
		if res.Findings[i].Check == check {
			return &res.Findings[i]
		}
	}
	return nil
}

func checkIDs(res Result) []string {
	out := make([]string, 0, len(res.Findings))
	for _, f := range res.Findings {
		out = append(out, f.Check)
	}
	return out
}

func wantFinding(t *testing.T, res Result, check, severity string) Finding {
	t.Helper()
	f := findingFor(res, check)
	if f == nil {
		t.Fatalf("want finding %q, got %v", check, checkIDs(res))
	}
	if f.Severity != severity {
		t.Errorf("%s: severity = %q, want %q", check, f.Severity, severity)
	}
	return *f
}

func wantNoFinding(t *testing.T, res Result, check string) {
	t.Helper()
	if f := findingFor(res, check); f != nil {
		t.Errorf("unexpected finding %q: %s", check, f.Message)
	}
}

func TestCleanFixtureHasNoFindings(t *testing.T) {
	res := runDir(t, "clean")
	if res.Audited != 1 {
		t.Fatalf("audited = %d, want 1", res.Audited)
	}
	if len(res.Findings) != 0 {
		t.Fatalf("want no findings, got %v", checkIDs(res))
	}
	if res.Worst() != 0 {
		t.Errorf("Worst() = %v, want 0", res.Worst())
	}
}

func TestNonHeadlessServiceIsHigh(t *testing.T) {
	res := runDir(t, "non-headless")
	f := wantFinding(t, res, "missing-headless-service", "high")
	if !strings.Contains(f.Message, "10.43.12.9") {
		t.Errorf("message should name the clusterIP, got %q", f.Message)
	}
}

func TestMissingServiceIsReported(t *testing.T) {
	res := runDir(t, "missing-service")
	f := wantFinding(t, res, "missing-headless-service", "high")
	if !strings.Contains(f.Message, "names no Service") {
		t.Errorf("message = %q", f.Message)
	}
}

func TestOnDeleteStrategyIsHigh(t *testing.T) {
	res := runDir(t, "ondelete")
	wantFinding(t, res, "ondelete-strategy", "high")
	// OnDelete has no rollingUpdate block, so partition must stay quiet.
	wantNoFinding(t, res, "partition-left-set")
}

func TestNoPDBIsReportedAndPDBSilencesIt(t *testing.T) {
	res := runDir(t, "no-pdb")
	f := wantFinding(t, res, "no-pdb", "high")
	if !strings.Contains(f.Message, "app=pg") {
		t.Errorf("message should name the pod labels, got %q", f.Message)
	}

	// The same StatefulSet with a matching PDB in the input is clean.
	wantNoFinding(t, runDir(t, "clean"), "no-pdb")
}

func TestPDBWithWrongSelectorDoesNotCount(t *testing.T) {
	wantFinding(t, runDir(t, "pdb-mismatch"), "no-pdb", "high")
}

func TestPDBMatchExpressionsCount(t *testing.T) {
	wantNoFinding(t, runDir(t, "pdb-matchexpressions"), "no-pdb")
}

func TestSingleReplicaIsHigh(t *testing.T) {
	wantFinding(t, runDir(t, "single-replica"), "single-replica", "high")

	unset := wantFinding(t, runDir(t, "replicas-unset"), "single-replica", "high")
	if !strings.Contains(unset.Message, "unset") {
		t.Errorf("an omitted replicas should be called out as unset, got %q", unset.Message)
	}
}

func TestMissingReadinessProbeIsMedium(t *testing.T) {
	f := wantFinding(t, runDir(t, "no-readiness"), "missing-readiness-probe", "medium")
	if !strings.Contains(f.Message, "postgres") {
		t.Errorf("message should name the container, got %q", f.Message)
	}
}

func TestParallelPodManagementIsMedium(t *testing.T) {
	wantFinding(t, runDir(t, "parallel"), "parallel-pod-management", "medium")
}

func TestEmptyDirOnlyStatefulSetIsMedium(t *testing.T) {
	wantFinding(t, runDir(t, "no-vct"), "no-volume-claim-templates", "medium")
}

func TestPartitionLeftSetIsMedium(t *testing.T) {
	f := wantFinding(t, runDir(t, "partition"), "partition-left-set", "medium")
	if !strings.Contains(f.Message, "partition is 2") {
		t.Errorf("message = %q", f.Message)
	}
	if !strings.Contains(f.Message, "0-1") {
		t.Errorf("message should name the pinned ordinals, got %q", f.Message)
	}
}

func TestLowSeverityFindings(t *testing.T) {
	res := runDir(t, "low-findings")
	wantFinding(t, res, "missing-resource-requests", "low")
	wantFinding(t, res, "default-termination-grace", "low")
	if res.Worst() != SeverityLow {
		t.Errorf("Worst() = %v, want low", res.Worst())
	}
}

func TestOddDocumentsParse(t *testing.T) {
	inv := load(t, "odd-documents")
	if len(inv.StatefulSets) != 1 {
		t.Fatalf("StatefulSets = %d, want 1", len(inv.StatefulSets))
	}
	// The headless Service arrives wrapped in a v1 List.
	if len(inv.Services) != 1 {
		t.Fatalf("Services = %d, want 1 (from the List)", len(inv.Services))
	}
	res := Run(inv, Options{})
	wantNoFinding(t, res, "missing-headless-service")
	// .txt is not YAML and must not be read.
	if inv.FilesRead != 2 {
		t.Errorf("FilesRead = %d, want 2", inv.FilesRead)
	}
}

func TestOnlyFiltersChecks(t *testing.T) {
	inv := load(t, "two-namespaces")
	res := Run(inv, Options{Only: []string{"no-pdb"}})
	if len(res.Findings) == 0 {
		t.Fatal("want at least one no-pdb finding")
	}
	for _, f := range res.Findings {
		if f.Check != "no-pdb" {
			t.Errorf("--only leaked check %q", f.Check)
		}
	}
}

func TestNamespaceFilter(t *testing.T) {
	inv := load(t, "two-namespaces")
	res := Run(inv, Options{Namespace: "cache"})
	if res.Audited != 1 {
		t.Fatalf("audited = %d, want 1", res.Audited)
	}
	for _, f := range res.Findings {
		if f.Namespace != "cache" {
			t.Errorf("finding from namespace %q leaked", f.Namespace)
		}
	}
}

func TestIgnoreNameFilter(t *testing.T) {
	inv := load(t, "two-namespaces")
	res := Run(inv, Options{IgnoreName: regexp.MustCompile("^redis$")})
	if res.Audited != 1 {
		t.Fatalf("audited = %d, want 1", res.Audited)
	}
	for _, f := range res.Findings {
		if f.Name == "redis" {
			t.Error("--ignore-name did not skip redis")
		}
	}
}

func TestFindingsSortedBySeverity(t *testing.T) {
	res := runDir(t, "missing-service")
	for i := 1; i < len(res.Findings); i++ {
		if res.Findings[i-1].Rank() < res.Findings[i].Rank() {
			t.Fatalf("findings not sorted by descending severity: %v", checkIDs(res))
		}
	}
}

func TestJSONOutputIsValidAndPerFinding(t *testing.T) {
	res := runDir(t, "missing-service")
	var buf bytes.Buffer
	if err := WriteJSON(&buf, res); err != nil {
		t.Fatal(err)
	}

	var decoded struct {
		Findings []map[string]any `json:"findings"`
		Audited  int              `json:"audited"`
	}
	if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, buf.String())
	}
	if len(decoded.Findings) != len(res.Findings) {
		t.Fatalf("JSON has %d findings, result has %d", len(decoded.Findings), len(res.Findings))
	}
	for _, f := range decoded.Findings {
		for _, key := range []string{"check", "severity", "namespace", "name", "source", "message", "remediation"} {
			if _, ok := f[key]; !ok {
				t.Errorf("finding is missing key %q: %v", key, f)
			}
		}
	}
}

func TestTableOutput(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteTable(&buf, runDir(t, "missing-service")); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"SEVERITY", "missing-headless-service", "data/pg", "high"} {
		if !strings.Contains(out, want) {
			t.Errorf("table output missing %q:\n%s", want, out)
		}
	}

	buf.Reset()
	if err := WriteTable(&buf, runDir(t, "clean")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "No findings") {
		t.Errorf("clean run should say so, got %q", buf.String())
	}
}

func TestParseSeverity(t *testing.T) {
	for in, want := range map[string]Severity{"low": SeverityLow, "medium": SeverityMedium, "high": SeverityHigh, "none": 0} {
		got, err := ParseSeverity(in)
		if err != nil {
			t.Fatalf("ParseSeverity(%q): %v", in, err)
		}
		if got != want {
			t.Errorf("ParseSeverity(%q) = %v, want %v", in, got, want)
		}
	}
	if _, err := ParseSeverity("critical"); err == nil {
		t.Error("ParseSeverity(critical) should fail")
	}
}

func TestParseOnlyRejectsUnknownCheck(t *testing.T) {
	ids, err := ParseOnly(" no-pdb , ondelete-strategy ")
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 2 || ids[0] != "no-pdb" || ids[1] != "ondelete-strategy" {
		t.Fatalf("ParseOnly = %v", ids)
	}
	if _, err := ParseOnly("no-such-check"); err == nil {
		t.Error("ParseOnly should reject an unknown check")
	}
	if ids, err := ParseOnly(""); err != nil || ids != nil {
		t.Errorf("ParseOnly(\"\") = %v, %v", ids, err)
	}
}

func TestLoadRejectsMissingPath(t *testing.T) {
	if _, err := Load(filepath.Join("..", "..", "testdata", "does-not-exist")); err == nil {
		t.Error("Load should fail on a missing path")
	}
}

func TestEveryCheckHasPositiveCoverage(t *testing.T) {
	// Every registered check must fire on at least one fixture, otherwise a
	// rule can rot without a test noticing.
	fired := map[string]bool{}
	for _, dir := range []string{
		"non-headless", "missing-service", "ondelete", "no-pdb", "single-replica",
		"no-readiness", "parallel", "no-vct", "partition", "low-findings",
	} {
		for _, f := range runDir(t, dir).Findings {
			fired[f.Check] = true
		}
	}
	for _, c := range Checks {
		if !fired[c.ID] {
			t.Errorf("check %q never fires on any fixture", c.ID)
		}
	}
}
