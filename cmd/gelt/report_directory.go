package main

import (
	"fmt"
	"io"

	"gelt/pkg/reportdir"
)

const reportDirectoryUsage = "Usage: gelt report-directory --directory ABSOLUTE_PATH --json\n"

func runReportDirectory(args []string, stdout, stderr io.Writer) int {
	directory := ""
	jsonOutput := false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--directory":
			if directory != "" || i+1 >= len(args) || args[i+1] == "" {
				fmt.Fprint(stderr, reportDirectoryUsage)
				return 1
			}
			directory = args[i+1]
			i++
		case "--json":
			if jsonOutput {
				fmt.Fprint(stderr, reportDirectoryUsage)
				return 1
			}
			jsonOutput = true
		default:
			fmt.Fprint(stderr, reportDirectoryUsage)
			return 1
		}
	}
	if directory == "" || !jsonOutput || stdout == nil {
		fmt.Fprint(stderr, reportDirectoryUsage)
		return 1
	}
	output, err := reportdir.LoadDirectory(directory)
	if err != nil {
		if err == reportdir.ErrTooLarge {
			fmt.Fprintln(stderr, "report-directory: size_limit")
		} else {
			fmt.Fprintln(stderr, "report-directory: local_read_unavailable")
		}
		return 1
	}
	n, err := stdout.Write(output)
	if err != nil || n != len(output) {
		fmt.Fprintln(stderr, "report-directory: output_unavailable")
		return 1
	}
	return 0
}
