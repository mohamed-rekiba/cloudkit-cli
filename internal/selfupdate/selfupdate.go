// Package selfupdate finds the latest release and replaces the running `ck`
// binary with it, for `ck update`. It reads the release pages and the files of
// a release over plain HTTPS. It calls no GitHub API, so it needs no token and
// has no rate limit. The checksum file of the release is the only proof of the
// archive: Verify must pass before Swap.
package selfupdate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// DefaultBaseURL is the releases page of Cloud Kit on GitHub.
const DefaultBaseURL = "https://github.com/mohamed-rekiba/cloudkit-cli/releases"

// These limits protect memory and disk from a bad server and from a
// decompression bomb. They are well above the real sizes.
const (
	maxArchiveBytes   = 128 << 20
	maxChecksumsBytes = 1 << 20
	maxBinaryBytes    = 256 << 20
)

// binaryName is the name of the binary file in the archive.
func binaryName(goos string) string {
	if goos == "windows" {
		return "ck.exe"
	}
	return "ck"
}

// releaseFile is the name of the archive of one version for one system. It
// must match the names that the release build writes, and Windows gets a zip
// file where the other systems get a tar.gz file.
func releaseFile(v Version, goos, goarch string) string {
	ext := "tar.gz"
	if goos == "windows" {
		ext = "zip"
	}
	return fmt.Sprintf("cloudkit_%s_%s_%s.%s", v, goos, goarch, ext)
}

// Client talks to a release server. The zero value needs OS and Arch.
type Client struct {
	// BaseURL is the releases page. Empty means DefaultBaseURL. A test sets
	// it to a local server.
	BaseURL string
	// HTTP makes the calls. A nil HTTP means a client with the defaults of
	// the standard library.
	HTTP *http.Client
	// OS and Arch choose the archive, in the names of GOOS and GOARCH. They
	// have no default: a wrong guess would install a binary that cannot run.
	// Fetch fails when either is empty.
	OS   string
	Arch string
	// OnStage, when set, is called after each stage ends well: "fetch" (the
	// checksums and the archive), "verify" (the checksum matches), and "swap"
	// (the new binary is in place). A failed stage calls nothing. The caller
	// uses it to draw progress.
	OnStage func(stage string)
}

// stage reports a finished stage to OnStage.
func (c *Client) stage(name string) {
	if c.OnStage != nil {
		c.OnStage(name)
	}
}

// base returns the releases page with no slash at the end.
func (c *Client) base() string {
	if c.BaseURL == "" {
		return DefaultBaseURL
	}
	return strings.TrimRight(c.BaseURL, "/")
}

// httpClient returns HTTP, or a default client.
func (c *Client) httpClient() *http.Client {
	if c.HTTP == nil {
		return &http.Client{}
	}
	return c.HTTP
}

// Latest returns the version of the latest release. GitHub answers
// releases/latest with a redirect to the page of the newest tag. Latest reads
// the tag from that redirect and does not follow it, which saves a page load
// and the API.
func (c *Client) Latest(ctx context.Context) (Version, error) {
	url := c.base() + "/latest"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Version{}, err
	}
	client := *c.httpClient()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return Version{}, fmt.Errorf("look up the latest release at %s: %w", url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))

	loc := resp.Header.Get("Location")
	if resp.StatusCode < 300 || resp.StatusCode > 399 || loc == "" {
		return Version{}, fmt.Errorf("look up the latest release at %s: expected a redirect, got status %d", url, resp.StatusCode)
	}
	tag := path.Base(strings.TrimRight(loc, "/"))
	v, err := ParseVersion(tag)
	if err != nil {
		return Version{}, fmt.Errorf("the redirect of %s points to %q, which is not a release tag: %w", url, loc, err)
	}
	return v, nil
}

// Release is the archive of one release that Fetch has fetched, held in
// memory. Verify checks it, and Swap installs it. The steps are separate so
// that a caller can show each one. The caller must call Swap only after
// Verify passes: Swap does not check the sum again.
type Release struct {
	c       *Client
	archive string
	want    string
	data    []byte
}

// Size returns the size of the archive in bytes.
func (r *Release) Size() int { return len(r.data) }

// Fetch fetches checksums.txt and the archive of the release v for the
// system of the client. It writes no file, so a failed update leaves nothing
// behind. It reads the sums first, so a release with no entry for this system
// fails before the large fetch.
func (c *Client) Fetch(ctx context.Context, v Version) (*Release, error) {
	goos, goarch := c.OS, c.Arch
	if goos == "" || goarch == "" {
		return nil, errors.New("selfupdate: OS and Arch are not set")
	}
	archive := releaseFile(v, goos, goarch)
	dir := fmt.Sprintf("%s/download/v%s", c.base(), v)

	sums, err := c.fetch(ctx, dir+"/checksums.txt", maxChecksumsBytes)
	if err != nil {
		return nil, err
	}
	want, err := checksumFor(sums, archive)
	if err != nil {
		return nil, err
	}
	data, err := c.fetch(ctx, dir+"/"+archive, maxArchiveBytes)
	if err != nil {
		return nil, err
	}
	c.stage("fetch")
	return &Release{c: c, archive: archive, want: want, data: data}, nil
}

// Verify checks the sha256 of the archive against checksums.txt. A
// difference means a damaged fetch or a changed file, and in both cases
// nothing may be installed.
func (r *Release) Verify() error {
	sum := sha256.Sum256(r.data)
	if got := hex.EncodeToString(sum[:]); got != r.want {
		return fmt.Errorf("the checksum of %s does not match checksums.txt (want %s, got %s). Nothing is installed", r.archive, r.want, got)
	}
	r.c.stage("verify")
	return nil
}

// Swap replaces the file at exePath with the `ck` binary of the archive. On
// any error the file stays as it was.
func (r *Release) Swap(exePath string) error {
	if err := replace(exePath, r.data, r.archive, r.c.OS); err != nil {
		return err
	}
	r.c.stage("swap")
	return nil
}

// Install runs Fetch, Verify, and Swap in order for the release v. Use it
// when no caller needs to show the steps. On any error the file at exePath
// stays as it was.
func (c *Client) Install(ctx context.Context, v Version, exePath string) error {
	r, err := c.Fetch(ctx, v)
	if err != nil {
		return err
	}
	if err := r.Verify(); err != nil {
		return err
	}
	return r.Swap(exePath)
}

// fetch fetches url. It reads one byte past limit, so it can tell a file that
// is too large from one that has exactly limit bytes.
func (c *Client) fetch(ctx context.Context, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch %s: status %d", url, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", url, err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("fetch %s: the file is larger than %d bytes", url, limit)
	}
	return data, nil
}

// checksumFor finds the sha256 of file in the text of checksums.txt. The file
// has one "<hex>  <file>" line per archive, in the format of sha256sum. A "*"
// before the name marks binary mode, and it is ignored.
func checksumFor(sums []byte, file string) (string, error) {
	for _, line := range strings.Split(string(sums), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == file {
			return strings.ToLower(fields[0]), nil
		}
	}
	return "", fmt.Errorf("checksums.txt has no line for %s", file)
}

// installHint is the command that installs `ck` from scratch. It is the way
// out when `ck` cannot write its own file.
func installHint(goos string) string {
	if goos == "windows" {
		return "irm https://mohamed-rekiba.github.io/cloudkit-cli/install.ps1 | iex"
	}
	return "curl -fsSL https://mohamed-rekiba.github.io/cloudkit-cli/install.sh | sh"
}

// replace writes the `ck` binary of the archive next to exePath and swaps it
// in. The temp file is in the same folder, so the rename stays on one file
// system, and a running `ck` never sees a half written file.
func replace(exePath string, archive []byte, name, goos string) error {
	tmp, err := os.CreateTemp(filepath.Dir(exePath), ".ck-update-*")
	if err != nil {
		return ui.Hint(fmt.Errorf("cannot write in %s: %w. Run ck update as a user who can write there, or install again", filepath.Dir(exePath), err), installHint(goos))
	}
	tmpPath := tmp.Name()
	done := false
	defer func() {
		if !done {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := extract(archive, tmp, name, goos); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpPath, 0o755); err != nil { //nolint:gosec // an executable must have the execute bit
		return err
	}
	if err := swap(tmpPath, exePath); err != nil {
		return fmt.Errorf("replace %s: %w", exePath, err)
	}
	done = true
	return nil
}

// extract copies the `ck` entry of the archive to w. The format follows goos,
// as in releaseFile.
func extract(archive []byte, w io.Writer, name, goos string) error {
	if goos == "windows" {
		return extractZip(archive, w, name)
	}
	return extractTar(archive, w, name)
}

// extractTar copies the `ck` entry of the tar.gz archive to w. It writes no
// other entry, and it never uses an entry name as a path on disk, so a name
// like ../x cannot escape. It looks for "ck" and not binaryName(goos),
// because only the Windows archive holds ck.exe, and that one is a zip.
func extractTar(archive []byte, w io.Writer, name string) error {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return fmt.Errorf("%s is not a gzip file: %w", name, err)
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("%s holds no %s binary", name, binaryName("linux"))
		}
		if err != nil {
			return fmt.Errorf("read %s: %w", name, err)
		}
		if badEntryName(hdr.Name) {
			return fmt.Errorf("%s holds an entry with an unsafe name: %q", name, hdr.Name)
		}
		if strings.TrimPrefix(hdr.Name, "./") != binaryName("linux") {
			continue
		}
		if hdr.Typeflag != tar.TypeReg {
			return fmt.Errorf("the %s entry of %s is not a regular file", binaryName("linux"), name)
		}
		if hdr.Size > maxBinaryBytes {
			return fmt.Errorf("the %s entry of %s is larger than %d bytes", binaryName("linux"), name, int64(maxBinaryBytes))
		}
		// The size in the header can be false, so the limit also bounds the
		// read.
		n, err := io.Copy(w, io.LimitReader(tr, maxBinaryBytes+1))
		if err != nil {
			return fmt.Errorf("read %s: %w", name, err)
		}
		if n > maxBinaryBytes {
			return fmt.Errorf("the %s entry of %s is larger than %d bytes", binaryName("linux"), name, int64(maxBinaryBytes))
		}
		if n == 0 {
			return fmt.Errorf("the %s entry of %s is empty", binaryName("linux"), name)
		}
		return nil
	}
}

// badEntryName reports a name that could leave the folder: an absolute name,
// a name with a backslash (a Windows separator), or a name with a ".." part.
func badEntryName(name string) bool {
	if strings.HasPrefix(name, "/") || strings.Contains(name, `\`) {
		return true
	}
	for _, part := range strings.Split(name, "/") {
		if part == ".." {
			return true
		}
	}
	return false
}

// IsHomebrew reports whether exePath is in a Homebrew prefix: the Cellar or
// Caskroom folder, or a folder under brewPrefix, the value of HOMEBREW_PREFIX.
// Homebrew owns those files and would undo a swap at its next upgrade, so
// `ck` must not replace them.
func IsHomebrew(exePath, brewPrefix string) bool {
	p := filepath.ToSlash(exePath)
	if strings.Contains(p, "/Cellar/") || strings.Contains(p, "/Caskroom/") {
		return true
	}
	if brewPrefix == "" {
		return false
	}
	prefix := strings.TrimRight(filepath.ToSlash(brewPrefix), "/")
	return prefix != "" && strings.HasPrefix(p, prefix+"/")
}
