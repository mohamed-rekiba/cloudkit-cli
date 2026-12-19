package job_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
)

// instanceChoices is what a fake cloud lists: three instances in mixed states.
var instanceChoices = []job.Choice{
	{Value: "my-instance", Aliases: []string{"i-0123456789abcdef0"}, Detail: "i-0123456789abcdef0, running", State: job.StateRunning},
	{Value: "my-host", Aliases: []string{"i-0123456789abcdef1"}, Detail: "i-0123456789abcdef1, stopped", State: job.StateStopped},
	{Value: "my spaced name", Detail: "stopped", State: job.StateStopped},
}

func fakeLookup(list []job.Choice) job.Lookup {
	return job.Lookup{
		Kind: job.KindInstance, What: "instance", Hint: "ck aws ec2 ls",
		Find: func(_ context.Context, ref string) ([]job.Choice, error) {
			return job.Match(list, ref), nil
		},
	}
}

func TestArgTagsTheCommandWithItsKind(t *testing.T) {
	t.Parallel()
	cmd := &cobra.Command{Use: "stop [instance]"}

	fakeLookup(nil).Arg(cmd)

	if k, ok := job.ArgKind(cmd); !ok || k != job.KindInstance {
		t.Errorf("ArgKind = %q, %v; want %q, true", k, ok, job.KindInstance)
	}
	if cmd.ValidArgsFunction == nil {
		t.Error("ValidArgsFunction is nil")
	}
}

func TestArgCompletesNamesAndAliasesWithTheirDetail(t *testing.T) {
	t.Parallel()
	cmd := &cobra.Command{Use: "stop [instance]"}
	fakeLookup(instanceChoices).Arg(cmd)

	got, dir := cmd.ValidArgsFunction(cmd, nil, "my-")

	want := []string{"my-instance\ti-0123456789abcdef0, running", "my-host\ti-0123456789abcdef1, stopped"}
	if !slices.Equal(got, want) {
		t.Errorf("completions = %q, want %q", got, want)
	}
	if dir != cobra.ShellCompDirectiveNoFileComp {
		t.Errorf("directive = %v, want NoFileComp", dir)
	}
}

func TestArgCompletesTheAliasesToo(t *testing.T) {
	t.Parallel()
	cmd := &cobra.Command{Use: "stop [instance]"}
	fakeLookup(instanceChoices).Arg(cmd)

	got, _ := cmd.ValidArgsFunction(cmd, nil, "i-")

	want := []string{"i-0123456789abcdef0\ti-0123456789abcdef0, running", "i-0123456789abcdef1\ti-0123456789abcdef1, stopped"}
	if !slices.Equal(got, want) {
		t.Errorf("completions = %q, want %q", got, want)
	}
}

func TestArgSkipsAValueWithASpace(t *testing.T) {
	t.Parallel()
	cmd := &cobra.Command{Use: "stop [instance]"}
	fakeLookup(instanceChoices).Arg(cmd)

	got, _ := cmd.ValidArgsFunction(cmd, nil, "my s")

	if len(got) != 0 {
		t.Errorf("completions = %q, want none: a space needs quoting", got)
	}
}

func TestArgCompletesNothingAfterTheFirstArgument(t *testing.T) {
	t.Parallel()
	cmd := &cobra.Command{Use: "stop [instance]"}
	fakeLookup(instanceChoices).Arg(cmd)

	got, dir := cmd.ValidArgsFunction(cmd, []string{"my-instance"}, "")

	if len(got) != 0 || dir != cobra.ShellCompDirectiveNoFileComp {
		t.Errorf("got %q, %v; want none and NoFileComp", got, dir)
	}
}

func TestCompletionOfAFailedFindGivesNothingAndNoError(t *testing.T) {
	t.Parallel()
	lk := fakeLookup(nil)
	lk.Find = func(context.Context, string) ([]job.Choice, error) { return nil, errors.New("no credentials") }
	cmd := &cobra.Command{Use: "stop [instance]"}
	lk.Arg(cmd)

	got, dir := cmd.ValidArgsFunction(cmd, nil, "")

	if len(got) != 0 || dir != cobra.ShellCompDirectiveNoFileComp {
		t.Errorf("got %q, %v; want none and NoFileComp", got, dir)
	}
}

func TestMustFlagCompletesTheValuesOfAFlag(t *testing.T) {
	t.Parallel()
	lk := job.Lookup{
		Kind: job.KindRegion, What: "region", Hint: "ck aws ec2 ls",
		Find: func(context.Context, string) ([]job.Choice, error) {
			return []job.Choice{{Value: "us-east-1"}, {Value: "us-west-2"}, {Value: "eu-west-1"}}, nil
		},
	}
	cmd := &cobra.Command{Use: "ls"}
	cmd.Flags().String("region", "", "the region")

	lk.MustFlag(cmd, "region")

	fn, ok := cmd.GetFlagCompletionFunc("region")
	if !ok {
		t.Fatal("no completion for --region")
	}
	got, _ := fn(cmd, nil, "us-")
	if want := []string{"us-east-1", "us-west-2"}; !slices.Equal(got, want) {
		t.Errorf("completions = %q, want %q", got, want)
	}
}

func TestMustFlagPanicsForAFlagThatHasACompletionAlready(t *testing.T) {
	t.Parallel()
	cmd := &cobra.Command{Use: "ls"}
	cmd.Flags().String("region", "", "the region")
	fakeLookup(nil).MustFlag(cmd, "region")

	defer func() {
		if recover() == nil {
			t.Error("MustFlag of a flag with a completion did not panic")
		}
	}()
	fakeLookup(nil).MustFlag(cmd, "region")
}

func TestMustFlagPanicsForAFlagThatDoesNotExist(t *testing.T) {
	t.Parallel()
	cmd := &cobra.Command{Use: "ls"}

	defer func() {
		got := recover()
		msg, _ := got.(string)
		if !strings.Contains(msg, "--region") || !strings.Contains(msg, "ls") {
			t.Errorf("panic = %v, want a message that names the flag and the command", got)
		}
	}()
	fakeLookup(nil).MustFlag(cmd, "region")
	t.Error("MustFlag of a missing flag did not panic")
}

func TestMustFlagRegistersTheCompletionOfAFlag(t *testing.T) {
	t.Parallel()
	cmd := &cobra.Command{Use: "ls"}
	cmd.Flags().String("region", "", "the region")

	fakeLookup(nil).MustFlag(cmd, "region")

	if _, ok := cmd.GetFlagCompletionFunc("region"); !ok {
		t.Error("no completion for --region")
	}
}
