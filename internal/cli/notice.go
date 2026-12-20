package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/selfupdate"
)

const (
	// noticeInterval keeps the check rare: one lookup for each day.
	noticeInterval = 24 * time.Hour
	// noticeLookupLimit stops a lookup on a network that hangs.
	noticeLookupLimit = 2 * time.Second
	// noticeWait is the longest pause that a finished command adds to wait for
	// the lookup.
	noticeWait = 300 * time.Millisecond
	// noticeCacheFile is the file of the last check, in the cache folder.
	noticeCacheFile = "update-check.json"
)

// noticeCache is the JSON in the cache file: the time of the last check, and
// the latest release that it saw.
type noticeCache struct {
	CheckedAt time.Time `json:"checked_at"`
	Latest    string    `json:"latest"`
}

// notice is the update check of one run. It must never slow down or fail a
// command, so it runs in three steps:
//  1. startNotice reads the cache file, one small read.
//  2. If the cache is older than a day, startNotice saves the time of this
//     check first, then looks up the latest release in a goroutine while the
//     command runs.
//  3. finish waits for the lookup for noticeWait at most, and drops a late
//     answer. The time was saved in step 2, so a slow network costs one short
//     wait for each day, not for each run.
//
// Every error is dropped. The notice is only a hint.
type notice struct {
	a       *env
	current selfupdate.Version
	path    string
	cache   noticeCache
	result  chan selfupdate.Version // nil when no lookup runs
	cancel  context.CancelFunc
}

// startNotice returns the check for cmd, or nil when none applies.
func (a *env) startNotice(cmd *cobra.Command) *notice {
	if !a.noticeAllowed(cmd) {
		return nil
	}
	current, err := selfupdate.ParseVersion(a.deps.Build.Version)
	if err != nil { // a development build has no release number to compare
		return nil
	}
	dir := a.CacheDir()
	if dir == "" {
		return nil
	}
	n := &notice{a: a, current: current, path: filepath.Join(dir, noticeCacheFile)}
	n.cache = n.read()
	if a.Now().Sub(n.cache.CheckedAt) < noticeInterval {
		return n
	}

	prev := n.cache
	n.cache.CheckedAt = a.Now()
	n.write(n.cache)
	ctx, cancel := context.WithTimeout(cmd.Context(), noticeLookupLimit)
	n.cancel = cancel
	// The buffer of one lets the goroutine end even after finish stopped waiting.
	n.result = make(chan selfupdate.Version, 1)
	go func() {
		v, err := a.updateClient().Latest(ctx)
		if err == nil {
			n.result <- v
		}
		close(n.result)
	}()
	n.cache.Latest = prev.Latest
	return n
}

// noticeAllowed keeps the notice out of places where output is data or where
// another program calls ck: JSON, a script, a pipe, and commands that run on
// their own.
func (a *env) noticeAllowed(cmd *cobra.Command) bool {
	if !a.Deps.Terminal || a.G.Output.JSON() || a.Getenv("CK_NO_UPDATE_CHECK") == "1" {
		return false
	}
	if f := cmd.Flags().Lookup("export"); f != nil && f.Changed {
		return false // a script evaluates stdout, so stdout must hold only shell code
	}
	if cmd.Name() == "proxy" { // ssh runs it on every connect
		return false
	}
	top := cmd
	for top.HasParent() && top.Parent().HasParent() {
		top = top.Parent()
	}
	switch top.Name() {
	case "update", "shell", "completion", "__complete", "__completeNoDesc":
		return false
	}
	return true
}

// finish prints the notice when a newer release exists. It runs after the
// command, so the notice never comes before the output.
func (n *notice) finish() {
	if n == nil {
		return
	}
	if n.cancel != nil {
		defer n.cancel()
	}
	if n.result != nil {
		wait := n.a.deps.NoticeWait
		if wait == 0 {
			wait = noticeWait
		}
		timer := time.NewTimer(wait)
		defer timer.Stop()
		select {
		case v, ok := <-n.result:
			if ok {
				n.cache.Latest = v.String()
				n.write(n.cache)
			}
		case <-timer.C:
		}
	}
	latest, err := selfupdate.ParseVersion(n.cache.Latest)
	if err != nil || latest.Compare(n.current) <= 0 {
		return
	}
	n.a.UI().Info("A new release of ck is out: %s -> %s. Run: ck update", n.current, latest)
}

// read returns the cache. A missing or bad file gives the zero value, which is
// older than a day, so a new lookup starts.
func (n *notice) read() noticeCache {
	var c noticeCache
	data, err := os.ReadFile(n.path)
	if err != nil || json.Unmarshal(data, &c) != nil {
		return noticeCache{}
	}
	return c
}

// write saves c through a temp file and a rename, so a second run never reads
// half a file. It drops errors: a cache that ck cannot write only costs one
// more lookup.
func (n *notice) write(c noticeCache) {
	data, err := json.Marshal(c)
	if err != nil || os.MkdirAll(filepath.Dir(n.path), 0o700) != nil {
		return
	}
	tmp, err := os.CreateTemp(filepath.Dir(n.path), ".update-check-*")
	if err != nil {
		return
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if werr != nil || cerr != nil || os.Rename(tmp.Name(), n.path) != nil {
		_ = os.Remove(tmp.Name())
	}
}
