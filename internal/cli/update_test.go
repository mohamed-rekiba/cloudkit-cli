package cli

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app/apptest"
)

// fakeRelease serves release 1.2.3 with an archive for this system. The ck binary
// in the archive holds "new binary".
type fakeRelease struct {
	srv      *httptest.Server
	archive  []byte
	checksum string
	tag      string
	omit     string // path that gets a 404
	hang     bool
	done     chan struct{}
}

func newFakeRelease(t *testing.T, mutate func(*fakeRelease)) *fakeRelease {
	t.Helper()
	f := &fakeRelease{tag: "v1.2.3", done: make(chan struct{})}
	f.archive = releaseArchive(t, ckBinary(), "new binary")
	f.checksum = sum(f.archive)
	if mutate != nil {
		mutate(f)
	}
	name := fmt.Sprintf("cloudkit_1.2.3_%s_%s.%s", runtime.GOOS, runtime.GOARCH, archiveExt())
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == f.omit {
			http.NotFound(w, r)
			return
		}
		switch r.URL.Path {
		case "/latest":
			if f.hang {
				select {
				case <-r.Context().Done():
				case <-f.done:
				}
				return
			}
			http.Redirect(w, r, "/tag/"+f.tag, http.StatusFound)
		case "/download/v1.2.3/checksums.txt":
			_, _ = fmt.Fprintf(w, "%s  %s\n", f.checksum, name)
		case "/download/v1.2.3/" + name:
			_, _ = w.Write(f.archive)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(func() {
		close(f.done)
		f.srv.Close()
	})
	return f
}

// archiveExt is the archive type of the release for this system: Windows gets a
// zip file and the other systems get a tar.gz file.
func archiveExt() string {
	if runtime.GOOS == "windows" {
		return "zip"
	}
	return "tar.gz"
}

// ckBinary is the name of the ck file in the release archive of this system.
func ckBinary() string {
	if runtime.GOOS == "windows" {
		return "ck.exe"
	}
	return "ck"
}

// releaseArchive builds the release archive that this system downloads.
func releaseArchive(t *testing.T, name, body string) []byte {
	t.Helper()
	if runtime.GOOS != "windows" {
		return tarGz(t, name, body)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(body)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func tarGz(t *testing.T, name, body string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(body)); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func sum(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// installedBinary writes a fake ck into a new folder and returns its path.
func installedBinary(t *testing.T, dirParts ...string) string {
	t.Helper()
	dir := filepath.Join(append([]string{t.TempDir()}, dirParts...)...)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "ck")
	if err := os.WriteFile(p, []byte("old binary"), 0o755); err != nil { //nolint:gosec // the test binary must be executable
		t.Fatal(err)
	}
	return p
}

func updateDeps(f *fakeRelease, exe, version string) Deps {
	return Deps{Build: BuildInfo{Version: version},
		UpdateBaseURL: f.srv.URL,
		Executable:    func() (string, error) { return exe, nil },
	}
}

func fileText(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p) //nolint:gosec // a path in a temp folder
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestUpdateWhenAlreadyLatestChangesNothing(t *testing.T) {
	t.Parallel()
	f := newFakeRelease(t, nil)
	exe := installedBinary(t)

	code, out, errOut := runCLI(t, updateDeps(f, exe, "1.2.3"), "update")

	if code != 0 || !strings.Contains(out, "latest version") {
		t.Errorf("code = %d, stdout = %q, stderr = %q; want 0 and a latest version message", code, out, errOut)
	}
	if fileText(t, exe) != "old binary" {
		t.Error("the binary changed")
	}
}

func TestUpdateCheckSaysANewerReleaseExistsAndChangesNothing(t *testing.T) {
	t.Parallel()
	f := newFakeRelease(t, nil)
	exe := installedBinary(t)

	code, out, errOut := runCLI(t, updateDeps(f, exe, "1.0.0"), "update", "--check")

	if code != 0 || !strings.Contains(out, "A newer release exists: 1.2.3 (you have 1.0.0)") {
		t.Errorf("code = %d, stdout = %q, stderr = %q", code, out, errOut)
	}
	if fileText(t, exe) != "old binary" {
		t.Error("--check changed the binary")
	}
}

func TestUpdateCheckJSONWritesOnlyJSONToStdout(t *testing.T) {
	t.Parallel()
	f := newFakeRelease(t, nil)
	exe := installedBinary(t)

	code, out, _ := runCLI(t, updateDeps(f, exe, "1.0.0"), "update", "--check", "-o", "json")

	var got updateCheck
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out)
	}
	want := updateCheck{Current: "1.0.0", Latest: "1.2.3", UpdateAvailable: true}
	if code != 0 || got != want {
		t.Errorf("code = %d, JSON = %+v, want %+v", code, got, want)
	}
}

func TestUpdateInstallsTheNewReleaseAndSaysSoOnStderr(t *testing.T) {
	t.Parallel()
	f := newFakeRelease(t, nil)
	exe := installedBinary(t)

	code, out, errOut := runCLI(t, updateDeps(f, exe, "1.0.0"), "update")

	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	if fileText(t, exe) != "new binary" {
		t.Error("the binary was not replaced")
	}
	if out != "" || !strings.Contains(errOut, "Installed ck 1.2.3") {
		t.Errorf("stdout = %q, stderr = %q; want nothing on stdout and the version on stderr", out, errOut)
	}
}

func TestUpdateInJSONModeKeepsStdoutEmptyOfText(t *testing.T) {
	t.Parallel()
	f := newFakeRelease(t, nil)
	exe := installedBinary(t)

	code, out, errOut := runCLI(t, updateDeps(f, exe, "1.2.3"), "update", "-o", "json")

	if code != 0 || out != "" || !strings.Contains(errOut, "latest version") {
		t.Errorf("code = %d, stdout = %q, stderr = %q", code, out, errOut)
	}
}

func TestUpdateWithVersionInstallsThatRelease(t *testing.T) {
	t.Parallel()
	f := newFakeRelease(t, func(f *fakeRelease) { f.hang = true }) // the test needs no lookup answer
	exe := installedBinary(t)

	code, _, errOut := runCLI(t, updateDeps(f, exe, "2.0.0"), "update", "--version", "v1.2.3")

	if code != 0 || fileText(t, exe) != "new binary" {
		t.Errorf("code = %d, stderr = %q, binary = %q", code, errOut, fileText(t, exe))
	}
}

func TestUpdateWithABadChecksumLeavesTheBinaryAsItWas(t *testing.T) {
	t.Parallel()
	f := newFakeRelease(t, func(f *fakeRelease) { f.checksum = strings.Repeat("a", 64) })
	exe := installedBinary(t)

	code, _, errOut := runCLI(t, updateDeps(f, exe, "1.0.0"), "update")

	if code != 1 || !strings.Contains(errOut, "does not match checksums.txt") {
		t.Errorf("code = %d, stderr = %q; want 1 and a checksum error", code, errOut)
	}
	if fileText(t, exe) != "old binary" {
		t.Error("the binary changed")
	}
}

func TestUpdateWithAMissingArchiveFails(t *testing.T) {
	t.Parallel()
	name := fmt.Sprintf("cloudkit_1.2.3_%s_%s.%s", runtime.GOOS, runtime.GOARCH, archiveExt())
	f := newFakeRelease(t, func(f *fakeRelease) { f.omit = "/download/v1.2.3/" + name })
	exe := installedBinary(t)

	code, _, errOut := runCLI(t, updateDeps(f, exe, "1.0.0"), "update")

	if code != 1 || !strings.Contains(errOut, "status 404") || fileText(t, exe) != "old binary" {
		t.Errorf("code = %d, stderr = %q, binary = %q", code, errOut, fileText(t, exe))
	}
}

func TestUpdateWithNoCkInTheArchiveFails(t *testing.T) {
	t.Parallel()
	f := newFakeRelease(t, func(f *fakeRelease) {
		f.archive = releaseArchive(t, "README.md", "text")
		f.checksum = sum(f.archive)
	})
	exe := installedBinary(t)

	code, _, errOut := runCLI(t, updateDeps(f, exe, "1.0.0"), "update")

	if code != 1 || !strings.Contains(errOut, "holds no "+ckBinary()+" binary") || fileText(t, exe) != "old binary" {
		t.Errorf("code = %d, stderr = %q, binary = %q", code, errOut, fileText(t, exe))
	}
}

func TestUpdateInAHomebrewFolderPrintsTheBrewCommandAndChangesNothing(t *testing.T) {
	t.Parallel()
	f := newFakeRelease(t, nil)
	exe := installedBinary(t, "Caskroom", "cloudkit", "1.0.0")

	code, out, errOut := runCLI(t, updateDeps(f, exe, "1.0.0"), "update")

	if code != 0 || !strings.Contains(out, "brew upgrade --cask cloudkit") {
		t.Errorf("code = %d, stdout = %q, stderr = %q", code, out, errOut)
	}
	if fileText(t, exe) != "old binary" {
		t.Error("the binary changed")
	}
}

func TestUpdateUnderHomebrewPrefixPrintsTheBrewCommand(t *testing.T) {
	t.Parallel()
	f := newFakeRelease(t, nil)
	exe := installedBinary(t, "brewroot", "bin")
	deps := updateDeps(f, exe, "1.0.0")
	prefix, err := filepath.EvalSymlinks(filepath.Join(filepath.Dir(exe), ".."))
	if err != nil {
		t.Fatal(err)
	}
	deps.Getenv = func(k string) string {
		if k == "HOMEBREW_PREFIX" {
			return prefix
		}
		return ""
	}

	code, out, _ := runCLI(t, deps, "update")

	if code != 0 || !strings.Contains(out, "brew upgrade --cask cloudkit") || fileText(t, exe) != "old binary" {
		t.Errorf("code = %d, stdout = %q", code, out)
	}
}

func TestUpdateOfADevBuildCountsItAsOlder(t *testing.T) {
	t.Parallel()
	f := newFakeRelease(t, nil)
	exe := installedBinary(t)

	code, out, _ := runCLI(t, updateDeps(f, exe, "dev"), "update", "--check")
	if code != 0 || !strings.Contains(out, "development build (dev)") || !strings.Contains(out, "counts as older") {
		t.Errorf("code = %d, stdout = %q", code, out)
	}

	code, _, errOut := runCLI(t, updateDeps(f, exe, "1.2.3-4-gabc1234"), "update")
	if code != 0 || fileText(t, exe) != "new binary" {
		t.Errorf("code = %d, stderr = %q, binary = %q; want a git describe build to update", code, errOut, fileText(t, exe))
	}
}

func TestUpdateLookupHonoursTheTimeout(t *testing.T) {
	t.Parallel()
	f := newFakeRelease(t, func(f *fakeRelease) { f.hang = true })
	exe := installedBinary(t)

	code, _, errOut := runCLI(t, updateDeps(f, exe, "1.0.0"), "update", "--timeout", "50ms")

	if code != 1 || !strings.Contains(errOut, "timed out after 50ms") {
		t.Errorf("code = %d, stderr = %q; want 1 and a timeout message", code, errOut)
	}
	if fileText(t, exe) != "old binary" {
		t.Error("the binary changed")
	}
}

func TestUpdateRejectsCheckWithVersionAndABadVersion(t *testing.T) {
	t.Parallel()
	f := newFakeRelease(t, nil)
	exe := installedBinary(t)

	code, _, errOut := runCLI(t, updateDeps(f, exe, "1.0.0"), "update", "--check", "--version", "1.2.3")
	if code != 1 || !strings.Contains(errOut, "none of the others can be") {
		t.Errorf("code = %d, stderr = %q; want the flags to exclude each other", code, errOut)
	}

	code, _, errOut = runCLI(t, updateDeps(f, exe, "1.0.0"), "update", "--version", "latest")
	if code != 1 || !strings.Contains(errOut, "--version") {
		t.Errorf("code = %d, stderr = %q; want a version error", code, errOut)
	}
}

func TestUpdateShowsTheStepsInOrder(t *testing.T) {
	t.Parallel()
	f := newFakeRelease(t, nil)
	exe := installedBinary(t)

	_, _, errOut := runCLI(t, updateDeps(f, exe, "1.0.0"), "update")

	last := -1
	for _, w := range []string{"ok  check", "ok  fetch", "ok  verify", "ok  swap", "Installed ck 1.2.3 in "} {
		i := strings.Index(errOut, w)
		if i <= last {
			t.Errorf("%q is missing or out of order in:\n%s", w, errOut)
		}
		last = i
	}
}

func TestUpdateMarksTheStageThatFailed(t *testing.T) {
	t.Parallel()
	f := newFakeRelease(t, func(f *fakeRelease) { f.checksum = strings.Repeat("a", 64) })
	exe := installedBinary(t)

	_, _, errOut := runCLI(t, updateDeps(f, exe, "1.0.0"), "update")

	if !strings.Contains(errOut, "ok    fetch") || !strings.Contains(errOut, "fail  verify") ||
		strings.Contains(errOut, "swap") || strings.Contains(errOut, "Installed") {
		t.Errorf("steps after a bad checksum:\n%s", errOut)
	}
}

func TestUpdateOnTheRailShowsEachStepWithItsTime(t *testing.T) {
	t.Parallel()
	for _, cols := range []int{60, 100, 120} {
		f := newFakeRelease(t, nil)
		exe := installedBinary(t)

		code, out, errOut := runCLI(t, terminalDeps(updateDeps(f, exe, "1.0.0"), cols), "update")

		if code != 0 || out != "" {
			t.Fatalf("code = %d\nstdout: %s\nstderr: %s", code, out, errOut)
		}
		plain := escapeCodes.ReplaceAllString(errOut, "")
		last := -1
		for _, w := range []string{"╭ update", "✔ The latest release is v1.2.3, and this is v1.0.0", "✔ Fetched ck 1.2.3 for " + runtime.GOOS + "/" + runtime.GOARCH, "✔ The checksum matches checksums.txt", "✔ Replaced", "╰ ✔ installed v1.2.3"} {
			i := strings.Index(plain, w)
			if i <= last {
				t.Errorf("width %d: %q is missing or out of order:\n%s", cols, w, plain)
			}
			last = i
		}
		if strings.Contains(plain, "STEPS") || strings.Contains(plain, "◆ ck update") {
			t.Errorf("width %d: the panel look is still there:\n%s", cols, plain)
		}
		apptest.CheckRailWidth(t, cols, plain)
		if fileText(t, exe) != "new binary" {
			t.Errorf("width %d: the binary was not replaced", cols)
		}
	}
}

func TestUpdateOnTheRailWhenUpToDateEndsTheRail(t *testing.T) {
	t.Parallel()
	f := newFakeRelease(t, nil)

	code, out, errOut := runCLI(t, terminalDeps(updateDeps(f, installedBinary(t), "1.2.3"), 100), "update")

	plain := escapeCodes.ReplaceAllString(errOut, "")
	if code != 0 || out != "" || !strings.HasPrefix(plain, "╭ update\n") || !strings.HasSuffix(plain, "╰ ✔ already up to date · v1.2.3\n") {
		t.Errorf("code = %d\nstdout: %q\nstderr: %q", code, out, plain)
	}
}

func TestUpdateCheckOnTheRailEndsWithTheNextCommand(t *testing.T) {
	t.Parallel()
	f := newFakeRelease(t, nil)
	exe := installedBinary(t)

	code, out, errOut := runCLI(t, terminalDeps(updateDeps(f, exe, "1.0.0"), 100), "update", "--check")

	plain := escapeCodes.ReplaceAllString(errOut, "")
	if code != 0 || out != "" || !strings.HasSuffix(plain, "╰ ▲ v1.2.3 is out, and this is v1.0.0 · next: ck update\n") || fileText(t, exe) != "old binary" {
		t.Errorf("code = %d\nstdout: %q\nstderr: %q", code, out, plain)
	}
}

func TestUpdateOnTheRailUnderHomebrewNamesTheBrewCommand(t *testing.T) {
	t.Parallel()
	f := newFakeRelease(t, nil)
	exe := installedBinary(t, "Caskroom", "cloudkit", "1.0.0")

	code, out, errOut := runCLI(t, terminalDeps(updateDeps(f, exe, "1.0.0"), 100), "update")

	plain := escapeCodes.ReplaceAllString(errOut, "")
	if code != 0 || out != "" || !strings.Contains(plain, "● Homebrew installed ck") || !strings.HasSuffix(plain, "╰ next: brew upgrade --cask cloudkit\n") {
		t.Errorf("code = %d\nstdout: %q\nstderr: %q", code, out, plain)
	}
}

func TestUpdateOnTheRailClosesTheRailBeforeTheErrorOfABadChecksum(t *testing.T) {
	t.Parallel()
	f := newFakeRelease(t, func(f *fakeRelease) { f.checksum = strings.Repeat("a", 64) })
	exe := installedBinary(t)

	code, _, errOut := runCLI(t, terminalDeps(updateDeps(f, exe, "1.0.0"), 100), "update")

	plain := escapeCodes.ReplaceAllString(errOut, "")
	if code != 1 || !strings.Contains(plain, "✔ Fetched ck 1.2.3") || strings.Contains(plain, "The checksum matches") || strings.Contains(plain, "Replaced") ||
		!strings.Contains(plain, "\n╰\n\n ✘ ERROR  the checksum of ") || fileText(t, exe) != "old binary" {
		t.Errorf("code = %d\n%s", code, plain)
	}
}

func TestUpdateWithJSONOnATerminalStaysPlain(t *testing.T) {
	t.Parallel()
	f := newFakeRelease(t, nil)

	code, _, errOut := runCLI(t, terminalDeps(updateDeps(f, installedBinary(t), "1.2.3"), 100), "update", "-o", "json")

	if code != 0 || strings.Contains(errOut, "╭") || strings.Contains(errOut, "\x1b[") || !strings.Contains(errOut, "latest version") {
		t.Errorf("code = %d, stderr = %q", code, errOut)
	}
}
