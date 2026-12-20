// Package aws is the AWS cloud part of Cloud Kit. It wraps the SDK calls,
// reads the AWS profile files, and holds the logic of EC2, ECS, RDS, and SSM
// for `ck aws`. It knows nothing of cobra or of a command.
package aws

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Kind tells where a profile gets its credentials. Login uses it to see
// whether `aws sso login` can help.
type Kind string

// The kinds of profile that Cloud Kit tells apart.
const (
	KindSSO     Kind = "sso"
	KindKeys    Kind = "keys"
	KindProcess Kind = "process"
	KindRole    Kind = "role" // has role_arn, with source_profile or credential_source
	KindUnknown Kind = "unknown"
)

// Profile is one named profile, merged from the config file and the
// credentials file. Values keeps every key for a reader that needs more.
type Profile struct {
	Name          string
	Kind          Kind
	Region        string
	SourceProfile string
	RoleARN       string
	SSOSession    string
	SSOStartURL   string
	SSORegion     string
	AccountID     string
	RoleName      string
	Values        map[string]string
}

// Profiles holds every profile of the user. The SDK can load one profile by
// name but cannot list them, so Cloud Kit reads the files itself.
type Profiles struct {
	byName map[string]Profile
}

// DefaultFiles finds the config file and the credentials file by the rules of
// the aws program: a variable wins, and ~/.aws is the default. It fails only
// when a default is needed and no home folder is known.
func DefaultFiles(getenv func(string) string) (config, credentials string, err error) {
	config, credentials = getenv("AWS_CONFIG_FILE"), getenv("AWS_SHARED_CREDENTIALS_FILE")
	if config != "" && credentials != "" {
		return config, credentials, nil
	}
	home := homeDir(getenv)
	if home == "" {
		return "", "", errors.New("cannot find the home folder: set HOME (USERPROFILE on Windows), or set AWS_CONFIG_FILE and AWS_SHARED_CREDENTIALS_FILE")
	}
	if config == "" {
		config = filepath.Join(home, ".aws", "config")
	}
	if credentials == "" {
		credentials = filepath.Join(home, ".aws", "credentials")
	}
	return config, credentials, nil
}

// homeDir returns HOME, or USERPROFILE on Windows, which sets no HOME. It
// returns "" when neither is set.
func homeDir(getenv func(string) string) string {
	if home := getenv("HOME"); home != "" {
		return home
	}
	return getenv("USERPROFILE")
}

// LoadProfiles reads both files and merges them. A missing file is normal: a
// user can have only one of the two. For a key in both files, the credentials
// file wins, as it does in the aws program.
func LoadProfiles(configPath, credentialsPath string) (Profiles, error) {
	cfg, err := readINI(configPath)
	if err != nil {
		return Profiles{}, err
	}
	creds, err := readINI(credentialsPath)
	if err != nil {
		return Profiles{}, err
	}

	sessions := map[string]map[string]string{}
	values := map[string]map[string]string{}
	for section, kv := range cfg {
		switch {
		case strings.HasPrefix(section, "sso-session "):
			sessions[strings.TrimSpace(strings.TrimPrefix(section, "sso-session "))] = kv
		case strings.HasPrefix(section, "profile "):
			values[strings.TrimSpace(strings.TrimPrefix(section, "profile "))] = kv
		case section == "default":
			values["default"] = kv
		}
	}
	// Only the config file writes "[profile name]". The credentials file writes
	// "[name]".
	for name, kv := range creds {
		merged := map[string]string{}
		maps.Copy(merged, values[name])
		maps.Copy(merged, kv)
		values[name] = merged
	}

	p := Profiles{byName: map[string]Profile{}}
	for name, kv := range values {
		p.byName[name] = newProfile(name, kv, sessions)
	}
	return p, nil
}

// newProfile builds a Profile from the keys of one section. A profile that
// names an sso-session gets its start URL and region from that session. The
// kind comes from the first rule that matches, so a profile with both SSO keys
// and static keys counts as SSO.
func newProfile(name string, kv map[string]string, sessions map[string]map[string]string) Profile {
	pr := Profile{
		Name:          name,
		Region:        kv["region"],
		SourceProfile: kv["source_profile"],
		RoleARN:       kv["role_arn"],
		SSOSession:    kv["sso_session"],
		SSOStartURL:   kv["sso_start_url"],
		SSORegion:     kv["sso_region"],
		AccountID:     kv["sso_account_id"],
		RoleName:      kv["sso_role_name"],
		Values:        kv,
	}
	if s, ok := sessions[pr.SSOSession]; ok {
		pr.SSOStartURL = s["sso_start_url"]
		pr.SSORegion = s["sso_region"]
	}
	switch {
	case pr.SSOSession != "" || pr.SSOStartURL != "" || pr.AccountID != "":
		pr.Kind = KindSSO
	case kv["aws_access_key_id"] != "":
		pr.Kind = KindKeys
	case kv["credential_process"] != "":
		pr.Kind = KindProcess
	case pr.RoleARN != "" && (pr.SourceProfile != "" || kv["credential_source"] != ""):
		pr.Kind = KindRole
	default:
		pr.Kind = KindUnknown
	}
	return pr
}

// Get returns the profile with that name. The bool is false when none exists.
func (p Profiles) Get(name string) (Profile, bool) {
	pr, ok := p.byName[name]
	return pr, ok
}

// Names lists the profile names in sorted order, so a pick list stays
// stable.
func (p Profiles) Names() []string {
	names := make([]string, 0, len(p.byName))
	for n := range p.byName {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

// Chain follows source_profile links from name to the profile that holds the
// credentials. The seen map stops a loop, which a hand-edited file can hold.
// A missing link is an error that names both profiles.
func (p Profiles) Chain(name string) ([]Profile, error) {
	var chain []Profile
	seen := map[string]bool{}
	for name != "" {
		if seen[name] {
			return nil, fmt.Errorf("the source_profile chain of %q has a loop at %q", chain[0].Name, name)
		}
		seen[name] = true
		pr, ok := p.byName[name]
		if !ok {
			if len(chain) == 0 {
				return nil, fmt.Errorf("no profile %q in the AWS config", name)
			}
			return nil, fmt.Errorf("profile %q names source_profile %q, which does not exist", chain[len(chain)-1].Name, name)
		}
		chain = append(chain, pr)
		if pr.Kind != KindRole {
			break
		}
		name = pr.SourceProfile
	}
	return chain, nil
}

// Root returns the end of the chain. A role does not log in itself: it
// borrows the credentials of its source, so the root decides how to log in.
func (p Profiles) Root(name string) (Profile, error) {
	chain, err := p.Chain(name)
	if err != nil {
		return Profile{}, err
	}
	return chain[len(chain)-1], nil
}

// readINI reads the sections of an AWS config file. It skips indented lines,
// which are sub-keys such as the ones under "s3 =", not profile keys.
func readINI(path string) (map[string]map[string]string, error) {
	sections := map[string]map[string]string{}
	f, err := os.Open(path) //nolint:gosec // G304: the path is the AWS config file, chosen by the user
	if errors.Is(err, fs.ErrNotExist) {
		return sections, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()

	var current map[string]string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		raw := sc.Text()
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			name := strings.TrimSpace(line[1 : len(line)-1])
			current = map[string]string{}
			sections[name] = current
			continue
		}
		if current == nil || raw[0] == ' ' || raw[0] == '\t' {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if ok {
			current[strings.TrimSpace(key)] = strings.TrimSpace(value)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return sections, nil
}
