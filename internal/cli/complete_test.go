package cli

import (
	"strings"
	"testing"
)

func TestCompletionScriptsExistForEachShell(t *testing.T) {
	t.Parallel()
	for _, shell := range []string{"bash", "zsh", "fish", "powershell"} {
		t.Run(shell, func(t *testing.T) {
			t.Parallel()
			code, out, errOut := runCLI(t, Deps{}, "completion", shell)

			if code != 0 || !strings.Contains(out, "__complete") {
				t.Errorf("code = %d, stdout has no __complete call\n%s", code, errOut)
			}
		})
	}
}
