package app

import (
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

func TestFormat(t *testing.T) {
	t.Parallel()
	tests := []struct {
		format    Format
		wantJSON  bool
		wantValid bool
	}{
		{FormatTable, false, true},
		{FormatJSON, true, true},
		{"yaml", false, false},
		{"", false, false},
	}
	for _, tt := range tests {
		t.Run(string(tt.format), func(t *testing.T) {
			t.Parallel()
			if got := tt.format.JSON(); got != tt.wantJSON {
				t.Errorf("JSON() = %v, want %v", got, tt.wantJSON)
			}
			if got := tt.format.Valid(); got != tt.wantValid {
				t.Errorf("Valid() = %v, want %v", got, tt.wantValid)
			}
		})
	}
}

func TestCheckFlagsRejectsAnUnknownOutputFormat(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		output  Format
		wantErr bool
	}{
		{"table", FormatTable, false},
		{"json", FormatJSON, false},
		{"yaml", "yaml", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := &Factory{G: Globals{Output: tt.output, ExportFormat: "posix"}}

			err := f.CheckFlags()

			if (err != nil) != tt.wantErr {
				t.Errorf("CheckFlags() = %v, want error = %v", err, tt.wantErr)
			}
		})
	}
}

// The spinner reads the UI on its own goroutine while the wait step calls UI()
// again. If UI() wrote a field that the spinner reads, the race detector would
// report it. This test runs both at once.
func TestUIDoesNotWriteWhileAnotherGoroutineReadsIt(t *testing.T) {
	t.Parallel()
	f := New(Deps{Runner: &run.Fake{}})
	u := f.UI()
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
				_ = u.JSON
			}
		}
	}()

	for range 1000 {
		_ = f.UI()
	}
	close(stop)
	<-done
}

func TestNewPanicsWithoutARunner(t *testing.T) {
	t.Parallel()
	defer func() {
		if recover() == nil {
			t.Error("New with a nil Runner did not panic: a test could start a real tool")
		}
	}()
	New(Deps{})
}
