package app

import (
	"testing"
	"time"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

func TestCompletionTimeoutIsCapped(t *testing.T) {
	t.Parallel()
	tests := []struct {
		timeout, want time.Duration
	}{
		{30 * time.Second, CompletionLimit},
		{0, CompletionLimit},
		{time.Second, time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.timeout.String(), func(t *testing.T) {
			a := New(Deps{Runner: &run.Fake{}})
			a.G.Timeout = tt.timeout
			if got := a.completionTimeout(); got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}
