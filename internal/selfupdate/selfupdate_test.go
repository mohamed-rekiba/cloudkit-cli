package selfupdate

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type entry struct {
	name string
	body string
}

func makeArchive(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		hdr := &tar.Header{Name: e.name, Mode: 0o644, Size: int64(len(e.body)), Typeflag: tar.TypeReg}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func sumLine(archive []byte, name string) string {
	s := sha256.Sum256(archive)
	return fmt.Sprintf("%s  %s\n", hex.EncodeToString(s[:]), name)
}

// release serves the files of one version under /download/v1.2.3/, as GitHub
// does.
func release(t *testing.T, files map[string][]byte) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/latest" {
			http.Redirect(w, r, "/tag/v1.2.3", http.StatusFound)
			return
		}
		body, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return &Client{BaseURL: srv.URL, OS: "linux", Arch: "amd64"}
}

func installed(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "ck")
	if err := os.WriteFile(p, []byte(content), 0o755); err != nil { //nolint:gosec // a test binary must be executable
		t.Fatal(err)
	}
	return p
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p) //nolint:gosec // the test passes a path in its own temp folder
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const archiveName = "cloudkit_1.2.3_linux_amd64.tar.gz"

func TestLatestReadsTheTagFromTheRedirect(t *testing.T) {
	t.Parallel()
	c := release(t, nil)

	v, err := c.Latest(context.Background())

	if err != nil || v.String() != "1.2.3" {
		t.Fatalf("Latest() = %v, %v; want 1.2.3", v, err)
	}
}

func TestLatestFailsWithoutARedirect(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(srv.Close)

	_, err := (&Client{BaseURL: srv.URL}).Latest(context.Background())

	if err == nil || !strings.Contains(err.Error(), "expected a redirect") {
		t.Errorf("err = %v, want a missing redirect", err)
	}
}

func TestInstallReplacesTheBinary(t *testing.T) {
	t.Parallel()
	archive := makeArchive(t, entry{"LICENSE", "mit"}, entry{"ck", "new binary"})
	c := release(t, map[string][]byte{
		"/download/v1.2.3/" + archiveName: archive,
		"/download/v1.2.3/checksums.txt":  []byte(sumLine(archive, archiveName)),
	})
	exe := installed(t, "old binary")

	if err := c.Install(context.Background(), Version{1, 2, 3}, exe); err != nil {
		t.Fatal(err)
	}

	if got := readFile(t, exe); got != "new binary" {
		t.Errorf("binary = %q, want the new one", got)
	}
	info, err := os.Stat(exe)
	// Windows has no execute bits, so only the other systems check the mode.
	if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o755) {
		t.Errorf("mode = %v, %v; want 0755", info.Mode(), err)
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(exe), ".ck-update-*"))
	if len(left) != 0 {
		t.Errorf("temp files left: %v", left)
	}
}

func TestInstallFailuresLeaveTheBinaryAsItWas(t *testing.T) {
	t.Parallel()
	good := makeArchive(t, entry{"ck", "new binary"})
	tests := []struct {
		name    string
		files   map[string][]byte
		wantErr string
	}{
		{"bad checksum", map[string][]byte{
			"/download/v1.2.3/" + archiveName: good,
			"/download/v1.2.3/checksums.txt":  []byte(strings.Repeat("0", 64) + "  " + archiveName + "\n"),
		}, "does not match"},
		{"no line for the archive", map[string][]byte{
			"/download/v1.2.3/" + archiveName: good,
			"/download/v1.2.3/checksums.txt":  []byte(sumLine(good, "other.tar.gz")),
		}, "no line for " + archiveName},
		{"archive is missing", map[string][]byte{
			"/download/v1.2.3/checksums.txt": []byte(sumLine(good, archiveName)),
		}, "status 404"},
		{"no ck in the archive", func() map[string][]byte {
			a := makeArchive(t, entry{"LICENSE", "mit"})
			return map[string][]byte{
				"/download/v1.2.3/" + archiveName: a,
				"/download/v1.2.3/checksums.txt":  []byte(sumLine(a, archiveName)),
			}
		}(), "holds no ck binary"},
		{"entry name with a path part", func() map[string][]byte {
			a := makeArchive(t, entry{"../ck", "evil"})
			return map[string][]byte{
				"/download/v1.2.3/" + archiveName: a,
				"/download/v1.2.3/checksums.txt":  []byte(sumLine(a, archiveName)),
			}
		}(), "unsafe name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c := release(t, tt.files)
			exe := installed(t, "old binary")

			err := c.Install(context.Background(), Version{1, 2, 3}, exe)

			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("err = %v, want it to contain %q", err, tt.wantErr)
			}
			if got := readFile(t, exe); got != "old binary" {
				t.Errorf("binary = %q, want it unchanged", got)
			}
			left, _ := filepath.Glob(filepath.Join(filepath.Dir(exe), ".ck-update-*"))
			if len(left) != 0 {
				t.Errorf("temp files left: %v", left)
			}
		})
	}
}

func TestInstallFailsInAFolderThatIsNotWritable(t *testing.T) {
	t.Parallel()
	archive := makeArchive(t, entry{"ck", "new binary"})
	c := release(t, map[string][]byte{
		"/download/v1.2.3/" + archiveName: archive,
		"/download/v1.2.3/checksums.txt":  []byte(sumLine(archive, archiveName)),
	})
	exe := filepath.Join(t.TempDir(), "missing", "ck")

	err := c.Install(context.Background(), Version{1, 2, 3}, exe)

	if err == nil || !strings.Contains(err.Error(), "cannot write in") {
		t.Errorf("err = %v, want a clear folder error", err)
	}
}

func TestInstallStopsWhenTheContextIsCanceled(t *testing.T) {
	t.Parallel()
	c := release(t, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	exe := installed(t, "old binary")

	err := c.Install(ctx, Version{1, 2, 3}, exe)

	if err == nil || readFile(t, exe) != "old binary" {
		t.Errorf("err = %v, want an error and an unchanged binary", err)
	}
}

func TestParseVersionRejects(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{"", "dev", "v1.2", "1.2.3-4-gabc1234", "1.2.3-dirty", "1.x.3"} {
		t.Run(bad, func(t *testing.T) {
			t.Parallel()
			if _, err := ParseVersion(bad); err == nil {
				t.Errorf("ParseVersion(%q) succeeded, want an error", bad)
			}
		})
	}
}

func TestVersionCompare(t *testing.T) {
	t.Parallel()
	tests := []struct {
		a, b string
		want int
	}{
		{"1.2.3", "v1.2.3", 0},
		{"1.2.3", "1.2.4", -1},
		{"1.10.0", "1.9.9", 1},
		{"2.0.0", "1.99.99", 1},
	}
	for _, tt := range tests {
		t.Run(tt.a+" vs "+tt.b, func(t *testing.T) {
			t.Parallel()
			a, errA := ParseVersion(tt.a)
			b, errB := ParseVersion(tt.b)
			if errA != nil || errB != nil {
				t.Fatalf("parse: %v, %v", errA, errB)
			}
			if got := a.Compare(b); got != tt.want {
				t.Errorf("Compare(%s, %s) = %d, want %d", tt.a, tt.b, got, tt.want)
			}
		})
	}
}

func TestIsHomebrew(t *testing.T) {
	t.Parallel()
	tests := []struct {
		path, prefix string
		want         bool
	}{
		{"/opt/homebrew/Caskroom/cloudkit/1.0.0/ck", "", true},
		{"/usr/local/Cellar/cloudkit/1.0.0/bin/ck", "", true},
		{"/home/linuxbrew/.linuxbrew/bin/ck", "/home/linuxbrew/.linuxbrew", true},
		{"/home/me/.local/bin/ck", "/home/linuxbrew/.linuxbrew", false},
		{"/opt/homebrew2/bin/ck", "/opt/homebrew", false},
		{"/home/me/.local/bin/ck", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.path+" with prefix "+tt.prefix, func(t *testing.T) {
			t.Parallel()
			if got := IsHomebrew(tt.path, tt.prefix); got != tt.want {
				t.Errorf("IsHomebrew(%q, %q) = %v, want %v", tt.path, tt.prefix, got, tt.want)
			}
		})
	}
}

func makeZip(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		w, err := zw.Create(e.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

const windowsArchive = "cloudkit_1.2.3_windows_amd64.zip"

func TestInstallReadsTheZipArchiveOfWindows(t *testing.T) {
	t.Parallel()
	archive := makeZip(t, entry{"LICENSE", "mit"}, entry{"ck.exe", "new binary"})
	c := release(t, map[string][]byte{
		"/download/v1.2.3/" + windowsArchive: archive,
		"/download/v1.2.3/checksums.txt":     []byte(sumLine(archive, windowsArchive)),
	})
	c.OS = "windows"
	exe := installed(t, "old binary")

	if err := c.Install(context.Background(), Version{1, 2, 3}, exe); err != nil {
		t.Fatal(err)
	}

	if got := readFile(t, exe); got != "new binary" {
		t.Errorf("binary = %q, want the new one", got)
	}
}

func TestInstallFromAZipFailsOnABadEntry(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		archive []byte
		wantErr string
	}{
		{"no ck.exe", makeZip(t, entry{"LICENSE", "mit"}), "holds no ck.exe binary"},
		{"the unix name", makeZip(t, entry{"ck", "x"}), "holds no ck.exe binary"},
		{"path part", makeZip(t, entry{"../ck.exe", "evil"}), "unsafe name"},
		{"backslash", makeZip(t, entry{`..\ck.exe`, "evil"}), "unsafe name"},
		{"empty", makeZip(t, entry{"ck.exe", ""}), "is empty"},
		{"not a zip", []byte("plain text"), "is not a zip file"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c := release(t, map[string][]byte{
				"/download/v1.2.3/" + windowsArchive: tt.archive,
				"/download/v1.2.3/checksums.txt":     []byte(sumLine(tt.archive, windowsArchive)),
			})
			c.OS = "windows"
			exe := installed(t, "old binary")

			err := c.Install(context.Background(), Version{1, 2, 3}, exe)

			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("err = %v, want it to contain %q", err, tt.wantErr)
			}
			if got := readFile(t, exe); got != "old binary" {
				t.Errorf("binary = %q, want it unchanged", got)
			}
		})
	}
}

func TestSwapAsideKeepsTheOldBinaryAsDotOld(t *testing.T) {
	t.Parallel()
	exe := installed(t, "old binary")
	next := filepath.Join(filepath.Dir(exe), "next")
	if err := os.WriteFile(next, []byte("new binary"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A file from an earlier update must not stop the swap.
	if err := os.WriteFile(exe+".old", []byte("older"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := swapAside(next, exe); err != nil {
		t.Fatal(err)
	}

	if got := readFile(t, exe); got != "new binary" {
		t.Errorf("binary = %q, want the new one", got)
	}
	if got := readFile(t, exe+".old"); got != "old binary" {
		t.Errorf(".old = %q, want the replaced binary", got)
	}
}

func TestSwapAsidePutsTheOldBinaryBackWhenTheNewOneIsMissing(t *testing.T) {
	t.Parallel()
	exe := installed(t, "old binary")

	err := swapAside(filepath.Join(filepath.Dir(exe), "missing"), exe)

	if err == nil {
		t.Fatal("swapAside = nil, want an error")
	}
	if got := readFile(t, exe); got != "old binary" {
		t.Errorf("binary = %q, want the old one back", got)
	}
}

func TestBinaryName(t *testing.T) {
	t.Parallel()
	tests := []struct{ goos, want string }{
		{"windows", "ck.exe"},
		{"linux", "ck"},
	}
	for _, tt := range tests {
		t.Run(tt.goos, func(t *testing.T) {
			t.Parallel()
			if got := binaryName(tt.goos); got != tt.want {
				t.Errorf("binaryName(%s) = %q, want %q", tt.goos, got, tt.want)
			}
		})
	}
}

func TestReleaseFile(t *testing.T) {
	t.Parallel()
	tests := []struct {
		goos, goarch, want string
	}{
		{"windows", "arm64", "cloudkit_1.2.3_windows_arm64.zip"},
	}
	for _, tt := range tests {
		t.Run(tt.goos+" "+tt.goarch, func(t *testing.T) {
			t.Parallel()
			if got := releaseFile(Version{1, 2, 3}, tt.goos, tt.goarch); got != tt.want {
				t.Errorf("releaseFile = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestInstallReportsEachStageThatEndsWell(t *testing.T) {
	t.Parallel()
	archive := makeArchive(t, entry{"ck", "new binary"})
	files := map[string][]byte{
		"/download/v1.2.3/" + archiveName: archive,
		"/download/v1.2.3/checksums.txt":  []byte(sumLine(archive, archiveName)),
	}
	c := release(t, files)
	var stages []string
	c.OnStage = func(s string) { stages = append(stages, s) }
	if err := c.Install(context.Background(), Version{1, 2, 3}, installed(t, "old binary")); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(stages, ","); got != "fetch,verify,swap" {
		t.Errorf("stages = %s, want fetch,verify,swap", got)
	}

	// A wrong checksum must stop the update after the fetch and before any
	// write.
	files["/download/v1.2.3/checksums.txt"] = []byte(strings.Repeat("0", 64) + "  " + archiveName + "\n")
	c = release(t, files)
	stages = nil
	c.OnStage = func(s string) { stages = append(stages, s) }
	if err := c.Install(context.Background(), Version{1, 2, 3}, installed(t, "old binary")); err == nil {
		t.Fatal("a wrong checksum installed")
	}
	if got := strings.Join(stages, ","); got != "fetch" {
		t.Errorf("stages = %s, want fetch only", got)
	}
}

func TestFetchVerifyAndSwapInstallInThreeSteps(t *testing.T) {
	t.Parallel()
	archive := makeArchive(t, entry{"ck", "new binary"})
	c := release(t, map[string][]byte{
		"/download/v1.2.3/" + archiveName: archive,
		"/download/v1.2.3/checksums.txt":  []byte(sumLine(archive, archiveName)),
	})
	exe := installed(t, "old binary")

	r, err := c.Fetch(context.Background(), Version{1, 2, 3})
	if err != nil {
		t.Fatal(err)
	}
	if readFile(t, exe) != "old binary" {
		t.Error("Fetch changed the binary")
	}
	if r.Size() != len(archive) {
		t.Errorf("Size() = %d, want %d", r.Size(), len(archive))
	}
	if err := r.Verify(); err != nil {
		t.Fatal(err)
	}
	if readFile(t, exe) != "old binary" {
		t.Error("Verify changed the binary")
	}
	if err := r.Swap(exe); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, exe); got != "new binary" {
		t.Errorf("binary = %q, want the new one", got)
	}
}

func TestVerifyFailsOnAWrongChecksumAndSwapIsNotReached(t *testing.T) {
	t.Parallel()
	archive := makeArchive(t, entry{"ck", "new binary"})
	c := release(t, map[string][]byte{
		"/download/v1.2.3/" + archiveName: archive,
		"/download/v1.2.3/checksums.txt":  []byte(strings.Repeat("0", 64) + "  " + archiveName + "\n"),
	})
	exe := installed(t, "old binary")

	r, err := c.Fetch(context.Background(), Version{1, 2, 3})
	if err != nil {
		t.Fatal(err)
	}
	err = r.Verify()

	if err == nil || !strings.Contains(err.Error(), "does not match checksums.txt") || readFile(t, exe) != "old binary" {
		t.Errorf("err = %v, want a checksum error and an unchanged binary", err)
	}
}
