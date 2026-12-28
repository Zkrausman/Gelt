package main

import (
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"gelt/internal/barbellpaper"
	"golang.org/x/sys/unix"
)

// Pin each component without following links, matching preflight.root.
func stateDirectory(path string) (*os.File, error) {
	const flags = unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC
	fd, err := unix.Open("/", flags, 0)
	if err != nil {
		return nil, errFetch
	}
	dir := os.NewFile(uintptr(fd), "/")
	for part := range strings.SplitSeq(strings.TrimPrefix(path, "/"), "/") {
		var s unix.Stat_t
		if !strings.HasPrefix(path, "/") || part == "" || part == "." || part == ".." || part == ".git" ||
			part == "gelt-datalake" || strings.Contains(strings.ToLower(part), "holdout") ||
			unix.Fstat(int(dir.Fd()), &s) != nil || s.Uid != 0 && int(s.Uid) != os.Geteuid() ||
			s.Mode&0022 != 0 && s.Mode&unix.S_ISVTX == 0 {
			_ = dir.Close()
			return nil, errFetch
		}
		fd, err = unix.Openat(int(dir.Fd()), part, flags, 0)
		_ = dir.Close()
		if err != nil {
			return nil, errFetch
		}
		dir = os.NewFile(uintptr(fd), part)
	}
	var s unix.Stat_t
	if unix.Fstat(int(dir.Fd()), &s) != nil || int(s.Uid) != os.Geteuid() || s.Mode != unix.S_IFDIR|0700 {
		_ = dir.Close()
		return nil, errFetch
	}
	return dir, nil
}

func privateFile(dir int, name string, limit int64) ([]byte, error) {
	fd, err := unix.Openat(dir, name, unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, errFetch
	}
	f := os.NewFile(uintptr(fd), name)
	defer func() { _ = f.Close() }()
	var s, after unix.Stat_t
	if unix.Fstat(fd, &s) != nil || s.Mode != unix.S_IFREG|0600 || int(s.Uid) != os.Geteuid() ||
		s.Nlink != 1 || s.Size < 1 || s.Size > limit {
		return nil, errFetch
	}
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(raw)) != s.Size || unix.Fstatat(dir, name, &after, unix.AT_SYMLINK_NOFOLLOW) != nil ||
		s.Dev != after.Dev || s.Ino != after.Ino || s.Ctim != after.Ctim {
		return nil, errFetch
	}
	return raw, nil
}

func environment(raw []byte) (credentials, error) {
	values := map[string]string{}
	for line := range strings.SplitSeq(strings.TrimSuffix(string(raw), "\n"), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok || values[key] != "" || !token.MatchString(value) {
			return credentials{}, errFetch
		}
		values[key] = value
	}
	c := credentials{values["APCA_API_KEY_ID"], values["APCA_API_SECRET_KEY"]}
	if len(values) != 3 || c.key == "" || c.secret == "" || values["APCA_API_BASE_URL"] != paperOrigin {
		return credentials{}, errFetch
	}
	return c, nil
}

type approval struct {
	credentials
	manifest, marker [32]byte
}

func authorize(dir *os.File, now time.Time) (approval, error) {
	fd := int(dir.Fd())
	raw, err := privateFile(fd, "manifest.json", 4096)
	m := object(raw)
	if err != nil || len(m) != 5 || m.str("purpose") != "fetch-snapshot" || m.str("origin") != paperOrigin ||
		string(m["tier3_locked"]) != "true" || m.str("route") != "ROUTE_SHADOW_ONLY" ||
		m.str("OwnerBTCFloor") != barbellpaper.OwnerBTCFloor {
		return approval{}, errFetch
	}
	marker, err := privateFile(fd, "OWNER_APPROVED", 1024)
	a := object(marker)
	start, e1 := time.Parse("2006-01-02T15:04:05Z", a.str("approved_at"))
	end, e2 := time.Parse("2006-01-02T15:04:05Z", a.str("expires_at"))
	if err != nil || len(a) != 4 || a.str("packet") != "SUPERVISED_PAPER_SOAK_2" ||
		a.str("manifest_sha256") != fmt.Sprintf("%x", sha256.Sum256(raw)) || e1 != nil || e2 != nil ||
		start.Format(time.RFC3339) != a.str("approved_at") || end.Format(time.RFC3339) != a.str("expires_at") ||
		start.After(now) || !now.Before(end) || end.Sub(start) > 24*time.Hour {
		return approval{}, errFetch
	}
	data, err := privateFile(fd, "paper.env", 4096)
	if err != nil {
		return approval{}, errFetch
	}
	c, err := environment(data)
	return approval{c, sha256.Sum256(raw), sha256.Sum256(marker)}, err
}

func publish(dir *os.File, snapshot []byte) error {
	fd, tmp := int(dir.Fd()), ".snapshot-"+rand.Text()
	n, err := unix.Openat(fd, tmp, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC, 0600)
	if err != nil {
		return errFetch
	}
	defer func() { _ = unix.Unlinkat(fd, tmp, 0) }()
	f := os.NewFile(uintptr(n), tmp)
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(snapshot)
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err != nil || closeErr != nil ||
		unix.Renameat(fd, tmp, fd, "snapshot.json") != nil || dir.Sync() != nil {
		return errFetch
	}
	return nil
}
