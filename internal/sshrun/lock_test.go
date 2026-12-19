package sshrun

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestAHeldLockBlocksASecondStart(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), TunnelLock("ec2-tunnel"))
	first, err := Acquire(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = first.Release() }()

	_, err = Acquire(path)

	held, ok := errors.AsType[*HeldError](err)
	if !ok {
		t.Fatalf("err = %v, want a *HeldError", err)
	}
	if held.PID != os.Getpid() {
		t.Errorf("holder pid = %d, want %d", held.PID, os.Getpid())
	}
}

func TestALockFileFromAProcessThatDiedDoesNotBlock(t *testing.T) {
	t.Parallel()
	// A crash leaves the file with an old pid, but the kernel has dropped the
	// lock. The new lock must work anyway.
	path := filepath.Join(t.TempDir(), TunnelLock("ec2-tunnel"))
	if err := os.WriteFile(path, []byte("99999\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	l, err := Acquire(path)

	if err != nil {
		t.Fatalf("Acquire = %v, want the stale lock taken", err)
	}
	defer func() { _ = l.Release() }()
	got, _ := os.ReadFile(path) //nolint:gosec // G304: the path is in the test temp folder
	if string(got) != strconv.Itoa(os.Getpid())+"\n" {
		t.Errorf("lock file = %q, want this pid", got)
	}
}

func TestReleaseFreesTheLockAndRemovesTheFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), TunnelLock("ec2-tunnel"))
	l, err := Acquire(path)
	if err != nil {
		t.Fatal(err)
	}

	if err := l.Release(); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("lock file still exists after Release: %v", err)
	}
	again, err := Acquire(path)
	if err != nil {
		t.Fatalf("Acquire after Release = %v", err)
	}
	_ = again.Release()
}

func TestLockNames(t *testing.T) {
	t.Parallel()
	t.Run("TunnelLock", func(t *testing.T) {
		t.Parallel()
		tests := []struct{ name, host, want string }{
			{"plain host", "ec2-tunnel", "cloudkit-tunnel-ec2-tunnel.lock"},
			{"unsafe characters", "a/b c", "cloudkit-tunnel-a_b_c.lock"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				if got := TunnelLock(tt.host); got != tt.want {
					t.Errorf("TunnelLock(%q) = %q, want %q", tt.host, got, tt.want)
				}
			})
		}
	})
	t.Run("SyncLock", func(t *testing.T) {
		t.Parallel()
		tests := []struct {
			name         string
			hostA, pathA string
			hostB, pathB string
			same         bool
		}{
			{"/data and /data/ share a lock", "h", "/data", "h", "/data/", true},
			{"/data and /data// share a lock", "h", "/data", "h", "/data//", true},
			{"/a/b and /a_b do not share a lock", "h", "/a/b", "h", "/a_b", false},
			{"two hosts do not share a lock", "h1", "/data", "h2", "/data", false},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				if got := SyncLock(tt.hostA, tt.pathA) == SyncLock(tt.hostB, tt.pathB); got != tt.same {
					t.Errorf("same lock = %v, want %v", got, tt.same)
				}
			})
		}
	})
}

func TestKillCommandFitsTheSystem(t *testing.T) {
	t.Parallel()
	tests := []struct {
		goos, want string
	}{
		{"linux", "kill 42"},
		{"windows", "taskkill /PID 42"},
	}
	for _, tt := range tests {
		t.Run(tt.goos, func(t *testing.T) {
			t.Parallel()
			if got := killCommand(tt.goos, 42); got != tt.want {
				t.Errorf("killCommand(%s) = %q, want %q", tt.goos, got, tt.want)
			}
		})
	}
}
