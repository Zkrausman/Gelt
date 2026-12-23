package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gelt/internal/barbell500"
	"golang.org/x/sys/unix"
)

const barbellLimit = 1 << 20

func barbellRoot(path string) (*os.Root, error) {
	name := filepath.Base(path)
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".json") ||
		strings.Contains(strings.ToUpper(path), "SEALED-HOLDOUT-") || strings.Contains(path, "/gelt-datalake/") {
		return nil, errOperator
	}
	return etfPrivateRoot(filepath.Dir(path))
}

func barbellTape(path string) (barbell500.Tape, error) {
	var t barbell500.Tape
	root, err := barbellRoot(path)
	if err != nil {
		return t, errOperator
	}
	defer func() { _ = root.Close() }()
	raw, err := readPrivate(root, filepath.Base(path), barbellLimit)
	if err != nil {
		return t, errOperator
	}
	return decodeBarbellTape(raw)
}

func decodeBarbellTape(raw []byte) (barbell500.Tape, error) {
	var t barbell500.Tape
	// Reject duplicate keys, case aliases, trailing values and deep nesting
	// before decoding the aligned [open,close] arrays.
	obj, err := decodeChainPage(raw)
	if err != nil || len(obj) != 5 || obj["tier3_locked"] != true || obj["route"] != barbell500.Route ||
		obj["source"] == nil || obj["sessions"] != json.Delim('[') || obj["bars"] == nil || json.Unmarshal(raw, &t) != nil {
		return barbell500.Tape{}, errOperator
	}
	return t, nil
}

func replayBarbell(etfPath, cryptoPath, path string, mode barbell500.Mode, w io.Writer) error {
	root, err := barbellRoot(path)
	if err != nil {
		return errOperator
	}
	defer func() { _ = root.Close() }()
	name := filepath.Base(path)
	if _, err := root.Lstat(name); !errors.Is(err, os.ErrNotExist) {
		return errOperator
	}
	etf, err := barbellTape(etfPath)
	if err != nil {
		return errOperator
	}
	crypto, err := barbellTape(cryptoPath)
	if err != nil {
		return errOperator
	}
	result, err := barbell500.ReplayWithMode(etf, crypto, mode)
	if err != nil {
		return errOperator
	}
	data, err := json.Marshal(result)
	if err != nil || len(data) > barbellLimit || publishBarbell(root, path, data) != nil {
		return errOperator
	}
	_, err = fmt.Fprintf(w, "{\"sha256\":\"%x\"}\n", sha256.Sum256(data))
	return err
}

func publishBarbell(root *os.Root, path string, data []byte) error {
	dir, err := root.Open(".")
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	tmp := ".barbell-" + rand.Text()
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer func() {
		if tmp != "" {
			_ = root.Remove(tmp)
		}
	}()
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err != nil || closeErr != nil {
		return errOperator
	}
	current, err := barbellRoot(path)
	if err != nil {
		return err
	}
	defer func() { _ = current.Close() }()
	before, e1 := dir.Stat()
	after, e2 := current.Stat(".")
	if e1 != nil || e2 != nil || !os.SameFile(before, after) {
		return errOperator
	}
	fd := int(dir.Fd())
	if err := unix.Renameat2(fd, tmp, fd, filepath.Base(path), unix.RENAME_NOREPLACE); err != nil {
		return err
	}
	tmp = ""
	return dir.Sync()
}
