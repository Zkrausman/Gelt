// Command gelt-verify-build verifies artifacts against independent release pins.
// Build the reader separately. Inspection never executes a candidate or tool.
package main

import (
	"bytes"
	"crypto/sha256"
	"debug/buildinfo"
	"debug/elf"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"syscall"
	"time"
)

var (
	revision  = regexp.MustCompile("^[a-f0-9]{40}$")
	toolchain = regexp.MustCompile(`^go1\.[1-9][0-9]*\.(0|[1-9][0-9]*)$`)
	units     = [...]string{"gelt-crypto-shadow.service", "gelt-crypto-shadow.timer", "gelt-crypto-shadow-watch.service"}
)

type artifact struct {
	path string
	info syscall.Stat_t
}

func (a artifact) unchanged() bool {
	var s syscall.Stat_t
	return syscall.Lstat(a.path, &s) == nil && s.Dev == a.info.Dev && s.Ino == a.info.Ino &&
		s.Size == a.info.Size && s.Mtim == a.info.Mtim && s.Ctim == a.info.Ctim
}

// Keep a bounded snapshot so hashing and parsing see exactly the same bytes.
func (a *artifact) read(pin string, limit int64) ([]byte, bool) {
	f, err := os.OpenFile(a.path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, false
	}
	defer func() { _ = f.Close() }()
	if syscall.Fstat(int(f.Fd()), &a.info) != nil || a.info.Mode&syscall.S_IFMT != syscall.S_IFREG ||
		a.info.Size <= 0 || a.info.Size > limit {
		return nil, false
	}
	data := make([]byte, a.info.Size)
	_, err = io.ReadFull(f, data)
	return data, err == nil && fmt.Sprintf("%x", sha256.Sum256(data)) == pin
}

// Go's parser ignores unknown lines. Require the canonical inline record in
// the Linux amd64 ELF section, including the Go module framing and padding.
func canonical(data []byte, info buildinfo.BuildInfo) bool {
	f, err := elf.NewFile(bytes.NewReader(data))
	if err != nil || f.Machine != elf.EM_X86_64 || f.Class != elf.ELFCLASS64 || f.Data != elf.ELFDATA2LSB {
		return false
	}
	var record []byte
	for _, s := range f.Sections {
		if s.Type == elf.SHT_NOBITS && s.Name != ".go.buildinfo" {
			continue
		}
		if s.Offset > uint64(len(data)) || s.FileSize > uint64(len(data))-s.Offset {
			return false
		}
		if s.Name == ".go.buildinfo" {
			if record != nil || s.Type != elf.SHT_PROGBITS {
				return false
			}
			record = data[s.Offset : s.Offset+s.FileSize]
		}
	}
	version := info.GoVersion
	info.GoVersion = ""
	mod := "\x30\x77\xaf\x0c\x92\x74\x08\x02\x41\xe1\xc1\x07\xe6\xd6\x18\xe6" + info.String() +
		"\xf9\x32\x43\x31\x86\x18\x20\x72\x00\x82\x42\x10\x41\x16\xd8\xf2"
	expected := make([]byte, 32)
	copy(expected, "\xff Go buildinf:\x08\x02")
	for _, s := range []string{version, mod} {
		expected = binary.AppendUvarint(expected, uint64(len(s)))
		expected = append(expected, s...)
	}
	return len(record)%16 == 0 && bytes.HasPrefix(record, expected) && len(record)-len(expected) < 16 &&
		len(bytes.Trim(record[len(expected):], "\x00")) == 0
}

func metadata(data []byte, rev, tool, profile string) bool {
	info, err := buildinfo.Read(bytes.NewReader(data))
	if err != nil || info.GoVersion != tool || info.Path != "gelt/cmd/gelt-"+strings.TrimSuffix(profile, "-prepare") {
		return false
	}
	settings := make(map[string]string)
	for _, s := range info.Settings {
		if _, duplicate := settings[s.Key]; duplicate || s.Key == "" {
			return false
		}
		settings[s.Key] = s.Value
	}
	tags := ""
	if profile == "ai-stage1-prepare" {
		tags = "gelt_stage1_offline_prepare"
	}
	stamp, err := time.Parse(time.RFC3339, settings["vcs.time"])
	return err == nil && stamp.UTC().Format(time.RFC3339) == settings["vcs.time"] &&
		settings["vcs"] == "git" && settings["vcs.revision"] == rev &&
		settings["vcs.modified"] == "false" && settings["GOOS"] == "linux" && settings["GOARCH"] == "amd64" &&
		settings["-compiler"] == "gc" && settings["-tags"] == tags && canonical(data, *info)
}

func verify(args []string) string {
	if len(args) < 5 || !revision.MatchString(args[0]) || !toolchain.MatchString(args[1]) {
		return ""
	}
	rev, tool, profile := args[0], args[1], args[2]
	switch profile {
	case "crypto-shadow":
		if len(args) != 6+len(units) || args[5] == "" {
			return ""
		}
	case "attended", "ai-stage1", "ai-stage1-prepare", "crypto-observer-operator":
		if len(args) != 5 {
			return ""
		}
	default:
		return ""
	}
	files := []artifact{{path: args[3]}}
	data, ok := files[0].read(args[4], 256<<20)
	if !ok || !metadata(data, rev, tool, profile) {
		return ""
	}
	receipt := fmt.Sprintf("vcs=git vcs.revision=%s vcs.modified=false toolchain=%s profile=%s sha256=%s", rev, tool, profile, args[4])
	if profile == "crypto-shadow" {
		for i, name := range units {
			a := artifact{path: args[5] + "/" + name}
			if _, ok := a.read(args[6+i], 1<<20); !ok {
				return ""
			}
			files = append(files, a)
			receipt += " " + name + "=" + args[6+i]
		}
	}
	for _, a := range files {
		if !a.unchanged() {
			return ""
		}
	}
	return receipt
}

func main() {
	if receipt := verify(os.Args[1:]); receipt != "" {
		if _, err := fmt.Println(receipt); err == nil {
			return
		}
	}
	fmt.Fprintln(os.Stderr, "gelt-verify-build: verification failed")
	os.Exit(1)
}
