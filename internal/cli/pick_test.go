package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/app/apptest"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

// errPicked stops a command right after its pick list, so a test sees the list
// and nothing that runs after it.
var errPicked = errors.New("picked: the test stops here")

// pickEnv holds two instances in each cloud (web-1 and web-2), two ECS clusters,
// two groups, and two host entries. It records every pick list.
type pickEnv struct {
	deps   Deps
	runner *run.Fake
	ec2    *fakeEC2
	home   string

	mu       sync.Mutex
	lists    [][]string // options of each pick list
	titles   []string
	connects int    // number of AWSConnect calls
	answer   string // question of the last Answer call
	pick     int    // index that Select returns
	pickErr  error  // error that Select returns
}

const (
	pickFirstID  = "i-0123456789abcdef0"
	pickSecondID = "i-0123456789abcdef1"
)

// newPickEnv builds the env as a terminal. first and second set the state of web-1
// and web-2 in both clouds, running or stopped.
func newPickEnv(t *testing.T, first, second string) *pickEnv {
	t.Helper()
	e := &pickEnv{home: t.TempDir(), pickErr: errPicked}
	e.ec2 = &fakeEC2{Instances: []ec2types.Instance{instance("web-1", pickFirstID, first), instance("web-2", pickSecondID, second)}}
	status := map[string]string{"running": "RUNNING", "stopped": "TERMINATED"}
	e.runner = &run.Fake{Handle: func(_ context.Context, c run.Cmd) run.Result {
		args := strings.Join(c.Args, " ")
		switch {
		case strings.HasPrefix(args, "compute instances list"):
			return run.Result{Stdout: jsonList(
				instanceJSON("web-1", "1111", "us-central1-a", status[first], "10.0.0.2", "", "{}"),
				instanceJSON("web-2", "2222", "us-central1-b", status[second], "10.0.0.3", "", "{}"))}
		case strings.HasPrefix(args, "compute instance-groups managed list"):
			return run.Result{Stdout: jsonList(groupJSON("web-mig", "regional", "us-central1", 3), groupJSON("batch-mig", "zonal", "us-central1-b", 1))}
		}
		return run.Result{Stdout: "token\n"}
	}}
	e.deps = Deps{Deps: app.Deps{Runner: e.runner,
		Terminal: true,
		Now:      func() time.Time { return time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC) },
		Getenv: func(k string) string {
			switch k {
			case "HOME":
				return e.home
			case "USER":
				return "me"
			}
			return ""
		},
		Select: func(_ context.Context, title string, options []string) (int, error) {
			e.mu.Lock()
			defer e.mu.Unlock()
			e.titles = append(e.titles, title)
			e.lists = append(e.lists, slices.Clone(options))
			return e.pick, e.pickErr
		},
		Answer: func(_ context.Context, question string) (bool, error) {
			e.mu.Lock()
			defer e.mu.Unlock()
			e.answer = question
			return false, nil
		},
	},
		Clouds: withAWS(func(context.Context, aws.Target) (*aws.API, error) {
			e.mu.Lock()
			e.connects++
			e.mu.Unlock()
			return &aws.API{STS: okSTS{}, EC2: e.ec2, ECS: &fakeECS{clusters: []string{"a-cluster", "b-cluster"}}, Region: "us-east-1"}, nil
		}),
	}
	apptest.WriteHostFile(t, e.home, apptest.BothCloudsHostFile)
	return e
}

// pickCase is one command that takes an optional name. flags and pos are the flags
// and the other arguments that it needs besides the name.
type pickCase struct {
	path  []string
	flags []string
	pos   []string
	hint  string // command that the error names when there is no pick list
}

// pickCases lists every command that takes a name and shows a pick list. A new
// command with a name argument must be added here on purpose.
func pickCases() []pickCase {
	ec2List, gceList := "ck aws ec2 ls", "ck gcp gce ls"
	var out []pickCase
	for _, verb := range []string{"start", "stop", "restart", "ssh", "prepare"} {
		out = append(out, pickCase{path: []string{"aws", "ec2", verb}, hint: ec2List})
	}
	out = append(out,
		pickCase{path: []string{"aws", "ec2", "port-forward"}, flags: []string{"--remote", "80"}, hint: ec2List},
		pickCase{path: []string{"aws", "ec2", "host", "add"}, hint: ec2List},
		pickCase{path: []string{"aws", "ec2", "host", "rm"}, hint: "ck aws ec2 host ls"},
	)
	for _, verb := range []string{"start", "stop", "restart", "ssh"} {
		out = append(out, pickCase{path: []string{"gcp", "gce", verb}, hint: gceList})
	}
	out = append(out,
		pickCase{path: []string{"gcp", "gce", "port-forward"}, flags: []string{"--remote", "80"}, hint: gceList},
		pickCase{path: []string{"gcp", "gce", "host", "add"}, hint: gceList},
		pickCase{path: []string{"gcp", "gce", "host", "rm"}, hint: "ck gcp gce host ls"},
		pickCase{path: []string{"aws", "ecs", "use"}, hint: "ck aws ecs clusters"},
	)
	for _, verb := range []string{"describe", "recreate", "restart", "instances"} {
		out = append(out, pickCase{path: []string{"gcp", "mig", verb}, hint: "ck gcp mig ls"})
	}
	out = append(out, pickCase{path: []string{"gcp", "mig", "resize"}, pos: []string{"3"}, hint: "ck gcp mig ls"})
	return out
}

// nameArg matches a name argument in a Use line, such as [instance] or <group>.
// The ssh-host of tunnel does not count: it has a default.
var nameArg = regexp.MustCompile(`[\[<](instance|group|cluster|host)[\]>]`)

// TestEveryNameArgumentIsOptionalAndPicks walks the commands of ec2, gce, ecs, and
// mig. Each command with a name argument must be in pickCases, take the name as
// optional, and complete it. In a terminal it shows a pick list. With no terminal,
// or with -o json, it fails with a hint before any cloud call.
func TestEveryNameArgumentIsOptionalAndPicks(t *testing.T) {
	t.Parallel()
	root, _ := newRootCmd(Deps{Deps: app.Deps{Runner: &run.Fake{}}})
	want := map[string]pickCase{}
	for _, c := range pickCases() {
		want[strings.Join(c.path, " ")] = c
	}

	// Find every command with a name argument, and compare the set to pickCases.
	found := map[string]bool{}
	var walk func(c *cobra.Command, path []string)
	walk = func(c *cobra.Command, path []string) {
		for _, sc := range c.Commands() {
			p := append(slices.Clone(path), sc.Name())
			key := strings.Join(p, " ")
			if nameArg.MatchString(sc.Use) {
				found[key] = true
				if key == "aws ec2 proxy" {
					// proxy runs inside ssh and cannot ask a question, so its arguments stay required.
					if strings.Contains(sc.Use, "[") {
						t.Errorf("%s: Use %q has an optional argument, but proxy must never ask", key, sc.Use)
					}
					continue
				}
				if _, ok := want[key]; !ok {
					t.Errorf("%s: Use %q has a name argument, and the command is not in pickCases", key, sc.Use)
				}
			}
			walk(sc, p)
		}
	}
	for _, area := range [][]string{{"aws", "ec2"}, {"gcp", "gce"}, {"aws", "ecs"}, {"gcp", "mig"}} {
		c, _, err := root.Find(area)
		if err != nil {
			t.Fatal(err)
		}
		walk(c, area)
	}
	for key := range want {
		if !found[key] {
			t.Errorf("pickCases has %q, and the tree has no such command with a name argument", key)
		}
	}

	for _, tc := range pickCases() {
		key := strings.Join(tc.path, " ")
		// The checks run one at a time. Cobra changes the flags of a command when a
		// lookup finds it.
		cmd, _, err := root.Find(tc.path)
		if err != nil || cmd.Name() != tc.path[len(tc.path)-1] {
			t.Fatalf("no command %s: %v", key, err)
		}
		// A command with no Args function accepts any arguments.
		if cmd.Args != nil {
			if err := cmd.Args(cmd, tc.pos); err != nil {
				t.Errorf("%s accepts no name: %v", key, err)
			}
		}
		if !strings.Contains(cmd.Use, "[") {
			t.Errorf("%s: Use %q has no optional argument", key, cmd.Use)
		}
		if cmd.ValidArgsFunction == nil {
			t.Errorf("%s has no completion for its argument", key)
		}
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			args := slices.Concat(tc.path, tc.flags, tc.pos)
			t.Run("without a terminal", func(t *testing.T) {
				t.Parallel()
				e := newPickEnv(t, "running", "stopped")
				e.deps.Terminal = false
				assertNoPick(t, e, tc, args)
			})
			t.Run("with -o json", func(t *testing.T) {
				t.Parallel()
				e := newPickEnv(t, "running", "stopped")
				assertNoPick(t, e, tc, append(slices.Clone(args), "-o", "json"))
			})
			t.Run("with a terminal", func(t *testing.T) {
				t.Parallel()
				// start lists stopped instances. The other commands list running ones.
				e := newPickEnv(t, "running", "stopped")
				if tc.path[len(tc.path)-1] == "start" {
					e = newPickEnv(t, "stopped", "running")
				}
				code, _, errOut := runCLI(t, e.deps, args...)
				if code != 1 || !strings.Contains(errOut, errPicked.Error()) {
					t.Errorf("code = %d, stderr = %q; want the pick list, then the stop of the test", code, errOut)
				}
				if len(e.lists) != 1 || len(e.lists[0]) == 0 {
					t.Errorf("pick lists = %v, want one list with rows", e.lists)
				}
			})
		})
	}
}

// assertNoPick runs a command that cannot show a pick list. It checks the error,
// the hint, the exit code, and that no cloud call happened.
func assertNoPick(t *testing.T, e *pickEnv, tc pickCase, args []string) {
	t.Helper()
	code, out, errOut := runCLI(t, e.deps, args...)
	if code != 1 {
		t.Errorf("exit code = %d, want 1 for a usage error", code)
	}
	if !strings.Contains(errOut, "There is no pick list without a terminal, or with -o json") || !strings.Contains(errOut, "try: "+tc.hint+"\n") {
		t.Errorf("stderr = %q, want the error and the hint %q", errOut, tc.hint)
	}
	if out != "" || len(e.lists) != 0 || e.connects != 0 || len(e.runner.Calls()) != 0 {
		t.Errorf("stdout = %q, lists = %v, connects = %d, calls = %d; want nothing", out, e.lists, e.connects, len(e.runner.Calls()))
	}
}

func TestThePickListShowsTheNameTheIDTheStateAndTheZone(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{"ec2", []string{"aws", "ec2", "ssh"}, []string{"web-1  " + pickFirstID + "  running  us-east-1a"}},
		{"gce", []string{"gcp", "gce", "ssh"}, []string{"web-1  1111  running  us-central1-a"}},
		{"mig", []string{"gcp", "mig", "describe"}, []string{"batch-mig  zonal     us-central1-b", "web-mig    regional  us-central1"}},
		{"host rm", []string{"aws", "ec2", "host", "rm"}, []string{"ec2-sync    " + pickFirstID + "  ec2-user  sync", "ec2-tunnel  " + pickFirstID + "  tunnel    tunnel"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newPickEnv(t, "running", "stopped")

			runCLI(t, e.deps, tt.args...)

			if len(e.lists) != 1 || !slices.Equal(e.lists[0], tt.want) {
				t.Errorf("pick lists = %q, want one list %q", e.lists, tt.want)
			}
		})
	}
}

func TestThePickListHasOnlyTheInstancesThatTheCommandCanUse(t *testing.T) {
	t.Parallel()
	for _, cloud := range [][]string{{"aws", "ec2"}, {"gcp", "gce"}} {
		for _, verb := range []string{"start", "stop", "restart", "ssh", "port-forward", "host add"} {
			t.Run(strings.Join(cloud, " ")+" "+verb, func(t *testing.T) {
				t.Parallel()
				e := newPickEnv(t, "running", "stopped")
				args := append(slices.Clone(cloud), strings.Fields(verb)...)
				if verb == "port-forward" {
					args = append(args, "--remote", "80")
				}
				wantName := "web-1"
				if verb == "start" {
					wantName = "web-2"
				}

				runCLI(t, e.deps, args...)

				if len(e.lists) != 1 || len(e.lists[0]) != 1 || !strings.HasPrefix(e.lists[0][0], wantName+" ") {
					t.Errorf("pick lists = %q, want one list with only %s", e.lists, wantName)
				}
			})
		}
	}
}

func TestAnEmptyPickListFailsWithAHint(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name          string
		first, second string
		verb          string
		wantText      string
		wantHint      string
	}{
		{"start, all running", "running", "running", "start", "no stopped instance", "ck %s ls"},
		{"stop, all stopped", "stopped", "stopped", "stop", "no running instance", "ck %s start"},
		{"ssh, all stopped", "stopped", "stopped", "ssh", "no running instance", "ck %s start"},
		{"restart, all stopped", "stopped", "stopped", "restart", "no running instance", "ck %s start"},
	}
	for _, cloud := range []struct{ path []string }{{[]string{"aws", "ec2"}}, {[]string{"gcp", "gce"}}} {
		for _, tt := range tests {
			t.Run(strings.Join(cloud.path, " ")+": "+tt.name, func(t *testing.T) {
				t.Parallel()
				e := newPickEnv(t, tt.first, tt.second)

				code, _, errOut := runCLI(t, e.deps, append(slices.Clone(cloud.path), tt.verb)...)

				hint := "try: " + strings.Replace(tt.wantHint, "%s", strings.Join(cloud.path, " "), 1) + "\n"
				if code != 1 || !strings.Contains(errOut, tt.wantText) || !strings.Contains(errOut, hint) {
					t.Errorf("code = %d, stderr = %q; want 1, %q, and %q", code, errOut, tt.wantText, hint)
				}
				if len(e.lists) != 0 {
					t.Errorf("a pick list showed with no row: %v", e.lists)
				}
			})
		}
	}
}

func TestNoInstanceAtAllNamesTheListCommand(t *testing.T) {
	t.Parallel()
	e := newPickEnv(t, "running", "running")
	e.ec2.Instances = []ec2types.Instance{}

	code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "ssh")

	if code != 1 || !strings.Contains(errOut, "no instance found") || !strings.Contains(errOut, "try: ck aws ec2 ls\n") {
		t.Errorf("code = %d, stderr = %q; want 1, no instance found, and the ls hint", code, errOut)
	}
}

func TestStopAsksAfterThePickAndYesSkipsIt(t *testing.T) {
	t.Parallel()
	e := newPickEnv(t, "running", "running")
	e.pickErr = nil

	code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "stop")

	if code != 1 || !strings.Contains(errOut, "stopped: you answered no") {
		t.Errorf("code = %d, stderr = %q; want 1 and the answer of no", code, errOut)
	}
	if !strings.Contains(e.answer, "Stop web-1 ("+pickFirstID) {
		t.Errorf("question = %q, want it to name the instance that was picked", e.answer)
	}
	if len(e.ec2.Changes) != 0 {
		t.Errorf("changes = %v, want none after a no", e.ec2.Changes)
	}

	e = newPickEnv(t, "running", "running")
	e.pickErr = nil
	e.pick = 1
	code, _, errOut = runCLI(t, e.deps, "aws", "ec2", "stop", "--yes")
	if code != 0 || e.answer != "" || !slices.Equal(e.ec2.Changes, []string{"stop " + pickSecondID}) {
		t.Errorf("code = %d, question = %q, changes = %v, stderr = %q; want 0, no question, and a stop of the second instance", code, e.answer, e.ec2.Changes, errOut)
	}
}

func TestHostRmRemovesTheEntryThatIsPicked(t *testing.T) {
	t.Parallel()
	e := newPickEnv(t, "running", "running")
	e.pickErr = nil
	e.pick = 1 // ec2-tunnel is second

	code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "host", "rm", "--yes")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	text, err := os.ReadFile(filepath.Join(e.home, ".config", "cloudkit", "ssh_config"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(text), "Host ec2-tunnel") || !strings.Contains(string(text), "Host ec2-sync") || !strings.Contains(string(text), "Host gce-sync") {
		t.Errorf("file =\n%s\nwant only ec2-tunnel gone", text)
	}
}

func TestHostRmWithNoEntryFailsWithAHint(t *testing.T) {
	t.Parallel()
	e := newPickEnv(t, "running", "running")
	apptest.WriteHostFile(t, e.home, "")

	code, _, errOut := runCLI(t, e.deps, "gcp", "gce", "host", "rm")

	if code != 1 || !strings.Contains(errOut, "no host entry found") || !strings.Contains(errOut, "try: ck gcp gce host add\n") {
		t.Errorf("code = %d, stderr = %q; want 1 and the add hint", code, errOut)
	}
}

func TestECSUseSavesTheClusterThatIsPicked(t *testing.T) {
	t.Parallel()
	e := newPickEnv(t, "running", "running")
	e.pickErr = nil
	e.pick = 1

	code, out, errOut := runCLI(t, e.deps, "aws", "ecs", "use", "-o", "json")
	if code != 1 || !strings.Contains(errOut, "pick list") {
		t.Fatalf("with -o json: code = %d, stdout = %q, stderr = %q; want the error", code, out, errOut)
	}

	code, _, errOut = runCLI(t, e.deps, "aws", "ecs", "use")
	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	path, err := aws.ECSContextFile(e.deps.Getenv, "default")
	if err != nil {
		t.Fatal(err)
	}
	saved, err := aws.LoadECSContext(path)
	if err != nil || saved.Cluster != "b-cluster" {
		t.Errorf("saved = %+v, %v; want the cluster b-cluster", saved, err)
	}
}

func TestMIGResizeTakesTheSizeAloneAndPicksTheGroup(t *testing.T) {
	t.Parallel()
	e := newPickEnv(t, "running", "running")
	e.pickErr = nil
	e.pick = 1 // web-mig sorts after batch-mig

	code, _, errOut := runCLI(t, e.deps, "gcp", "mig", "resize", "5", "--yes")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	var resized string
	for _, c := range e.runner.Calls() {
		if args := strings.Join(c.Args, " "); strings.Contains(args, "resize") {
			resized = args
		}
	}
	if !strings.Contains(resized, "web-mig") || !strings.Contains(resized, "--size 5") {
		t.Errorf("resize call = %q, want web-mig and --size 5", resized)
	}
}

func TestProxyKeepsItsArgumentsRequired(t *testing.T) {
	t.Parallel()
	e := newPickEnv(t, "running", "running")

	code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "proxy")

	if code != 1 || !strings.Contains(errOut, "accepts 2 arg") || len(e.lists) != 0 {
		t.Errorf("code = %d, stderr = %q, lists = %v; want a usage error and no pick list", code, errOut, e.lists)
	}
}
