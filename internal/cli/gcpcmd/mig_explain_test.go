package gcpcmd

import "testing"

func TestMIGExplainPrintsTheGcloudWrites(t *testing.T) {
	t.Parallel()
	const managed = "gcloud compute instance-groups managed "
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"resize", []string{"resize", "web-mig", "5", "--region", "us-central1"},
			managed + "resize web-mig --size 5 --region us-central1\n"},
		{"resize and wait", []string{"resize", "web-mig", "0", "--zone", "us-central1-b", "--wait"},
			managed + "resize web-mig --size 0 --zone us-central1-b\n" + managed + "wait-until web-mig --stable --zone us-central1-b\n"},
		{"restart", []string{"restart", "web-mig", "--region", "us-central1", "--project", "my-project"},
			managed + "rolling-action restart web-mig --region us-central1 --project my-project\n"},
		{"recreate", []string{"recreate", "web-mig", "--region", "us-central1"},
			managed + "rolling-action replace web-mig --region us-central1\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newGCPEnv(t)

			// No --yes and no terminal: explaining asks nothing.
			code, out, errOut := runCLI(t, e.deps, append(append([]string{"gcp", "mig"}, tt.args...), "--explain")...)

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			if out != tt.want {
				t.Errorf("stdout =\n%s\nwant\n%s", out, tt.want)
			}
			e.noneStarting(t, "compute instance-groups managed resize", "compute instance-groups managed rolling-action", "compute instance-groups managed wait-until")
		})
	}
}

func TestMIGExplainPrintsTheGcloudReads(t *testing.T) {
	t.Parallel()
	const managed = "gcloud compute instance-groups managed "
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"ls", []string{"ls", "--region", "us-central1"}, managed + "list --regions us-central1 --format=json\n"},
		{"describe", []string{"describe", "web-mig", "--region", "us-central1"}, managed + "describe web-mig --region us-central1 --format=json\n"},
		{"instances", []string{"instances", "web-mig", "--zone", "us-central1-b"}, managed + "list-instances web-mig --zone us-central1-b --format=json\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newGCPEnv(t)

			code, out, errOut := runCLI(t, e.deps, append(append([]string{"gcp", "mig"}, tt.args...), "--explain")...)

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			if out != tt.want {
				t.Errorf("stdout =\n%s\nwant\n%s", out, tt.want)
			}
			e.noneStarting(t, "compute instance-groups managed list", "compute instance-groups managed describe")
		})
	}
}
