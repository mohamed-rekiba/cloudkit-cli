package aws

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const sampleConfig = `# a comment
[default]
region = eu-west-1

[profile sso-old]
sso_start_url = https://example.awsapps.com/start
sso_region = us-east-1
sso_account_id = 111111111111
sso_role_name = Admin
region = us-east-1

[profile sso-new]
sso_session = corp
sso_account_id = 222222222222
sso_role_name = ReadOnly

[sso-session corp]
sso_start_url = https://corp.awsapps.com/start
sso_region = eu-central-1

[profile keys]
aws_access_key_id = AKIAEXAMPLE

[profile proc]
credential_process = /usr/local/bin/get-creds

[profile role]
role_arn = arn:aws:iam::333333333333:role/Deploy
source_profile = sso-new
region = ap-south-1

[profile role2]
role_arn = arn:aws:iam::444444444444:role/Deep
source_profile = role

[profile loop-a]
role_arn = arn:aws:iam::1:role/A
source_profile = loop-b

[profile loop-b]
role_arn = arn:aws:iam::1:role/B
source_profile = loop-a

[profile nested]
region = us-west-2
s3 =
    max_concurrent_requests = 20
`

//nolint:gosec // G101: fake keys for a test of the file reader
const sampleCredentials = `[cred-only]
aws_access_key_id = AKIAEXAMPLE2
aws_secret_access_key = example
`

func loadSample(t *testing.T) Profiles {
	t.Helper()
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config")
	creds := filepath.Join(dir, "credentials")
	if err := os.WriteFile(cfg, []byte(sampleConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(creds, []byte(sampleCredentials), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := LoadProfiles(cfg, creds)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestProfileKinds(t *testing.T) {
	t.Parallel()
	p := loadSample(t)
	tests := []struct {
		name string
		want Kind
	}{
		{"default", KindUnknown},
		{"sso-old", KindSSO},
		{"sso-new", KindSSO},
		{"keys", KindKeys},
		{"cred-only", KindKeys},
		{"proc", KindProcess},
		{"role", KindRole},
		{"nested", KindUnknown},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, ok := p.Get(tt.name)
			if !ok {
				t.Fatalf("profile %s not found", tt.name)
			}
			if got.Kind != tt.want {
				t.Errorf("kind = %s, want %s", got.Kind, tt.want)
			}
		})
	}
}

func TestSSOSessionGivesTheStartURLAndRegion(t *testing.T) {
	t.Parallel()
	p := loadSample(t)

	got, _ := p.Get("sso-new")

	if got.SSOStartURL != "https://corp.awsapps.com/start" || got.SSORegion != "eu-central-1" {
		t.Errorf("sso-new = %+v, want the values of [sso-session corp]", got)
	}
	if got.AccountID != "222222222222" || got.RoleName != "ReadOnly" {
		t.Errorf("sso-new account = %s, role = %s", got.AccountID, got.RoleName)
	}
}

func TestNestedKeysAreSkipped(t *testing.T) {
	t.Parallel()
	p := loadSample(t)

	got, _ := p.Get("nested")

	if got.Region != "us-west-2" {
		t.Errorf("region = %q, want us-west-2", got.Region)
	}
	if _, ok := got.Values["max_concurrent_requests"]; ok {
		t.Error("an indented key leaked into the profile")
	}
}

func TestSourceProfileChain(t *testing.T) {
	t.Parallel()
	p := loadSample(t)

	chain, err := p.Chain("role2")

	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, c := range chain {
		names = append(names, c.Name)
	}
	if strings.Join(names, ",") != "role2,role,sso-new" {
		t.Errorf("chain = %v, want role2,role,sso-new", names)
	}
	root, _ := p.Root("role2")
	if root.Name != "sso-new" || root.Kind != KindSSO {
		t.Errorf("root = %+v, want the SSO profile sso-new", root)
	}
}

func TestALoopInAChainIsAnError(t *testing.T) {
	t.Parallel()
	p := loadSample(t)

	_, err := p.Chain("loop-a")

	if err == nil || !strings.Contains(err.Error(), "loop") {
		t.Errorf("err = %v, want a loop error", err)
	}
}

func TestAChainToAMissingProfileIsAnError(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config")
	_ = os.WriteFile(cfg, []byte("[profile child]\nrole_arn = arn:aws:iam::1:role/x\nsource_profile = gone\n"), 0o600)
	p, err := LoadProfiles(cfg, filepath.Join(dir, "none"))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := p.Chain("child"); err == nil || !strings.Contains(err.Error(), "gone") {
		t.Errorf("err = %v, want the missing profile named", err)
	}
}

func TestFilesThatDoNotExistGiveNoProfiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	p, err := LoadProfiles(filepath.Join(dir, "no-config"), filepath.Join(dir, "no-credentials"))

	if err != nil {
		t.Fatalf("err = %v, want nil for missing files", err)
	}
	if len(p.Names()) != 0 {
		t.Errorf("names = %v, want none", p.Names())
	}
}

func TestNamesAreSortedAndHaveNoSSOSessions(t *testing.T) {
	t.Parallel()
	p := loadSample(t)

	names := p.Names()

	if !slices.IsSorted(names) {
		t.Errorf("names = %v, want sorted", names)
	}
	if slices.Contains(names, "corp") {
		t.Errorf("names = %v, want no sso-session sections", names)
	}
	if !slices.Contains(names, "cred-only") {
		t.Errorf("names = %v, want the profile from the credentials file", names)
	}
}

func TestDefaultFiles(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		env        map[string]string
		wantConfig string
		wantCreds  string
		wantErr    string
	}{
		{
			name:       "home from HOME",
			env:        map[string]string{"HOME": "/home/me"},
			wantConfig: filepath.Join("/home/me", ".aws", "config"),
			wantCreds:  filepath.Join("/home/me", ".aws", "credentials"),
		},
		{
			name:       "home from USERPROFILE",
			env:        map[string]string{"USERPROFILE": `C:\Users\me`},
			wantConfig: filepath.Join(`C:\Users\me`, ".aws", "config"),
			wantCreds:  filepath.Join(`C:\Users\me`, ".aws", "credentials"),
		},
		{
			name:       "both variables set",
			env:        map[string]string{"AWS_CONFIG_FILE": "/etc/c", "AWS_SHARED_CREDENTIALS_FILE": "/etc/k"},
			wantConfig: "/etc/c",
			wantCreds:  "/etc/k",
		},
		{
			name:       "one variable set",
			env:        map[string]string{"HOME": "/home/me", "AWS_CONFIG_FILE": "/etc/c"},
			wantConfig: "/etc/c",
			wantCreds:  filepath.Join("/home/me", ".aws", "credentials"),
		},
		{
			name:    "no home and a path is missing",
			env:     map[string]string{"AWS_CONFIG_FILE": "/etc/c"},
			wantErr: "cannot find the home folder",
		},
		{
			name:    "no home at all",
			env:     map[string]string{},
			wantErr: "cannot find the home folder",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			config, creds, err := DefaultFiles(func(k string) string { return tt.env[k] })
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want one with %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if config != tt.wantConfig || creds != tt.wantCreds {
				t.Errorf("files = %q, %q; want %q, %q", config, creds, tt.wantConfig, tt.wantCreds)
			}
		})
	}
}
