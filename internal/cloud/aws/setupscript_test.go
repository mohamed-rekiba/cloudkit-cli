package aws

import (
	"encoding/json"
	"strings"
	"testing"
)

func mustScript(t *testing.T, user string, port int) string {
	t.Helper()
	s, err := (ServerSetup{User: user, Port: port}).Script()
	if err != nil {
		t.Fatalf("Script(%q, %d): %v", user, port, err)
	}
	return s
}

func TestScriptHasTheConfigFromTheFlags(t *testing.T) {
	t.Parallel()
	s := mustScript(t, "tunnel", 8080)
	want := `Match User tunnel
    AllowTcpForwarding remote
    PermitListen 8080
    GatewayPorts clientspecified
    ForceCommand /bin/false
    PermitTTY no
    X11Forwarding no
    AllowAgentForwarding no
    AllowStreamLocalForwarding no
`
	if !strings.Contains(s, want) {
		t.Errorf("script has no Match block:\n%s", s)
	}
	if !strings.Contains(s, "/etc/ssh/sshd_config.d/60-cloudkit-tunnel.conf") {
		t.Error("script does not name the drop-in file")
	}

	other := mustScript(t, "dev_tunnel-2", 2222)
	for _, w := range []string{"Match User dev_tunnel-2\n", "PermitListen 2222\n", "TUNNEL_USER='dev_tunnel-2'", "PORT='2222'"} {
		if !strings.Contains(other, w) {
			t.Errorf("script lacks %q", w)
		}
	}
}

func TestScriptStartsSafely(t *testing.T) {
	t.Parallel()
	s := mustScript(t, "tunnel", 8080)
	if !strings.HasPrefix(s, "#!/bin/bash\nset -eu\n") {
		t.Errorf("script must start with a shebang and set -eu:\n%.80s", s)
	}
}

// at finds sub in the script and returns its offset. The script has a fixed
// order of steps, and the tests compare offsets to check that order.
func at(t *testing.T, s, sub string) int {
	t.Helper()
	i := strings.Index(s, sub)
	if i < 0 {
		t.Fatalf("script lacks %q", sub)
	}
	return i
}

func TestScriptRunsTheStepsInOrder(t *testing.T) {
	t.Parallel()
	s := mustScript(t, "tunnel", 8080)
	steps := []string{
		"# Step 1: check the system",
		"# Step 2: install the EC2 Instance Connect agent",
		"# Step 3: check the tunnel limits",
		"# Step 4: make the tunnel user",
		"# Step 5: write the sshd file",
		"# Step 6: check the syntax",
		"# Step 7: check the result",
		"# Step 8: reload sshd",
	}
	prev := -1
	for _, st := range steps {
		i := at(t, s, st)
		if i <= prev {
			t.Errorf("%q is out of order", st)
		}
		prev = i
	}
}

func TestScriptStopsOnAnOtherSystem(t *testing.T) {
	t.Parallel()
	s := mustScript(t, "tunnel", 8080)
	for _, w := range []string{
		"amzn:2023) PKG=dnf",
		"amzn:2) PKG=yum",
		"https://docs.aws.amazon.com/AWSEC2/latest/UserGuide/ec2-instance-connect-set-up.html",
		"Install the EC2 Instance Connect agent by hand",
	} {
		if !strings.Contains(s, w) {
			t.Errorf("script lacks %q", w)
		}
	}
	// The agent installs its own sshd lines, so it must go in before the user
	// and the sshd file, or its lines could undo ours.
	agent := at(t, s, "install -y ec2-instance-connect")
	if agent > at(t, s, "useradd") || agent > at(t, s, `install -m 0600`) {
		t.Error("the agent install must come before the user and the sshd file")
	}
}

func TestScriptStopsOnAmazonLinux2BeforeTheUser(t *testing.T) {
	t.Parallel()
	s := mustScript(t, "tunnel", 8080)
	stop := at(t, s, `"$os_ver" = 2 ]`)
	if stop > at(t, s, "useradd") {
		t.Error("the Amazon Linux 2 stop must come before the user is made")
	}
	if !strings.Contains(s, "ck aws ec2 host add") {
		t.Error("the stop message must name host add, which works on Amazon Linux 2")
	}
	if !strings.Contains(s, "sshd_config.d/") || !strings.Contains(s, "OpenSSH") {
		t.Error("the script must check Include and the OpenSSH version")
	}
}

func TestScriptRollsBackWithoutReloadOnAFailedSyntaxCheck(t *testing.T) {
	t.Parallel()
	s := mustScript(t, "tunnel", 8080)
	check := at(t, s, "sshd -t")
	block := s[check:]
	// A bad file must be put back before sshd reloads, or sshd would load it.
	rb := strings.Index(block, "rollback")
	reload := strings.Index(block, "systemctl reload sshd")
	if rb < 0 || reload < 0 || rb > reload {
		t.Fatalf("the rollback must come before the reload:\n%s", block)
	}
	if strings.Count(s, "systemctl reload sshd") != 1 {
		t.Error("the script must reload sshd in one place only")
	}
	// The failed syntax check rolls back and then stops the script, so the
	// reload below is out of reach.
	line := block[:strings.Index(block, "\n# Step 7")]
	if !strings.Contains(line, "rollback") || !strings.Contains(line, "die ") {
		t.Errorf("a failed sshd -t must roll back and stop:\n%s", line)
	}
}

func TestScriptRollsBackOnAFailedEffectiveConfigCheck(t *testing.T) {
	t.Parallel()
	s := mustScript(t, "tunnel", 8080)
	i := at(t, s, "# Step 7")
	step := s[i:strings.Index(s, "# Step 8")]
	for _, w := range []string{
		`sshd -T -C "user=${TUNNEL_USER},host=localhost,addr=127.0.0.1"`,
		"'allowtcpforwarding remote'",
		`"permitlisten *:${PORT}"`,
		"rollback",
		"die ",
	} {
		if !strings.Contains(step, w) {
			t.Errorf("step 7 lacks %q:\n%s", w, step)
		}
	}
}

func TestScriptChangesNothingOnASecondRun(t *testing.T) {
	t.Parallel()
	s := mustScript(t, "tunnel", 8080)
	for _, w := range []string{
		`rpm -q ec2-instance-connect`, // skips the install when it is there
		`id -u "$TUNNEL_USER"`,        // skips the user when it exists
		`cmp -s "$NEW" "$CONF"`,       // skips the write when the file is equal
		`if [ "$CHANGED" = 1 ]; then`, // skips the reload when nothing changed
		`say "nothing changed"`,
		`say "sshd file is up to date"`,
		`say "user ${TUNNEL_USER} exists"`,
		`say "agent is installed"`,
		`useradd --create-home --shell /sbin/nologin "$TUNNEL_USER"`,
	} {
		if !strings.Contains(s, w) {
			t.Errorf("script lacks %q", w)
		}
	}
	// Indented lines sit inside an if, so a second run does not repeat them.
	for _, cmd := range []string{"install -y ec2-instance-connect", "useradd "} {
		line := lineWith(t, s, cmd)
		if !strings.HasPrefix(line, "  ") {
			t.Errorf("%q must sit inside a guard, got a bare line", cmd)
		}
	}
}

func lineWith(t *testing.T, s, sub string) string {
	t.Helper()
	i := at(t, s, sub)
	start := strings.LastIndex(s[:i], "\n") + 1
	end := strings.Index(s[i:], "\n")
	return strings.TrimRight(s[start:i+end], " \t")
}

func TestScriptQuotesTheValues(t *testing.T) {
	t.Parallel()
	s := mustScript(t, "tunnel", 8080)
	for _, w := range []string{`id -u "$TUNNEL_USER"`, `"$CONF"`, `useradd --create-home --shell /sbin/nologin "$TUNNEL_USER"`} {
		if !strings.Contains(s, w) {
			t.Errorf("script lacks the quoted use %q", w)
		}
	}
}

func TestScriptRejectsBadValues(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		user string
		port int
		want string
	}{
		{"empty user", "", 8080, "tunnel user"},
		{"upper case", "Tunnel", 8080, "tunnel user"},
		{"starts with a digit", "1tunnel", 8080, "tunnel user"},
		{"has a space", "tun nel", 8080, "tunnel user"},
		{"has a quote", "tun'nel", 8080, "tunnel user"},
		{"has a semicolon", "a;rm", 8080, "tunnel user"},
		{"has a newline", "a\nb", 8080, "tunnel user"},
		{"too long", strings.Repeat("a", 33), 8080, "tunnel user"},
		{"root", "root", 8080, "root"},
		{"ec2-user", "ec2-user", 8080, "ec2-user"},
		{"port 0", "tunnel", 0, "port"},
		{"port too big", "tunnel", 65536, "port"},
		{"negative port", "tunnel", -1, "port"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := (ServerSetup{User: tt.user, Port: tt.port}).Script()
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want one with %q", err, tt.want)
			}
		})
	}
	for _, ok := range []string{"tunnel", "_svc", "dev-tunnel", "a", strings.Repeat("a", 32)} {
		if _, err := (ServerSetup{User: ok, Port: 1}).Script(); err != nil {
			t.Errorf("user %q: %v", ok, err)
		}
	}
	if _, err := (ServerSetup{User: "tunnel", Port: 65535}).Script(); err != nil {
		t.Errorf("port 65535: %v", err)
	}
}

func TestServerPolicy(t *testing.T) {
	t.Parallel()
	got := ServerPolicy("us-east-1", "111111111111", "i-0123456789abcdef0", "tunnel")
	var doc struct {
		Version   string
		Statement []struct {
			Condition map[string]map[string]json.RawMessage
		}
	}
	if err := json.Unmarshal([]byte(got), &doc); err != nil {
		t.Fatalf("policy is not JSON: %v\n%s", err, got)
	}
	if doc.Version != "2012-10-17" || len(doc.Statement) != 3 {
		t.Fatalf("policy = %s", got)
	}
	for _, w := range []string{
		`"ec2-instance-connect:SendSSHPublicKey"`,
		`"arn:aws:ec2:us-east-1:111111111111:instance/i-0123456789abcdef0"`,
		`"ssm:StartSession"`,
		`"arn:aws:ssm:us-east-1::document/AWS-StartSSHSession"`,
		`"ssmmessages:OpenDataChannel"`,
		`"arn:aws:ssm:*:*:session/*"`,
		`"ssm:resourceTag/aws:ssmmessages:session-id": "${aws:userid}"`,
	} {
		if !strings.Contains(got, w) {
			t.Errorf("policy lacks %s:\n%s", w, got)
		}
	}
	var users []string
	if err := json.Unmarshal(doc.Statement[0].Condition["StringEquals"]["ec2:osuser"], &users); err != nil {
		t.Fatal(err)
	}
	if len(users) != 2 || users[0] != "tunnel" || users[1] != "ec2-user" {
		t.Errorf("ec2:osuser = %v, want [tunnel ec2-user]", users)
	}
	if strings.Contains(got, "<") {
		t.Errorf("a placeholder is left:\n%s", got)
	}
}
