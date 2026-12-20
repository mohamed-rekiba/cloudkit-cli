package jobtest

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
)

// RunCloud tests the parts of one cloud with calls that need no network and
// no data: the names in Info, the help text, the flags of Flagger, and the
// answers that a part gives without a call. Every cloud runs it: AWS and GCP
// in process, and a plugin over gRPC. A test that has fake cloud data adds
// more checks after it.
func RunCloud(t *testing.T, c job.Parts) {
	t.Helper()
	info := c.Info()
	for name, v := range map[string]string{
		"Key": info.Key, "Badge": info.Badge, "Group": info.Group,
		"Path": info.Path, "Short": info.Short,
	} {
		if strings.TrimSpace(v) == "" {
			t.Errorf("Info.%s is empty", name)
		}
	}
	if !strings.HasPrefix(info.Path, "ck ") || !strings.HasSuffix(info.Path, " "+info.Group) {
		t.Errorf("Info.Path = %q, want %q, then the group %q", info.Path, "ck <cloud>", info.Group)
	}
	for _, tool := range info.Tools {
		if tool.Name == "" || tool.Hint == "" {
			t.Errorf("a tool in Info.Tools has no name or no hint: %+v", tool)
		}
	}
	for name, text := range info.Text {
		if strings.TrimSpace(text.Short) == "" && strings.TrimSpace(text.Long) == "" && strings.TrimSpace(text.Wait) == "" {
			t.Errorf("Info.Text[%q] has no text", name)
		}
	}
	if f, ok := c.(job.Flagger); ok {
		checkFlags(t, f.Flags())
	}
	for _, a := range []job.Action{job.ActionStart, job.ActionStop, job.ActionRestart} {
		// A call with wait blocks until the work ends, so Waits must say true.
		if !c.Waits(a, true) {
			t.Errorf("Waits(%s, true) = false, want true", a)
		}
		_ = c.Waits(a, false)
	}
	_ = c.Place()
	checkExplain(t, c)
	for _, tunnel := range []bool{true, false} {
		if c.DefaultHost(tunnel) == "" {
			t.Errorf("DefaultHost(%v) is empty", tunnel)
		}
	}
	if p, ok := c.(job.Preparer); ok {
		if s, err := p.Script(job.PrepareParams{User: "tunnel", Port: 8080}); err != nil || strings.TrimSpace(s) == "" {
			t.Errorf("Script = %q, %v, want a script", s, err)
		}
	}
	if p, ok := c.(job.Proxier); ok {
		if p.CheckProxy("", "") == nil {
			t.Error("CheckProxy with no instance and no port passed, want an error")
		}
	}
}

// checkFlags validates the flag data of a cloud. Bad data shows only when the
// builder adds the flag, and then it can panic. This check fails sooner.
func checkFlags(t *testing.T, flags []job.Flag) {
	t.Helper()
	valid := []job.FlagType{job.FlagString, job.FlagStrings, job.FlagBool, job.FlagInt}
	seen := map[string]bool{}
	for _, f := range flags {
		key := f.Job + " --" + f.Name
		if f.Job == "" || f.Name == "" || strings.TrimSpace(f.Usage) == "" {
			t.Errorf("flag %q needs a job, a name, and a usage", key)
		}
		if seen[key] {
			t.Errorf("flag %q is declared twice", key)
		}
		seen[key] = true
		if !slices.Contains(valid, f.Type) {
			t.Errorf("flag %q has the type %q", key, f.Type)
		}
		if f.Type == job.FlagInt && f.Default != "" {
			if _, err := strconv.Atoi(f.Default); err != nil {
				t.Errorf("flag %q has the default %q, not a number", key, f.Default)
			}
		}
	}
}

// checkExplain tests the answers of the Explainer part. They need no call,
// so they work here with no cloud data.
func checkExplain(t *testing.T, c job.Parts) {
	t.Helper()
	steps, err := c.ExplainList(job.ListFilter{})
	if err != nil || len(steps) == 0 {
		t.Errorf("ExplainList = %v, %v, want at least one step", steps, err)
	}
	for _, s := range steps {
		if (s.Tool == "") == (s.Note == "") {
			t.Errorf("ExplainList step %+v must have a tool or a note, not both", s)
		}
	}
	// An empty name never says enough: the builder must look it up.
	if inst, ok := c.ExplainFind(""); ok {
		t.Errorf("ExplainFind(\"\") = %+v, true; want false", inst)
	}
}
