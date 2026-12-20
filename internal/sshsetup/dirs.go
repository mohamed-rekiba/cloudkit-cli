// Package sshsetup writes the SSH files of `ck aws ec2 host` and
// `ck gcp gce host`: the host entries in the cloudkit SSH file, the Include
// line in ~/.ssh/config, and the key pair of an entry. It knows no cloud: the
// caller builds each Entry and says whether a key pair is needed. Every write
// goes through a temp file, so a crash leaves no half file in ~/.ssh.
package sshsetup

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// Dirs holds the folders that Setup writes to. A test fills it with temp
// folders, so no test touches the real ~/.ssh. Windows paths are built by
// hand, so a test on any OS can check them.
type Dirs struct {
	// Home is the home folder of the user.
	Home string
	// Config is the folder that holds the cloudkit folder. It is
	// $XDG_CONFIG_HOME or ~/.config, and %APPDATA% on Windows.
	Config string
	// Windows selects the path form: backslashes in paths, and an absolute
	// path in the Include line.
	Windows bool
}

// NewDirs finds the folders for the OS goos. It takes getenv and goos as
// arguments, so a test sets any environment. USERPROFILE is the fallback for
// HOME because Windows has no HOME.
func NewDirs(goos string, getenv func(string) string) (Dirs, error) {
	home := getenv("HOME")
	if home == "" {
		home = getenv("USERPROFILE")
	}
	if home == "" {
		return Dirs{}, errors.New("cannot find the home folder: set HOME (USERPROFILE on Windows)")
	}
	d := Dirs{Home: home, Windows: goos == "windows"}
	switch {
	case d.Windows && getenv("APPDATA") != "":
		d.Config = getenv("APPDATA")
	case d.Windows:
		d.Config = d.join(home, "AppData", "Roaming")
	case getenv("XDG_CONFIG_HOME") != "":
		d.Config = getenv("XDG_CONFIG_HOME")
	default:
		d.Config = d.join(home, ".config")
	}
	return d, nil
}

// SSHConfig is the ~/.ssh/config file of the user. Setup adds one line to it
// and never changes another line.
func (d Dirs) SSHConfig() string { return d.join(d.Home, ".ssh", "config") }

// HostFile is the cloudkit SSH file. Cloud Kit owns it, so the user keeps
// hand-written entries in ~/.ssh/config and Setup never edits that file past
// the Include line.
func (d Dirs) HostFile() string { return d.join(d.Config, "cloudkit", "ssh_config") }

// ShellFile is a file in the folder of the shell files that `ck` writes.
// Cloud Kit owns each file there.
func (d Dirs) ShellFile(name string) string { return d.join(d.Config, "cloudkit", "shell", name) }

// KeyDir is the folder of the key pairs that Setup makes. It is apart from
// the other keys of the user, so removing a host entry never touches them.
func (d Dirs) KeyDir() string { return d.join(d.Home, ".ssh", "cloudkit") }

// KeyPath is the private key file of a host entry. The public key has the
// same path plus .pub.
func (d Dirs) KeyPath(host string) string { return d.join(d.KeyDir(), host) }

// GCloudKeyPath is the key that `gcloud compute ssh` makes. gcloud owns it:
// Setup never makes, changes, or deletes it.
func (d Dirs) GCloudKeyPath() string { return d.join(d.Home, ".ssh", "google_compute_engine") }

// KeyRef is the private key path as a host entry writes it. It uses ~ because
// ssh expands it on every OS.
func KeyRef(host string) string { return "~/.ssh/cloudkit/" + host }

// IncludeLine is the line that Setup adds at the top of ~/.ssh/config. On
// Unix a file under the home folder gets the ~/ form. On Windows the line
// holds an absolute path with forward slashes, a form that ssh reads on every
// OS. A space in the path needs quotes.
func (d Dirs) IncludeLine() string {
	return "Include " + quoteIfSpaced(d.includePath())
}

// includePath returns the path of the host file in the form that the Include
// line holds.
func (d Dirs) includePath() string {
	file := slash(d.HostFile())
	if !d.Windows {
		if rel, ok := strings.CutPrefix(file, strings.TrimRight(slash(d.Home), "/")+"/"); ok {
			return "~/" + rel
		}
	}
	return file
}

// join joins path parts with the separator of the OS that Dirs is for.
// filepath.Join uses the separator of the OS that runs the test, so it cannot
// build a Windows path on Linux.
func (d Dirs) join(elem ...string) string {
	if !d.Windows {
		return filepath.Join(elem...)
	}
	parts := make([]string, 0, len(elem))
	for _, e := range elem {
		parts = append(parts, strings.Trim(e, `\/`))
	}
	// A UNC path starts with two backslashes, and Trim above removed them.
	if len(elem) > 0 && strings.HasPrefix(elem[0], `\\`) {
		return `\\` + strings.Join(parts, `\`)
	}
	return strings.Join(parts, `\`)
}

// slash turns every backslash into a forward slash.
func slash(p string) string { return strings.ReplaceAll(p, `\`, "/") }

// quoteIfSpaced wraps p in double quotes when it has a space or a tab, as
// ssh_config needs for an Include path.
func quoteIfSpaced(p string) string {
	if strings.ContainsAny(p, " \t") {
		return `"` + p + `"`
	}
	return p
}

// isInclude reports whether line is an Include of the cloudkit SSH file. It
// accepts every form that ssh reads (~/, absolute, quoted, any case of the
// keyword), so a line that the user wrote by hand still counts and Setup adds
// no second one. Windows paths compare with no regard to case.
func (d Dirs) isInclude(line string) bool {
	fields := strings.Fields(strings.TrimSpace(line))
	if len(fields) < 2 || !strings.EqualFold(fields[0], "include") {
		return false
	}
	rest := strings.TrimSpace(strings.TrimSpace(line)[len(fields[0]):])
	rest = strings.Trim(rest, `"`)
	rest = slash(rest)
	if r, ok := strings.CutPrefix(rest, "~/"); ok {
		rest = path.Join(slash(d.Home), r)
	}
	want := path.Clean(slash(d.HostFile()))
	if d.Windows {
		return strings.EqualFold(path.Clean(rest), want)
	}
	return path.Clean(rest) == want
}

// hostName and safeWord are the allow lists for a Host name and for any other
// value in a host entry.
var (
	hostName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	safeWord = regexp.MustCompile(`^[A-Za-z0-9._@:+=,/-]+$`)
)

// ValidHost checks the Host name of an entry. The name becomes the name of a
// key file, and ssh reads a space, *, ?, and ! in a Host line as
// a list or a pattern. The name must start with a letter or a digit, so it is
// never read as an option.
func ValidHost(name string) error {
	if !hostName.MatchString(name) {
		return fmt.Errorf("%q is not a host name: use letters, digits, dots, dashes, and underscores", name)
	}
	return nil
}

// ValidWord checks a value that goes into a line of the cloudkit SSH file,
// such as a user name, a profile, or a region. A space, a quote, or a newline
// would let the value add options of its own to the line. what names the
// field in the error.
func ValidWord(what, value string) error {
	if !safeWord.MatchString(value) {
		return fmt.Errorf("%s %q has a character that a host entry cannot hold: use letters, digits, and . _ @ : + = , / -", what, value)
	}
	return nil
}

// Word is a value for ValidWords. What is the name of the field in an error.
type Word struct{ What, Value string }

// ValidWords runs ValidWord on each word and stops at the first error. It
// skips an empty value: an empty field adds no text to the host entry.
func ValidWords(words ...Word) error {
	for _, w := range words {
		if w.Value == "" {
			continue
		}
		if err := ValidWord(w.What, w.Value); err != nil {
			return err
		}
	}
	return nil
}

// Exists reports whether a file is there. Any error other than "not found",
// such as a folder with no read right, is an error and not a false: a wrong
// false would make the caller overwrite a file.
func Exists(path string) (bool, error) {
	_, err := os.Stat(path)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return false, fmt.Errorf("check %s: %w", path, err)
}

// WriteFileAtomic writes a file through a temp file in the same folder, so
// a failed write never leaves half a file. A file that exists keeps its mode,
// and perm applies to a new file. Other packages use it for the shell files
// and the session files of Cloud Kit.
func WriteFileAtomic(path string, data []byte, perm fs.FileMode) error {
	return writeAtomic(path, data, perm)
}
