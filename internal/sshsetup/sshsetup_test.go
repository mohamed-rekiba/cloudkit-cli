package sshsetup

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

// keygenFake acts as ssh-keygen. It writes the key pair that -f names, or
// prints the public key for -y.
func keygenFake(t *testing.T) *run.Fake {
	t.Helper()
	return &run.Fake{Handle: func(_ context.Context, c run.Cmd) run.Result {
		if c.Name != "ssh-keygen" {
			return run.Result{}
		}
		file := c.Args[slices.Index(c.Args, "-f")+1]
		if slices.Contains(c.Args, "-y") {
			return run.Result{Stdout: "ssh-ed25519 AAAAFROMPRIVATE\n"}
		}
		if err := os.WriteFile(file, []byte("PRIVATE"), 0o600); err != nil {
			return run.Result{Err: err}
		}
		if err := os.WriteFile(file+".pub", []byte("ssh-ed25519 AAAANEW ck\n"), 0o644); err != nil { //nolint:gosec // G306: the real ssh-keygen writes the public key with mode 644
			return run.Result{Err: err}
		}
		return run.Result{}
	}}
}

func newSetup(t *testing.T) (*Setup, *run.Fake, *[]string) {
	t.Helper()
	home := t.TempDir()
	r := keygenFake(t)
	var out []string
	s := &Setup{
		Dirs:   Dirs{Home: home, Config: filepath.Join(home, ".config")},
		Runner: r,
		Out:    func(_, text string) { out = append(out, text) },
	}
	return s, r, &out
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // G304: a path under the temp home of the test
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func files(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			out = append(out, p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func tunnelEntry(host string) Entry {
	return Entry{Host: host, Options: []Option{
		{"HostName", "i-0123456789abcdef0"},
		{"User", "tunnel"},
		{"IdentityFile", KeyRef(host)},
		{"ProxyCommand", "ck aws ec2 proxy %h %p --user %r --key " + KeyRef(host) + ".pub"},
	}}
}

func TestNewDirs(t *testing.T) {
	t.Parallel()
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	tests := []struct {
		name        string
		goos        string
		env         map[string]string
		wantConfig  string
		wantInclude string
	}{
		{"linux default", "linux", map[string]string{"HOME": "/home/me"}, "/home/me/.config", "Include ~/.config/cloudkit/ssh_config"},
		{"macos default", "darwin", map[string]string{"HOME": "/Users/me"}, "/Users/me/.config", "Include ~/.config/cloudkit/ssh_config"},
		{"XDG_CONFIG_HOME inside home", "linux", map[string]string{"HOME": "/home/me", "XDG_CONFIG_HOME": "/home/me/cfg"}, "/home/me/cfg", "Include ~/cfg/cloudkit/ssh_config"},
		{"XDG_CONFIG_HOME outside home", "linux", map[string]string{"HOME": "/home/me", "XDG_CONFIG_HOME": "/etc/xdg"}, "/etc/xdg", "Include /etc/xdg/cloudkit/ssh_config"},
		{"a folder with a space", "linux", map[string]string{"HOME": "/home/me", "XDG_CONFIG_HOME": "/srv/my cfg"}, "/srv/my cfg", `Include "/srv/my cfg/cloudkit/ssh_config"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			d, err := NewDirs(tt.goos, env(tt.env))
			if err != nil {
				t.Fatal(err)
			}
			if filepath.ToSlash(d.Config) != tt.wantConfig {
				t.Errorf("Config = %q, want %q", d.Config, tt.wantConfig)
			}
			if got := d.IncludeLine(); got != tt.wantInclude {
				t.Errorf("IncludeLine = %q, want %q", got, tt.wantInclude)
			}
		})
	}
}

func TestNewDirsOnWindows(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		env         map[string]string
		wantConfig  string
		wantInclude string
	}{
		{"APPDATA", map[string]string{"USERPROFILE": `C:\Users\me`, "APPDATA": `C:\Users\me\AppData\Roaming`}, `C:\Users\me\AppData\Roaming`, "Include C:/Users/me/AppData/Roaming/cloudkit/ssh_config"},
		{"no APPDATA", map[string]string{"USERPROFILE": `C:\Users\me`}, `C:\Users\me\AppData\Roaming`, "Include C:/Users/me/AppData/Roaming/cloudkit/ssh_config"},
		{"a name with a space", map[string]string{"USERPROFILE": `C:\Users\Jo Me`, "APPDATA": `C:\Users\Jo Me\AppData\Roaming`}, `C:\Users\Jo Me\AppData\Roaming`, `Include "C:/Users/Jo Me/AppData/Roaming/cloudkit/ssh_config"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			d, err := NewDirs("windows", func(k string) string { return tt.env[k] })
			if err != nil {
				t.Fatal(err)
			}
			if d.Config != tt.wantConfig {
				t.Errorf("Config = %q, want %q", d.Config, tt.wantConfig)
			}
			if got := d.IncludeLine(); got != tt.wantInclude {
				t.Errorf("IncludeLine = %q, want %q", got, tt.wantInclude)
			}
			// KeyRef uses ~ and forward slashes on every OS, because ssh reads
			// that form everywhere.
			if want := KeyRef("ec2-tunnel"); want != "~/.ssh/cloudkit/ec2-tunnel" {
				t.Errorf("KeyRef = %q", want)
			}
		})
	}
}

func TestNewDirsWithNoHomeFails(t *testing.T) {
	t.Parallel()
	if _, err := NewDirs("linux", func(string) string { return "" }); err == nil {
		t.Error("NewDirs found a home folder with no HOME and no USERPROFILE")
	}
}

func TestIsIncludeReadsEveryPathForm(t *testing.T) {
	t.Parallel()
	d := Dirs{Home: "/home/me", Config: "/home/me/.config"}
	tests := []struct {
		line string
		want bool
	}{
		{"Include ~/.config/cloudkit/ssh_config", true},
		{"include /home/me/.config/cloudkit/ssh_config", true},
		{`  Include "/home/me/.config/cloudkit/ssh_config"`, true},
		{"Include ~/.config/other/ssh_config", false},
		{"Host ~/.config/cloudkit/ssh_config", false},
		{"# Include ~/.config/cloudkit/ssh_config", false},
		{"Include", false},
	}
	for _, tt := range tests {
		t.Run(tt.line, func(t *testing.T) {
			t.Parallel()
			if got := d.isInclude(tt.line); got != tt.want {
				t.Errorf("isInclude(%q) = %v, want %v", tt.line, got, tt.want)
			}
		})
	}
}

func TestValidation(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		check   func(string) error
		input   string
		wantErr bool
	}{
		{"ValidHost ec2-tunnel", ValidHost, "ec2-tunnel", false},
		{"ValidHost web.1", ValidHost, "web.1", false},
		{"ValidHost a_b", ValidHost, "a_b", false},
		{"ValidHost 9lives", ValidHost, "9lives", false},
		{"ValidHost empty", ValidHost, "", true},
		{"ValidHost option", ValidHost, "-oProxyCommand=x", true},
		{"ValidHost space", ValidHost, "a b", true},
		{"ValidHost dots", ValidHost, "../x", true},
		{"ValidHost slash", ValidHost, "a/b", true},
		{"ValidHost star", ValidHost, "web*", true},
		{"ValidHost newline", ValidHost, "a\nb", true},
		{"ValidHost hidden", ValidHost, ".hidden", true},
		{"ValidWord space", func(v string) error { return ValidWord("profile", v) }, "my profile", true},
		{"ValidWord newline", func(v string) error { return ValidWord("profile", v) }, "a\nHost x", true},
		{"ValidWord quote", func(v string) error { return ValidWord("profile", v) }, `q"uote`, true},
		{"ValidWord percent", func(v string) error { return ValidWord("profile", v) }, "100%", true},
		{"ValidWord empty", func(v string) error { return ValidWord("profile", v) }, "", true},
		{"ValidWord my-profile", func(v string) error { return ValidWord("profile", v) }, "my-profile", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if err := tt.check(tt.input); (err != nil) != tt.wantErr {
				t.Errorf("%s(%q) = %v, want an error: %v", tt.name, tt.input, err, tt.wantErr)
			}
		})
	}
}

func TestEnsureKeyMakesANewKeyPair(t *testing.T) {
	t.Parallel()
	s, r, _ := newSetup(t)

	k, err := s.EnsureKey(context.Background(), "ec2-tunnel")

	if err != nil {
		t.Fatal(err)
	}
	if !k.Created || k.Private != s.Dirs.KeyPath("ec2-tunnel") || k.Public != k.Private+".pub" {
		t.Errorf("key = %+v", k)
	}
	calls := r.Calls()
	if len(calls) != 1 {
		t.Fatalf("calls = %v, want one ssh-keygen", calls)
	}
	want := []string{"-q", "-t", "ed25519", "-N", "", "-C", "ck-ec2-tunnel", "-f", k.Private}
	if calls[0].Name != "ssh-keygen" || !slices.Equal(calls[0].Args, want) {
		t.Errorf("call = %s %q, want ssh-keygen %q", calls[0].Name, calls[0].Args, want)
	}
	if runtime.GOOS != "windows" {
		for _, p := range []string{k.Private, k.Public} {
			info, err := os.Stat(p)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm() != 0o600 {
				t.Errorf("%s mode = %o, want 600", p, info.Mode().Perm())
			}
		}
		info, _ := os.Stat(s.Dirs.KeyDir())
		if info.Mode().Perm() != 0o700 {
			t.Errorf("key folder mode = %o, want 700", info.Mode().Perm())
		}
	}
}

func TestEnsureKeyKeepsAnExistingKey(t *testing.T) {
	t.Parallel()
	s, r, out := newSetup(t)
	priv := s.Dirs.KeyPath("ec2-tunnel")
	if err := os.MkdirAll(filepath.Dir(priv), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(priv, []byte("MY PRIVATE KEY"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(priv+".pub", []byte("ssh-ed25519 AAAAMINE me\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	k, err := s.EnsureKey(context.Background(), "ec2-tunnel")

	if err != nil {
		t.Fatal(err)
	}
	if k.Created {
		t.Error("Created = true for a key that exists")
	}
	if len(r.Calls()) != 0 {
		t.Errorf("calls = %v, want none: an existing key stays", r.Calls())
	}
	if read(t, priv) != "MY PRIVATE KEY" || read(t, priv+".pub") != "ssh-ed25519 AAAAMINE me\n" {
		t.Error("an existing key changed")
	}
	if !strings.Contains(strings.Join(*out, "\n"), "Keep") {
		t.Errorf("output = %q, want a line that says the key stays", *out)
	}
}

func TestEnsureKeyWritesAMissingPublicKeyFromThePrivateKey(t *testing.T) {
	t.Parallel()
	s, r, _ := newSetup(t)
	priv := s.Dirs.KeyPath("ec2-tunnel")
	if err := os.MkdirAll(filepath.Dir(priv), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(priv, []byte("MY PRIVATE KEY"), 0o600); err != nil {
		t.Fatal(err)
	}

	k, err := s.EnsureKey(context.Background(), "ec2-tunnel")

	if err != nil {
		t.Fatal(err)
	}
	if read(t, priv) != "MY PRIVATE KEY" {
		t.Error("the private key changed")
	}
	if got := read(t, k.Public); got != "ssh-ed25519 AAAAFROMPRIVATE\n" {
		t.Errorf("public key = %q", got)
	}
	if calls := r.Calls(); len(calls) != 1 || !slices.Contains(calls[0].Args, "-y") {
		t.Errorf("calls = %v, want one ssh-keygen -y", calls)
	}
}

func TestEnsureKeyRefusesAPublicKeyWithNoPrivateKey(t *testing.T) {
	t.Parallel()
	s, r, _ := newSetup(t)
	priv := s.Dirs.KeyPath("ec2-tunnel")
	if err := os.MkdirAll(filepath.Dir(priv), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(priv+".pub", []byte("ssh-ed25519 AAAAMINE me\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := s.EnsureKey(context.Background(), "ec2-tunnel")

	if err == nil || !strings.Contains(err.Error(), priv+".pub") {
		t.Errorf("err = %v, want it to name the public key", err)
	}
	if len(r.Calls()) != 0 {
		t.Error("ssh-keygen ran next to a public key that exists")
	}
}

func TestEnsureKeyChecksTheHostName(t *testing.T) {
	t.Parallel()
	s, r, _ := newSetup(t)

	if _, err := s.EnsureKey(context.Background(), "../escape"); err == nil {
		t.Error("EnsureKey took a host name with a slash")
	}
	if len(r.Calls()) != 0 {
		t.Error("ssh-keygen ran for a bad host name")
	}
}

func TestEnsureKeyNeedsSSHKeygen(t *testing.T) {
	t.Parallel()
	s, r, _ := newSetup(t)
	r.Missing = []string{"ssh-keygen"}

	_, err := s.EnsureKey(context.Background(), "ec2-tunnel")

	if err == nil || !strings.Contains(err.Error(), "ssh-keygen is not installed") {
		t.Errorf("err = %v, want the install hint", err)
	}
}

func TestEnsureKeyFailureOfSSHKeygen(t *testing.T) {
	t.Parallel()
	s, _, _ := newSetup(t)
	s.Runner = &run.Fake{Handle: func(context.Context, run.Cmd) run.Result { return run.Result{Code: 1} }}

	if _, err := s.EnsureKey(context.Background(), "ec2-tunnel"); err == nil {
		t.Error("EnsureKey hid the failure of ssh-keygen")
	}
}

func TestWriteEntryMakesTheFileAndKeepsOtherEntries(t *testing.T) {
	t.Parallel()
	s, _, _ := newSetup(t)
	ctx := context.Background()

	if err := s.WriteEntry(ctx, tunnelEntry("one")); err != nil {
		t.Fatal(err)
	}
	if err := s.WriteEntry(ctx, tunnelEntry("two")); err != nil {
		t.Fatal(err)
	}

	got := read(t, s.Dirs.HostFile())
	want := tunnelEntry("one").String() + "\n" + tunnelEntry("two").String()
	if got != want {
		t.Errorf("file =\n%s\nwant\n%s", got, want)
	}
	if runtime.GOOS != "windows" {
		info, _ := os.Stat(s.Dirs.HostFile())
		if info.Mode().Perm() != 0o600 {
			t.Errorf("mode = %o, want 600", info.Mode().Perm())
		}
	}
}

func TestWriteEntryReplacesTheEntryOfTheSameHost(t *testing.T) {
	t.Parallel()
	s, _, _ := newSetup(t)
	ctx := context.Background()
	for _, h := range []string{"one", "two", "three"} {
		if err := s.WriteEntry(ctx, tunnelEntry(h)); err != nil {
			t.Fatal(err)
		}
	}
	changed := tunnelEntry("two")
	changed.Options[1].Value = "ec2-user"

	if err := s.WriteEntry(ctx, changed); err != nil {
		t.Fatal(err)
	}

	got := read(t, s.Dirs.HostFile())
	want := tunnelEntry("one").String() + "\n" + changed.String() + "\n" + tunnelEntry("three").String()
	if got != want {
		t.Errorf("file =\n%s\nwant\n%s", got, want)
	}
}

func TestWriteEntryOfASameEntryChangesNothing(t *testing.T) {
	t.Parallel()
	s, _, out := newSetup(t)
	ctx := context.Background()
	if err := s.WriteEntry(ctx, tunnelEntry("one")); err != nil {
		t.Fatal(err)
	}
	before := read(t, s.Dirs.HostFile())
	*out = nil

	if err := s.WriteEntry(ctx, tunnelEntry("one")); err != nil {
		t.Fatal(err)
	}

	if read(t, s.Dirs.HostFile()) != before {
		t.Error("the file changed")
	}
	if !strings.Contains(strings.Join(*out, "\n"), "Keep") {
		t.Errorf("output = %q, want a line that says the entry stays", *out)
	}
}

func TestWriteEntryKeepsTextOutsideTheEntries(t *testing.T) {
	t.Parallel()
	s, _, _ := newSetup(t)
	if err := os.MkdirAll(filepath.Dir(s.Dirs.HostFile()), 0o700); err != nil {
		t.Fatal(err)
	}
	seed := "# my note\n\nHost mine\n    HostName example.com\n"
	if err := os.WriteFile(s.Dirs.HostFile(), []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := s.WriteEntry(context.Background(), tunnelEntry("one")); err != nil {
		t.Fatal(err)
	}

	want := seed + "\n" + tunnelEntry("one").String()
	if got := read(t, s.Dirs.HostFile()); got != want {
		t.Errorf("file =\n%s\nwant\n%s", got, want)
	}
}

func TestEntryHosts(t *testing.T) {
	t.Parallel()
	s, _, _ := newSetup(t)
	ctx := context.Background()
	if got, err := s.Hosts(t.Context()); err != nil || len(got) != 0 {
		t.Fatalf("Hosts of no file = %v, %v; want none", got, err)
	}
	for _, h := range []string{"b", "a"} {
		if err := s.WriteEntry(ctx, tunnelEntry(h)); err != nil {
			t.Fatal(err)
		}
	}

	got, err := s.Hosts(t.Context())

	if err != nil || !slices.Equal(got, []string{"b", "a"}) {
		t.Errorf("Hosts = %v, %v; want [b a], in file order", got, err)
	}
}

func TestInfosReadsTheFieldsOfEachEntry(t *testing.T) {
	t.Parallel()
	s, _, _ := newSetup(t)
	if got, err := s.Infos(t.Context()); err != nil || len(got) != 0 {
		t.Fatalf("Infos of no file = %v, %v; want none", got, err)
	}
	seed := "Host a b\n    HostName ignored\n\nHost web\n    HostName i-0123456789abcdef0\n    User ec2-user\n    ProxyCommand ck aws ec2 proxy %h %p --user %r\n"
	if err := os.MkdirAll(filepath.Dir(s.Dirs.HostFile()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.Dirs.HostFile(), []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}
	tun := tunnelEntry("tun")
	tun.Options = append(tun.Options, Option{"RemoteForward", "0.0.0.0:8080 localhost:8080"})
	if err := s.WriteEntry(context.Background(), tun); err != nil {
		t.Fatal(err)
	}

	got, err := s.Infos(t.Context())

	if err != nil || len(got) != 2 {
		t.Fatalf("Infos = %v, %v; want 2 entries, and none for the list Host a b", got, err)
	}
	if want := (HostInfo{Host: "web", Instance: "i-0123456789abcdef0", User: "ec2-user", Kind: "sync", ProxyCommand: "ck aws ec2 proxy %h %p --user %r"}); got[0] != want {
		t.Errorf("first = %+v, want %+v", got[0], want)
	}
	if got[1].Host != "tun" || got[1].Kind != "tunnel" {
		t.Errorf("second = %+v, want the host tun with the kind tunnel", got[1])
	}
}

func TestIncludeGoesAtTheTopOnceAndKeepsTheRestOfTheFile(t *testing.T) {
	t.Parallel()
	s, _, _ := newSetup(t)
	cfg := s.Dirs.SSHConfig()
	if err := os.MkdirAll(filepath.Dir(cfg), 0o700); err != nil {
		t.Fatal(err)
	}
	seed := "Host work\n    HostName work.example.com\n"
	if err := os.WriteFile(cfg, []byte(seed), 0o640); err != nil { //nolint:gosec // G306: the test checks that a mode of 640 stays
		t.Fatal(err)
	}

	need, err := s.IncludeNeeded(t.Context())
	if err != nil || !need {
		t.Fatalf("IncludeNeeded = %v, %v; want true", need, err)
	}
	if err := s.AddInclude(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := s.AddInclude(t.Context()); err != nil {
		t.Fatal(err)
	}

	want := "Include ~/.config/cloudkit/ssh_config\n\n" + seed
	if got := read(t, cfg); got != want {
		t.Errorf("config =\n%s\nwant\n%s", got, want)
	}
	if need, _ := s.IncludeNeeded(t.Context()); need {
		t.Error("IncludeNeeded = true after the line is there")
	}
	if runtime.GOOS != "windows" {
		if info, _ := os.Stat(cfg); info.Mode().Perm() != 0o640 {
			t.Errorf("mode = %o, want the mode of the file, 640", info.Mode().Perm())
		}
	}
}

func TestIncludeMakesTheConfigFileWhenThereIsNone(t *testing.T) {
	t.Parallel()
	s, _, _ := newSetup(t)

	if err := s.AddInclude(t.Context()); err != nil {
		t.Fatal(err)
	}

	if got := read(t, s.Dirs.SSHConfig()); got != "Include ~/.config/cloudkit/ssh_config\n" {
		t.Errorf("config = %q", got)
	}
	if runtime.GOOS != "windows" {
		if info, _ := os.Stat(s.Dirs.SSHConfig()); info.Mode().Perm() != 0o600 {
			t.Errorf("mode = %o, want 600", info.Mode().Perm())
		}
	}
}

func TestIncludeFollowsASymlinkOfTheConfig(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("a symlink needs rights that a Windows test run may not have")
	}
	s, _, _ := newSetup(t)
	target := filepath.Join(s.Dirs.Home, "dotfiles", "ssh_config")
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("Host a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(s.Dirs.SSHConfig()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, s.Dirs.SSHConfig()); err != nil {
		t.Fatal(err)
	}

	if err := s.AddInclude(t.Context()); err != nil {
		t.Fatal(err)
	}

	if info, err := os.Lstat(s.Dirs.SSHConfig()); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the symlink was replaced: %v", err)
	}
	if !strings.HasPrefix(read(t, target), "Include ") {
		t.Errorf("the file behind the link = %q", read(t, target))
	}
}

func TestDryRunChangesNothing(t *testing.T) {
	t.Parallel()
	s, r, out := newSetup(t)
	ctx := context.Background()
	cfg := s.Dirs.SSHConfig()
	if err := os.MkdirAll(filepath.Dir(cfg), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, []byte("Host work\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// An earlier run made the entry and the key of "old".
	if _, err := s.EnsureKey(ctx, "old"); err != nil {
		t.Fatal(err)
	}
	if err := s.WriteEntry(ctx, tunnelEntry("old")); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, s.Dirs.Home)
	calls := len(r.Calls())
	*out = nil
	s.DryRun = true

	if _, err := s.EnsureKey(ctx, "new"); err != nil {
		t.Fatal(err)
	}
	if err := s.WriteEntry(ctx, tunnelEntry("new")); err != nil {
		t.Fatal(err)
	}
	if err := s.AddInclude(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveEntry(t.Context(), "old"); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveKey(t.Context(), "old"); err != nil {
		t.Fatal(err)
	}

	if after := snapshot(t, s.Dirs.Home); !maps.Equal(before, after) {
		t.Errorf("files changed:\nbefore %v\nafter  %v", before, after)
	}
	if len(r.Calls()) != calls {
		t.Errorf("calls = %v, want no new call", r.Calls()[calls:])
	}
	text := strings.Join(*out, "\n")
	for _, want := range []string{"[dry-run]", "key pair", "ProxyCommand", s.Dirs.HostFile(), "Include", "Delete the host entry old"} {
		if !strings.Contains(text, want) {
			t.Errorf("output does not show %q:\n%s", want, text)
		}
	}
}

// snapshot maps each file under root to its content, so a test can show that
// a run changed nothing.
func snapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	m := map[string]string{}
	for _, p := range files(t, root) {
		m[p] = read(t, p)
	}
	return m
}

func TestRemoveDeletesTheKeyPairAndTheEntry(t *testing.T) {
	t.Parallel()
	s, _, _ := newSetup(t)
	ctx := context.Background()
	k, err := s.EnsureKey(ctx, "one")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.EnsureKey(ctx, "two"); err != nil {
		t.Fatal(err)
	}
	for _, h := range []string{"one", "two"} {
		if err := s.WriteEntry(ctx, tunnelEntry(h)); err != nil {
			t.Fatal(err)
		}
	}

	if err := s.RemoveKey(t.Context(), "one"); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveEntry(t.Context(), "one"); err != nil {
		t.Fatal(err)
	}

	for _, p := range []string{k.Private, k.Public} {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("%s still exists", p)
		}
	}
	if _, err := os.Stat(s.Dirs.KeyPath("two")); err != nil {
		t.Errorf("the key of another host is gone: %v", err)
	}
	if got := read(t, s.Dirs.HostFile()); got != tunnelEntry("two").String() {
		t.Errorf("file =\n%s", got)
	}
}

func TestRemoveOfAnEntryThatIsNotThereFails(t *testing.T) {
	t.Parallel()
	s, _, _ := newSetup(t)

	err := s.RemoveEntry(t.Context(), "nope")

	if err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("err = %v, want it to name the host", err)
	}
}

func TestRemoveKeyOfAKeyThatIsNotThereIsFine(t *testing.T) {
	t.Parallel()
	s, _, _ := newSetup(t)

	if err := s.RemoveKey(t.Context(), "nope"); err != nil {
		t.Errorf("RemoveKey = %v, want nil", err)
	}
}

func TestRemoveIncludeOnlyWhenNoEntryIsLeft(t *testing.T) {
	t.Parallel()
	s, _, _ := newSetup(t)
	ctx := context.Background()
	cfg := s.Dirs.SSHConfig()
	if err := os.MkdirAll(filepath.Dir(cfg), 0o700); err != nil {
		t.Fatal(err)
	}
	seed := "Host work\n    HostName work.example.com\n"
	if err := os.WriteFile(cfg, []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, h := range []string{"one", "two"} {
		if err := s.WriteEntry(ctx, tunnelEntry(h)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.AddInclude(t.Context()); err != nil {
		t.Fatal(err)
	}

	if err := s.RemoveEntry(t.Context(), "one"); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveIncludeIfUnused(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(read(t, cfg), "Include ") {
		t.Fatalf("the Include went while an entry is left:\n%s", read(t, cfg))
	}

	if err := s.RemoveEntry(t.Context(), "two"); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveIncludeIfUnused(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := read(t, cfg); got != seed {
		t.Errorf("config = %q, want the file as it was before setup: %q", got, seed)
	}
}

func TestRemoveIncludeOfAConfigWithNoIncludeChangesNothing(t *testing.T) {
	t.Parallel()
	s, _, _ := newSetup(t)

	if err := s.RemoveIncludeIfUnused(t.Context()); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(s.Dirs.SSHConfig()); err == nil {
		t.Error("RemoveIncludeIfUnused made ~/.ssh/config")
	}
}

func TestGCloudKeyPath(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		goos string
		env  map[string]string
		want string
	}{
		{"linux", "linux", map[string]string{"HOME": "/home/me"}, filepath.Join("/home/me", ".ssh", "google_compute_engine")},
		{"windows", "windows", map[string]string{"USERPROFILE": `C:\Users\me`}, `C:\Users\me\.ssh\google_compute_engine`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			d, err := NewDirs(tt.goos, func(k string) string { return tt.env[k] })
			if err != nil {
				t.Fatal(err)
			}
			if got := d.GCloudKeyPath(); got != tt.want {
				t.Errorf("GCloudKeyPath = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestACanceledContextStopsTheFileCalls(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	tests := []struct {
		name string
		call func(s *Setup) error
	}{
		{"RemoveKey", func(s *Setup) error { return s.RemoveKey(ctx, "one") }},
		{"Hosts", func(s *Setup) error { _, err := s.Hosts(ctx); return err }},
		{"Infos", func(s *Setup) error { _, err := s.Infos(ctx); return err }},
		{"WriteEntry", func(s *Setup) error { return s.WriteEntry(ctx, tunnelEntry("one")) }},
		{"RemoveEntry", func(s *Setup) error { return s.RemoveEntry(ctx, "one") }},
		{"IncludeNeeded", func(s *Setup) error { _, err := s.IncludeNeeded(ctx); return err }},
		{"AddInclude", func(s *Setup) error { return s.AddInclude(ctx) }},
		{"RemoveIncludeIfUnused", func(s *Setup) error { return s.RemoveIncludeIfUnused(ctx) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s, _, _ := newSetup(t)
			if err := tt.call(s); !errors.Is(err, context.Canceled) {
				t.Errorf("%s with a canceled context = %v, want context.Canceled", tt.name, err)
			}
			if got := files(t, s.Dirs.Home); len(got) != 0 {
				t.Errorf("%s changed files: %v", tt.name, got)
			}
		})
	}
}
