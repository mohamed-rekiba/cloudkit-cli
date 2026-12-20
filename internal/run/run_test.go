package run

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// needSh skips a test that needs sh, because Windows has none.
func needSh(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("this check runs sh, which Windows does not have")
	}
}

// TestHelperProcess is the child program of the tests below. The test binary
// runs itself with an env flag to act as a tool with a chosen behaviour. In a
// normal run it does nothing.
func TestHelperProcess(*testing.T) {
	if os.Getenv("CK_TEST_HELPER") != "sleep" {
		return
	}
	fmt.Println("ready")
	time.Sleep(time.Minute)
}

// syncWriter is a buffer with a lock. A test reads it while a tool still
// writes to it.
type syncWriter struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (w *syncWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p)
}

func (w *syncWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

func TestExecReturnsTheExitCodeOfTheTool(t *testing.T) {
	t.Parallel()
	needSh(t)
	r := &Exec{}

	err := r.Run(context.Background(), Cmd{Name: "sh", Args: []string{"-c", "exit 23"}})

	if got := ExitCode(err); got != 23 {
		t.Fatalf("ExitCode = %d, want 23 (err: %v)", got, err)
	}
}

func TestExecOutputCapturesStdout(t *testing.T) {
	t.Parallel()
	needSh(t)
	r := &Exec{}

	out, err := r.Output(context.Background(), Cmd{Name: "sh", Args: []string{"-c", "echo hello; echo noise >&2"}})

	if err != nil {
		t.Fatalf("Output: %v", err)
	}
	if string(out) != "hello\n" {
		t.Errorf("stdout = %q, want %q", out, "hello\n")
	}
}

func TestExecOutputPutsStderrInTheError(t *testing.T) {
	t.Parallel()
	needSh(t)
	r := &Exec{}

	_, err := r.Output(context.Background(), Cmd{Name: "sh", Args: []string{"-c", "echo access denied >&2; exit 254"}})

	if ExitCode(err) != 254 {
		t.Errorf("ExitCode = %d, want 254", ExitCode(err))
	}
	if err == nil || !strings.Contains(err.Error(), "access denied") {
		t.Errorf("error = %v, want the stderr of the tool in it", err)
	}
}

func TestExecStopsTheToolWhenTheContextEnds(t *testing.T) {
	t.Parallel()
	needSh(t)
	r := &Exec{StopDelay: 2 * time.Second}
	ctx, cancel := context.WithCancel(context.Background())
	// The trap in the script shows that the tool gets SIGTERM first and can
	// clean up before any kill.
	out := &syncWriter{}
	done := make(chan error, 1)
	go func() {
		done <- r.Run(ctx, Cmd{
			Name:   "sh",
			Args:   []string{"-c", "trap 'echo stopped; exit 0' TERM; echo ready; while :; do sleep 0.05; done"},
			Stdout: out,
		})
	}()
	waitFor(t, func() bool { return strings.Contains(out.String(), "ready") })

	cancel()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the tool did not stop after the context ended")
	}
	if !strings.Contains(out.String(), "stopped") {
		t.Errorf("stdout = %q, want the TERM trap to run", out.String())
	}
}

func TestExecForegroundToolGetsTermAfterTheGraceTime(t *testing.T) {
	t.Parallel()
	needSh(t)
	grace := 400 * time.Millisecond
	r := &Exec{GraceDelay: grace, StopDelay: 2 * time.Second}
	ctx, cancel := context.WithCancel(context.Background())
	out := &syncWriter{}
	done := make(chan error, 1)
	go func() {
		done <- r.Run(ctx, Cmd{
			Name:       "sh",
			Args:       []string{"-c", "trap 'echo stopped; exit 0' TERM; echo ready; while :; do sleep 0.05; done"},
			Stdout:     out,
			Foreground: true,
		})
	}()
	waitFor(t, func() bool { return strings.Contains(out.String(), "ready") })

	start := time.Now()
	cancel()
	time.Sleep(grace / 4)
	if strings.Contains(out.String(), "stopped") {
		t.Fatal("the tool got SIGTERM inside the grace time")
	}

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the tool did not stop after the grace time")
	}
	if elapsed := time.Since(start); elapsed < grace {
		t.Errorf("the tool stopped after %v, want at least the grace time %v", elapsed, grace)
	}
	if !strings.Contains(out.String(), "stopped") {
		t.Errorf("stdout = %q, want the TERM trap to run", out.String())
	}
}

func TestExecForegroundToolThatIgnoresTermIsKilled(t *testing.T) {
	t.Parallel()
	needSh(t)
	r := &Exec{GraceDelay: 50 * time.Millisecond, StopDelay: 300 * time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	out := &syncWriter{}
	done := make(chan error, 1)
	go func() {
		done <- r.Run(ctx, Cmd{
			Name:       "sh",
			Args:       []string{"-c", "trap '' TERM; echo ready; while :; do sleep 0.05; done"},
			Stdout:     out,
			Foreground: true,
		})
	}()
	waitFor(t, func() bool { return strings.Contains(out.String(), "ready") })

	cancel()

	select {
	case err := <-done:
		if err == nil {
			t.Error("err = nil, want an error for a killed tool")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the tool that ignores SIGTERM was not killed")
	}
}

func TestExecForegroundToolThatExitsByItselfGetsNoSignal(t *testing.T) {
	t.Parallel()
	needSh(t)
	// The terminal sends Ctrl+C to a foreground tool by itself. The grace time
	// gives the tool room to exit before `ck` sends any signal.
	r := &Exec{GraceDelay: 5 * time.Second}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	out := &syncWriter{}

	err := r.Run(ctx, Cmd{
		Name:       "sh",
		Args:       []string{"-c", "trap 'echo stopped' TERM; sleep 0.2; echo done"},
		Stdout:     out,
		Foreground: true,
	})

	if err != nil {
		t.Errorf("err = %v, want nil", err)
	}
	if got := out.String(); got != "done\n" {
		t.Errorf("stdout = %q, want %q", got, "done\n")
	}
}

func TestLoggedWritesEachCallBeforeItRuns(t *testing.T) {
	t.Parallel()
	var log bytes.Buffer
	r := Logged{Runner: &Fake{}, Log: &log}

	_ = r.Run(context.Background(), Cmd{Name: "sh", Args: []string{"-c", "exit 0", "it's"}})

	want := "+ sh -c 'exit 0' 'it'\\''s'\n"
	if log.String() != want {
		t.Errorf("log = %q, want %q", log.String(), want)
	}
}

func TestNeedNamesEachMissingToolWithItsInstallHint(t *testing.T) {
	t.Parallel()
	r := &Fake{Missing: []string{"rsync", "session-manager-plugin"}}

	err := Need(r, SSH, Rsync, SessionManagerPlugin)

	if err == nil {
		t.Fatal("Need returned nil, want an error for the missing tools")
	}
	msg := err.Error()
	for _, want := range []string{"rsync is not installed", Rsync.Hint, "session-manager-plugin is not installed", SessionManagerPlugin.Hint} {
		if !strings.Contains(msg, want) {
			t.Errorf("error %q does not contain %q", msg, want)
		}
	}
	if strings.Contains(msg, "ssh is not installed") {
		t.Errorf("error %q names ssh, which is installed", msg)
	}
}

func TestNeedPassesWhenEveryToolIsInstalled(t *testing.T) {
	t.Parallel()
	if err := Need(&Fake{}, AWS, SSH); err != nil {
		t.Errorf("Need = %v, want nil", err)
	}
}

func TestFakeRecordsCallsAndWritesItsResult(t *testing.T) {
	t.Parallel()
	f := &Fake{Handle: func(_ context.Context, c Cmd) Result {
		if c.Name == "aws" {
			return Result{Stdout: "{}", Code: 0}
		}
		return Result{Code: 2, Stderr: "bad"}
	}}

	out, err := f.Output(context.Background(), Cmd{Name: "aws", Args: []string{"sts"}})
	if err != nil || string(out) != "{}" {
		t.Fatalf("Output = %q, %v", out, err)
	}
	err = f.Run(context.Background(), Cmd{Name: "ssh"})
	if ExitCode(err) != 2 {
		t.Errorf("ExitCode = %d, want 2", ExitCode(err))
	}
	if got := f.Names(); strings.Join(got, ",") != "aws,ssh" {
		t.Errorf("calls = %v, want aws,ssh", got)
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestRsyncHintNamesWSLOnWindows(t *testing.T) {
	t.Parallel()
	if got := rsyncHint("windows"); !strings.Contains(got, "WSL") || !strings.Contains(got, "rsync port") {
		t.Errorf("rsyncHint(windows) = %q, want it to name WSL and an rsync port", got)
	}
	if got := rsyncHint("linux"); !strings.Contains(got, "brew install rsync") {
		t.Errorf("rsyncHint(linux) = %q", got)
	}
}

func TestExecEndsAChildProcessWhenTheContextEnds(t *testing.T) {
	t.Parallel()
	// The child is the test binary, so the check runs on every system. On
	// Windows the stop is a kill.
	r := &Exec{StopDelay: 2 * time.Second}
	ctx, cancel := context.WithCancel(context.Background())
	out := &syncWriter{}
	done := make(chan error, 1)
	go func() {
		done <- r.Run(ctx, Cmd{
			Name:   os.Args[0],
			Args:   []string{"-test.run=^TestHelperProcess$"},
			Env:    []string{"CK_TEST_HELPER=sleep"},
			Stdout: out,
		})
	}()
	waitFor(t, func() bool { return strings.Contains(out.String(), "ready") })

	cancel()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want context.Canceled", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the child did not end after the context ended")
	}
}
