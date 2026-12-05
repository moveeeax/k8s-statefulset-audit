package audit

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Options narrows what the audit looks at and reports.
type Options struct {
	// Only, when non-empty, restricts the run to these check ids.
	Only []string
	// IgnoreName skips StatefulSets whose name matches this regexp.
	IgnoreName *regexp.Regexp
	// Namespace, when non-empty, restricts the run to that namespace.
	Namespace string
}

// ParseOnly validates a comma-separated check list against the known checks.
func ParseOnly(raw string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	known := map[string]bool{}
	for _, c := range Checks {
		known[c.ID] = true
	}

	var out []string
	for _, part := range strings.Split(raw, ",") {
		id := strings.TrimSpace(part)
		if id == "" {
			continue
		}
		if !known[id] {
			return nil, fmt.Errorf("unknown check %q (known: %s)", id, strings.Join(CheckIDs(), ", "))
		}
		out = append(out, id)
	}
	return out, nil
}

// Result is the outcome of one audit run.
type Result struct {
	Findings  []Finding `json:"findings"`
	Audited   int       `json:"audited"`
	FilesRead int       `json:"files_read"`
}

// Counts returns how many findings there are at each severity.
func (r Result) Counts() map[Severity]int {
	out := map[Severity]int{}
	for _, f := range r.Findings {
		out[f.Rank()]++
	}
	return out
}

// Worst returns the highest severity present, or 0 when there are no findings.
func (r Result) Worst() Severity {
	var worst Severity
	for _, f := range r.Findings {
		if f.Rank() > worst {
			worst = f.Rank()
		}
	}
	return worst
}

// Run applies the selected checks to every StatefulSet in the inventory.
func Run(inv *Inventory, opts Options) Result {
	selected := Checks
	if len(opts.Only) > 0 {
		want := map[string]bool{}
		for _, id := range opts.Only {
			want[id] = true
		}
		selected = nil
		for _, c := range Checks {
			if want[c.ID] {
				selected = append(selected, c)
			}
		}
	}

	res := Result{FilesRead: inv.FilesRead, Findings: []Finding{}}
	for _, sts := range inv.StatefulSets {
		if opts.Namespace != "" && namespaceOf(sts.Metadata) != opts.Namespace {
			continue
		}
		if opts.IgnoreName != nil && opts.IgnoreName.MatchString(sts.Metadata.Name) {
			continue
		}
		res.Audited++
		for _, c := range selected {
			if f := c.run(sts, inv); f != nil {
				res.Findings = append(res.Findings, *f)
			}
		}
	}

	sort.SliceStable(res.Findings, func(i, j int) bool {
		a, b := res.Findings[i], res.Findings[j]
		if a.Rank() != b.Rank() {
			return a.Rank() > b.Rank()
		}
		if a.Namespace != b.Namespace {
			return a.Namespace < b.Namespace
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.Check < b.Check
	})
	return res
}
