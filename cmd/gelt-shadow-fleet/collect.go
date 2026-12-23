package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"gelt/internal/shadowfleet"
)

const tapeBytes = 16 << 20

var errCollection = errors.New("unsafe or invalid collector tape")

func collectBars(ctx context.Context, values map[string]string, enc *json.Encoder, transport http.RoundTripper) error {
	frame, path := values["timeframe"], values["out"]
	step := shadowfleet.CoinbaseInterval(frame)
	from, e1 := time.Parse(time.RFC3339, values["from"])
	to, e2 := time.Parse(time.RFC3339, values["to"])
	if base := values["base-url"]; base != "" && base != shadowfleet.CoinbaseOrigin ||
		step == 0 || e1 != nil || e2 != nil || from.Unix() <= 0 || from.Location() != time.UTC || to.Location() != time.UTC ||
		values["from"] != from.Format(time.RFC3339) || values["to"] != to.Format(time.RFC3339) ||
		!from.Equal(from.Truncate(step)) || !to.Equal(to.Truncate(step)) || !from.Before(to) || to.Sub(from) > shadowfleet.CoinbaseLimit*step {
		return errOperator
	}
	now := time.Now().UTC()
	if cutoff := now.Add(-shadowfleet.CoinbaseGrace).Truncate(step); to.After(cutoff) {
		to = cutoff
	}
	if !from.Before(to) {
		return errors.New("no completed candles in requested interval")
	}

	root, err := tapeRoot(path)
	if err != nil {
		return errCollection
	}
	defer func() { _ = root.Close() }()
	lock, err := root.Open(".")
	if err != nil {
		return errCollection
	}
	defer func() { _ = lock.Close() }()
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return errCollection
	}
	name := filepath.Base(path)
	raw, err := readCollectorTape(root, name)
	if err != nil {
		return errCollection
	}
	old, err := resumeFrames(raw, frame, now)
	if err != nil {
		return err
	}
	cursor := from
	if len(old) > 0 {
		cursor = old[len(old)-1].At
		if from.Before(old[0].At.Add(-step)) || from.After(cursor) || to.Before(cursor) {
			return errCollection
		}
	}
	if cursor.Before(to) {
		if len(old)+int(to.Sub(cursor)/step) > shadowfleet.CoinbaseLimit {
			return errCollection
		}
		next, err := shadowfleet.ReadCoinbase(ctx, frame, cursor, to, transport)
		if err != nil {
			return err
		}
		frames := append(old, next...)
		data, err := json.Marshal(frames)
		if err != nil || len(data) > tapeBytes {
			return errCollection
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := writeCollectorTape(ctx, root, lock, name, raw, data); err != nil {
			return errCollection
		}
		old, raw = frames, data
	}
	return enc.Encode(struct {
		Count  int       `json:"frames"`
		At     time.Time `json:"as_of"`
		Digest string    `json:"sha256"`
	}{len(old), old[len(old)-1].At, fmt.Sprintf("%x", sha256.Sum256(raw))})
}

// Require an explicit dedicated export directory. Walk it by descriptor so
// no ancestor can redirect the output through a symlink.
func tapeRoot(path string) (*os.Root, error) {
	parent, name := filepath.Dir(path), filepath.Base(path)
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || parent == "/" || strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".json") {
		return nil, errCollection
	}
	root, err := os.OpenRoot("/")
	if err != nil {
		return nil, err
	}
	for _, part := range strings.Split(strings.TrimPrefix(parent, "/"), "/") {
		if part == ".gelt-brk150-paper" || part == ".git" || part == "forward" {
			_ = root.Close()
			return nil, errCollection
		}
		info, err := root.Lstat(part)
		if err != nil || !info.IsDir() {
			_ = root.Close()
			return nil, errCollection
		}
		child, err := root.OpenRoot(part)
		_ = root.Close()
		if err != nil {
			return nil, err
		}
		opened, err := child.Stat(".")
		if err != nil || !os.SameFile(info, opened) {
			_ = child.Close()
			return nil, errCollection
		}
		marker, err := child.Lstat(".git")
		if !errors.Is(err, os.ErrNotExist) && (err != nil || !emptyGitMarker(child, marker)) {
			_ = child.Close()
			return nil, errCollection
		}
		root = child
	}
	info, err := root.Stat(".")
	if err != nil || info.Mode().Perm()&0077 != 0 || int(info.Sys().(*syscall.Stat_t).Uid) != os.Geteuid() {
		_ = root.Close()
		return nil, errCollection
	}
	return root, nil
}

// Only an unchanged, demonstrably empty directory is inert. Use openat
// directly so even an in-root symlink swapped in after Lstat is never followed.
func emptyGitMarker(child *os.Root, info os.FileInfo) bool {
	if !info.IsDir() || info.Mode().Perm()&0444 == 0 {
		return false
	}
	parent, err := child.Open(".")
	if err != nil {
		return false
	}
	defer func() { _ = parent.Close() }()
	fd, err := syscall.Openat(int(parent.Fd()), ".git", syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return false
	}
	dir := os.NewFile(uintptr(fd), ".git")
	opened, err := dir.Stat()
	if err != nil || !os.SameFile(info, opened) {
		_ = dir.Close()
		return false
	}
	entries, readErr := dir.ReadDir(1)
	if dir.Close() != nil || len(entries) != 0 || readErr != io.EOF {
		return false
	}
	after, err := child.Lstat(".git")
	return err == nil && os.SameFile(info, after) &&
		info.Sys().(*syscall.Stat_t).Ctim == after.Sys().(*syscall.Stat_t).Ctim
}

var collectorTemp = regexp.MustCompile(`^\.coinbase-[A-Z2-7]{26}$`)

func readCollectorTape(root *os.Root, name string) ([]byte, error) {
	dir, err := root.Open(".")
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	// A crash can leave an uncommitted temp file. Ignore bounded writer
	// debris without deleting or adopting it as a committed cursor.
	entries, err := dir.ReadDir(34)
	if err != nil && err != io.EOF || len(entries) >= 34 {
		return nil, errCollection
	}
	found := false
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			return nil, errCollection
		}
		if entry.Name() == name {
			found = true
		} else if !collectorTemp.MatchString(entry.Name()) {
			return nil, errCollection
		}
	}
	if !found {
		return nil, nil
	}
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() <= 0 || info.Size() > tapeBytes ||
		info.Sys().(*syscall.Stat_t).Nlink != 1 || int(info.Sys().(*syscall.Stat_t).Uid) != os.Geteuid() {
		return nil, errCollection
	}
	raw, err := io.ReadAll(io.LimitReader(f, tapeBytes+1))
	if err != nil || int64(len(raw)) != info.Size() {
		return nil, errCollection
	}
	return raw, nil
}

// Only this writer's compact canonical format is resumable. Compare bytes
// to reject duplicate/unknown fields, aliases and silent JSON coercions.
func resumeFrames(raw []byte, frame string, now time.Time) ([]shadowfleet.CoinbaseFrame, error) {
	if raw == nil {
		return nil, nil
	}
	step := shadowfleet.CoinbaseInterval(frame)
	d := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := d.Token(); err != nil || tok != json.Delim('[') {
		return nil, errCollection
	}
	var frames []shadowfleet.CoinbaseFrame
	for d.More() {
		var item json.RawMessage
		var f shadowfleet.CoinbaseFrame
		if len(frames) >= shadowfleet.CoinbaseLimit || d.Decode(&item) != nil || len(item) > 4096 ||
			json.Unmarshal(item, &f) != nil || !f.Valid(frame, now) || len(frames) > 0 && !f.At.Equal(frames[len(frames)-1].At.Add(step)) {
			return nil, errCollection
		}
		frames = append(frames, f)
	}
	canonical, err := json.Marshal(frames)
	if err != nil || len(frames) == 0 || !bytes.Equal(canonical, raw) {
		return nil, errCollection
	}
	return frames, nil
}

func writeCollectorTape(ctx context.Context, root *os.Root, dir *os.File, name string, prior, data []byte) error {
	tmp := ".coinbase-" + rand.Text()
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer func() {
		if tmp != "" {
			_ = root.Remove(tmp)
		}
	}()
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close(), ctx.Err()); err != nil {
		return err
	}
	current, err := readCollectorTape(root, name)
	if err != nil || !bytes.Equal(current, prior) {
		return errCollection
	}
	if err = root.Rename(tmp, name); err != nil {
		return err
	}
	tmp = ""
	return dir.Sync()
}
