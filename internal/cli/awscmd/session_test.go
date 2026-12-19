package awscmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	sdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sts"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

// Config text for the tests. dev-admin and dev-readonly assume a role through dev-sso.
const (
	cfgDevSSO = `[profile dev-sso]
sso_session = corp
sso_account_id = 111111111111
sso_role_name = Admin
region = us-east-1
[sso-session corp]
sso_start_url = https://example.awsapps.com/start
sso_region = us-east-1
`
	cfgProdSSO = `[profile prod-sso]
sso_session = corp
sso_account_id = 333333333333
sso_role_name = Admin
region = eu-west-1
`
	cfgAdminRole = `[profile dev-admin]
role_arn = arn:aws:iam::222222222222:role/Admin
source_profile = dev-sso
region = us-west-2
`
	cfgReadRole = `[profile dev-readonly]
role_arn = arn:aws:iam::222222222222:role/ReadOnly
source_profile = dev-sso
`
	cfgKeys    = "[profile static-keys]\naws_access_key_id = AKIAEXAMPLE\nregion = ap-south-1\n"
	cfgProcess = "[profile from-process]\ncredential_process = /usr/local/bin/my-creds\n"
)

// world is the fake AWS account, terminal, and runner of one test.
type world struct {
	t    *testing.T
	mu   sync.Mutex
	deps Deps
	r    *run.Fake
	env  map[string]string

	expired    bool            // all profiles fail until the fake aws sso login runs
	broken     map[string]bool // these profiles fail even after a login
	loginFails bool
	expires    time.Time // zero means the credentials do not expire
	expiryErr  error
	accounts   map[string]string // the account id of each profile; the default is 111111111111

	titles  []string
	options [][]string
	pick    []int // the option that each pick list gets, in order
	now     time.Time
}

func newWorld(t *testing.T, config ...string) *world {
	t.Helper()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config")
	if err := os.WriteFile(cfgPath, []byte(strings.Join(config, "")), 0o600); err != nil {
		t.Fatal(err)
	}
	w := &world{
		t:        t,
		env:      map[string]string{"AWS_CONFIG_FILE": cfgPath, "AWS_SHARED_CREDENTIALS_FILE": filepath.Join(dir, "none")},
		broken:   map[string]bool{},
		accounts: map[string]string{"dev-admin": "222222222222", "dev-readonly": "222222222222"},
		now:      time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC),
	}
	w.r = &run.Fake{Handle: func(_ context.Context, c run.Cmd) run.Result {
		if c.Name == "aws" && len(c.Args) > 1 && c.Args[0] == "sso" && c.Args[1] == "login" {
			if w.loginFails {
				return run.Result{Code: 1}
			}
			w.mu.Lock()
			w.expired = false
			w.mu.Unlock()
		}
		return run.Result{}
	}}
	w.deps = Deps{Deps: app.Deps{Runner: w.r,
		// The PIDs are made up and all count as alive, so a save never removes the file of another terminal.
		Alive:    func(int) bool { return true },
		Terminal: true,
		Now:      func() time.Time { return w.now },
		Getenv:   func(k string) string { return w.env[k] },
		Select: func(_ context.Context, title string, options []string) (int, error) {
			w.mu.Lock()
			defer w.mu.Unlock()
			w.titles = append(w.titles, title)
			w.options = append(w.options, options)
			if len(w.pick) == 0 {
				return 0, nil
			}
			i := w.pick[0]
			w.pick = w.pick[1:]
			return i, nil
		},
	},
		AWSConnect: func(_ context.Context, tg aws.Target) (*aws.API, error) {
			return &aws.API{Region: tg.Region, STS: profileSTS{w, tg.Profile}, Credentials: w}, nil
		},
	}
	return w
}

// Retrieve lets world act as the credentials source of the SDK. It fails with
// expiryErr when a test sets that field.
func (w *world) Retrieve(context.Context) (sdk.Credentials, error) {
	if w.expiryErr != nil {
		return sdk.Credentials{}, w.expiryErr
	}
	return sdk.Credentials{CanExpire: !w.expires.IsZero(), Expires: w.expires}, nil
}

type profileSTS struct {
	w       *world
	profile string
}

func (p profileSTS) GetCallerIdentity(context.Context, *sts.GetCallerIdentityInput, ...func(*sts.Options)) (*sts.GetCallerIdentityOutput, error) {
	p.w.mu.Lock()
	defer p.w.mu.Unlock()
	if p.w.expired || p.w.broken[p.profile] {
		return nil, errors.New("the credentials are not valid")
	}
	account := p.w.accounts[p.profile]
	if account == "" {
		account = "111111111111"
	}
	return &sts.GetCallerIdentityOutput{
		Account: sdk.String(account),
		Arn:     sdk.String("arn:aws:sts::" + account + ":assumed-role/Admin/me"),
		UserId:  sdk.String("AROAEXAMPLE:me"),
	}, nil
}

func (w *world) run(args ...string) (int, string, string) {
	w.t.Helper()
	return runCLI(w.t, w.deps, args...)
}

func (w *world) logins() []string { return callsStarting(w.r, "aws sso login") }

func TestSessionWithOneSSOProfilePicksItAndShowsTheTable(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO, cfgKeys)

	code, out, errOut := w.run("aws", "session")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if len(w.titles) != 0 {
		t.Errorf("a list showed for one SSO profile: %v", w.titles)
	}
	if !strings.Contains(errOut, "Using the only SSO profile: dev-sso") {
		t.Errorf("stderr = %q, want the note about the only profile", errOut)
	}
	for key, want := range map[string]string{
		"Account": "1111-1111-1111", "Profile": "dev-sso", "Region": "us-east-1",
		"Identity ARN": "arn:aws:sts::111111111111:assumed-role/Admin/me", "User ID": "AROAEXAMPLE:me",
	} {
		if got := tableValue(out, key); got != want {
			t.Errorf("%s = %q, want %q\n%s", key, got, want, out)
		}
	}
	if !strings.HasPrefix(out, "INFO") || !strings.Contains(out, "VALUE") {
		t.Errorf("table has no INFO/VALUE header:\n%s", out)
	}
	if strings.Contains(out, "export ") {
		t.Errorf("stdout has export lines without --export:\n%s", out)
	}
	if !strings.Contains(errOut, `The shell is unchanged`) || !strings.Contains(errOut, app.ShellInstallHint) {
		t.Errorf("stderr = %q, want the note that the shell is unchanged and how to load the functions", errOut)
	}
	if len(w.logins()) != 0 {
		t.Errorf("valid credentials ran %v", w.logins())
	}
}

func TestSessionWithNoSSOProfileNamesTheConfigFile(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgKeys)

	code, _, errOut := w.run("aws", "session")

	if code != 1 || !strings.Contains(errOut, w.env["AWS_CONFIG_FILE"]) || !strings.Contains(errOut, "aws configure sso") {
		t.Errorf("code = %d, stderr = %q; want 1, the config path, and aws configure sso", code, errOut)
	}
}

func TestSessionListsTheSSOProfilesWithAccountAndRegion(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO, cfgProdSSO, cfgKeys)
	w.pick = []int{1}

	code, out, errOut := w.run("aws", "session")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if len(w.options) != 1 || len(w.options[0]) != 2 {
		t.Fatalf("lists = %v, want one list of the two SSO profiles", w.options)
	}
	for i, want := range [][]string{{"dev-sso", "1111-1111-1111", "us-east-1"}, {"prod-sso", "3333-3333-3333", "eu-west-1"}} {
		for _, part := range want {
			if !strings.Contains(w.options[0][i], part) {
				t.Errorf("option %d = %q, want %q in it", i, w.options[0][i], part)
			}
		}
	}
	if got := tableValue(out, "Profile"); got != "prod-sso" {
		t.Errorf("Profile = %q, want the second choice", got)
	}
	if got := tableValue(out, "Region"); got != "eu-west-1" {
		t.Errorf("Region = %q", got)
	}
}

func TestSessionWithTwoChoicesAndNoTerminalFails(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO, cfgProdSSO)
	w.deps.Terminal = false

	code, out, errOut := w.run("aws", "session")

	if code != 1 || !strings.Contains(errOut, "dev-sso") || !strings.Contains(errOut, "prod-sso") {
		t.Errorf("code = %d, stderr = %q; want 1 and the choices named", code, errOut)
	}
	if out != "" || len(w.logins()) != 0 {
		t.Errorf("a command with no choice made output %q and ran %v", out, w.logins())
	}
}

func TestSessionTakesTheProfileFromTheArgumentThenTheFlag(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"the argument", []string{"aws", "session", "prod-sso"}, "prod-sso"},
		{"the flag", []string{"aws", "session", "--profile", "prod-sso"}, "prod-sso"},
		{"the argument wins", []string{"aws", "session", "dev-sso", "--profile", "prod-sso"}, "dev-sso"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, cfgDevSSO, cfgProdSSO)

			code, out, errOut := w.run(tt.args...)

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			if len(w.titles) != 0 {
				t.Errorf("a list showed for a named profile: %v", w.titles)
			}
			if got := tableValue(out, "Profile"); got != tt.want {
				t.Errorf("Profile = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSessionWithAnUnknownProfileFails(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO)

	code, _, errOut := w.run("aws", "session", "no-such-profile")

	if code != 1 || !strings.Contains(errOut, `no profile "no-such-profile"`) {
		t.Errorf("code = %d, stderr = %q", code, errOut)
	}
}

func TestSwitchWorksForEveryKindOfProfile(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, profile, region string
	}{
		{"sso", "dev-sso", "us-east-1"},
		{"keys", "static-keys", "ap-south-1"},
		{"process", "from-process", "N/A"},
		{"role", "dev-admin", "us-west-2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, cfgDevSSO, cfgAdminRole, cfgKeys, cfgProcess)

			code, out, errOut := w.run("aws", "switch", tt.profile)

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			if got := tableValue(out, "Profile"); got != tt.profile {
				t.Errorf("Profile = %q, want %q", got, tt.profile)
			}
			if got := tableValue(out, "Region"); got != tt.region {
				t.Errorf("Region = %q, want %q", got, tt.region)
			}
		})
	}
}

func TestSwitchListsEveryProfile(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO, cfgProdSSO, cfgAdminRole, cfgKeys, cfgProcess)
	w.pick = []int{4} // index 4 is static-keys, the last of the sorted names

	code, out, errOut := w.run("aws", "switch")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if len(w.options) != 1 || len(w.options[0]) != 5 {
		t.Fatalf("lists = %v, want one list of five profiles", w.options)
	}
	if got := tableValue(out, "Profile"); got != "static-keys" {
		t.Errorf("Profile = %q, want static-keys", got)
	}
	if !strings.Contains(w.options[0][2], "(process)") || !strings.Contains(w.options[0][4], "(keys)") {
		t.Errorf("options = %v, want the kind of profile for a profile with no account", w.options[0])
	}
}

func TestSwitchDoesNotOfferTheChainedProfiles(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO, cfgAdminRole)

	code, out, errOut := w.run("aws", "switch", "dev-sso")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if len(w.titles) != 0 || tableValue(out, "Profile") != "dev-sso" {
		t.Errorf("switch asked about a chained profile: lists %v, out %s", w.titles, out)
	}
}

func TestAProfileThatIsNotSSOAndNotValidFailsWithNoLogin(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgKeys)
	w.broken["static-keys"] = true

	code, _, errOut := w.run("aws", "switch", "static-keys")

	if code != 1 || !strings.Contains(errOut, "not valid for profile 'static-keys'") {
		t.Errorf("code = %d, stderr = %q", code, errOut)
	}
	if len(w.logins()) != 0 {
		t.Errorf("ran %v for a profile with keys", w.logins())
	}
}

func TestSessionWithOneChainedProfilePicksItWithANote(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO, cfgAdminRole)

	code, out, errOut := w.run("aws", "session")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if !strings.Contains(errOut, "Found the chained profile dev-admin") {
		t.Errorf("stderr = %q, want the note about the chained profile", errOut)
	}
	for key, want := range map[string]string{"Profile": "dev-admin", "Region": "us-west-2", "Account": "2222-2222-2222"} {
		if got := tableValue(out, key); got != want {
			t.Errorf("%s = %q, want %q\n%s", key, got, want, out)
		}
	}
	if len(w.titles) != 0 {
		t.Errorf("a list showed for one chained profile: %v", w.titles)
	}
}

func TestSessionMarksTheProfileInUseInTheListOfChainedProfiles(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO, cfgAdminRole, cfgReadRole)
	w.env["AWS_PROFILE"] = "dev-readonly"

	code, _, errOut := w.run("aws", "session")

	if code != 0 || len(w.options) == 0 {
		t.Fatalf("code = %d, lists = %v\n%s", code, w.options, errOut)
	}
	// The last list holds the chained profiles. The list of SSO profiles comes before it.
	rows := w.options[len(w.options)-1]
	for _, row := range rows {
		if marked := strings.HasSuffix(row, "current"); marked != strings.HasPrefix(row, "dev-readonly") {
			t.Errorf("row %q: marked = %v, want the mark on dev-readonly only", row, marked)
		}
	}
}

func TestSessionWithTwoChainedProfilesShowsAList(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO, cfgAdminRole, cfgReadRole)
	w.pick = []int{1}

	code, out, errOut := w.run("aws", "session")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if len(w.titles) != 1 || w.titles[0] != "Pick a chained profile of dev-sso" {
		t.Fatalf("lists = %v, want the list of chained profiles", w.titles)
	}
	if !strings.Contains(w.options[0][0], "dev-admin") || !strings.Contains(w.options[0][0], "arn:aws:iam::222222222222:role/Admin") || !strings.Contains(w.options[0][1], "dev-readonly") {
		t.Errorf("options = %v, want each name and the role ARN", w.options[0])
	}
	if got := tableValue(out, "Profile"); got != "dev-readonly" {
		t.Errorf("Profile = %q, want dev-readonly", got)
	}
	// dev-readonly sets no region, so the region comes from the base profile.
	if got := tableValue(out, "Region"); got != "us-east-1" {
		t.Errorf("Region = %q, want the region of the base profile", got)
	}
}

func TestSessionWithTwoChainedProfilesAndNoTerminalFails(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO, cfgAdminRole, cfgReadRole)
	w.deps.Terminal = false

	code, out, errOut := w.run("aws", "session", "dev-sso")

	if code != 1 || !strings.Contains(errOut, "dev-admin") || !strings.Contains(errOut, "dev-readonly") {
		t.Errorf("code = %d, stderr = %q; want 1 and the choices named", code, errOut)
	}
	if out != "" {
		t.Errorf("stdout = %q, want nothing", out)
	}
}

func TestSessionFallsBackToTheBaseProfileWhenTheChainedLoginFails(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO, cfgAdminRole)
	w.broken["dev-admin"] = true

	code, out, errOut := w.run("aws", "session", "--export")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if !strings.Contains(errOut, "Login with the chained profile dev-admin failed") || !strings.Contains(errOut, "Using the base profile dev-sso") {
		t.Errorf("stderr = %q, want the warning and the fallback", errOut)
	}
	if !strings.Contains(out, "export AWS_PROFILE='dev-sso'\n") || !strings.Contains(out, "export AWS_ACCOUNT_ID='111111111111'\n") {
		t.Errorf("stdout = %q, want the base profile and its account", out)
	}
	if !strings.Contains(out, "export AWS_REGION='us-east-1'\n") {
		t.Errorf("stdout = %q, want the region of the base profile", out)
	}
}

func TestSessionRunsSSOLoginWhenTheSessionHasExpired(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO, cfgAdminRole)
	w.expired = true

	code, out, errOut := w.run("aws", "session")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	// One login is enough: the chained profile reuses the login of its base profile.
	if got := w.logins(); len(got) != 1 || got[0] != "aws sso login --profile dev-sso" {
		t.Errorf("logins = %v, want one login of dev-sso", got)
	}
	for _, c := range w.r.Calls() {
		if c.Name == "aws" && !c.Foreground {
			t.Errorf("login %v does not own the terminal", c)
		}
	}
	if tableValue(out, "Profile") != "dev-admin" {
		t.Errorf("out = %s", out)
	}
}

func TestSessionStopsWhenTheSSOLoginFails(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO)
	w.expired = true
	w.loginFails = true

	code, out, errOut := w.run("aws", "session")

	if code != 1 || !strings.Contains(errOut, "aws sso login --profile dev-sso failed") {
		t.Errorf("code = %d, stderr = %q", code, errOut)
	}
	if out != "" {
		t.Errorf("stdout = %q, want nothing", out)
	}
}

func TestExpiryWarnings(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		left  time.Duration
		want  string // text expected on stderr; empty means no warning
		level string // the label of the warning, or empty for none
	}{
		{"1 hour", time.Hour, "", ""},
		{"901 seconds", 901 * time.Second, "", ""},
		{"900 seconds", 900 * time.Second, "expire in 15 minute(s)", "warn"},
		{"301 seconds", 301 * time.Second, "expire in 5 minute(s)", "warn"},
		{"300 seconds", 300 * time.Second, "expire in 5 minute(s)", "CRITICAL"},
		{"30 seconds", 30 * time.Second, "expire in 0 minute(s)", "CRITICAL"},
		{"already past", -time.Minute, "expire in 0 minute(s)", "CRITICAL"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, cfgDevSSO)
			w.expires = w.now.Add(tt.left)

			code, _, errOut := w.run("aws", "session")

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			if tt.level == "" {
				if strings.Contains(errOut, "expire in") {
					t.Errorf("stderr = %q, want no warning", errOut)
				}
				return
			}
			if !strings.Contains(errOut, tt.want) || !strings.Contains(errOut, "ck aws login dev-sso") {
				t.Errorf("stderr = %q, want %q and the login command", errOut, tt.want)
			}
			if got := strings.Contains(errOut, "CRITICAL"); got != (tt.level == "CRITICAL") {
				t.Errorf("CRITICAL in stderr = %v, want %v\n%s", got, tt.level == "CRITICAL", errOut)
			}
		})
	}
}

func TestTheTableShowsTheExpiryOnlyWhenThereIsOne(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		expires time.Duration // time left from now; zero means no expiry
		want    string        // the expected Expires value; empty means no row
	}{
		{"credentials that cannot expire show no time", 0, ""},
		{"credentials that expire show the time and the minutes left", 2 * time.Hour, "2026-12-19T11:00:00Z (in 120 min)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, cfgDevSSO)
			if tt.expires != 0 {
				w.expires = w.now.Add(tt.expires)
			}

			_, out, _ := w.run("aws", "session")

			if tt.want == "" {
				if strings.Contains(out, "Expires") {
					t.Errorf("credentials that cannot expire show a time:\n%s", out)
				}
				return
			}
			if got := tableValue(out, "Expires"); got != tt.want {
				t.Errorf("Expires = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestAnExpiryThatCannotBeReadWarnsAndGoesOn(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO)
	w.expiryErr = errors.New("token expired")

	code, out, errOut := w.run("aws", "session")

	if code != 0 || !strings.Contains(errOut, "Cannot read when the credentials expire") {
		t.Errorf("code = %d, stderr = %q", code, errOut)
	}
	if tableValue(out, "Profile") != "dev-sso" {
		t.Errorf("no table:\n%s", out)
	}
}

func TestJSONOutputHasOnlyJSONOnStdout(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO)
	w.expires = w.now.Add(4 * time.Minute)

	code, out, errOut := w.run("aws", "session", "-o", "json")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	var got struct {
		Account, Profile, Region, ARN, UserID string
		Expires                               time.Time
	}
	dec := json.NewDecoder(strings.NewReader(out))
	if err := dec.Decode(&got); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out)
	}
	if dec.More() {
		t.Errorf("stdout has more than one JSON value:\n%s", out)
	}
	var raw map[string]any
	_ = json.Unmarshal([]byte(out), &raw)
	if raw["account"] != "111111111111" || raw["profile"] != "dev-sso" || raw["region"] != "us-east-1" || raw["user_id"] != "AROAEXAMPLE:me" || raw["expires"] == nil {
		t.Errorf("JSON = %v", raw)
	}
	if !strings.Contains(errOut, "CRITICAL") {
		t.Errorf("stderr = %q, want the warning on stderr", errOut)
	}
}

func TestExportPutsOnlyShellCodeOnStdout(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO)

	code, out, errOut := w.run("aws", "session", "--export")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	want := "export AWS_PROFILE='dev-sso'\n" +
		"export AWS_DEFAULT_PROFILE='dev-sso'\n" +
		"export AWS_REGION='us-east-1'\n" +
		"export AWS_DEFAULT_REGION='us-east-1'\n" +
		"export AWS_ACCOUNT_ID='111111111111'\n"
	if out != want {
		t.Errorf("stdout =\n%s\nwant\n%s", out, want)
	}
	if tableValue(errOut, "Account") != "1111-1111-1111" {
		t.Errorf("the table is not on stderr:\n%s", errOut)
	}
	if strings.Contains(errOut, "The shell is unchanged") {
		t.Errorf("stderr = %q, want no hint when the prompt hook runs", errOut)
	}
}

func TestExportDrawsTheCardInColorWhenOnlyStderrIsATerminal(t *testing.T) {
	t.Parallel()
	// A script captures stdout with $(...), so stdout is a pipe. The card still goes
	// to stderr, which stays a terminal.
	w := newWorld(t, cfgDevSSO)
	w.deps.Color = false
	w.deps.ErrColor = true

	code, out, errOut := w.run("aws", "session", "--export")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if ansiCode.MatchString(out) {
		t.Errorf("stdout has escape codes, but the shell evaluates it:\n%q", out)
	}
	if !ansiCode.MatchString(errOut) || !strings.Contains(errOut, "╭") {
		t.Errorf("the card on stderr is not drawn in color:\n%s", errOut)
	}
}

func TestExportTakesTheRegionFromTheFlagAndQuotesTheProfile(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "[profile it's-a-test]\nsso_account_id = 111111111111\nsso_start_url = https://example.awsapps.com/start\nregion = us-east-1\n")

	code, out, errOut := w.run("aws", "switch", "it's-a-test", "--region", "eu-central-1", "--export")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	for _, want := range []string{`export AWS_PROFILE='it'\''s-a-test'` + "\n", "export AWS_REGION='eu-central-1'\n", "export AWS_DEFAULT_REGION='eu-central-1'\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, out)
		}
	}
}

func TestExportWithJSONKeepsStdoutForShellCode(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO)

	_, out, errOut := w.run("aws", "session", "--export", "-o", "json")

	if strings.Contains(out, "{") || !strings.HasPrefix(out, "export ") {
		t.Errorf("stdout = %q, want shell code only", out)
	}
	if !strings.Contains(errOut, `"profile": "dev-sso"`) {
		t.Errorf("stderr = %q, want the JSON", errOut)
	}
}

func TestExportFlagIsHidden(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO)

	_, out, _ := w.run("aws", "session", "--help")

	if strings.Contains(out, "--export") {
		t.Errorf("help shows the hidden flag:\n%s", out)
	}
}

func TestLogoutWithExportClearsTheVariables(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO)

	code, out, errOut := w.run("aws", "logout", "--export")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	want := "unset AWS_PROFILE\nunset AWS_DEFAULT_PROFILE\nunset AWS_REGION\nunset AWS_DEFAULT_REGION\nunset AWS_ACCOUNT_ID\n"
	if out != want {
		t.Errorf("stdout = %q, want %q", out, want)
	}
	if !strings.Contains(errOut, "Logged out. The AWS variables are cleared.") {
		t.Errorf("stderr = %q", errOut)
	}
}

func TestLogoutInAShellWithNoHookSaysTheShellIsUnchanged(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO)

	code, out, errOut := w.run("aws", "logout")

	if code != 0 || !strings.Contains(errOut, "The shell is unchanged") || !strings.Contains(errOut, app.ShellInstallHint) {
		t.Errorf("code = %d, stderr = %q; want 0, the note, and the way to load the hook", code, errOut)
	}
	if strings.Contains(errOut, "cleared") {
		t.Errorf("stderr = %q, want no claim that the variables are cleared", errOut)
	}
	if out != "" {
		t.Errorf("stdout = %q, want nothing", out)
	}
}

func TestLoginRunsSSOLoginForTheRootProfile(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		env  string
		want string
	}{
		{"the argument", []string{"dev-sso"}, "", "aws sso login --profile dev-sso"},
		{"the flag", []string{"--profile", "prod-sso"}, "", "aws sso login --profile prod-sso"},
		{"AWS_PROFILE", nil, "prod-sso", "aws sso login --profile prod-sso"},
		{"the argument wins over AWS_PROFILE", []string{"dev-sso"}, "prod-sso", "aws sso login --profile dev-sso"},
		{"the root of a chain", []string{"dev-admin"}, "", "aws sso login --profile dev-sso"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, cfgDevSSO, cfgProdSSO, cfgAdminRole)
			w.env["AWS_PROFILE"] = tt.env

			code, out, errOut := w.run(append([]string{"aws", "login"}, tt.args...)...)

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			calls := w.logins()
			if len(calls) != 1 || calls[0] != tt.want {
				t.Errorf("logins = %v, want %q", calls, tt.want)
			}
			for _, c := range w.r.Calls() {
				if strings.HasPrefix(c.String(), "aws sso") && !c.Foreground {
					t.Errorf("login %v does not own the terminal", c)
				}
			}
			if out != "" {
				t.Errorf("stdout = %q, want nothing", out)
			}
		})
	}
}

func TestLoginWithNoProfileShowsTheSSOList(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO, cfgProdSSO, cfgKeys)
	w.pick = []int{1}

	code, _, errOut := w.run("aws", "login")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if got := w.logins(); len(got) != 1 || got[0] != "aws sso login --profile prod-sso" {
		t.Errorf("logins = %v", got)
	}
	if len(w.options) != 1 || len(w.options[0]) != 2 {
		t.Errorf("lists = %v, want the two SSO profiles", w.options)
	}
}

func TestLoginFailures(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		setup func(w *world)
		args  []string
		want  string
	}{
		{"a profile with keys", func(*world) {}, []string{"static-keys"}, "does not use SSO"},
		{"a role on a profile with keys", func(*world) {}, []string{"keys-role"}, "does not use SSO"},
		{"an unknown profile", func(*world) {}, []string{"nope"}, `no profile "nope"`},
		{"aws is not installed", func(w *world) { w.r.Missing = []string{"aws"} }, []string{"dev-sso"}, "aws is not installed"},
		{"the login fails", func(w *world) { w.loginFails = true }, []string{"dev-sso"}, "aws sso login --profile dev-sso failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, cfgDevSSO, cfgKeys, "[profile keys-role]\nrole_arn = arn:aws:iam::222222222222:role/Admin\nsource_profile = static-keys\n")
			tt.setup(w)

			code, _, errOut := w.run(append([]string{"aws", "login"}, tt.args...)...)

			if code != 1 || !strings.Contains(errOut, tt.want) {
				t.Errorf("code = %d, stderr = %q; want 1 and %q", code, errOut, tt.want)
			}
			if tt.name != "the login fails" && len(w.logins()) != 0 {
				t.Errorf("ran %v", w.logins())
			}
		})
	}
}

// ansiCode matches an ANSI sequence that sets colors or styles.
var ansiCode = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func TestTheSessionBoxFitsTheWidthAndColorsTheTimeLeft(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		left time.Duration
		want string // the escape code that must come before the time left
	}{
		{"green over 15 minutes", 2 * time.Hour, "\x1b[32min 120 min"},
		{"yellow under 15 minutes", 10 * time.Minute, "\x1b[33min 10 min"},
		{"red when expired", -time.Minute, "\x1b[31min 0 min"},
	}
	for _, tt := range tests {
		for _, cols := range []int{60, 100, 120} {
			t.Run(fmt.Sprintf("%s at %d", tt.name, cols), func(t *testing.T) {
				t.Parallel()
				w := newWorld(t, cfgDevSSO)
				w.deps.Color, w.deps.ErrColor, w.deps.Progress = true, true, true
				w.deps.Width = func() int { return cols }
				w.expires = w.now.Add(tt.left)

				code, out, errOut := w.run("aws", "session")

				if code != 0 {
					t.Fatalf("code = %d\n%s", code, errOut)
				}
				if !strings.Contains(errOut, tt.want) {
					t.Errorf("the box lacks %q:\n%q", tt.want, errOut)
				}
				if out != "" {
					t.Errorf("stdout = %q, want nothing: a terminal sees the record once, in the box", out)
				}
				plain := ansiCode.ReplaceAllString(errOut, "")
				lines := strings.Split(strings.TrimRight(plain, "\n"), "\n")
				for _, l := range lines {
					if n := utf8.RuneCountInString(l); n > cols-1 {
						t.Errorf("line of %d columns, want at most %d: %q", n, cols-1, l)
					}
				}
				if !strings.HasPrefix(lines[0], "╭ ") || !strings.Contains(lines[0], "AWS") || !strings.Contains(lines[0], "session") {
					t.Errorf("the title line lacks the badge and the name: %q", lines[0])
				}
				if !strings.Contains(plain, "✔ Session ─") || !strings.Contains(plain, "✔ Checked the credentials  dev-sso · us-east-1") {
					t.Errorf("the screen lacks the box or the done line of the check:\n%s", plain)
				}
				if last := lines[len(lines)-1]; last != "╰" {
					t.Errorf("last line = %q, want the end of the rail", last)
				}
			})
		}
	}
}

func TestSwitchPickListMarksTheProfileInUse(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO, cfgProdSSO)
	w.env["AWS_PROFILE"] = "prod-sso"

	code, _, errOut := w.run("aws", "switch")

	if code != 0 || len(w.options) != 1 {
		t.Fatalf("code = %d, lists = %d\n%s", code, len(w.options), errOut)
	}
	for _, row := range w.options[0] {
		if marked := strings.HasSuffix(row, "current"); marked != strings.HasPrefix(row, "prod-sso") {
			t.Errorf("row %q: mark = %v, want it on prod-sso only", row, marked)
		}
	}
}

func TestExportFormatChoosesTheShellCodeOnStdout(t *testing.T) {
	t.Parallel()
	posix := "export AWS_PROFILE='dev-sso'\n" +
		"export AWS_DEFAULT_PROFILE='dev-sso'\n" +
		"export AWS_REGION='us-east-1'\n" +
		"export AWS_DEFAULT_REGION='us-east-1'\n" +
		"export AWS_ACCOUNT_ID='111111111111'\n"
	powershell := "$env:AWS_PROFILE = 'dev-sso'\n" +
		"$env:AWS_DEFAULT_PROFILE = 'dev-sso'\n" +
		"$env:AWS_REGION = 'us-east-1'\n" +
		"$env:AWS_DEFAULT_REGION = 'us-east-1'\n" +
		"$env:AWS_ACCOUNT_ID = '111111111111'\n"
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"posix is the default", []string{"aws", "session", "--export"}, posix},
		{"posix by name", []string{"aws", "session", "--export", "--export-format", "posix"}, posix},
		{"powershell", []string{"aws", "session", "--export", "--export-format", "powershell"}, powershell},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, cfgDevSSO)

			code, out, errOut := w.run(tt.args...)

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			if out != tt.want {
				t.Errorf("stdout =\n%s\nwant\n%s", out, tt.want)
			}
		})
	}
}

func TestExportFormatRejectsAnUnknownShell(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO)

	code, out, errOut := w.run("aws", "session", "--export", "--export-format", "fish")

	if code == 0 || out != "" {
		t.Errorf("code = %d, stdout = %q, want a failure with no stdout", code, out)
	}
	if !strings.Contains(errOut, "--export-format") || !strings.Contains(errOut, "use posix or powershell") {
		t.Errorf("stderr = %q, want the choices", errOut)
	}
}
