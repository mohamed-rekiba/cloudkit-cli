package ui

import "testing"

func TestCommandTextLaysOutAToolCall(t *testing.T) {
	t.Parallel()
	ssm := []string{"aws", "ssm", "start-session", "--target", "i-0123456789abcdef0", "--profile", "my-profile", "--region", "us-east-1"}
	tests := []struct {
		name  string
		words []string
		multi bool
		want  string
	}{
		{"one line", ssm, false, "aws ssm start-session --target i-0123456789abcdef0 --profile my-profile --region us-east-1"},
		{"one flag on each line", ssm, true, "aws ssm start-session \\\n  --target i-0123456789abcdef0 \\\n  --profile my-profile \\\n  --region us-east-1"},
		{"a flag with no value", []string{"gcloud", "compute", "ssh", "vm-1", "--tunnel-through-iap", "--zone", "us-central1-b"}, true,
			"gcloud compute ssh vm-1 \\\n  --tunnel-through-iap \\\n  --zone us-central1-b"},
		{"no flags stays on one line", []string{"aws", "sso", "login"}, true, "aws sso login"},
		{"the words after -- stay together", []string{"ssh", "-N", "my-host", "--", "uptime", "-a"}, true, "ssh \\\n  -N my-host \\\n  -- uptime -a"},
		{"a quoted value stays whole", []string{"aws", "ssm", "start-session", "--parameters", `'{"portNumber":["5432"]}'`}, true,
			"aws ssm start-session \\\n  --parameters '{\"portNumber\":[\"5432\"]}'"},
		{"no words", nil, true, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := CommandText(tt.words, tt.multi); got != tt.want {
				t.Errorf("CommandText() =\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}
