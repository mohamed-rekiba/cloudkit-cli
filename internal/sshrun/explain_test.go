package sshrun

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

// explaining sets the Explain hook of the client, and returns the commands
// that the hook got.
func (h *harness) explaining() *[]string {
	var got []string
	h.client.Explain = func(cmds ...run.Cmd) error {
		for _, c := range cmds {
			got = append(got, c.String())
		}
		return nil
	}
	return &got
}

// holdLock takes the lock name, as a running tunnel or sync would.
func (h *harness) holdLock(name string) {
	h.t.Helper()
	held, err := Acquire(filepath.Join(h.dir, name))
	if err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(func() { _ = held.Release() })
}

func TestTunnelWithExplainShowsTheSSHCommandAndStartsNothing(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	got := h.explaining()
	// A running tunnel holds the lock. Explaining one changes nothing, so it
	// needs no lock.
	h.holdLock(TunnelLock("ec2-tunnel"))

	err := h.client.Tunnel(context.Background(), "ec2-tunnel")

	if err != nil {
		t.Fatalf("Tunnel = %v", err)
	}
	want := "ssh -N -o ServerAliveInterval=10 -o ServerAliveCountMax=3 -o ExitOnForwardFailure=yes -o ConnectTimeout=20 ec2-tunnel"
	if len(*got) != 1 || (*got)[0] != want {
		t.Errorf("explained = %v, want [%s]", *got, want)
	}
	if ran := h.calls("ssh -N"); len(ran) != 0 {
		t.Errorf("ssh ran: %v", ran)
	}
}

func TestSyncWithExplainShowsTheRsyncCommandAndStartsNothing(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	got := h.explaining()
	h.holdLock(SyncLock("ec2-sync", "/data"))
	src := localDir(t) + "/"

	err := h.client.Sync(context.Background(), SyncOptions{Source: src, Dest: "ec2-sync:/data", DryRun: true})

	if err != nil {
		t.Fatal(err)
	}
	want := `rsync -az --partial -e 'ssh -o ServerAliveInterval=10 -o ServerAliveCountMax=3 -o ConnectTimeout=20' --dry-run ` + shellWord(src) + " ec2-sync:/data"
	if len(*got) != 1 || (*got)[0] != want {
		t.Errorf("explained = %v\nwant [%s]", *got, want)
	}
	if ran := h.calls("rsync"); len(ran) != 0 {
		t.Errorf("rsync ran: %v", ran)
	}
}

func TestSyncBetweenTwoInstancesWithExplainShowsBothPasses(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	got := h.explaining()
	h.client.CacheDir = filepath.Join(h.dir, "cache")

	err := h.client.Sync(context.Background(), SyncOptions{Source: "i-0aaaaaaaaaaaaaaa1:/data", Dest: "i-0bbbbbbbbbbbbbbb1:/backup"})

	if err != nil {
		t.Fatal(err)
	}
	relay := filepath.Join(h.client.CacheDir, "relay", RelayFolder("i-0aaaaaaaaaaaaaaa1", "/data"))
	if len(*got) != 2 || !strings.HasSuffix((*got)[0], " i-0aaaaaaaaaaaaaaa1:/data/ "+shellWord(relay+"/")) || !strings.HasSuffix((*got)[1], " "+shellWord(relay+"/")+" i-0bbbbbbbbbbbbbbb1:/backup/") {
		t.Errorf("explained = %v, want the pass to the relay folder, then the pass from it", *got)
	}
	if ran := h.calls("rsync"); len(ran) != 0 {
		t.Errorf("rsync ran: %v", ran)
	}
	if _, err := os.Stat(relay); !os.IsNotExist(err) {
		t.Errorf("the relay folder exists (err = %v): --explain must write nothing", err)
	}
}

func TestExplainChecksNoCredentials(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		run  func(c *Client, local string) error
	}{
		{"tunnel", func(c *Client, _ string) error { return c.Tunnel(context.Background(), "ec2-tunnel") }},
		{"sync", func(c *Client, local string) error {
			return c.Sync(context.Background(), SyncOptions{Source: "ec2-sync:/data", Dest: local})
		}},
		{"sync between two instances", func(c *Client, _ string) error {
			return c.Sync(context.Background(), SyncOptions{Source: "i-0aaaaaaaaaaaaaaa1:/data", Dest: "i-0bbbbbbbbbbbbbbb1:/backup"})
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			got := h.explaining()
			h.client.CacheDir = filepath.Join(h.dir, "cache")
			// The check would fail. It only says yes or no, so --explain skips it.
			h.cloud.credsErr = errors.New("expired")
			h.cloud.ipErr = errors.New("no network")

			if err := tt.run(h.client, localDir(t)); err != nil {
				t.Fatalf("err = %v, want the command", err)
			}
			if len(*got) == 0 {
				t.Error("explained nothing")
			}
			if len(h.cloud.credsSeen) != 0 {
				t.Errorf("checked the credentials of %v, want no check", h.cloud.credsSeen)
			}
		})
	}
}
