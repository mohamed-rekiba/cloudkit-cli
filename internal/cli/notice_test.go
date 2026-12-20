package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
)

var noticeNow = time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

const noticeLine = "A new release of ck is out: 1.0.0 -> 1.2.3. Run: ck update\n"

// noticeDeps builds deps for a person at a terminal on build 1.0.0. The cache
// folder is a temp folder. vars adds environment variables.
func noticeDeps(t *testing.T, baseURL string, env map[string]string) (Deps, string) {
	t.Helper()
	cache := t.TempDir()
	vars := map[string]string{"XDG_CACHE_HOME": cache}
	for k, v := range env {
		vars[k] = v
	}
	return Deps{Deps: app.Deps{Terminal: true,
		Now:    func() time.Time { return noticeNow },
		Getenv: func(k string) string { return vars[k] },
	},
		Build:         BuildInfo{Version: "1.0.0"},
		UpdateBaseURL: baseURL,
		// A long wait keeps a slow machine from dropping the answer of the local
		// server. A test of a hanging server sets a short wait.
		NoticeWait: time.Minute,
	}, filepath.Join(cache, "cloudkit", noticeCacheFile)
}

func seedCache(t *testing.T, path string, c noticeCache) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(c)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func readCache(t *testing.T, path string) noticeCache {
	t.Helper()
	data, err := os.ReadFile(path) //nolint:gosec // G304: a path in a temp folder
	if err != nil {
		t.Fatalf("the cache file is missing: %v", err)
	}
	var c noticeCache
	if err := json.Unmarshal(data, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

// countingServer counts the calls to /latest. It answers with tag.
func countingServer(t *testing.T, tag string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		http.Redirect(w, r, "/tag/"+tag, http.StatusFound)
	}))
	t.Cleanup(srv.Close)
	return srv, &n
}

func TestNoticeWithNoCacheLooksUpAndPrintsAndSavesTheCache(t *testing.T) {
	t.Parallel()
	srv, calls := countingServer(t, "v1.2.3")
	deps, cache := noticeDeps(t, srv.URL, nil)

	code, out, errOut := runCLI(t, deps, "version")

	if code != 0 {
		t.Fatalf("code = %d, stderr: %s", code, errOut)
	}
	if errOut != noticeLine {
		t.Errorf("stderr = %q, want %q", errOut, noticeLine)
	}
	if strings.Contains(out, "new release") {
		t.Errorf("the notice is on stdout: %q", out)
	}
	if calls.Load() != 1 {
		t.Errorf("calls = %d, want 1", calls.Load())
	}
	got := readCache(t, cache)
	if got.Latest != "1.2.3" || !got.CheckedAt.Equal(noticeNow) {
		t.Errorf("cache = %+v", got)
	}
}

func TestNoticeWithFreshCacheMakesNoCall(t *testing.T) {
	t.Parallel()
	srv, calls := countingServer(t, "v9.9.9")
	deps, cache := noticeDeps(t, srv.URL, nil)
	seedCache(t, cache, noticeCache{CheckedAt: noticeNow.Add(-time.Hour), Latest: "1.2.3"})

	_, _, errOut := runCLI(t, deps, "version")

	if errOut != noticeLine {
		t.Errorf("stderr = %q, want %q", errOut, noticeLine)
	}
	if calls.Load() != 0 {
		t.Errorf("calls = %d, want 0", calls.Load())
	}
}

func TestNoticeWithFreshCacheAtTheCurrentVersionSaysNothing(t *testing.T) {
	t.Parallel()
	deps, cache := noticeDeps(t, "http://127.0.0.1:1", nil)
	seedCache(t, cache, noticeCache{CheckedAt: noticeNow, Latest: "1.0.0"})

	_, _, errOut := runCLI(t, deps, "version")

	if errOut != "" {
		t.Errorf("stderr = %q, want empty", errOut)
	}
}

func TestNoticeWithStaleCacheLooksUpAgain(t *testing.T) {
	t.Parallel()
	srv, calls := countingServer(t, "v1.2.3")
	deps, cache := noticeDeps(t, srv.URL, nil)
	seedCache(t, cache, noticeCache{CheckedAt: noticeNow.Add(-25 * time.Hour), Latest: "1.0.0"})

	_, _, errOut := runCLI(t, deps, "version")

	if errOut != noticeLine {
		t.Errorf("stderr = %q, want %q", errOut, noticeLine)
	}
	if calls.Load() != 1 {
		t.Errorf("calls = %d, want 1", calls.Load())
	}
	if got := readCache(t, cache); got.Latest != "1.2.3" || !got.CheckedAt.Equal(noticeNow) {
		t.Errorf("cache = %+v", got)
	}
}

func TestNoticeWithNoNetworkSaysNothingAndKeepsTheExitCode(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close() // the port is closed now
	deps, cache := noticeDeps(t, srv.URL, nil)

	code, _, errOut := runCLI(t, deps, "version")

	if code != 0 || errOut != "" {
		t.Errorf("code = %d, stderr = %q", code, errOut)
	}
	// The time of the check is saved before the lookup, so a dead network costs one wait a day.
	if got := readCache(t, cache); !got.CheckedAt.Equal(noticeNow) || got.Latest != "" {
		t.Errorf("cache = %+v", got)
	}
}

func TestNoticeWithAHangingServerDoesNotDelayTheCommand(t *testing.T) {
	t.Parallel()
	rel := newFakeRelease(t, func(f *fakeRelease) { f.hang = true })
	deps, _ := noticeDeps(t, rel.srv.URL, nil)
	deps.NoticeWait = 20 * time.Millisecond

	start := time.Now()
	code, _, errOut := runCLI(t, deps, "version")
	elapsed := time.Since(start)

	if code != 0 || errOut != "" {
		t.Errorf("code = %d, stderr = %q", code, errOut)
	}
	// The server never answers. A command that waited for the lookup would stop only at
	// the lookup limit, so a fast exit proves that it did not wait.
	if elapsed >= noticeLookupLimit {
		t.Errorf("the command took %s, so it waited for the lookup", elapsed)
	}
}

func TestNoticeUsesTheHomeFolderWithoutXDG(t *testing.T) {
	t.Parallel()
	srv, _ := countingServer(t, "v1.2.3")
	home := t.TempDir()
	deps, _ := noticeDeps(t, srv.URL, map[string]string{"XDG_CACHE_HOME": "", "HOME": home})

	runCLI(t, deps, "version")

	readCache(t, filepath.Join(home, ".cache", "cloudkit", noticeCacheFile))
}

func TestNoticeDoesNotAppear(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		args   []string
		env    map[string]string
		mutate func(*Deps)
	}{
		{name: "json output", args: []string{"-o", "json", "version"}},
		{name: "no terminal", args: []string{"version"}, mutate: func(d *Deps) { d.Terminal = false }},
		{name: "opt out", args: []string{"version"}, env: map[string]string{"CK_NO_UPDATE_CHECK": "1"}},
		{name: "dev build", args: []string{"version"}, mutate: func(d *Deps) { d.Build.Version = "dev" }},
		{name: "update", args: []string{"update", "--check"}},
		{name: "shell", args: []string{"shell", "install", "--print", "zsh"}},
		{name: "completion", args: []string{"completion", "bash"}},
		{name: "complete request", args: []string{"__complete", ""}},
		{name: "export", args: []string{"aws", "logout", "--export"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			srv, calls := countingServer(t, "v1.2.3")
			deps, cache := noticeDeps(t, srv.URL, tt.env)
			if tt.mutate != nil {
				tt.mutate(&deps)
			}

			_, _, errOut := runCLI(t, deps, tt.args...)

			if strings.Contains(errOut, "A new release of ck is out") {
				t.Errorf("the notice appeared: %q", errOut)
			}
			if tt.name != "update" && calls.Load() != 0 {
				t.Errorf("calls = %d, want 0", calls.Load())
			}
			if _, err := os.Stat(cache); err == nil {
				t.Errorf("the cache file was written")
			}
		})
	}
}
