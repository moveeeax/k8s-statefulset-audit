package audit

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
)

// WriteJSON emits the whole result as a single JSON object.
func WriteJSON(w io.Writer, res Result) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(res)
}

// WriteTable emits a human-readable table plus a one-line summary.
func WriteTable(w io.Writer, res Result) error {
	if len(res.Findings) == 0 {
		_, err := fmt.Fprintf(w, "No findings. Audited %d StatefulSet(s) across %d file(s).\n", res.Audited, res.FilesRead)
		return err
	}

	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "SEVERITY\tCHECK\tOBJECT\tDETAIL")
	for _, f := range res.Findings {
		fmt.Fprintf(tw, "%s\t%s\t%s/%s\t%s\n",
			strings.ToUpper(f.Severity), f.Check, f.Namespace, f.Name, f.Message)
	}
	if err := tw.Flush(); err != nil {
		return err
	}

	counts := res.Counts()
	_, err := fmt.Fprintf(w,
		"\n%d finding(s) across %d StatefulSet(s) in %d file(s): %d high, %d medium, %d low.\n",
		len(res.Findings), res.Audited, res.FilesRead,
		counts[SeverityHigh], counts[SeverityMedium], counts[SeverityLow])
	return err
}
