package aws

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"text/template"
)

// ServerSetup holds the choices that `ck aws ec2 prepare` turns into a
// script.
type ServerSetup struct {
	User string // the OS user that opens tunnels, with no shell
	Port int    // the only port that this user may listen on
}

// osUser matches the strict form of a name that useradd takes: it starts with
// a lower case letter or "_", and it has 32 characters at most. The strict
// form also keeps the name safe inside a shell string.
var osUser = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)

// SyncUser is the OS user that `ck sync` connects as. It is the default user
// of Amazon Linux, so the prepare step does not make it.
const SyncUser = "ec2-user"

// Validate rejects a value that is unsafe or wrong before it goes into the
// script. The script runs as root, so the check is the only guard.
func (s ServerSetup) Validate() error {
	if !osUser.MatchString(s.User) {
		return fmt.Errorf("--tunnel-user %q is not a valid tunnel user name: use lower case letters, digits, _ and -, from 1 to 32 characters, and start with a letter or _", s.User)
	}
	if s.User == "root" || s.User == SyncUser {
		return fmt.Errorf("--tunnel-user must not be %s: the tunnel user has no shell, and %s is for sync", s.User, SyncUser)
	}
	if s.Port < 1 || s.Port > 65535 {
		return fmt.Errorf("--port needs a port from 1 to 65535 (got %d)", s.Port)
	}
	return nil
}

// Script renders the shell script that prepares the instance. It calls
// Validate first, so each value is safe inside single quotes and inside the
// sshd file.
func (s ServerSetup) Script() (string, error) {
	if err := s.Validate(); err != nil {
		return "", err
	}
	var b bytes.Buffer
	if err := serverScript.Execute(&b, s); err != nil {
		return "", fmt.Errorf("build the setup script: %w", err)
	}
	return b.String(), nil
}

var serverScript = template.Must(template.New("server").Parse(`#!/bin/bash
set -eu

TUNNEL_USER='{{.User}}'
PORT='{{.Port}}'
CONF=/etc/ssh/sshd_config.d/60-cloudkit-tunnel.conf
SSHD_CONFIG=/etc/ssh/sshd_config
AGENT_PAGE='https://docs.aws.amazon.com/AWSEC2/latest/UserGuide/ec2-instance-connect-set-up.html'

# CHANGED means sshd needs a reload. CONF_CHANGED means this run wrote the
# sshd file, so a failed check must put the old file back.
CHANGED=0
CONF_CHANGED=0
HAD_CONF=0
NEW=$(mktemp)
BACKUP=$(mktemp)
trap 'rm -f "$NEW" "$BACKUP"' EXIT

say() { printf 'ck: %s\n' "$*"; }
die() { printf 'ck: %s\n' "$*" >&2; exit 1; }
rollback() {
  if [ "$CONF_CHANGED" = 1 ]; then
    if [ "$HAD_CONF" = 1 ]; then
      cp -p "$BACKUP" "$CONF"
    else
      rm -f "$CONF"
    fi
    say "put the old sshd file back"
  fi
}

# Step 1: check the system.
os_id=$(grep -E '^ID=' /etc/os-release | head -n 1 | cut -d= -f2 | tr -d '"')
os_ver=$(grep -E '^VERSION_ID=' /etc/os-release | head -n 1 | cut -d= -f2 | tr -d '"')
case "${os_id}:${os_ver}" in
  amzn:2023) PKG=dnf ;;
  amzn:2) PKG=yum ;;
  *) die "this system (${os_id:-unknown} ${os_ver:-unknown}) is not Amazon Linux 2023 or 2. Install the EC2 Instance Connect agent by hand: ${AGENT_PAGE}" ;;
esac

# Step 2: install the EC2 Instance Connect agent. The package adds lines to
# the end of the main sshd file, so nothing else changes before this.
if rpm -q ec2-instance-connect >/dev/null 2>&1; then
  say "agent is installed"
else
  "$PKG" install -y ec2-instance-connect
  say "installed the EC2 Instance Connect agent"
  CHANGED=1
fi

# Step 3: check the tunnel limits. They need Include (OpenSSH 8.2) and
# PermitListen (OpenSSH 7.8). Amazon Linux 2 has OpenSSH 7.4.
if [ "$os_ver" = 2 ]; then
  die "Amazon Linux 2 has OpenSSH 7.4, which has no PermitListen and no Include. Tunnel setup stops here. Sync works: run ck aws ec2 host add"
fi
ssh_ver=$(/usr/sbin/sshd -? 2>&1 | sed -n 's/^OpenSSH_\([0-9][0-9]*\)\.\([0-9][0-9]*\).*/\1 \2/p' | head -n 1)
[ -n "$ssh_ver" ] || die "cannot read the OpenSSH version of this instance"
ssh_major=${ssh_ver% *}
ssh_minor=${ssh_ver#* }
if [ "$ssh_major" -lt 8 ] || { [ "$ssh_major" -eq 8 ] && [ "$ssh_minor" -lt 2 ]; }; then
  die "OpenSSH ${ssh_major}.${ssh_minor} is too old for the tunnel limits: they need 8.2 or newer"
fi
if ! grep -Eq '^[[:space:]]*Include[[:space:]]+/etc/ssh/sshd_config\.d/' "$SSHD_CONFIG"; then
  die "${SSHD_CONFIG} has no Include line for /etc/ssh/sshd_config.d/*.conf, so sshd would not read the tunnel file"
fi

# Step 4: make the tunnel user, with no password.
if id -u "$TUNNEL_USER" >/dev/null 2>&1; then
  say "user ${TUNNEL_USER} exists"
else
  useradd --create-home --shell /sbin/nologin "$TUNNEL_USER"
  say "made user ${TUNNEL_USER}"
  CHANGED=1
fi

# Step 5: write the sshd file. Keep the old file for the rollback.
cat >"$NEW" <<'CK_EOF'
Match User {{.User}}
    AllowTcpForwarding remote
    PermitListen {{.Port}}
    GatewayPorts clientspecified
    ForceCommand /bin/false
    PermitTTY no
    X11Forwarding no
    AllowAgentForwarding no
    AllowStreamLocalForwarding no
CK_EOF
if [ -f "$CONF" ] && cmp -s "$NEW" "$CONF"; then
  say "sshd file is up to date"
else
  if [ -f "$CONF" ]; then
    cp -p "$CONF" "$BACKUP"
    HAD_CONF=1
  fi
  install -m 0600 -o root -g root "$NEW" "$CONF"
  CONF_CHANGED=1
  CHANGED=1
  say "wrote ${CONF}"
fi

# Step 6: check the syntax. On a failure, put the old file back, and stop
# before the reload.
if ! out=$(/usr/sbin/sshd -t 2>&1); then
  rollback
  die "sshd rejected the config. Nothing was reloaded. ${out}"
fi

# Step 7: check the result for the tunnel user. This catches a file that
# sshd does not read.
if ! eff=$(/usr/sbin/sshd -T -C "user=${TUNNEL_USER},host=localhost,addr=127.0.0.1" 2>&1) \
  || ! printf '%s\n' "$eff" | grep -Fxq 'allowtcpforwarding remote' \
  || ! printf '%s\n' "$eff" | grep -Fxq "permitlisten *:${PORT}"; then
  rollback
  die "sshd does not give ${TUNNEL_USER} the limits (allowtcpforwarding remote, permitlisten *:${PORT}). Nothing was reloaded"
fi

# Step 8: reload sshd, only when something changed.
if [ "$CHANGED" = 1 ]; then
  systemctl reload sshd || die "the sshd reload failed"
  say "reloaded sshd"
else
  say "nothing changed"
fi
say "done"
`))

type policy struct {
	Version   string      `json:"Version"`
	Statement []statement `json:"Statement"`
}

type statement struct {
	Effect    string         `json:"Effect"`
	Action    string         `json:"Action"`
	Resource  any            `json:"Resource"`
	Condition map[string]any `json:"Condition,omitempty"`
}

// ServerPolicy returns the IAM policy that a developer needs for the
// instance. It lets the developer push a key for the tunnel user and for
// SyncUser only, and open an SSM session to this instance only. The third
// statement limits the data channel to the session of the same user.
func ServerPolicy(region, account, instanceID, tunnelUser string) string {
	osUsers := []string{tunnelUser, SyncUser}
	inst := fmt.Sprintf("arn:aws:ec2:%s:%s:instance/%s", region, account, instanceID)
	p := policy{Version: "2012-10-17", Statement: []statement{
		{
			Effect:    "Allow",
			Action:    "ec2-instance-connect:SendSSHPublicKey",
			Resource:  inst,
			Condition: map[string]any{"StringEquals": map[string]any{"ec2:osuser": osUsers}},
		},
		{
			Effect:   "Allow",
			Action:   "ssm:StartSession",
			Resource: []string{inst, fmt.Sprintf("arn:aws:ssm:%s::document/AWS-StartSSHSession", region)},
		},
		{
			Effect:    "Allow",
			Action:    "ssmmessages:OpenDataChannel",
			Resource:  "arn:aws:ssm:*:*:session/*",
			Condition: map[string]any{"StringEquals": map[string]any{"ssm:resourceTag/aws:ssmmessages:session-id": "${aws:userid}"}},
		},
	}}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		// The policy holds only strings and maps, which always encode.
		panic(fmt.Sprintf("encode the policy: %v", err))
	}
	return string(b)
}
