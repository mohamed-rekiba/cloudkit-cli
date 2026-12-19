package plugin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

// IndexFile is the name of the file that lists the plugins and the SHA-256 of
// each program.
const IndexFile = "plugins.json"

// Dir finds the plugins folder. It follows the XDG rule for data, and on
// Windows it prefers %LOCALAPPDATA%. It takes getenv and goos as arguments so
// a test can set both. A real run passes runtime.GOOS.
func Dir(getenv func(string) string, goos string) (string, error) {
	if goos == "windows" {
		if d := getenv("LOCALAPPDATA"); d != "" {
			return filepath.Join(d, "cloudkit", "plugins"), nil
		}
	}
	if d := getenv("XDG_DATA_HOME"); d != "" {
		return filepath.Join(d, "cloudkit", "plugins"), nil
	}
	for _, name := range []string{"HOME", "USERPROFILE"} {
		if h := getenv(name); h != "" {
			return filepath.Join(h, ".local", "share", "cloudkit", "plugins"), nil
		}
	}
	return "", errors.New("cannot find the plugins folder: set HOME (USERPROFILE on Windows), or XDG_DATA_HOME")
}

// Entry is one plugin in plugins.json.
type Entry struct {
	// Name is the cloud name. It is also the command name: `ck <name>`.
	Name string `json:"name"`
	// File is the program file, relative to the plugins folder. It holds
	// .exe on Windows, so ck cannot rebuild it from Name on every system.
	File string `json:"file"`
	// SHA256 is the trust anchor: ck starts the program only when its hash
	// equals this hex string.
	SHA256 string `json:"sha256"`
	// Version is what the program said at `ck plugin add`. It is for display.
	Version string `json:"version,omitempty"`
	// Protocol is the protocol version at add time. A newer ck can tell an old
	// plugin from a broken one.
	Protocol int `json:"protocol"`
	// Manifest is the Describe answer as protojson. ck builds the commands
	// from it and starts nothing. The sum ties it to the program, so a
	// swapped program cannot run behind an old manifest.
	Manifest json.RawMessage `json:"manifest,omitempty"`
}

// Values that State returns. `ck plugin ls` prints them as they are.
const (
	StateOK      = "ok"
	StateMissing = "the file is missing"
	StateChanged = "the file changed"
)

// Store reads and writes the plugins folder and plugins.json in it.
type Store struct{ Dir string }

type index struct {
	Plugins []Entry `json:"plugins"`
}

// List returns the plugins sorted by name, so output is stable. A missing
// plugins.json is a new install, not an error.
func (s Store) List(ctx context.Context) ([]Entry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(s.Dir, IndexFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var idx index
	if err := json.Unmarshal(data, &idx); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(s.Dir, IndexFile), err)
	}
	slices.SortFunc(idx.Plugins, func(a, b Entry) int { return strings.Compare(a.Name, b.Name) })
	return idx.Plugins, nil
}

// Get finds one plugin. The bool is false when no plugin has that name.
func (s Store) Get(ctx context.Context, name string) (Entry, bool, error) {
	list, err := s.List(ctx)
	if err != nil {
		return Entry{}, false, err
	}
	for _, e := range list {
		if e.Name == name {
			return e, true, nil
		}
	}
	return Entry{}, false, nil
}

// Save adds e, or replaces the entry of the same name, so adding a plugin
// again updates its sum.
func (s Store) Save(ctx context.Context, e Entry) error {
	list, err := s.List(ctx)
	if err != nil {
		return err
	}
	list = slices.DeleteFunc(list, func(o Entry) bool { return o.Name == e.Name })
	return s.write(append(list, e))
}

// Remove deletes the program first and the entry second. If the first step
// fails, the entry stays, so the user can try again.
func (s Store) Remove(ctx context.Context, name string) error {
	e, ok, err := s.Get(ctx, name)
	if err != nil || !ok {
		return err
	}
	if err := s.RemoveProgram(ctx, e); err != nil {
		return err
	}
	return s.Forget(ctx, name)
}

// RemoveProgram deletes the program file. A file that is already gone is fine:
// the goal is that no file stays.
func (s Store) RemoveProgram(ctx context.Context, e Entry) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(s.Dir, e.File)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Forget drops the entry, with its sum, from plugins.json and leaves the file.
func (s Store) Forget(ctx context.Context, name string) error {
	list, err := s.List(ctx)
	if err != nil {
		return err
	}
	return s.write(slices.DeleteFunc(list, func(e Entry) bool { return e.Name == name }))
}

// IsReserved reports whether a plugin may not use name, because it is a command
// of the root or a built-in cloud. The caller passes the built-in clouds in
// taken.
func IsReserved(name string, taken ...string) bool {
	return slices.Contains(reserved, name) || slices.Contains(taken, name)
}

// write saves the list through a temp file and a rename, so a crash cannot
// leave a half-written plugins.json.
func (s Store) write(list []Entry) error {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(index{Plugins: list}, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(s.Dir, IndexFile)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// State compares the file on disk with the saved sum. It runs nothing, so it
// is safe on a plugin that ck does not trust.
func (s Store) State(ctx context.Context, e Entry) string {
	sum, err := FileSum(ctx, filepath.Join(s.Dir, e.File))
	switch {
	case errors.Is(err, os.ErrNotExist):
		return StateMissing
	case err != nil || sum != e.SHA256:
		return StateChanged
	}
	return StateOK
}

// Install copies src into the plugins folder and checks the copy against sum.
// The check closes the gap between the hash that the user saw and the bytes
// that ck keeps: a file that changed during the copy is deleted. It returns the
// file name.
func (s Store) Install(ctx context.Context, src, name, sum string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return "", err
	}
	file := FileName(name)
	in, err := os.Open(src) //nolint:gosec // G304: the person named this file in ck plugin add
	if err != nil {
		return "", err
	}
	defer func() { _ = in.Close() }()
	dst := filepath.Join(s.Dir, file)
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o700) //nolint:gosec // G304: dst is in the plugins folder
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return "", err
	}
	if err := out.Close(); err != nil {
		return "", err
	}
	got, err := FileSum(ctx, dst)
	if err != nil {
		return "", err
	}
	if got != sum {
		_ = os.Remove(dst)
		return "", fmt.Errorf("the file changed while ck copied it: it has the SHA-256 %s, not %s", got, sum)
	}
	return file, nil
}

// exeSuffix is the program suffix of the running system.
func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

// FileName gives the program file name that Install writes for a plugin name.
func FileName(name string) string {
	return Prefix + name + exeSuffix()
}

// FileSum returns the hex SHA-256 of a file. It honors a cancelled context
// before it reads.
func FileSum(ctx context.Context, path string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	f, err := os.Open(path) //nolint:gosec // G304: the path is in the plugins folder, or the file that the person named
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// validName limits a plugin name to what is safe in a command name and a file
// name.
var validName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// reserved lists the commands of the root, which a plugin may not shadow. A
// built-in cloud reserves its name too: the caller passes it as taken.
var reserved = []string{"doctor", "sync", "shell", "update", "version", "plugin", "help", "completion"}

// NameOf reads the plugin name from the program file name, which must be
// ck-cloud-<name> (with .exe on Windows). It rejects names that clash with a
// command of ck.
func NameOf(file string, taken ...string) (string, error) {
	base := strings.TrimSuffix(filepath.Base(file), ".exe")
	name, ok := strings.CutPrefix(base, Prefix)
	if !ok || name == "" {
		return "", fmt.Errorf("%s: the program must be named %s<name>", filepath.Base(file), Prefix)
	}
	if !validName.MatchString(name) {
		return "", fmt.Errorf("%s: the name %q must use lower case letters, digits, and hyphens, and start with a letter", filepath.Base(file), name)
	}
	if IsReserved(name, taken...) {
		return "", fmt.Errorf("%s: %q is a command of ck. Pick another name", filepath.Base(file), name)
	}
	return name, nil
}
