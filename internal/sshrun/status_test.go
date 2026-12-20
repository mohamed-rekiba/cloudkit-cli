package sshrun

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

const (
	erase = "\r\x1b[K"

	rsync3Stats = `
Number of files: 1,234 (reg: 1,000, dir: 234)
Number of created files: 12 (reg: 12)
Number of regular files transferred: 12
Total file size: 99,999,999 bytes
Total transferred file size: 3,565,158 bytes
`
	// gnuRsyncStats is the block of --stats of GNU rsync 3.4.1, in the order
	// and the words of output_summary in main.c, with the explanation of
	// each line in rsync.1.md. The itemized counts, the deleted files, and the
	// file list times are lines the parser must skip.
	gnuRsyncStats = `
Number of files: 1,234 (reg: 1,000, dir: 234)
Number of created files: 12 (reg: 12)
Number of deleted files: 0
Number of regular files transferred: 12
Total file size: 99,999,999 bytes
Total transferred file size: 3,565,158 bytes
Literal data: 3,565,158 bytes
Matched data: 0 bytes
File list size: 65,536
File list generation time: 0.001 seconds
File list transfer time: 0.000 seconds
Total bytes sent: 3,567,000
Total bytes received: 412

sent 3,567,000 bytes  received 412 bytes  2,378,274.67 bytes/sec
total size is 99,999,999  speedup is 28.03
`
	// In a locale with a decimal comma, rsync puts a period between each set
	// of 3 digits.
	gnuRsyncStatsComma = `
Number of files: 1.234 (reg: 1.000, dir: 234)
Number of regular files transferred: 12
Total transferred file size: 3.565.158 bytes
`
	openrsyncStats = `Number of files: 3
Number of files transferred: 2
Total file size: 5006 B
Total transferred file size: 5006 B
`
)

func TestParseStats(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		out         string
		files, size int64
	}{
		{"rsync 3", rsync3Stats, 12, 3565158},
		{"GNU rsync 3.4.1 --stats", gnuRsyncStats, 12, 3565158},
		{"GNU rsync 3 with a comma as the decimal point", gnuRsyncStatsComma, 12, 3565158},
		{"GNU rsync 3 --no-human-readable", "Number of regular files transferred: 12\nTotal transferred file size: 3565158 bytes\n", 12, 3565158},
		{"GNU rsync 3.0, before the word regular", "Number of files transferred: 7\nTotal transferred file size: 1,024 bytes\n", 7, 1024},
		{"openrsync", openrsyncStats, 2, 5006},
		{"no stats", "", -1, -1},
		{"size with a unit, as with -h", "Number of regular files transferred: 4\nTotal transferred file size: 3.40M bytes\n", 4, -1},
		{"zero files", "Number of regular files transferred: 0\nTotal transferred file size: 0 bytes\n", 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			files, size := parseStats(tt.out)
			if files != tt.files || size != tt.size {
				t.Errorf("parseStats = %d, %d, want %d, %d", files, size, tt.files, tt.size)
			}
		})
	}
}

// liveHarness is a harness whose stderr is a terminal, so the live status
// line is on. The clock is fixed.
func liveHarness(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t)
	now := time.Date(2026, 1, 2, 10, 42, 0, 0, time.UTC)
	h.client.UI.Progress = true
	// A wide terminal keeps the long temp folder of a test from wrapping.
	h.client.UI.Width = func() int { return 300 }
	h.client.Clock = ui.Clock{Now: func() time.Time { return now }}
	return h
}

func TestTunnelLiveLineKeepsSSHOutputApartAndClearsOnCtrlC(t *testing.T) {
	t.Parallel()
	h := liveHarness(t)
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	h.tool = func(ctx context.Context, c run.Cmd) run.Result {
		_, _ = c.Stderr.Write([]byte("ssh: a warning\n"))
		close(started)
		<-ctx.Done()
		return run.Result{Err: ctx.Err()}
	}
	done := make(chan error, 1)
	go func() { done <- h.client.Tunnel(ctx, "ec2-tunnel") }()
	<-started

	cancel()
	err := <-done

	if err != nil {
		t.Fatalf("Tunnel = %v, want nil", err)
	}
	out := h.errOut.String()
	line := "◐ AWS  ec2-tunnel  connecting  :8080 → localhost:8080"
	want := erase + line + erase + "ssh: a warning\n" + erase + line + erase + "■ AWS  ec2-tunnel  closed after 0s\n"
	if !strings.HasSuffix(out, want) {
		t.Errorf("stderr ends with %q, want %q", out[max(0, len(out)-len(want)-40):], want)
	}
	if strings.Contains(out, "Connecting. The tunnel is up") {
		t.Errorf("the old log line shows with a live line: %q", out)
	}
}

func TestTunnelWithoutATerminalKeepsTheLogLines(t *testing.T) {
	t.Parallel()
	h := newHarness(t)

	if err := h.client.Tunnel(context.Background(), "ec2-tunnel"); err != nil {
		t.Fatal(err)
	}

	out := h.errOut.String()
	if !strings.Contains(out, "  Connecting. The tunnel is up when no errors follow.\n") {
		t.Errorf("stderr = %q, want the connecting line", out)
	}
	if strings.Contains(out, "\x1b") || strings.Contains(out, "\r") {
		t.Errorf("stderr has escape codes: %q", out)
	}
}

func TestSyncWatchShowsTheLastSyncFilesAndSize(t *testing.T) {
	t.Parallel()
	h := liveHarness(t)
	ctx, cancel := context.WithCancel(context.Background())
	var mu sync.Mutex
	passes := 0
	second := make(chan struct{})
	h.tool = func(ctx context.Context, _ run.Cmd) run.Result {
		mu.Lock()
		passes++
		n := passes
		mu.Unlock()
		if n == 1 {
			return run.Result{Stdout: rsync3Stats}
		}
		close(second)
		<-ctx.Done()
		return run.Result{Err: ctx.Err()}
	}
	src := localDir(t)
	done := make(chan error, 1)
	go func() {
		done <- h.client.Sync(ctx, SyncOptions{Source: src, Dest: "ec2-sync:/data", Watch: true})
	}()
	<-second

	cancel()
	err := <-done

	if err != nil {
		t.Fatalf("Sync = %v, want nil", err)
	}
	out := h.errOut.String()
	want := "● AWS  ec2-sync  watching " + src + "  last sync 10:42  12 files  3.4 MB"
	if !strings.Contains(out, erase+want) {
		t.Errorf("stderr = %q, want it to contain the line %q", out, want)
	}
	if strings.Contains(out, "Number of") {
		t.Errorf("the rsync statistics reached the terminal: %q", out)
	}
	if want := "■ AWS  ec2-sync  closed after 0s · 1 sync\n"; !strings.HasSuffix(out, erase+want) {
		t.Errorf("stderr ends with %q, want the erase and the stop line %q", out[max(0, len(out)-60):], want)
	}
	if got := h.calls("rsync"); len(got) == 0 || !strings.HasPrefix(got[0], "rsync --stats ") {
		t.Errorf("rsync calls = %v, want --stats", got)
	}
}

func TestSyncWatchShowsOnlyTheTimeWhenRsyncGivesNoStats(t *testing.T) {
	t.Parallel()
	h := liveHarness(t)
	ctx, cancel := context.WithCancel(context.Background())
	passes := 0
	second := make(chan struct{})
	h.tool = func(ctx context.Context, _ run.Cmd) run.Result {
		passes++
		if passes == 1 {
			return run.Result{}
		}
		close(second)
		<-ctx.Done()
		return run.Result{Err: ctx.Err()}
	}
	src := localDir(t)
	done := make(chan error, 1)
	go func() {
		done <- h.client.Sync(ctx, SyncOptions{Source: src, Dest: "ec2-sync:/data", Watch: true})
	}()
	<-second
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Sync = %v, want nil", err)
	}

	want := "● AWS  ec2-sync  watching " + src + "  last sync 10:42" + erase
	if !strings.Contains(h.errOut.String(), want) {
		t.Errorf("stderr = %q, want it to contain %q", h.errOut.String(), want)
	}
}

func TestLoopShowsADropAndACountdownOnTheLiveLine(t *testing.T) {
	t.Parallel()
	f := &fakeLoop{tryTime: time.Second}
	u := &ui.UI{Out: &bytes.Buffer{}, Err: &f.errOut, Progress: true}
	st := u.NewStatus(ui.Clock{Now: func() time.Time { return f.now }})
	stop := st.Start(context.Background())
	tries := 0

	err := f.loop().Run(context.Background(), Job{
		Name: "Tunnel", Tool: "ssh", Status: st, Classify: SSHOutcome,
		Try: func(ctx context.Context) error {
			st.Connecting("web", ":8080 → localhost:8080", "")
			return f.exits(&tries, 255, 255, 0)(ctx)
		},
	})
	stop()

	if err != nil {
		t.Fatal(err)
	}
	out := f.errOut.String()
	for _, want := range []string{
		"● Tunnel dropped (ssh exit 255). Reconnecting in 5s...\n",
		erase + "◐ web  reconnecting in 5s  (try 2)",
		erase + "◐ web  reconnecting in 10s  (try 3)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("stderr = %q, want it to contain %q", out, want)
		}
	}
}

func TestTunnelOpensTheRailThenTheLiveLine(t *testing.T) {
	t.Parallel()
	h := liveHarness(t)
	h.client.UI.Color, h.client.UI.ErrColor = true, true
	h.client.UI.Width = func() int { return 100 }
	ctx, cancel := context.WithCancel(context.Background())
	h.tool = func(ctx context.Context, _ run.Cmd) run.Result {
		cancel()
		return run.Result{Err: ctx.Err()}
	}

	if err := h.client.Tunnel(ctx, "ec2-tunnel"); err != nil {
		t.Fatalf("Tunnel = %v, want nil", err)
	}

	out := ansi.Strip(h.errOut.String())
	banner := strings.Index(out, "╭  AWS  tunnel  ec2-tunnel")
	line := strings.Index(out, "◐ ec2-tunnel  connecting  :8080 → localhost:8080")
	if banner < 0 || line < 0 || banner > line {
		t.Errorf("want the banner, then the live line (banner at %d, line at %d):\n%s", banner, line, out)
	}
	if !strings.Contains(out, "tunnel  ec2-tunnel  :8080 → localhost:8080") {
		t.Errorf("the banner has no key facts:\n%s", out)
	}
	if !strings.HasSuffix(out, "╰ ■ ec2-tunnel  closed after 0s\n") {
		t.Errorf("stderr ends with %q, want the stop line", out[max(0, len(out)-60):])
	}
	if strings.Contains(out, "Tunnel closed.") {
		t.Errorf("the closing message repeats the stop line:\n%s", out)
	}
}

func TestTunnelGiveUpEndsWithARedStopLine(t *testing.T) {
	t.Parallel()
	h := liveHarness(t)
	h.client.UI.Color, h.client.UI.ErrColor = true, true
	h.tool = func(context.Context, run.Cmd) run.Result {
		return run.Result{Err: &run.ExitError{Code: 255}}
	}

	err := h.client.Tunnel(context.Background(), "ec2-tunnel")

	if err == nil {
		t.Fatal("Tunnel = nil, want the error of the last try")
	}
	out := h.errOut.String()
	if want := "╰ ✘ ec2-tunnel  gave up after 0s · 5 drops\n"; !strings.HasSuffix(ansi.Strip(out), want) {
		t.Errorf("stderr ends with %q, want %q", ansi.Strip(out)[max(0, len(ansi.Strip(out))-70):], want)
	}
	if !strings.Contains(out[strings.LastIndex(out, erase):], "\x1b[31m") {
		t.Errorf("the mark of the stop line is not red: %q", out[strings.LastIndex(out, erase):])
	}
}

func TestSyncWatchOpensTheRailWithThePaths(t *testing.T) {
	t.Parallel()
	h := liveHarness(t)
	h.client.UI.Color, h.client.UI.ErrColor = true, true
	ctx, cancel := context.WithCancel(context.Background())
	h.tool = func(ctx context.Context, _ run.Cmd) run.Result {
		cancel()
		return run.Result{Err: ctx.Err()}
	}
	src := localDir(t)

	if err := h.client.Sync(ctx, SyncOptions{Source: src, Dest: "ec2-sync:/srv/app", Watch: true}); err != nil {
		t.Fatalf("Sync = %v", err)
	}

	out := ansi.Strip(h.errOut.String())
	for _, want := range []string{"╭  AWS  sync --watch  ec2-sync", src + " → ec2-sync:/srv/app"} {
		if !strings.Contains(out, want) {
			t.Errorf("stderr lacks %q:\n%s", want, out)
		}
	}
}

func TestTunnelOfAnUnknownCloudHasNoBadge(t *testing.T) {
	t.Parallel()
	h := liveHarness(t)
	h.client.UI.Color, h.client.UI.ErrColor = true, true
	ctx, cancel := context.WithCancel(context.Background())
	base := h.runner.Handle
	h.runner.Handle = func(ctx context.Context, c run.Cmd) run.Result {
		switch {
		case strings.HasPrefix(c.String(), "ssh -G ec2-tunnel"):
			return run.Result{Stdout: strings.ReplaceAll(tunnelConfig, "aws ssm start-session", "my-proxy")}
		case strings.HasPrefix(c.String(), "ssh -N"):
			cancel()
			return run.Result{Err: ctx.Err()}
		}
		return base(ctx, c)
	}

	if err := h.client.Tunnel(ctx, "ec2-tunnel"); err != nil {
		t.Fatalf("Tunnel = %v", err)
	}

	out := ansi.Strip(h.errOut.String())
	for _, want := range []string{"╭ tunnel  ec2-tunnel", "◐ ec2-tunnel  connecting", "╰ ■ ec2-tunnel  closed after 0s"} {
		if !strings.Contains(out, want) {
			t.Errorf("stderr lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "AWS") || strings.Contains(out, "GCP") {
		t.Errorf("a host of no known cloud has a badge:\n%s", out)
	}
}
