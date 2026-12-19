package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/shellinit"
)

// store makes a Store over a fake environment. HOME is a temp folder, so a
// test never writes to the real state folder.
func store(t *testing.T, env map[string]string) (*Store, string) {
	t.Helper()
	home := t.TempDir()
	all := map[string]string{"HOME": home}
	for k, v := range env {
		all[k] = v
	}
	return New(Env{GOOS: "linux", Getenv: func(k string) string { return all[k] }, Alive: allAlive}), home
}

// allAlive is the fake process check for tests that use made-up PIDs. It says
// that every shell runs, so Save removes no file of another terminal.
func allAlive(int) bool { return true }

var awsSession = Session{Cloud: AWS, Name: "my-profile", Region: "us-east-1", Account: "111111111111"}

var awsVars = []shellinit.Var{
	{Name: "AWS_PROFILE", Value: "my-profile"},
	{Name: "AWS_REGION", Value: "us-east-1"},
}

func TestSaveWritesTheSessionAndThePendingFileForTheShell(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		pid, shell  string
		pendingFile string
		wantCode    string
	}{
		{"zsh", "4242", "zsh", "4242.pending.zsh", "export AWS_PROFILE='my-profile'\nexport AWS_REGION='us-east-1'\n"},
		{"powershell", "9", "powershell", "9.pending.ps1", "$env:AWS_PROFILE = 'my-profile'\n$env:AWS_REGION = 'us-east-1'\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s, home := store(t, map[string]string{"CK_SHELL_PID": tt.pid, "CK_SHELL": tt.shell})

			pending, err := s.Save(t.Context(), awsSession, awsVars)
			if err != nil {
				t.Fatal(err)
			}

			if !pending {
				t.Error("Save said the shell is unchanged, want a pending file")
			}
			dir := filepath.Join(home, ".local", "state", "cloudkit", "sessions")
			code, err := readFile(filepath.Join(dir, tt.pendingFile))
			if err != nil {
				t.Fatal(err)
			}
			if string(code) != tt.wantCode {
				t.Errorf("pending file =\n%s\nwant\n%s", code, tt.wantCode)
			}
			if _, err := os.Stat(filepath.Join(dir, tt.pid+".json")); err != nil {
				t.Errorf("no session file: %v", err)
			}
		})
	}
}

func TestFilesAndFolderAreForTheOwnerOnly(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no Unix modes")
	}
	s, home := store(t, map[string]string{"CK_SHELL_PID": "4242", "CK_SHELL": "bash"})

	if _, err := s.Save(t.Context(), awsSession, awsVars); err != nil {
		t.Fatal(err)
	}

	dir := filepath.Join(home, ".local", "state", "cloudkit", "sessions")
	for path, want := range map[string]os.FileMode{
		dir:                                     0o700,
		filepath.Join(dir, "4242.json"):         0o600,
		filepath.Join(dir, "4242.pending.bash"): 0o600,
	} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != want {
			t.Errorf("%s has mode %o, want %o", filepath.Base(path), got, want)
		}
	}
}

func TestLoadReadsWhatSaveWrote(t *testing.T) {
	t.Parallel()
	s, _ := store(t, map[string]string{"CK_SHELL_PID": "4242", "CK_SHELL": "zsh"})
	if _, err := s.Save(t.Context(), awsSession, awsVars); err != nil {
		t.Fatal(err)
	}

	got, err := s.Load(t.Context(), AWS)
	if err != nil {
		t.Fatal(err)
	}

	if got != awsSession {
		t.Errorf("Load = %+v, want %+v", got, awsSession)
	}
}

func TestTwoCloudsInOneTerminalKeepTheirOwnSessions(t *testing.T) {
	t.Parallel()
	s, _ := store(t, map[string]string{"CK_SHELL_PID": "4242", "CK_SHELL": "zsh"})
	gcp := Session{Cloud: GCP, Name: "dev", Account: "me@example.com", Project: "my-project"}
	if _, err := s.Save(t.Context(), awsSession, awsVars); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save(t.Context(), gcp, nil); err != nil {
		t.Fatal(err)
	}

	a, _ := s.Load(t.Context(), AWS)
	g, _ := s.Load(t.Context(), GCP)

	if a != awsSession || g != gcp {
		t.Errorf("aws = %+v, gcp = %+v", a, g)
	}
}

func TestTwoTerminalsKeepTwoSessions(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	at := func(pid string) *Store {
		env := map[string]string{"HOME": home, "CK_SHELL_PID": pid, "CK_SHELL": "zsh"}
		return New(Env{GOOS: "linux", Getenv: func(k string) string { return env[k] }, Alive: allAlive})
	}
	other := Session{Cloud: AWS, Name: "other-profile", Region: "eu-west-1", Account: "222222222222"}
	if _, err := at("100").Save(t.Context(), awsSession, awsVars); err != nil {
		t.Fatal(err)
	}
	if _, err := at("200").Save(t.Context(), other, nil); err != nil {
		t.Fatal(err)
	}

	first, _ := at("100").Load(t.Context(), AWS)
	second, _ := at("200").Load(t.Context(), AWS)

	if first != awsSession {
		t.Errorf("terminal 100 = %+v, want %+v", first, awsSession)
	}
	if second != other {
		t.Errorf("terminal 200 = %+v, want %+v", second, other)
	}
}

func TestWithoutAShellPIDLoadReadsTheVariablesOfTheCloud(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		cloud string
		env   map[string]string
		want  Session
	}{
		{"aws", AWS, map[string]string{
			"AWS_PROFILE": "my-profile", "AWS_DEFAULT_REGION": "us-east-1", "AWS_ACCOUNT_ID": "111111111111",
		}, awsSession},
		{"gcp", GCP, map[string]string{
			"CLOUDSDK_ACTIVE_CONFIG_NAME": "dev", "GCLOUD_ACCOUNT": "me@example.com", "GCLOUD_PROJECT": "my-project",
		}, Session{Cloud: GCP, Name: "dev", Account: "me@example.com", Project: "my-project"}},
		{"the aws region variable wins over the default region variable", AWS, map[string]string{
			"AWS_PROFILE": "my-profile", "AWS_REGION": "us-east-1", "AWS_DEFAULT_REGION": "eu-west-1",
		}, Session{Cloud: AWS, Name: "my-profile", Region: "us-east-1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s, _ := store(t, tt.env)

			got, err := s.Load(t.Context(), tt.cloud)
			if err != nil {
				t.Fatal(err)
			}

			if got != tt.want {
				t.Errorf("Load = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// A new terminal has no session, even when it inherits a cloud variable from
// its parent or another terminal has a file. Only a file of its own PID counts.
func TestAShellPIDMakesTheSessionFileTheOnlySource(t *testing.T) {
	t.Parallel()
	const otherAWS = `{"aws":{"cloud":"aws","name":"other-profile"}}` + "\n"
	tests := []struct {
		name  string
		env   map[string]string
		seed  map[string]string
		cloud string
		want  Session
	}{
		{"an inherited aws variable", map[string]string{"AWS_PROFILE": "my-profile", "AWS_REGION": "us-east-1"}, nil, AWS, Session{Cloud: AWS}},
		{"an inherited gcp variable", map[string]string{"CLOUDSDK_ACTIVE_CONFIG_NAME": "dev"}, nil, GCP, Session{Cloud: GCP}},
		{"the file of another terminal", nil, map[string]string{"100.json": otherAWS}, AWS, Session{Cloud: AWS}},
		{"a file that has no entry of the cloud", map[string]string{"AWS_PROFILE": "my-profile"}, map[string]string{"300.json": `{"gcp":{"cloud":"gcp","name":"dev"}}` + "\n"}, AWS, Session{Cloud: AWS}},
		{"an entry in the file of this terminal", map[string]string{"AWS_PROFILE": "from-env"}, map[string]string{"300.json": otherAWS}, AWS, Session{Cloud: AWS, Name: "other-profile"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := map[string]string{"CK_SHELL_PID": "300", "CK_SHELL": "zsh"}
			for k, v := range tt.env {
				env[k] = v
			}
			s, home := store(t, env)
			dir := filepath.Join(home, ".local", "state", "cloudkit", "sessions")
			if len(tt.seed) > 0 {
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			for name, content := range tt.seed {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			got, err := s.Load(t.Context(), tt.cloud)
			if err != nil {
				t.Fatal(err)
			}

			if got != tt.want {
				t.Errorf("Load = %+v, want %+v", got, tt.want)
			}
			for name := range tt.seed {
				if !present(dir, name) {
					t.Errorf("Load removed %s", name)
				}
			}
		})
	}
}

func TestWithoutAShellPIDSaveWritesNothing(t *testing.T) {
	t.Parallel()
	s, home := store(t, map[string]string{"CK_SHELL": "zsh"})

	pending, err := s.Save(t.Context(), awsSession, awsVars)
	if err != nil {
		t.Fatal(err)
	}

	if pending {
		t.Error("Save wrote a pending file with no CK_SHELL_PID")
	}
	if _, err := os.Stat(filepath.Join(home, ".local")); !os.IsNotExist(err) {
		t.Errorf("Save made a state folder: %v", err)
	}
}

func TestAShellPIDThatIsNotANumberIsAnError(t *testing.T) {
	t.Parallel()
	s, _ := store(t, map[string]string{"CK_SHELL_PID": "../x", "CK_SHELL": "zsh"})

	if _, err := s.Save(t.Context(), awsSession, awsVars); err == nil || !strings.Contains(err.Error(), "CK_SHELL_PID") {
		t.Errorf("Save error = %v, want a message that names CK_SHELL_PID", err)
	}
	if _, err := s.Load(t.Context(), AWS); err == nil {
		t.Error("Load accepted a CK_SHELL_PID that is not a number")
	}
}

func TestTrackedNeedsTheShellPIDAndTheShell(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		env  map[string]string
		want bool
	}{
		{"both", map[string]string{"CK_SHELL_PID": "1", "CK_SHELL": "bash"}, true},
		{"no pid", map[string]string{"CK_SHELL": "bash"}, false},
		{"no shell", map[string]string{"CK_SHELL_PID": "1"}, false},
		{"a pid that is not a number", map[string]string{"CK_SHELL_PID": "x", "CK_SHELL": "bash"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s, _ := store(t, tc.env)
			if got := s.Tracked(); got != tc.want {
				t.Errorf("Tracked = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestDirIsInTheStateFolderOfTheSystem(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		goos string
		env  map[string]string
		want string
	}{
		{"XDG_STATE_HOME", "linux", map[string]string{"HOME": "home", "XDG_STATE_HOME": "state"}, "state/cloudkit/sessions"},
		{"the home folder", "linux", map[string]string{"HOME": "home"}, "home/.local/state/cloudkit/sessions"},
		{"LOCALAPPDATA on Windows", "windows", map[string]string{"USERPROFILE": "profile", "LOCALAPPDATA": "local"}, "local/cloudkit/state/sessions"},
		{"USERPROFILE on Windows", "windows", map[string]string{"USERPROFILE": "profile"}, "profile/AppData/Local/cloudkit/state/sessions"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := New(Env{GOOS: tt.goos, Getenv: func(k string) string { return tt.env[k] }, Alive: allAlive})

			dir, err := s.Dir()
			if err != nil {
				t.Fatal(err)
			}

			if filepath.ToSlash(dir) != tt.want {
				t.Errorf("Dir = %s, want %s", dir, tt.want)
			}
		})
	}
}

func TestTheFileOfASessionIsInTheFolderOfXDG(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	s, _ := store(t, map[string]string{"XDG_STATE_HOME": state, "CK_SHELL_PID": "7", "CK_SHELL": "bash"})

	if _, err := s.Save(t.Context(), awsSession, awsVars); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(state, "cloudkit", "sessions", "7.json")); err != nil {
		t.Errorf("no session file under XDG_STATE_HOME: %v", err)
	}
}

func TestTwoSavesBeforeTheNextPromptKeepBothChanges(t *testing.T) {
	t.Parallel()
	s, home := store(t, map[string]string{"CK_SHELL_PID": "4242", "CK_SHELL": "zsh"})
	if _, err := s.Save(t.Context(), awsSession, awsVars); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save(t.Context(), awsSession, []shellinit.Var{{Name: "AWS_REGION", Value: "eu-west-1"}}); err != nil {
		t.Fatal(err)
	}

	code, _ := readFile(filepath.Join(home, ".local", "state", "cloudkit", "sessions", "4242.pending.zsh"))

	want := "export AWS_PROFILE='my-profile'\nexport AWS_REGION='us-east-1'\nexport AWS_REGION='eu-west-1'\n"
	if string(code) != want {
		t.Errorf("pending file =\n%s\nwant\n%s", code, want)
	}
}

func TestClearRemovesTheCloudAndWritesTheClearingCode(t *testing.T) {
	t.Parallel()
	s, home := store(t, map[string]string{"CK_SHELL_PID": "4242", "CK_SHELL": "zsh", "AWS_PROFILE": "from-env"})
	if _, err := s.Save(t.Context(), awsSession, awsVars); err != nil {
		t.Fatal(err)
	}

	pending, err := s.Clear(t.Context(), AWS, []shellinit.Var{{Name: "AWS_PROFILE"}})
	if err != nil {
		t.Fatal(err)
	}

	if !pending {
		t.Error("Clear said the shell is unchanged")
	}
	got, _ := s.Load(t.Context(), AWS)
	if got != (Session{Cloud: AWS}) {
		t.Errorf("Load after Clear = %+v, want an empty session, not the variables of the shell", got)
	}
	code, _ := readFile(filepath.Join(home, ".local", "state", "cloudkit", "sessions", "4242.pending.zsh"))
	if !strings.HasSuffix(string(code), "unset AWS_PROFILE\n") {
		t.Errorf("pending file lacks the unset line:\n%s", code)
	}
}

func TestLoadOfACorruptFileNamesTheFile(t *testing.T) {
	t.Parallel()
	s, home := store(t, map[string]string{"CK_SHELL_PID": "4242", "CK_SHELL": "zsh"})
	dir := filepath.Join(home, ".local", "state", "cloudkit", "sessions")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "4242.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := s.Load(t.Context(), AWS)

	if err == nil || !strings.Contains(err.Error(), "4242.json") {
		t.Errorf("Load error = %v, want one that names 4242.json", err)
	}
}

func readFile(path string) ([]byte, error) {
	return os.ReadFile(path) //nolint:gosec // G304: the path is in a temp folder of the test
}

// livePIDs makes an Alive check that says true for these PIDs only.
func livePIDs(pids ...int) func(int) bool {
	return func(pid int) bool {
		for _, p := range pids {
			if p == pid {
				return true
			}
		}
		return false
	}
}

func pruneStore(t *testing.T, own string, alive func(int) bool) (*Store, string) {
	t.Helper()
	home := t.TempDir()
	env := map[string]string{"HOME": home, "CK_SHELL_PID": own, "CK_SHELL": "zsh"}
	s := New(Env{GOOS: "linux", Getenv: func(k string) string { return env[k] }, Alive: alive})
	return s, filepath.Join(home, ".local", "state", "cloudkit", "sessions")
}

func seed(t *testing.T, dir string, names ...string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func present(dir, name string) bool {
	_, err := os.Lstat(filepath.Join(dir, name))
	return err == nil
}

func TestSaveAndClearRemoveOnlyTheFilesOfShellsThatNoLongerRun(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		own   string // CK_SHELL_PID of the terminal that makes the call
		alive []int
		seed  []string
		clear bool // true runs Clear, false runs Save
		vars  []shellinit.Var
		gone  []string
		kept  []string
	}{
		{
			name: "Save removes the files of shells that no longer run", own: "300", alive: []int{300, 200}, vars: awsVars,
			seed: []string{"100.json", "100.pending.zsh", "100.pending.ps1", "200.json", "200.pending.bash"},
			gone: []string{"100.json", "100.pending.zsh", "100.pending.ps1"},
			kept: []string{"200.json", "200.pending.bash", "300.json", "300.pending.zsh"},
		},
		{
			name: "Save keeps the files of this shell even when the check says it is gone", own: "300", vars: awsVars,
			seed: []string{"300.json"},
			kept: []string{"300.json", "300.pending.zsh"},
		},
		{
			name: "Save leaves files that are not named by a PID", own: "300",
			seed: []string{"notes.txt", "abc.json", "100.json.bak", ".ck-123", "100.pending"},
			kept: []string{"notes.txt", "abc.json", "100.json.bak", ".ck-123", "100.pending"},
		},
		{
			name: "Clear removes the files of shells that no longer run", own: "300", alive: []int{300}, clear: true, vars: awsVars,
			seed: []string{"100.json"},
			gone: []string{"100.json"},
		},
		{
			name: "a Save with no shell PID removes nothing", own: "", vars: awsVars,
			seed: []string{"100.json"},
			kept: []string{"100.json"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s, dir := pruneStore(t, tt.own, livePIDs(tt.alive...))
			seed(t, dir, tt.seed...)

			var err error
			if tt.clear {
				_, err = s.Clear(t.Context(), AWS, tt.vars)
			} else {
				_, err = s.Save(t.Context(), awsSession, tt.vars)
			}
			if err != nil {
				t.Fatal(err)
			}

			for _, name := range tt.gone {
				if present(dir, name) {
					t.Errorf("%s is still there", name)
				}
			}
			for _, name := range tt.kept {
				if !present(dir, name) {
					t.Errorf("%s is gone", name)
				}
			}
		})
	}
}

func TestTheDefaultCheckSeesThisProcessAndNotAnInvalidPID(t *testing.T) {
	t.Parallel()
	if !processAlive(os.Getpid()) {
		t.Error("processAlive says that this process does not run")
	}
	for _, pid := range []int{0, -1} {
		if processAlive(pid) {
			t.Errorf("processAlive(%d) = true", pid)
		}
	}
}

func TestACanceledContextStopsTheCallBeforeItTouchesAFile(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	tests := []struct {
		name string
		call func(s *Store) error
	}{
		{"Load", func(s *Store) error { _, err := s.Load(ctx, AWS); return err }},
		{"Save", func(s *Store) error { _, err := s.Save(ctx, awsSession, awsVars); return err }},
		{"Clear", func(s *Store) error { _, err := s.Clear(ctx, AWS, awsVars); return err }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s, home := store(t, map[string]string{"CK_SHELL_PID": "4242", "CK_SHELL": "zsh"})

			err := tt.call(s)

			if !errors.Is(err, context.Canceled) {
				t.Errorf("error = %v, want context.Canceled", err)
			}
			if _, err := os.Stat(filepath.Join(home, ".local")); !os.IsNotExist(err) {
				t.Errorf("the call made a state folder: %v", err)
			}
		})
	}
}
