package audit

import "fmt"

// Severity ranks a finding. The zero value is intentionally invalid so an
// unparsed threshold cannot silently become "low".
type Severity int

const (
	SeverityLow Severity = iota + 1
	SeverityMedium
	SeverityHigh
)

func (s Severity) String() string {
	switch s {
	case SeverityLow:
		return "low"
	case SeverityMedium:
		return "medium"
	case SeverityHigh:
		return "high"
	}
	return "unknown"
}

// ParseSeverity accepts low/medium/high, plus "none" to disable the CI gate.
func ParseSeverity(s string) (Severity, error) {
	switch s {
	case "low":
		return SeverityLow, nil
	case "medium":
		return SeverityMedium, nil
	case "high":
		return SeverityHigh, nil
	case "none":
		return 0, nil
	}
	return 0, fmt.Errorf("unknown severity %q (want high, medium, low or none)", s)
}

// Finding is one problem with one StatefulSet.
type Finding struct {
	Check       string   `json:"check"`
	Severity    string   `json:"severity"`
	Namespace   string   `json:"namespace"`
	Name        string   `json:"name"`
	Kind        string   `json:"kind"`
	Source      string   `json:"source"`
	Message     string   `json:"message"`
	Remediation string   `json:"remediation"`
	severity    Severity `json:"-"`
}

func (f Finding) Rank() Severity { return f.severity }

func newFinding(check string, sev Severity, sts StatefulSet, message, remediation string) Finding {
	return Finding{
		Check:       check,
		Severity:    sev.String(),
		Namespace:   namespaceOf(sts.Metadata),
		Name:        sts.Metadata.Name,
		Kind:        "StatefulSet",
		Source:      sts.Source,
		Message:     message,
		Remediation: remediation,
		severity:    sev,
	}
}
