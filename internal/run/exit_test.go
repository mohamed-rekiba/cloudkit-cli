package run

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func TestExitCode(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		err  error
		want int
	}{
		{"no error", nil, 0},
		{"a plain error", errors.New("boom"), 1},
		{"the code of an exit error", &ExitError{Code: 23, Err: errors.New("rsync failed")}, 23},
		{"a wrapped exit error", fmt.Errorf("sync: %w", &ExitError{Code: 255}), 255},
		{"Ctrl+C", fmt.Errorf("ssh: %w", context.Canceled), 130},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := ExitCode(tt.err); got != tt.want {
				t.Errorf("ExitCode() = %d, want %d", got, tt.want)
			}
		})
	}
}
