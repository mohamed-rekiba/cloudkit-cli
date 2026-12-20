package app

import (
	"testing"
	"time"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

func TestTimeoutIsTheValueOfTheFlag(t *testing.T) {
	t.Parallel()
	f := New(Deps{Runner: &run.Fake{}})
	f.G.Timeout = 7 * time.Second

	if got := f.Timeout(); got != 7*time.Second {
		t.Errorf("Timeout() = %v, want 7s", got)
	}
}

func TestTimeoutIsReadWhenItIsCalled(t *testing.T) {
	t.Parallel()
	f := New(Deps{Runner: &run.Fake{}})
	read := f.Timeout
	f.G.Timeout = 9 * time.Second

	if got := read(); got != 9*time.Second {
		t.Errorf("Timeout() = %v, want the flag value set after the func was taken", got)
	}
}
