package plugin_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/plugin"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

func TestAChangedProgramDoesNotLoadAndTheErrorNamesTheFix(t *testing.T) {
	store, e := install(t, "fake", "fake")
	f, err := os.OpenFile(filepath.Join(store.Dir, e.File), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("tampered"); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	_, err = plugin.Launch(store.Dir, e)
	if !errors.Is(err, plugin.ErrSumMismatch) {
		t.Fatalf("Launch error = %v, want ErrSumMismatch", err)
	}
	if _, ok := errors.AsType[*plugin.LoadError](err); !ok {
		t.Errorf("the error is not a LoadError: %v", err)
	}
	if got := ui.HintOf(err); got != "ck plugin rm fake" {
		t.Errorf("hint = %q, want the command that removes the plugin", got)
	}
	if !strings.Contains(err.Error(), "add the program again only if you trust it") {
		t.Errorf("the error does not say what to do: %v", err)
	}
	if s := store.State(t.Context(), e); s != plugin.StateChanged {
		t.Errorf("State = %q, want %q", s, plugin.StateChanged)
	}
}

func TestAProgramWithAnotherProtocolDoesNotLoadAndTheErrorNamesTheFix(t *testing.T) {
	store := plugin.Store{Dir: filepath.Join(t.TempDir(), "plugins")}
	sum, err := plugin.FileSum(t.Context(), built["old"])
	if err != nil {
		t.Fatal(err)
	}
	file, err := store.Install(t.Context(), built["old"], "fake", sum)
	if err != nil {
		t.Fatal(err)
	}
	// The sum is right, so only the protocol check can refuse it.
	_, err = plugin.Verify(context.Background(), store.Dir, plugin.Entry{Name: "fake", File: file, SHA256: sum})
	if !errors.Is(err, plugin.ErrProtocol) {
		t.Fatalf("Verify error = %v, want ErrProtocol", err)
	}
	for _, want := range []string{"protocol", "Build the plugin against this version of ck"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error lacks %q: %v", want, err)
		}
	}
	if got := ui.HintOf(err); got != "ck doctor" {
		t.Errorf("hint = %q", got)
	}
}

func TestAMissingProgramDoesNotLoad(t *testing.T) {
	t.Parallel()
	store := plugin.Store{Dir: t.TempDir()}
	e := plugin.Entry{Name: "gone", File: "ck-cloud-gone", SHA256: strings.Repeat("ab", 32)}
	_, err := plugin.Launch(store.Dir, e)
	if !errors.Is(err, plugin.ErrMissing) {
		t.Fatalf("Launch error = %v, want ErrMissing", err)
	}
	if s := store.State(t.Context(), e); s != plugin.StateMissing {
		t.Errorf("State = %q", s)
	}
}

func TestABadSumInPluginsJSONDoesNotLoad(t *testing.T) {
	store, e := install(t, "fake", "fake")
	for _, bad := range []string{"", "zz", "abcd"} {
		t.Run("sum "+bad, func(t *testing.T) {
			entry := e
			entry.SHA256 = bad
			if _, err := plugin.Launch(store.Dir, entry); !errors.Is(err, plugin.ErrSumMismatch) {
				t.Errorf("sum %q: Launch error = %v, want ErrSumMismatch", bad, err)
			}
		})
	}
}

func TestVerifyRefusesNamesThatClashWithABuiltInCloud(t *testing.T) {
	// The fake reports the path "ck fake vm". An entry named "other" expects
	// "ck other vm", so Verify must refuse it.
	store, e := install(t, "fake", "fake")
	e.Name = "other"
	_, err := plugin.Verify(context.Background(), store.Dir, e)
	if err == nil || !strings.Contains(err.Error(), `the path must be "ck other vm"`) {
		t.Errorf("Verify error = %v", err)
	}
}
