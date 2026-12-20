package plugin_test

import "testing"

func TestAPluginCloudExplainsAPowerChange(t *testing.T) {
	store, e := install(t, "fake", "fake")

	code, out, errOut := runFake(t, store, e, "fake", "vm", "stop", "web-1", "--explain")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if want := "fakecloud stop-vm i-0001 --wait=false\n"; out != want {
		t.Errorf("stdout = %q, want %q", out, want)
	}
}

func TestAPluginCloudExplainsItsList(t *testing.T) {
	store, e := install(t, "fake", "fake")

	code, out, errOut := runFake(t, store, e, "fake", "vm", "ls", "--state", "running", "--explain")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if want := "fakecloud list-vms --state running\n"; out != want {
		t.Errorf("stdout = %q, want %q", out, want)
	}
}

func TestAPluginCloudExplainsItsSSHCommand(t *testing.T) {
	store, e := install(t, "fake", "fake")

	code, out, errOut := runFake(t, store, e, "fake", "vm", "ssh", "web-1", "--explain")

	if code != 0 || out != "fakeshell i-0001\n" {
		t.Errorf("code = %d, stdout = %q, stderr = %q, want the command of the plugin", code, out, errOut)
	}
}
