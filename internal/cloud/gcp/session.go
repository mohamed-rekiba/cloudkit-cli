package gcp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

// ActiveConfigVar is the variable that gcloud reads to pick a configuration
// for one shell. It beats the active configuration of the machine, so two
// terminals can use two configurations.
const ActiveConfigVar = "CLOUDSDK_ACTIVE_CONFIG_NAME"

// Configuration is one named gcloud configuration, with the values that
// `ck gcp` shows for it.
type Configuration struct {
	Name    string `json:"name"`
	Active  bool   `json:"active"`
	Account string `json:"account"`
	Project string `json:"project"`
	Region  string `json:"region"`
	Zone    string `json:"zone"`
}

// rawConfiguration holds the fields of the gcloud JSON that Cloud Kit uses.
type rawConfiguration struct {
	Name       string `json:"name"`
	IsActive   bool   `json:"is_active"`
	Properties struct {
		Core struct {
			Account string `json:"account"`
			Project string `json:"project"`
		} `json:"core"`
		Compute struct {
			Region string `json:"region"`
			Zone   string `json:"zone"`
		} `json:"compute"`
	} `json:"properties"`
}

// Configurations lists the gcloud configurations of the machine. It skips
// --project on purpose: the project is a property of each configuration.
func (g *GCloud) Configurations(ctx context.Context) ([]Configuration, error) {
	out, err := g.Runner.Output(ctx, run.Cmd{Name: "gcloud", Args: []string{"config", "configurations", "list", "--format=json"}})
	if err != nil {
		return nil, fmt.Errorf("gcloud config configurations list: %w", err)
	}
	var raw []rawConfiguration
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, fmt.Errorf("read the JSON of gcloud config configurations list: %w", err)
	}
	list := make([]Configuration, len(raw))
	for i, r := range raw {
		list[i] = Configuration{
			Name:    r.Name,
			Active:  r.IsActive,
			Account: r.Properties.Core.Account,
			Project: r.Properties.Core.Project,
			Region:  r.Properties.Compute.Region,
			Zone:    r.Properties.Compute.Zone,
		}
	}
	return list, nil
}

// Activate changes the active configuration of the machine, so it affects
// every shell that does not set ActiveConfigVar.
func (g *GCloud) Activate(ctx context.Context, name string) error {
	if _, err := g.Runner.Output(ctx, ActivateCmd(name)); err != nil {
		return fmt.Errorf("activate the configuration %q: %w", name, err)
	}
	return nil
}

// ActivateCmd is the command that makes the configuration name the active
// one.
func ActivateCmd(name string) run.Cmd {
	return run.Cmd{Name: "gcloud", Args: []string{"config", "configurations", "activate", name}}
}

// LoginCmd is the command that logs in the configuration config. Login runs
// it in the foreground.
func LoginCmd(config string) run.Cmd {
	return run.Cmd{Name: "gcloud", Args: []string{"auth", "login"}, Env: configEnv(config)}
}

// configEnv returns the variable that pins a call to one configuration. It
// replaces any value that the shell already holds in ActiveConfigVar. An
// empty name returns nothing, so gcloud uses its own choice.
func configEnv(config string) []string {
	if config == "" {
		return nil
	}
	return []string{ActiveConfigVar + "=" + config}
}

// CheckToken asks gcloud for an access token and throws it away. The call is
// the cheapest way to learn that the login works. An empty config checks the
// active configuration.
func (g *GCloud) CheckToken(ctx context.Context, config string) error {
	if _, err := g.Runner.Output(ctx, run.Cmd{Name: "gcloud", Args: []string{"auth", "print-access-token"}, Env: configEnv(config)}); err != nil {
		return fmt.Errorf("gcloud auth print-access-token: %w", err)
	}
	return nil
}

// Login runs `gcloud auth login` in the foreground, because it opens a
// browser and may ask for input. The prompts go to out. Callers pass stderr,
// so the stdout of `ck` holds data only.
func (g *GCloud) Login(ctx context.Context, config string, in io.Reader, out io.Writer) error {
	login := LoginCmd(config)
	login.Foreground, login.Stdin, login.Stdout, login.Stderr = true, in, out, out
	if err := g.Runner.Run(ctx, login); err != nil {
		return fmt.Errorf("gcloud auth login failed: %w", err)
	}
	return nil
}
