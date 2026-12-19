package plugin_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/plugin"
)

func TestDirFollowsTheRulesOfEachSystem(t *testing.T) {
	t.Parallel()
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	tests := []struct {
		name    string
		env     map[string]string
		goos    string
		want    string
		wantErr bool
	}{
		{"xdg", map[string]string{"XDG_DATA_HOME": "/x", "HOME": "/h"}, "linux", filepath.Join("/x", "cloudkit", "plugins"), false},
		{"home", map[string]string{"HOME": "/h"}, "darwin", filepath.Join("/h", ".local", "share", "cloudkit", "plugins"), false},
		{"userprofile", map[string]string{"USERPROFILE": "/u"}, "linux", filepath.Join("/u", ".local", "share", "cloudkit", "plugins"), false},
		{"windows", map[string]string{"LOCALAPPDATA": "/l", "HOME": "/h"}, "windows", filepath.Join("/l", "cloudkit", "plugins"), false},
		{"windows without LOCALAPPDATA", map[string]string{"USERPROFILE": "/u"}, "windows", filepath.Join("/u", ".local", "share", "cloudkit", "plugins"), false},
		{"no home", nil, "linux", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := plugin.Dir(env(tt.env), tt.goos)
			if (err != nil) != tt.wantErr || got != tt.want {
				t.Errorf("Dir = %q, %v, want %q, error %v", got, err, tt.want, tt.wantErr)
			}
		})
	}
}

func TestNameOfChecksTheFileName(t *testing.T) {
	t.Parallel()
	tests := []struct {
		file, want string
		ok         bool
		taken      []string
	}{
		{"/tmp/ck-cloud-my-cloud", "my-cloud", true, nil},
		{"ck-cloud-azure.exe", "azure", true, nil},
		{"my-cloud", "", false, nil},
		{"ck-cloud-", "", false, nil},
		{"ck-cloud-My_Cloud", "", false, nil},
		{"ck-cloud-aws", "", false, []string{"aws", "gcp"}},
		{"ck-cloud-aws", "aws", true, nil},
		{"ck-cloud-plugin", "", false, nil},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			t.Parallel()
			got, err := plugin.NameOf(tt.file, tt.taken...)
			if (err == nil) != tt.ok || got != tt.want {
				t.Errorf("NameOf(%q) = %q, %v", tt.file, got, err)
			}
		})
	}
}

func TestTheStoreKeepsEntriesInPluginsJSON(t *testing.T) {
	t.Parallel()
	s := plugin.Store{Dir: filepath.Join(t.TempDir(), "plugins")}
	if list, err := s.List(t.Context()); err != nil || len(list) != 0 {
		t.Fatalf("List of a new folder = %v, %v", list, err)
	}
	src := filepath.Join(t.TempDir(), "ck-cloud-b")
	if err := os.WriteFile(src, []byte("program b"), 0o600); err != nil {
		t.Fatal(err)
	}
	sum, err := plugin.FileSum(t.Context(), src)
	if err != nil {
		t.Fatal(err)
	}
	file, err := s.Install(t.Context(), src, "b", sum)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []plugin.Entry{{Name: "b", File: file, SHA256: sum}, {Name: "a", File: plugin.FileName("a"), SHA256: "00"}} {
		if err := s.Save(t.Context(), e); err != nil {
			t.Fatal(err)
		}
	}
	list, err := s.List(t.Context())
	if err != nil || len(list) != 2 || list[0].Name != "a" || list[1].Name != "b" {
		t.Fatalf("List = %+v, %v: want a, then b", list, err)
	}
	if got := s.State(t.Context(), list[1]); got != plugin.StateOK {
		t.Errorf("State of an unchanged program = %q", got)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(s.Dir, file))
		if err != nil || info.Mode().Perm() != 0o700 {
			t.Errorf("program mode = %v, %v: want 0700", info.Mode().Perm(), err)
		}
	}
	// A wrong sum must delete the copy, so no untrusted program stays.
	if _, err := s.Install(t.Context(), src, "c", "00"); err == nil {
		t.Error("Install with a wrong sum returned no error")
	}
	if _, err := os.Stat(filepath.Join(s.Dir, plugin.FileName("c"))); err == nil {
		t.Error("Install left the program after a wrong sum")
	}
	if err := s.Remove(t.Context(), "b"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.Dir, file)); err == nil {
		t.Error("Remove left the program")
	}
	if e, ok, _ := s.Get(t.Context(), "b"); ok {
		t.Errorf("Get(b) after Remove = %+v", e)
	}
	// Remove twice must work: the second call has nothing to delete.
	if err := s.Remove(t.Context(), "a"); err != nil {
		t.Errorf("Remove of a gone program: %v", err)
	}
}

func TestAStoreCallWithACanceledContextDoesNothing(t *testing.T) {
	t.Parallel()
	s := plugin.Store{Dir: filepath.Join(t.TempDir(), "plugins")}
	src := filepath.Join(t.TempDir(), "ck-cloud-x")
	if err := os.WriteFile(src, []byte("program"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	e := plugin.Entry{Name: "x", File: plugin.FileName("x"), SHA256: "00"}
	tests := []struct {
		name string
		call func() error
	}{
		{"List", func() error { _, err := s.List(ctx); return err }},
		{"Get", func() error { _, _, err := s.Get(ctx, "x"); return err }},
		{"Save", func() error { return s.Save(ctx, e) }},
		{"Remove", func() error { return s.Remove(ctx, "x") }},
		{"RemoveProgram", func() error { return s.RemoveProgram(ctx, e) }},
		{"Forget", func() error { return s.Forget(ctx, "x") }},
		{"Install", func() error { _, err := s.Install(ctx, src, "x", "00"); return err }},
		{"FileSum", func() error { _, err := plugin.FileSum(ctx, src); return err }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.call(); !errors.Is(err, context.Canceled) {
				t.Errorf("%s with a canceled context = %v, want context.Canceled", tt.name, err)
			}
		})
	}
	if _, err := os.Stat(s.Dir); err == nil {
		t.Error("a canceled call made the plugins folder")
	}
}
