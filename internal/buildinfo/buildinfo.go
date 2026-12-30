// Package buildinfo reports the provenance embedded in this executable.
// Set the three strings with -ldflags -X at build time. A local build
// without stamps uses only the Go toolchain's embedded VCS settings.
package buildinfo

import (
	"fmt"
	"os"
	"runtime/debug"
)

var (
	Version   = "dev"
	Commit    = "unknown"
	BuildTime = ""
)

type Metadata struct {
	Version   string `json:"build_version"`
	Commit    string `json:"git_commit"`
	BuildTime string `json:"build_time,omitempty"`
}

func Info() Metadata { return Metadata{Version, Commit, BuildTime} }

func init() {
	if info, ok := debug.ReadBuildInfo(); ok {
		m := Info().withVCS(info.Settings)
		Version, Commit, BuildTime = m.Version, m.Commit, m.BuildTime
	}
}

func (m Metadata) withVCS(settings []debug.BuildSetting) Metadata {
	for _, s := range settings {
		switch s.Key {
		case "vcs.revision":
			if m.Commit == "unknown" && s.Value != "" {
				m.Commit = s.Value[:min(12, len(s.Value))]
			}
		case "vcs.time":
			if m.BuildTime == "" {
				m.BuildTime = s.Value
			}
		case "vcs.modified":
			if s.Value == "true" && m.Version == "dev" {
				m.Version += "-dirty"
			}
		}
	}
	return m
}

func (m Metadata) String() string {
	if m.BuildTime != "" {
		return fmt.Sprintf("%s (commit %s, built %s)", m.Version, m.Commit, m.BuildTime)
	}
	return fmt.Sprintf("%s (commit %s)", m.Version, m.Commit)
}

func String() string { return Info().String() }

// PrintVersion runs before command dispatch, including custom flag parsers.
// Use the command's stable name even when its executable has been renamed.
func PrintVersion(name string) bool {
	// With other arguments, a parser may consume "--version" as a value.
	if len(os.Args) != 2 || os.Args[1] != "-version" && os.Args[1] != "--version" {
		return false
	}
	fmt.Println(name, String())
	return true
}
