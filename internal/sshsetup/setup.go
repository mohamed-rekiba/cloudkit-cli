package sshsetup

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/text"
)

// Setup changes the SSH files of one user. With DryRun, each method says
// what it would do and changes nothing, so the checks of a dry run run the
// same code as a real run.
type Setup struct {
	Dirs   Dirs
	Runner run.Runner // runs ssh-keygen. It is the only program that Setup starts.
	DryRun bool
	// Out receives one line for each change, or for each change that a dry
	// run would make. what names the thing that changes: "key pair",
	// "host entry", or "Include line". The caller can group the lines by
	// it. A nil Out drops the lines.
	Out func(what, text string)
}

// say sends one line to Out, and marks it when the run is a dry run.
func (s *Setup) say(what, format string, args ...any) {
	if s.Out == nil {
		return
	}
	msg := fmt.Sprintf(format, args...)
	if s.DryRun {
		msg = "[dry-run] " + msg
	}
	s.Out(what, msg)
}

// Key holds the paths of the key pair of a host entry.
type Key struct {
	Private string
	Public  string
	// Created is true when this call made the key pair.
	Created bool
}

// EnsureKey makes the ed25519 key pair for the host, with ssh-keygen and no
// passphrase. The key must work in a tunnel with no person at the terminal.
// It never overwrites a key: an existing key stays. A private key with no
// public key gets its public key back from ssh-keygen -y. A public key with
// no private key is an error, because ck cannot tell whose key it is.
func (s *Setup) EnsureKey(ctx context.Context, host string) (Key, error) {
	if err := ValidHost(host); err != nil {
		return Key{}, err
	}
	k := Key{Private: s.Dirs.KeyPath(host)}
	k.Public = k.Private + ".pub"
	havePriv, err := Exists(k.Private)
	if err != nil {
		return Key{}, err
	}
	havePub, err := Exists(k.Public)
	if err != nil {
		return Key{}, err
	}

	switch {
	case havePriv && havePub:
		s.say("key pair", "Keep the key pair %s", k.Private)
		return k, nil
	case havePub:
		return Key{}, fmt.Errorf("%s exists but %s does not. ck does not overwrite a key. Move or delete the public key, then run the command again", k.Public, k.Private)
	}
	if !s.DryRun {
		if err := run.Need(s.Runner, run.SSHKeygen); err != nil {
			return Key{}, err
		}
	}

	if havePriv {
		s.say("key pair", "Write the public key %s from the private key", k.Public)
		if s.DryRun {
			return k, nil
		}
		out, err := s.Runner.Output(ctx, run.Cmd{Name: "ssh-keygen", Args: []string{"-y", "-f", k.Private}})
		if err != nil {
			return Key{}, fmt.Errorf("read the public key of %s: %w", k.Private, err)
		}
		if err := os.WriteFile(k.Public, out, 0o600); err != nil {
			return Key{}, fmt.Errorf("write the public key: %w", err)
		}
		return k, nil
	}

	s.say("key pair", "Create the key pair %s (ed25519, no passphrase, mode 600)", k.Private)
	k.Created = true
	if s.DryRun {
		return k, nil
	}
	if err := os.MkdirAll(s.Dirs.KeyDir(), 0o700); err != nil {
		return Key{}, fmt.Errorf("make the key folder: %w", err)
	}
	args := []string{"-q", "-t", "ed25519", "-N", "", "-C", "ck-" + host, "-f", k.Private}
	if _, err := s.Runner.Output(ctx, run.Cmd{Name: "ssh-keygen", Args: args}); err != nil {
		return Key{}, fmt.Errorf("make the key pair: %w", err)
	}
	for _, p := range []string{k.Private, k.Public} {
		if err := os.Chmod(p, 0o600); err != nil {
			return Key{}, fmt.Errorf("set the mode of %s: %w", p, err)
		}
	}
	return k, nil
}

// RemoveKey deletes the key pair of the host. A key that is not there is
// not an error, so a second run of `host rm` still works.
func (s *Setup) RemoveKey(ctx context.Context, host string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := ValidHost(host); err != nil {
		return err
	}
	priv := s.Dirs.KeyPath(host)
	for _, p := range []string{priv, priv + ".pub"} {
		ok, err := Exists(p)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		s.say("key pair", "Delete %s", p)
		if s.DryRun {
			continue
		}
		if err := os.Remove(p); err != nil {
			return fmt.Errorf("delete %s: %w", p, err)
		}
	}
	return nil
}

// Hosts lists the host names of the entries in the cloudkit SSH file, in file
// order. A list or a pattern in a Host line has no one name, so it is left
// out.
func (s *Setup) Hosts(ctx context.Context) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	text, err := readFile(s.Dirs.HostFile())
	if err != nil {
		return nil, err
	}
	_, blocks := parse(text)
	var hosts []string
	for _, b := range blocks {
		if b.host != "" {
			hosts = append(hosts, b.host)
		}
	}
	return hosts, nil
}

// HostInfo is one host entry of the cloudkit SSH file, as `host ls` shows it.
// Kind is "tunnel" for an entry with a RemoteForward, and "sync" for any
// other.
type HostInfo struct {
	Host     string `json:"host"`
	Instance string `json:"instance"`
	User     string `json:"user"`
	Kind     string `json:"kind"`
	// ProxyCommand tells which cloud the entry is for. It stays out of the
	// JSON.
	ProxyCommand string `json:"-"`
}

// Infos lists the entries of the cloudkit SSH file, in file order. An entry
// with a list or a pattern in its Host line is not one that `ck` wrote, so
// it is left out.
func (s *Setup) Infos(ctx context.Context) ([]HostInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	text, err := readFile(s.Dirs.HostFile())
	if err != nil {
		return nil, err
	}
	_, blocks := parse(text)
	var out []HostInfo
	for _, b := range blocks {
		if b.host == "" {
			continue
		}
		info := HostInfo{Host: b.host, Kind: "sync"}
		for _, line := range b.lines[1:] {
			key, value, _ := strings.Cut(strings.TrimSpace(line), " ")
			value = strings.TrimSpace(value)
			switch strings.ToLower(key) {
			case "hostname":
				info.Instance = value
			case "user":
				info.User = value
			case "remoteforward":
				info.Kind = "tunnel"
			case "proxycommand":
				info.ProxyCommand = value
			}
		}
		out = append(out, info)
	}
	return out, nil
}

// WriteEntry adds the entry to the cloudkit SSH file, or replaces the entry
// of the same host. It keeps every other line of the file. An entry with the
// same text is not written again, so a repeat run changes no file.
func (s *Setup) WriteEntry(ctx context.Context, e Entry) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := ValidHost(e.Host); err != nil {
		return err
	}
	file := s.Dirs.HostFile()
	old, err := readFile(file)
	if err != nil {
		return err
	}
	preamble, blocks := parse(old)
	want := strings.Split(strings.TrimRight(e.String(), "\n"), "\n")

	found := false
	for i, b := range blocks {
		if b.host != e.Host {
			continue
		}
		found = true
		if strings.Join(b.lines, "\n") == strings.Join(want, "\n") {
			s.say("host entry", "Keep the host entry %s in %s", e.Host, file)
			return nil
		}
		blocks[i].lines = want
	}
	if found {
		s.say("host entry", "Update the host entry %s in %s:\n%s", e.Host, file, text.Indent(e.String()))
	} else {
		blocks = append(blocks, block{host: e.Host, lines: want})
		s.say("host entry", "Add the host entry %s to %s:\n%s", e.Host, file, text.Indent(e.String()))
	}
	if s.DryRun {
		return nil
	}
	return writeAtomic(file, []byte(render(preamble, blocks)), 0o600)
}

// RemoveEntry deletes the entry of the host from the cloudkit SSH file. A
// host with no entry is an error, unlike RemoveKey, because the name is
// probably a typo.
func (s *Setup) RemoveEntry(ctx context.Context, host string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	file := s.Dirs.HostFile()
	text, err := readFile(file)
	if err != nil {
		return err
	}
	preamble, blocks := parse(text)
	i := -1
	for n, b := range blocks {
		if b.host == host {
			i = n
		}
	}
	if i < 0 {
		return fmt.Errorf("there is no host entry %q in %s", host, file)
	}
	s.say("host entry", "Delete the host entry %s from %s", host, file)
	if s.DryRun {
		return nil
	}
	blocks = append(blocks[:i], blocks[i+1:]...)
	return writeAtomic(file, []byte(render(preamble, blocks)), 0o600)
}

// IncludeNeeded reports whether ~/.ssh/config lacks the Include line. A file
// that does not exist lacks it.
func (s *Setup) IncludeNeeded(ctx context.Context) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	text, err := readFile(s.Dirs.SSHConfig())
	if err != nil {
		return false, err
	}
	for _, line := range strings.Split(text, "\n") {
		if s.Dirs.isInclude(line) {
			return false, nil
		}
	}
	return true, nil
}

// AddInclude puts the Include line at the top of ~/.ssh/config, before any
// Host line. ssh takes the first value it finds for an option, so the entries
// of Cloud Kit win over a pattern such as Host * further down. It adds the
// line once and keeps the rest of the file as it is. The caller asks the user
// first, because the file is not ours.
func (s *Setup) AddInclude(ctx context.Context) error {
	need, err := s.IncludeNeeded(ctx)
	if err != nil {
		return err
	}
	cfg := s.Dirs.SSHConfig()
	if !need {
		s.say("Include line", "Keep the Include line in %s", cfg)
		return nil
	}
	line := s.Dirs.IncludeLine()
	s.say("Include line", "Add the line %q at the top of %s", line, cfg)
	if s.DryRun {
		return nil
	}
	text, err := readFile(cfg)
	if err != nil {
		return err
	}
	out := line + "\n"
	if strings.TrimSpace(text) != "" {
		out += "\n" + text
	}
	return writeAtomic(cfg, []byte(out), 0o600)
}

// RemoveIncludeIfUnused deletes the Include line from ~/.ssh/config when the
// cloudkit SSH file has no entry left. Until then, other entries need it.
func (s *Setup) RemoveIncludeIfUnused(ctx context.Context) error {
	hosts, err := s.Hosts(ctx)
	if err != nil {
		return err
	}
	if len(hosts) > 0 {
		return nil
	}
	cfg := s.Dirs.SSHConfig()
	text, err := readFile(cfg)
	if err != nil {
		return err
	}
	lines := strings.Split(text, "\n")
	var kept []string
	removed := false
	skip := -1 // index of the blank line that follows the Include line
	for i, l := range lines {
		if i == skip {
			continue
		}
		if s.Dirs.isInclude(l) {
			removed = true
			// AddInclude wrote a blank line after the line. Drop it too, so
			// the file returns to what it was.
			if i == 0 && len(lines) > 1 && strings.TrimSpace(lines[1]) == "" {
				skip = 1
			}
			continue
		}
		kept = append(kept, l)
	}
	if !removed {
		return nil
	}
	s.say("Include line", "Delete the Include line from %s", cfg)
	if s.DryRun {
		return nil
	}
	return writeAtomic(cfg, []byte(strings.Join(kept, "\n")), 0o600)
}

// readFile reads a file as text with LF line ends. A file that does not
// exist gives empty text, because a first run starts with no file.
func readFile(path string) (string, error) {
	b, err := os.ReadFile(path) //nolint:gosec // G304: the path is under the home or the config folder
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	return strings.ReplaceAll(string(b), "\r\n", "\n"), nil
}

// writeAtomic replaces the file through a temp file in the same folder, so
// the rename stays on one volume and a failed write never leaves half a
// file. An existing file keeps its mode, and a symlink stays a symlink: the
// file behind it changes.
func writeAtomic(path string, data []byte, perm fs.FileMode) error {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	if info, err := os.Stat(path); err == nil {
		perm = info.Mode().Perm()
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("make the folder %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".ck-*")
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // fails when the rename worked, which is fine
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("set the mode of %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("replace %s: %w", path, err)
	}
	return nil
}
