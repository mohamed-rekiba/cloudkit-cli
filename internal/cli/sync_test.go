package cli

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/app/apptest"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshrun"
)

const (
	awsSyncEntry = "user ec2-user\nhostname i-0123456789abcdef0\nidentityfile ~/.ssh/k\n" +
		"proxycommand sh -c \"aws ssm start-session --target %h --region us-east-1 --profile my-profile\"\n"
	gcpSyncEntry = "user my-user\nhostname my-instance\nidentityfile ~/.ssh/k\n" +
		"proxycommand gcloud compute start-iap-tunnel %h 22 --listen-on-stdin --project my-project --zone us-central1-a\n"
	plainEntry = "user me\nhostname 203.0.113.7\nidentityfile ~/.ssh/k\nproxycommand nc %h %p\n"

	sshOpt = "ssh -o ServerAliveInterval=10 -o ServerAliveCountMax=3 -o ConnectTimeout=20"
)

// syncWorld fakes ssh, rsync, gcloud, and AWS for ck sync. A host named ec2-* is an
// AWS entry, gce-* is a GCP entry, and plain-* belongs to no cloud.
type syncWorld struct {
	t     *testing.T
	deps  Deps
	r     *run.Fake
	cache string // XDG_CACHE_HOME of the run
	tmp   string // TMPDIR of the run, where the lock files go

	mu        sync.Mutex
	rsyncCode func(call int) int
	rsyncs    int
}

func newSyncWorld(t *testing.T) *syncWorld {
	t.Helper()
	w := &syncWorld{t: t, cache: t.TempDir(), tmp: t.TempDir()}
	w.r = &run.Fake{Handle: w.handle}
	w.deps = Deps{Deps: app.Deps{Runner: w.r,
		Getenv: func(k string) string {
			switch k {
			case "TMPDIR":
				return w.tmp
			case "XDG_CACHE_HOME":
				return w.cache
			}
			return ""
		},
	},
		Clouds: withAWS(func(context.Context, aws.Target) (*aws.API, error) {
			return &aws.API{STS: okSTS{}, EC2: &fakeEC2{}}, nil
		}),
	}
	return w
}

func (w *syncWorld) handle(_ context.Context, c run.Cmd) run.Result {
	switch {
	case c.Name == "ssh" && len(c.Args) == 2 && c.Args[0] == "-G":
		alias := c.Args[1]
		switch {
		case strings.HasPrefix(alias, "ec2-"):
			return run.Result{Stdout: "host " + alias + "\n" + awsSyncEntry}
		case strings.HasPrefix(alias, "gce-"):
			return run.Result{Stdout: "host " + alias + "\n" + gcpSyncEntry}
		case strings.HasPrefix(alias, "plain-"):
			return run.Result{Stdout: "host " + alias + "\n" + plainEntry}
		}
		return run.Result{Stdout: "host " + alias + "\nhostname " + alias + "\n"}
	case c.Name == "rsync":
		w.mu.Lock()
		defer w.mu.Unlock()
		w.rsyncs++
		if w.rsyncCode != nil {
			return run.Result{Code: w.rsyncCode(w.rsyncs)}
		}
	}
	return run.Result{}
}

func (w *syncWorld) run(args ...string) (int, string) {
	w.t.Helper()
	code, _, errOut := runCLI(w.t, w.deps, args...)
	return code, errOut
}

// rsyncs returns the arguments of each rsync call, in call order.
func (w *syncWorld) rsyncArgs() [][]string {
	var out [][]string
	for _, c := range w.r.Calls() {
		if c.Name == "rsync" {
			out = append(out, c.Args)
		}
	}
	return out
}

func (w *syncWorld) count(prefix string) int { return len(callsStarting(w.r, prefix)) }

func TestSyncBetweenTwoInstancesOfEveryPairOfClouds(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, from, to string
		gcloudChecks   int
	}{
		{"aws to aws", "ec2-a", "ec2-b", 0},
		{"gcp to gcp", "gce-a", "gce-b", 2},
		{"aws to gcp", "ec2-a", "gce-b", 1},
		{"gcp to aws", "gce-a", "ec2-b", 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newSyncWorld(t)

			code, errOut := w.run("sync", tt.from+":/srv/app", tt.to+":/srv/app")

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			relay := filepath.Join(w.cache, "cloudkit", "relay", tt.from+"-"+srvAppSum) + "/"
			want := [][]string{
				{"-az", "--partial", "-e", sshOpt, tt.from + ":/srv/app/", relay},
				{"-az", "--partial", "-e", sshOpt, relay, tt.to + ":/srv/app/"},
			}
			got := w.rsyncArgs()
			if len(got) != 2 || !slices.EqualFunc(got, want, slices.Equal[[]string]) {
				t.Errorf("rsync calls:\n got %q\nwant %q", got, want)
			}
			if n := w.count("gcloud auth print-access-token"); n != tt.gcloudChecks {
				t.Errorf("gcloud credential checks = %d, want %d: each side checks the credentials of its own cloud", n, tt.gcloudChecks)
			}
			if st, err := os.Stat(relay); err != nil || !st.IsDir() {
				t.Errorf("the relay folder %s is missing after the run: %v", relay, err)
			}
		})
	}
}

func TestSyncBetweenTwoInstancesKeepsTheRelayFolderForTheNextRun(t *testing.T) {
	t.Parallel()
	w := newSyncWorld(t)
	relay := filepath.Join(w.cache, "cloudkit", "relay", "ec2-a-"+srvAppSum)
	if code, errOut := w.run("sync", "ec2-a:/srv/app", "gce-b:/srv/app"); code != 0 {
		t.Fatalf("first run: code = %d\n%s", code, errOut)
	}
	marker := filepath.Join(relay, "cached-file")
	if err := os.WriteFile(marker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	if code, errOut := w.run("sync", "ec2-a:/srv/app", "gce-b:/srv/app"); code != 0 {
		t.Fatalf("second run: code = %d\n%s", code, errOut)
	}

	if _, err := os.Stat(marker); err != nil {
		t.Errorf("the second run removed the relay folder content: %v", err)
	}
	if got := w.rsyncArgs(); len(got) != 4 {
		t.Errorf("rsync calls = %d, want 2 for each run", len(got))
	}
}

func TestSyncBetweenTwoInstancesFindsTheCacheFolderLikeTheUpdateNotice(t *testing.T) {
	t.Parallel()
	w := newSyncWorld(t)
	home := t.TempDir()
	w.deps.Getenv = func(k string) string {
		switch k {
		case "TMPDIR":
			return w.tmp
		case "HOME":
			return home
		}
		return ""
	}

	code, errOut := w.run("sync", "ec2-a:/d", "ec2-b:/d")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(home, ".cache", "cloudkit", "relay", "ec2-a-4823e769dbaf")); err != nil { // 4823e769dbaf is the start of the SHA-256 of "/d"
		t.Errorf("no relay folder under ~/.cache/cloudkit: %v", err)
	}
}

func TestSyncBetweenTwoInstancesWithNoCacheFolderFailsBeforeRsync(t *testing.T) {
	t.Parallel()
	w := newSyncWorld(t)
	w.deps.Getenv = func(k string) string {
		if k == "TMPDIR" {
			return w.tmp
		}
		return ""
	}

	code, errOut := w.run("sync", "ec2-a:/d", "ec2-b:/d")

	if code != 1 || !strings.Contains(errOut, "no cache folder") {
		t.Errorf("code = %d, stderr = %q", code, errOut)
	}
	if w.count("rsync") != 0 {
		t.Error("rsync ran with no cache folder")
	}
}

func TestSyncBetweenTwoInstancesAppliesTheFlagsToBothPasses(t *testing.T) {
	t.Parallel()
	w := newSyncWorld(t)

	code, errOut := w.run("sync", "--delete", "--dry-run", "--exclude", "node_modules", "--exclude=.git", "ec2-a:/srv/app", "gce-b:/srv/app")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	got := w.rsyncArgs()
	if len(got) != 2 {
		t.Fatalf("rsync calls = %d, want 2", len(got))
	}
	for i, args := range got {
		line := strings.Join(args, " ")
		for _, want := range []string{"--exclude node_modules --exclude .git", "--delete", "--dry-run"} {
			if !strings.Contains(line, want) {
				t.Errorf("pass %d: rsync %q does not contain %q", i+1, line, want)
			}
		}
	}
}

func TestSyncBetweenTwoInstancesNeverCopiesWithoutTheFlag(t *testing.T) {
	t.Parallel()
	w := newSyncWorld(t)

	if code, errOut := w.run("sync", "ec2-a:/srv/app", "gce-b:/srv/app"); code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}

	for i, args := range w.rsyncArgs() {
		for _, flag := range []string{"--delete", "--dry-run"} {
			if slices.Contains(args, flag) {
				t.Errorf("pass %d has %s without the flag", i+1, flag)
			}
		}
	}
}

func TestSyncBetweenTwoInstancesTreatsPathsAsFolderContents(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, src, dst, wantFrom, wantTo string
	}{
		{"no trailing slash", "ec2-a:/srv/app", "ec2-b:/srv/app", "ec2-a:/srv/app/", "ec2-b:/srv/app/"},
		{"a trailing slash stays one slash", "ec2-a:/srv/app/", "ec2-b:/srv/app/", "ec2-a:/srv/app/", "ec2-b:/srv/app/"},
		{"an empty path is the home folder", "ec2-a:", "ec2-b:", "ec2-a:./", "ec2-b:./"},
		{"the root folder", "ec2-a:/", "ec2-b:/", "ec2-a:/", "ec2-b:/"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newSyncWorld(t)

			if code, errOut := w.run("sync", tt.src, tt.dst); code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}

			got := w.rsyncArgs()
			if len(got) != 2 {
				t.Fatalf("rsync calls = %d, want 2", len(got))
			}
			if from := got[0][len(got[0])-2]; from != tt.wantFrom {
				t.Errorf("pass 1 source = %q, want %q", from, tt.wantFrom)
			}
			if to := got[1][len(got[1])-1]; to != tt.wantTo {
				t.Errorf("pass 2 destination = %q, want %q", to, tt.wantTo)
			}
		})
	}
}

func TestSyncBetweenTwoInstancesStopsAfterAFailedFirstPass(t *testing.T) {
	t.Parallel()
	w := newSyncWorld(t)
	w.rsyncCode = func(int) int { return 23 }

	code, _ := w.run("sync", "ec2-a:/d", "ec2-b:/d")

	if code != 23 {
		t.Errorf("code = %d, want the exit code of rsync, 23", code)
	}
	if got := w.rsyncArgs(); len(got) != 1 {
		t.Errorf("rsync calls = %d, want 1: pass 2 must not run after pass 1 failed", len(got))
	}
}

func TestSyncBetweenTwoInstancesWithWatchFailsBeforeAnyConnection(t *testing.T) {
	t.Parallel()
	for _, cmd := range [][]string{{"sync"}, {"aws", "ec2", "sync"}, {"gcp", "gce", "sync"}} {
		t.Run(strings.Join(cmd, " "), func(t *testing.T) {
			t.Parallel()
			w := newSyncWorld(t)
			from, to := "ec2-a:/d", "ec2-b:/d"
			if cmd[0] == "gcp" {
				from, to = "gce-a:/d", "gce-b:/d"
			}

			code, errOut := w.run(append(cmd, "--watch", from, to)...)

			if code != 1 || !strings.Contains(errOut, "--watch does not work between two instances") {
				t.Errorf("code = %d, stderr = %q", code, errOut)
			}
			if n := len(w.r.Calls()); n != 0 {
				t.Errorf("%d tool calls before the --watch error, want none", n)
			}
		})
	}
}

func TestSyncWithAnEntryOfNoKnownCloudFailsWithTheEntryAndAHint(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		args  []string
		alias string
	}{
		{"as the source", []string{"plain-a:/d", "ec2-b:/d"}, "plain-a"},
		{"as the destination", []string{"gce-a:/d", "plain-b:/d"}, "plain-b"},
		{"with a local path", []string{"./", "plain-b:/d"}, "plain-b"},
		{"with no entry at all", []string{"nohost:/d", "ec2-b:/d"}, "nohost"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newSyncWorld(t)

			code, errOut := w.run(append([]string{"sync"}, tt.args...)...)

			if code != 1 {
				t.Errorf("code = %d, want 1", code)
			}
			for _, want := range []string{"no known cloud", `"` + tt.alias + `"`, "ck doctor --host " + tt.alias} {
				if !strings.Contains(errOut, want) {
					t.Errorf("stderr = %q, want it to contain %q", errOut, want)
				}
			}
			if w.count("rsync") != 0 {
				t.Error("rsync ran for an entry of no known cloud")
			}
		})
	}
}

func TestSyncWithOneRemotePathWorksForEachCloud(t *testing.T) {
	t.Parallel()
	for _, host := range []string{"ec2-a", "gce-a"} {
		t.Run(host, func(t *testing.T) {
			t.Parallel()
			w := newSyncWorld(t)
			src := apptest.LocalDir(t)

			code, errOut := w.run("sync", src, host+":/data")

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			got := w.rsyncArgs()
			want := []string{"-az", "--partial", "-e", sshOpt, src, host + ":/data"}
			if len(got) != 1 || !slices.Equal(got[0], want) {
				t.Errorf("rsync calls = %q, want [%q]", got, want)
			}
		})
	}
}

func TestSyncWithTwoLocalPathsFails(t *testing.T) {
	t.Parallel()
	w := newSyncWorld(t)

	code, errOut := w.run("sync", "./a", "./b")

	if code != 1 || !strings.Contains(errOut, "both local") {
		t.Errorf("code = %d, stderr = %q", code, errOut)
	}
}

func TestSyncWithTheSameEntryOnBothSidesFails(t *testing.T) {
	t.Parallel()
	w := newSyncWorld(t)

	code, errOut := w.run("sync", "ec2-a:/one", "ec2-a:/two")

	if code != 1 || !strings.Contains(errOut, `the SSH host entry "ec2-a"`) || !strings.Contains(errOut, "two different entries") {
		t.Errorf("code = %d, stderr = %q", code, errOut)
	}
	if w.count("rsync") != 0 {
		t.Error("rsync ran with one entry on both sides")
	}
}

func TestEC2SyncTakesTwoEC2EntriesAndRefusesAGCEEntry(t *testing.T) {
	t.Parallel()
	wantSyncOfOneCloud(t, []string{"aws", "ec2", "sync"}, "ec2", "gce", "aws ssm start-session", "GCE")
}

func TestGCESyncTakesTwoGCEEntriesAndRefusesAnEC2Entry(t *testing.T) {
	t.Parallel()
	wantSyncOfOneCloud(t, []string{"gcp", "gce", "sync"}, "gce", "ec2", "start-iap-tunnel", "EC2")
}

// wantSyncOfOneCloud checks that sync takes two entries of its own cloud, and
// refuses an entry of the other cloud, or a local folder with one, in either place.
// own and other are prefixes of entry names. fix is text that the error must hold.
// name is the other cloud, for the messages.
func wantSyncOfOneCloud(t *testing.T, command []string, own, other, fix, name string) {
	t.Helper()
	w := newSyncWorld(t)
	if code, errOut := w.run(append(append([]string{}, command...), own+"-a:/d", own+"-b:/d")...); code != 0 || w.count("rsync") != 2 {
		t.Fatalf("two entries of %s: code = %d, rsync calls = %d\n%s", own, code, w.count("rsync"), errOut)
	}

	for _, args := range [][]string{
		{own + "-a:/d", other + "-b:/d"},
		{other + "-a:/d", own + "-b:/d"},
		{".", other + "-b:/d"}, // "." is a local folder on every OS, where "/tmp" is not on Windows
	} {
		w := newSyncWorld(t)

		code, errOut := w.run(append(append([]string{}, command...), args...)...)

		if code != 1 || !strings.Contains(errOut, other+"-") || !strings.Contains(errOut, fix) {
			t.Errorf("%v: code = %d, stderr = %q; want the %s entry refused", args, code, errOut, name)
		}
		if w.count("rsync") != 0 {
			t.Errorf("%v: rsync ran for a %s entry", args, name)
		}
	}
}

func TestSyncBetweenTwoInstancesTakesBothLocksInTheOrderOfTheNames(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"ec2-a:/d", "ec2-b:/d"}, {"ec2-b:/d", "ec2-a:/d"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			w := newSyncWorld(t)
			// Another run holds both locks. The error must name the first entry, whatever the
			// order of the arguments.
			for _, alias := range []string{"ec2-a", "ec2-b"} {
				held, err := sshrun.Acquire(filepath.Join(w.tmp, sshrun.SyncLock(alias, "/d")))
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = held.Release() }()
			}

			code, errOut := w.run(append([]string{"sync"}, args...)...)

			if code != 1 || !strings.Contains(errOut, "'ec2-a:/d' is already running") {
				t.Errorf("code = %d, stderr = %q; want the lock of ec2-a named first", code, errOut)
			}
			if w.count("rsync") != 0 {
				t.Error("rsync ran with a held lock")
			}
		})
	}
}

func TestSyncBetweenTwoInstancesFailsOnAHeldLockAndReleasesTheOther(t *testing.T) {
	t.Parallel()
	w := newSyncWorld(t)
	held, err := sshrun.Acquire(filepath.Join(w.tmp, sshrun.SyncLock("ec2-b", "/d")))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Release() }()

	code, errOut := w.run("sync", "ec2-a:/d", "ec2-b:/d")

	if code != 1 || !strings.Contains(errOut, "'ec2-b:/d' is already running") {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	if w.count("rsync") != 0 {
		t.Error("rsync ran with a held lock")
	}
	// The lock of ec2-a, taken first, must be released.
	again, err := sshrun.Acquire(filepath.Join(w.tmp, sshrun.SyncLock("ec2-a", "/d")))
	if err != nil {
		t.Errorf("the lock of ec2-a stayed held after the failed run: %v", err)
	} else {
		_ = again.Release()
	}
}

func TestSyncBetweenTwoInstancesReleasesBothLocksAfterTheRun(t *testing.T) {
	t.Parallel()
	w := newSyncWorld(t)

	if code, errOut := w.run("sync", "ec2-a:/d", "gce-b:/d"); code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}

	entries, err := os.ReadDir(w.tmp)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "cloudkit-sync-") {
			t.Errorf("lock file %s stays after the run", e.Name())
		}
	}
}

// srvAppSum is the first 6 bytes of the SHA-256 of "/srv/app" in hex, made with
// shasum outside ck.
const srvAppSum = "dae668e4084f"

func TestSyncBetweenTwoInstancesUsesOneRelayFolderForEachSourcePath(t *testing.T) {
	t.Parallel()
	w := newSyncWorld(t)
	for _, args := range [][]string{
		{"sync", "ec2-a:/srv/app", "gce-b:/srv/app"},
		{"sync", "ec2-a:/srv/other", "gce-b:/srv/app"},
		{"sync", "ec2-a:/srv/app/", "gce-b:/srv/elsewhere"},
	} {
		if code, errOut := w.run(args...); code != 0 {
			t.Fatalf("%v: code = %d\n%s", args, code, errOut)
		}
	}
	got := w.rsyncArgs()
	if len(got) != 6 {
		t.Fatalf("rsync calls = %d, want 6", len(got))
	}
	relay := func(sum string) string { return filepath.Join(w.cache, "cloudkit", "relay", "ec2-a-"+sum) + "/" }
	// Each run makes two rsync calls. The first call ends with the relay folder.
	for i, want := range []string{relay(srvAppSum), relay("1c8a91610064"), relay(srvAppSum)} {
		if dst := got[2*i][len(got[2*i])-1]; dst != want {
			t.Errorf("run %d: relay folder = %s, want %s", i+1, dst, want)
		}
	}
}

func TestSyncBetweenTwoHostsDrawsOneRail(t *testing.T) {
	t.Parallel()
	w := newSyncWorld(t)
	w.deps.Deps = apptest.RailDeps(w.deps.Deps, 100)

	code, errOut := w.run("sync", "ec2-a:/srv/app", "gce-b:/srv/app")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	plain := ansi.Strip(errOut)
	for _, want := range []string{"AWS  ec2-a  Checked the credentials", "GCP  gce-b  Checked the credentials", "Copied the relay folder to gce-b:/srv/app"} {
		if !strings.Contains(plain, want) {
			t.Errorf("missing %q:\n%s", want, plain)
		}
	}
	if !strings.Contains(plain, "╭") || !strings.Contains(plain, "╰") {
		t.Errorf("the rail is not open and closed:\n%s", plain)
	}
	if n := strings.Count(plain, "╭"); n != 1 {
		t.Errorf("rails opened = %d, want 1:\n%s", n, plain)
	}
}
