package main

import (
	"io"

	"gelt/pkg/reportdir"
)

const reportDirectoryUsage = "Usage: gelt report-directory --directory ABSOLUTE_PATH --json\n"

// writeDiagnostic is best-effort because its callers already return a failure
// status; a second output error cannot change that status.
func writeDiagnostic(w io.Writer, message string) {
	_, _ = io.WriteString(w, message)
}

func runReportDirectory(args []string, stdout, stderr io.Writer) int {
	directory := ""
	jsonOutput := false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--directory":
			if directory != "" || i+1 >= len(args) || args[i+1] == "" {
				writeDiagnostic(stderr, reportDirectoryUsage)
				return 1
			}
			directory = args[i+1]
			i++
		case "--json":
			if jsonOutput {
				writeDiagnostic(stderr, reportDirectoryUsage)
				return 1
			}
			jsonOutput = true
		default:
			writeDiagnostic(stderr, reportDirectoryUsage)
			return 1
		}
	}
	if directory == "" || !jsonOutput || stdout == nil {
		writeDiagnostic(stderr, reportDirectoryUsage)
		return 1
	}
	output, err := reportdir.LoadDirectory(directory)
	if err != nil {
		if err == reportdir.ErrTooLarge {
			writeDiagnostic(stderr, "report-directory: size_limit\n")
		} else {
			writeDiagnostic(stderr, "report-directory: local_read_unavailable\n")
		}
		return 1
	}
	n, err := stdout.Write(output)
	if err != nil || n != len(output) {
		writeDiagnostic(stderr, "report-directory: output_unavailable\n")
		return 1
	}
	return 0
}
