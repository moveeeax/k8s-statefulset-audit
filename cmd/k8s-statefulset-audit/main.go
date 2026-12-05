package main

import (
	"flag"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/moveeeax/k8s-statefulset-audit/internal/audit"
)

// version is overridden at release time with -ldflags "-X main.version=...".
var version = "0.1.0"

const (
	exitClean    = 0
	exitFindings = 1
	exitUsage    = 2
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr *os.File) int {
	fs := flag.NewFlagSet("k8s-statefulset-audit", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		fromFiles  = fs.String("from-files", "", "directory or comma-separated list of files/directories holding the manifests (required)")
		asJSON     = fs.Bool("json", false, "emit JSON instead of a table")
		only       = fs.String("only", "", "comma-separated check ids to run (default: all)")
		ignoreName = fs.String("ignore-name", "", "skip StatefulSets whose name matches this regular expression")
		namespace  = fs.String("namespace", "", "only audit StatefulSets in this namespace")
		failOn     = fs.String("fail-on", "high", "exit 1 when a finding at or above this severity exists: high, medium, low or none")
		listChecks = fs.Bool("list-checks", false, "print the check ids with their severities and exit")
		showVer    = fs.Bool("version", false, "print the version and exit")
	)

	fs.Usage = func() {
		fmt.Fprintf(stderr, "k8s-statefulset-audit %s - audit StatefulSet manifests offline\n\n", version)
		fmt.Fprintf(stderr, "Usage:\n  k8s-statefulset-audit --from-files <dir|file[,...]> [flags]\n\nFlags:\n")
		fs.PrintDefaults()
		fmt.Fprintf(stderr, "\nExit codes:\n  0  no findings at or above --fail-on\n  1  findings at or above --fail-on\n  2  usage or input error\n")
	}

	if err := fs.Parse(args); err != nil {
		return exitUsage
	}

	if *showVer {
		fmt.Fprintln(stdout, version)
		return exitClean
	}
	if *listChecks {
		for _, c := range audit.Checks {
			fmt.Fprintf(stdout, "%-28s %-6s %s\n", c.ID, c.Severity, c.Summary)
		}
		return exitClean
	}

	if strings.TrimSpace(*fromFiles) == "" {
		fmt.Fprintln(stderr, "error: --from-files is required")
		fs.Usage()
		return exitUsage
	}

	threshold, err := audit.ParseSeverity(*failOn)
	if err != nil {
		fmt.Fprintf(stderr, "error: --fail-on: %v\n", err)
		return exitUsage
	}

	opts := audit.Options{Namespace: *namespace}
	if opts.Only, err = audit.ParseOnly(*only); err != nil {
		fmt.Fprintf(stderr, "error: --only: %v\n", err)
		return exitUsage
	}
	if strings.TrimSpace(*ignoreName) != "" {
		re, err := regexp.Compile(*ignoreName)
		if err != nil {
			fmt.Fprintf(stderr, "error: --ignore-name: %v\n", err)
			return exitUsage
		}
		opts.IgnoreName = re
	}

	inv, err := audit.Load(*fromFiles)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return exitUsage
	}

	res := audit.Run(inv, opts)

	if *asJSON {
		if err := audit.WriteJSON(stdout, res); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return exitUsage
		}
	} else if err := audit.WriteTable(stdout, res); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return exitUsage
	}

	if threshold != 0 && res.Worst() >= threshold {
		return exitFindings
	}
	return exitClean
}
