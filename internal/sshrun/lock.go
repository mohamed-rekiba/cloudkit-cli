package sshrun

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// Lock is an exclusive lock on a file: flock on Unix, LockFileEx on Windows.
// The kernel drops it when the process ends, so a lock from a process that
// died never blocks. A pid file would need a check for a stale pid.
type Lock struct {
	f *os.File
}

// HeldError says that another process holds the lock. The caller shows the
// pid, so the user can find that run.
type HeldError struct {
	Path string
	PID  int // 0 when the holder did not write its pid yet
}

// Error names the lock file and the holder.
func (e *HeldError) Error() string {
	return fmt.Sprintf("the lock %s is held by pid %d", e.Path, e.PID)
}

// unsafeChars matches what a lock file name must not hold. A host name comes
// from the user and may have a slash.
var unsafeChars = regexp.MustCompile(`[^A-Za-z0-9._-]`)

// TunnelLock is the name of the lock file of the tunnel of a host. There is
// one tunnel for each host.
func TunnelLock(host string) string {
	return "cloudkit-tunnel-" + unsafeChars.ReplaceAllString(host, "_") + ".lock"
}

// SyncLock is the name of the lock file of the syncs of one remote path, in
// both directions. A checksum of the path is in the name, because a path may
// hold a slash. The checksum ignores trailing slashes, so /data and /data/
// share a lock, and /a/b and /a_b do not.
func SyncLock(host, remotePath string) string {
	return "cloudkit-sync-" + pathKey(host, remotePath) + ".lock"
}

// RelayFolder is the name of the cache folder for a sync between two
// instances. The key is the same as in SyncLock, so two source paths never
// share a folder, and the lock of the source keeps two runs out of one
// folder.
func RelayFolder(host, remotePath string) string {
	return pathKey(host, remotePath)
}

// pathKey joins the host and a short checksum of the path. Six bytes of
// sha256 are enough to tell the paths of one host apart.
func pathKey(host, remotePath string) string {
	sum := sha256.Sum256([]byte(strings.TrimRight(remotePath, "/")))
	return unsafeChars.ReplaceAllString(host, "_") + "-" + hex.EncodeToString(sum[:6])
}

// Acquire takes the lock at path, or returns a *HeldError at once. It never
// waits, because a second tunnel to one host must fail and not queue.
func Acquire(path string) (*Lock, error) {
	for {
		l, err := tryAcquire(path)
		if !errors.Is(err, errReplaced) {
			return l, err
		}
	}
}

// errLocked is what lockExclusive returns when another process holds the
// lock. It keeps the system error codes out of this file.
var errLocked = errors.New("the lock is held")

// errReplaced means the holder removed the file between the open and the
// lock, so the lock is on a file that no longer has the name. Acquire starts
// again.
var errReplaced = errors.New("the lock file was replaced")

// tryAcquire makes one go at the lock. It checks after the lock that the
// handle and the path are one file, because Release removes the file and
// another process may have locked the old one.
func tryAcquire(path string) (*Lock, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600) //nolint:gosec // G304: the path is TMPDIR and a name with the unsafe characters replaced
	if err != nil {
		return nil, fmt.Errorf("open the lock file: %w", err)
	}
	if err := lockExclusive(f); err != nil {
		defer func() { _ = f.Close() }()
		if errors.Is(err, errLocked) {
			// The holder wrote its pid. A holder that is still starting has
			// not, and the pid is then 0.
			data, _ := io.ReadAll(f)
			pid, _ := strconv.Atoi(strings.TrimSpace(string(data)))
			return nil, &HeldError{Path: path, PID: pid}
		}
		return nil, fmt.Errorf("lock %s: %w", path, err)
	}
	held, err1 := f.Stat()
	named, err2 := os.Stat(path)
	if err1 != nil || err2 != nil || !os.SameFile(held, named) {
		_ = f.Close()
		return nil, errReplaced
	}
	if err := f.Truncate(0); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("write the lock file: %w", err)
	}
	if _, err := f.WriteAt([]byte(strconv.Itoa(os.Getpid())+"\n"), 0); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("write the lock file: %w", err)
	}
	return &Lock{f: f}, nil
}
