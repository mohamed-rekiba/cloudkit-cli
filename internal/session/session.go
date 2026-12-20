// Package session keeps the choice of cloud, profile, region, and account for
// one terminal.
//
// The shell file of `ck` sets CK_SHELL_PID once in each terminal. The package
// names the files of that terminal with this number, so a switch in one
// terminal leaves the others alone.
//
// A child process cannot set the variables of its parent shell. So Save also
// writes shell code to a pending file. The prompt hook of the shell file runs
// that code before the next prompt and deletes the file.
package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/shellinit"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshsetup"
)

// The keys of the clouds that keep a session.
const (
	AWS = "aws"
	GCP = "gcp"
)

// Session is what one terminal chose for one cloud.
type Session struct {
	Cloud string `json:"cloud"`
	// Name is an AWS profile or a gcloud configuration.
	Name    string `json:"name,omitempty"`
	Region  string `json:"region,omitempty"`
	Account string `json:"account,omitempty"`
	// Project is set for GCP only.
	Project string `json:"project,omitempty"`
}

// Env holds the parts of the outside world that the Store reads, so a test can
// swap them.
type Env struct {
	GOOS   string
	Getenv func(string) string
	// Alive tells whether a process is running. When nil, the Store asks the
	// OS.
	Alive func(pid int) bool
}

func (e Env) alive(pid int) bool {
	if e.Alive != nil {
		return e.Alive(pid)
	}
	return processAlive(pid)
}

func (e Env) getenv(k string) string {
	if e.Getenv == nil {
		return ""
	}
	return e.Getenv(k)
}

// Store reads and writes the session files of the terminal that CK_SHELL_PID
// names. It caches nothing: each call reads the disk, because another `ck`
// process may have changed the files.
type Store struct{ env Env }

// New makes a Store that reads env.
func New(env Env) *Store { return &Store{env: env} }

var pidPattern = regexp.MustCompile(`^[0-9]+$`)

// pid returns CK_SHELL_PID, or "" when the shell file did not set it. The
// value must be digits, because it goes into a file name.
func (s *Store) pid() (string, error) {
	pid := s.env.getenv("CK_SHELL_PID")
	if pid != "" && !pidPattern.MatchString(pid) {
		return "", errors.New("CK_SHELL_PID is not a number. Open a new shell, or run: ck shell install")
	}
	return pid, nil
}

// pendingExt picks the file extension that the prompt hook of the shell can
// source. It returns "" for a shell that Cloud Kit has no hook for.
func (s *Store) pendingExt() string {
	switch sh := s.env.getenv("CK_SHELL"); sh {
	case shellinit.Zsh, shellinit.Bash:
		return sh
	case shellinit.PowerShell:
		return "ps1"
	}
	return ""
}

// Tracked reports whether this shell loaded the prompt hook, so Save and
// Clear can reach it. Both CK_SHELL_PID and CK_SHELL must be set.
func (s *Store) Tracked() bool {
	pid, err := s.pid()
	return err == nil && pid != "" && s.pendingExt() != ""
}

// Dir returns the folder of the session files. It follows the state folder
// rule of each OS.
func (s *Store) Dir() (string, error) {
	home := s.env.getenv("HOME")
	if home == "" {
		home = s.env.getenv("USERPROFILE")
	}
	var base string
	switch {
	case s.env.GOOS == "windows" && s.env.getenv("LOCALAPPDATA") != "":
		base = filepath.Join(s.env.getenv("LOCALAPPDATA"), "cloudkit", "state")
	case s.env.GOOS == "windows" && home != "":
		base = filepath.Join(home, "AppData", "Local", "cloudkit", "state")
	case s.env.getenv("XDG_STATE_HOME") != "":
		base = filepath.Join(s.env.getenv("XDG_STATE_HOME"), "cloudkit")
	case home != "":
		base = filepath.Join(home, ".local", "state", "cloudkit")
	default:
		return "", errors.New("cannot find the home folder: set HOME (USERPROFILE on Windows)")
	}
	return filepath.Join(base, "sessions"), nil
}

// file returns the path of the session file for the terminal with this PID.
func (s *Store) file(pid string) (string, error) {
	dir, err := s.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, pid+".json"), nil
}

// read returns the sessions in the file at path, one for each cloud. A file
// that does not exist gives ok false and no error.
func read(path string) (all map[string]Session, ok bool, err error) {
	b, err := os.ReadFile(path) //nolint:gosec // G304: the path is in the state folder and the PID is checked to be digits
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("read %s: %w", path, err)
	}
	if err := json.Unmarshal(b, &all); err != nil {
		return nil, false, fmt.Errorf("read %s: %w. Delete the file, then run the session command again", path, err)
	}
	return all, true, nil
}

// Load returns the session of the cloud. With a CK_SHELL_PID, the file of
// that terminal is the only source: a variable that the terminal inherited is
// not a session. With no CK_SHELL_PID, Load reads the variables that the
// cloud tools read. A cloud with no session gives a Session with only Cloud
// set. Load changes no file.
func (s *Store) Load(ctx context.Context, cloud string) (Session, error) {
	if err := ctx.Err(); err != nil {
		return Session{}, err
	}
	pid, err := s.pid()
	if err != nil {
		return Session{}, err
	}
	if pid == "" {
		return s.fromEnv(cloud), nil
	}
	path, err := s.file(pid)
	if err != nil {
		return Session{}, err
	}
	all, _, err := read(path)
	if err != nil {
		return Session{}, err
	}
	got := all[cloud]
	got.Cloud = cloud
	return got, nil
}

// fromEnv reads the session from the variables that the cloud tools use.
// A field tries its names in order, so the same variable wins here as in the
// tool.
func (s *Store) fromEnv(cloud string) Session {
	g := s.env.getenv
	first := func(names ...string) string {
		for _, n := range names {
			if v := g(n); v != "" {
				return v
			}
		}
		return ""
	}
	switch cloud {
	case AWS:
		return Session{
			Cloud:   AWS,
			Name:    first("AWS_PROFILE", "AWS_DEFAULT_PROFILE"),
			Region:  first("AWS_REGION", "AWS_DEFAULT_REGION"),
			Account: g("AWS_ACCOUNT_ID"),
		}
	case GCP:
		return Session{
			Cloud:   GCP,
			Name:    first("CLOUDSDK_ACTIVE_CONFIG_NAME", "GCLOUD_ACTIVE_CONFIG"),
			Region:  g("CLOUDSDK_COMPUTE_REGION"),
			Account: g("GCLOUD_ACCOUNT"),
			Project: first("GCLOUD_PROJECT", "CLOUDSDK_CORE_PROJECT"),
		}
	}
	return Session{Cloud: cloud}
}

// Save keeps sess as the session of its cloud, and queues vars for the shell.
// It reports whether the shell will change. False means Tracked is false:
// Save wrote nothing, and the caller must say that the shell is unchanged.
func (s *Store) Save(ctx context.Context, sess Session, vars []shellinit.Var) (bool, error) {
	return s.update(ctx, sess.Cloud, &sess, vars)
}

// Clear removes the session of the cloud, and queues vars that clear the
// variables. The result means the same as for Save.
func (s *Store) Clear(ctx context.Context, cloud string, vars []shellinit.Var) (bool, error) {
	return s.update(ctx, cloud, nil, vars)
}

// update writes sess, or removes the cloud when sess is nil, and queues vars.
func (s *Store) update(ctx context.Context, cloud string, sess *Session, vars []shellinit.Var) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	pid, err := s.pid()
	if err != nil {
		return false, err
	}
	ext := s.pendingExt()
	if pid == "" || ext == "" {
		return false, nil
	}
	path, err := s.file(pid)
	if err != nil {
		return false, err
	}
	all, _, err := read(path)
	if err != nil {
		return false, err
	}
	if all == nil {
		all = map[string]Session{}
	}
	if sess == nil {
		delete(all, cloud)
	} else {
		all[cloud] = *sess
	}
	b, err := json.Marshal(all)
	if err != nil {
		return false, fmt.Errorf("write %s: %w", path, err)
	}
	dir := filepath.Dir(path)
	if err := sshsetup.WriteFileAtomic(path, append(b, '\n'), 0o600); err != nil {
		return false, err
	}
	if err := os.Chmod(dir, 0o700); err != nil && s.env.GOOS != "windows" { //nolint:gosec // G302: a folder needs the search bit, and 0700 is the owner only
		return false, fmt.Errorf("set the mode of %s: %w", dir, err)
	}
	s.prune(ctx, dir, pid)
	if len(vars) == 0 {
		return true, nil
	}
	return true, appendPending(filepath.Join(dir, pid+".pending."+ext), shellinit.ExportFor(exportFormat(ext), vars))
}

// stateFile matches the files of a terminal: the session file and the pending
// file. The PID of the shell names both.
var stateFile = regexp.MustCompile(`^([0-9]+)\.(?:json|pending\.[a-z0-9]+)$`)

// prune removes the files of shells that no longer run, so the folder does
// not grow. It keeps the files of the calling shell (own), and every file
// that no PID names. A failure is not an error of the command, so prune says
// nothing: the next Save tries again. When the OS gives an old PID to a new
// process, the old files stay until that process ends.
func (s *Store) prune(ctx context.Context, dir, own string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if ctx.Err() != nil {
			return
		}
		m := stateFile.FindStringSubmatch(e.Name())
		if m == nil || e.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(m[1])
		if err != nil || m[1] == own || s.env.alive(pid) {
			continue
		}
		_ = os.Remove(filepath.Join(dir, e.Name()))
	}
}

// exportFormat returns the export format that matches the pending file
// extension.
func exportFormat(ext string) string {
	if ext == "ps1" {
		return shellinit.PowerShell
	}
	return shellinit.POSIX
}

// appendPending adds code to the pending file. The file can hold code of an
// earlier command that the prompt has not read yet, so it must not replace it.
func appendPending(path, code string) error {
	old, err := os.ReadFile(path) //nolint:gosec // G304: the path is in the state folder and the PID is checked to be digits
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if len(old) > 0 {
		code = strings.TrimRight(string(old), "\n") + "\n" + code
	}
	return sshsetup.WriteFileAtomic(path, []byte(code), 0o600)
}
