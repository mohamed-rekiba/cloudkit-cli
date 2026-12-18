# shellcheck shell=bash
# Resolve services dir when sourced (BASH_SOURCE is set when sourced)
if [[ -n "${BASH_SOURCE[0]:-}" ]]; then
  SERVICES_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
else
  SERVICES_DIR=$(cd "$(dirname "$0")" && pwd)
fi
export SERVICES_DIR

# _ec2_resolve_host HOST TOOL...
#
# Checks that each TOOL is installed, then reads HOST from ~/.ssh/config. Sets
# ssh_config and instance_id in the caller, which declares both with `local`.
# On an error it calls `exit`, so call it from a subshell.
_ec2_resolve_host() {
  local host="$1"
  shift

  local tool
  for tool in "$@"; do
    if ! command -v "$tool" > /dev/null 2>&1; then
      printf "%sError: %s is required. Please install it.%s\n" "${RED}" "$tool" "${NC}" >&2
      exit 1
    fi
  done

  ssh_config=$(ssh -G "$host" 2>/dev/null)

  # ssh -G prints hostname as the alias itself when ~/.ssh/config has no entry
  instance_id=$(printf '%s\n' "$ssh_config" | awk '/^hostname /{print $2; exit}')
  if ! [[ "$instance_id" =~ ^m?i-[0-9a-f]+$ ]]; then
    printf "%sError: HostName for '%s' in ~/.ssh/config is not an instance ID (got '%s').%s\n" \
      "${RED}" "$host" "$instance_id" "${NC}" >&2
    exit 1
  fi
}

# _ec2_ensure_credentials SSH_CONFIG
#
# Exports AWS_PROFILE and AWS_REGION from the ProxyCommand in SSH_CONFIG (the
# output of `ssh -G`), so the credential check and the IP lookup hit the
# account that the connection uses. For an SSO profile with an expired
# session, it runs `aws sso login`. On an error it calls `exit`, so call it
# from a subshell.
_ec2_ensure_credentials() {
  local proxy profile region
  proxy=$(printf '%s\n' "$1" | awk '/^proxycommand /{sub(/^proxycommand /, ""); print; exit}')
  profile=$(printf '%s' "$proxy" | sed -nE "s/.*--profile[= ]+([^ \"']+).*/\1/p")
  region=$(printf '%s' "$proxy" | sed -nE "s/.*--region[= ]+([^ \"']+).*/\1/p")
  if [[ -n "$profile" ]]; then
    export AWS_PROFILE="$profile"
    export AWS_DEFAULT_PROFILE="$profile"
  fi
  if [[ -n "$region" ]]; then
    export AWS_REGION="$region"
    export AWS_DEFAULT_REGION="$region"
  fi

  local profile_name="${AWS_PROFILE:-default}"
  local err
  if ! err=$(aws sts get-caller-identity 2>&1 > /dev/null); then
    if [[ "$(_detect_credential_type "$profile_name")" != "sso" ]]; then
      printf "%sError: AWS credentials are not valid for profile '%s':%s\n" "${RED}" "$profile_name" "${NC}" >&2
      printf "  %s\n" "$err" >&2
      printf "  Run 'aws configure list --profile %s' to check.\n" "$profile_name" >&2
      exit 1
    fi
    printf "%sAWS SSO session expired. Initiating SSO login for %s...%s\n" "${BOLD_GREEN}" "$profile_name" "${NC}"
    aws sso login --profile "$profile_name" || exit 1
    if ! aws sts get-caller-identity > /dev/null 2>&1; then
      printf "%sFailed to authenticate with profile: %s%s\n" "${RED}" "$profile_name" "${NC}" >&2
      exit 1
    fi
  fi
}

# _ec2_lock_file NAME
#
# Prints the path of the lock file for NAME, under TMPDIR.
_ec2_lock_file() {
  local dir="${TMPDIR:-/tmp}"
  printf '%s/cloudkit-ec2-%s.pid' "${dir%/}" "${1//[^A-Za-z0-9._-]/_}"
}

# _ec2_lock_holder LOCK_FILE
#
# Prints the pid in LOCK_FILE when that process still runs. Prints nothing
# otherwise.
_ec2_lock_holder() {
  local pid=""
  if [[ -f "$1" ]]; then
    pid=$(cat "$1" 2>/dev/null)
    if [[ -z "$pid" ]] || ! kill -0 "$pid" 2>/dev/null; then
      pid=""
    fi
  fi
  printf '%s' "$pid"
}

# _ec2_lock_write LOCK_FILE
#
# Writes the pid of the calling subshell to LOCK_FILE. Call it from the
# subshell directly, not inside $(...). $$ is the pid of the caller's shell in
# both bash and zsh, so the parent of a child that this function starts gives
# the pid of the subshell.
_ec2_lock_write() {
  local self
  command sleep 5 & self=$(ps -o ppid= -p $! 2>/dev/null | tr -d ' ')
  kill $! 2>/dev/null
  wait $! 2>/dev/null
  printf '%s\n' "$self" > "$1"
}

# _ec2_tunnel [SSH_HOST]
#
# Opens a reverse SSH tunnel over SSM to the instance named by the SSH_HOST
# entry in ~/.ssh/config (default: ec2-tunnel), and reconnects when the
# connection drops. The body runs in a subshell, so `exit`, the
# exported AWS_* variables, and the INT/TERM trap do not leak into the
# caller's interactive shell.
_ec2_tunnel() (
  local host="${1:-ec2-tunnel}"

  local ssh_config instance_id
  _ec2_resolve_host "$host" ssh aws

  # ssh -G prints forwards as "[bind]:port [host]:port". Only the first one is
  # shown in the banner; ssh still opens every forward in the entry.
  local forward
  forward=$(printf '%s\n' "$ssh_config" | awk '/^remoteforward /{print $2, $3; exit}')
  if [[ -z "$forward" ]]; then
    printf "%sError: No RemoteForward found for '%s' in ~/.ssh/config.%s\n" "${RED}" "$host" "${NC}" >&2
    exit 1
  fi

  local listen local_target remote_port bind_host=""
  read -r listen local_target <<< "$(printf '%s' "$forward" | tr -d '[]')"
  remote_port="${listen##*:}"
  if [[ "$listen" == *:* ]]; then
    bind_host="${listen%:*}"
  fi

  _ec2_ensure_credentials "$ssh_config"
  local profile_name="${AWS_PROFILE:-default}"

  local public_ip private_ip ip ip_type
  read -r public_ip private_ip <<< "$(aws ec2 describe-instances --instance-ids "$instance_id" \
    --query 'Reservations[0].Instances[0].[PublicIpAddress,PrivateIpAddress]' \
    --output text 2>/dev/null)"

  if [[ -n "$public_ip" && "$public_ip" != "None" ]]; then
    ip="$public_ip"; ip_type="public"
  elif [[ -n "$private_ip" && "$private_ip" != "None" ]]; then
    ip="$private_ip"; ip_type="private, reachable only inside the VPC"
  else
    ip="<unknown>"; ip_type="IP lookup failed"
  fi

  printf "\n%sStarting EC2 tunnel via %s (%s, profile: %s)%s\n" \
    "${BOLD_GREEN}" "$host" "$instance_id" "$profile_name" "${NC}"
  printf "  %s%s:%s%s (%s) -> %s%s%s\n" \
    "${CYAN}" "$ip" "$remote_port" "${NC}" "$ip_type" "${BLUE}" "$local_target" "${NC}"
  if [[ -z "$bind_host" || "$bind_host" == "localhost" || "$bind_host" == "127.0.0.1" ]]; then
    printf "  %sNote: the forward binds to the instance loopback only. Other hosts cannot reach it.%s\n" \
      "${YELLOW}" "${NC}"
  fi
  printf "  %sPress Ctrl+C to close.%s\n\n" "${GRAY}" "${NC}"

  # Two tunnels for one host fight for the same remote port: each try of one
  # closes the session of the other. So one tunnel runs for each host. The lock
  # file holds the pid of the running tunnel. An old autossh tunnel counts too;
  # Debian and Ubuntu run autossh as /usr/lib/autossh/autossh.
  local lock running
  lock=$(_ec2_lock_file "tunnel-${host}")
  running=$(_ec2_lock_holder "$lock")
  if [[ -z "$running" ]]; then
    running=$(pgrep -f "(^|/)autossh .* ${host}\$" | tr '\n' ' ' | sed 's/ $//')
  fi
  if [[ -n "$running" ]]; then
    printf "%sError: a tunnel for '%s' is already running (pid %s).%s\n" \
      "${RED}" "$host" "$running" "${NC}" >&2
    printf "  Close it with Ctrl+C in its terminal, or run: kill %s\n" "$running" >&2
    exit 1
  fi

  _ec2_lock_write "$lock"

  trap 'rm -f "$lock"; printf "\n%sTunnel closed.%s\n" "${GRAY}" "${NC}"; exit 0' INT TERM

  # A dropped link leaves the old session on the instance, and the instance
  # sshd does not drop dead clients, so that session keeps the remote port
  # bound. Then every new forward fails. So each try first kills the sshd
  # processes that listen on the port. OpenSSH 9.8 and later name the session
  # process "sshd-session". This also takes the port from any other tunnel that
  # holds it. The step is best effort: a failure here does not stop the tunnel.
  local cleanup_cmd
  cleanup_cmd=$(printf '%s' \
    "pids=\$(sudo -n ss -ltnpH 'sport = :${remote_port}' 2>/dev/null" \
    " | grep -oE '\"sshd(-session)?\",pid=[0-9]+' | grep -oE '[0-9]+\$' | sort -u);" \
    " if [ -n \"\$pids\" ]; then sudo -n kill \$pids && echo \"\$pids\"; fi")

  # ssh exits 255 when the link drops or the forward fails, and 0 only when it
  # closes cleanly. ServerAlive* finds a dead link in about 30 seconds, and
  # ExitOnForwardFailure makes a failed forward a failed try. The wait starts
  # at 5 seconds and doubles up to 30. A session that ran for a minute resets it.
  local wait_s=5 started rc killed
  while true; do
    printf "  %sChecking for old tunnel sessions on port %s...%s\n" "${GRAY}" "$remote_port" "${NC}"
    killed=$(ssh -o ClearAllForwardings=yes -o BatchMode=yes -o ConnectTimeout=20 \
      -o ServerAliveInterval=5 -o ServerAliveCountMax=3 \
      "$host" "$cleanup_cmd" 2>/dev/null) || true
    if [[ -n "$killed" ]]; then
      printf "  %sClosed old tunnel session (pid %s).%s\n" "${YELLOW}" "$(tr '\n' ' ' <<< "$killed" | sed 's/ $//')" "${NC}"
    fi

    # ssh -N prints nothing while the tunnel works, so say that up front.
    printf "  %sConnecting. The tunnel is up when no errors follow.%s\n\n" "${BOLD_GREEN}" "${NC}"
    started=$SECONDS
    rc=0
    ssh -N -o ServerAliveInterval=10 -o ServerAliveCountMax=3 -o ExitOnForwardFailure=yes "$host" || rc=$?
    if [[ "$rc" -eq 0 ]]; then
      break
    fi
    if (( SECONDS - started >= 60 )); then
      wait_s=5
    fi
    printf "\n  %sTunnel dropped (ssh exit %s). Reconnecting in %ss...%s\n" "${YELLOW}" "$rc" "$wait_s" "${NC}"
    sleep "$wait_s"
    wait_s=$(( wait_s * 2 > 30 ? 30 : wait_s * 2 ))
  done
  rm -f "$lock"
)

# _ec2_is_remote PATH
#
# True when PATH has the form HOST:PATH. A local path that contains a colon
# needs a ./ prefix, for example ./a:b.
_ec2_is_remote() {
  [[ "$1" =~ ^[A-Za-z0-9_][A-Za-z0-9_.-]*: ]]
}

# _ec2_sync [OPTIONS] SOURCE DESTINATION
#
# Copies files with rsync between a local path and a path on an instance. The
# instance is the SSH host in ~/.ssh/config, the same entry that `ec2 tunnel`
# uses. Exactly one of SOURCE and DESTINATION is remote (HOST:PATH). The body
# runs in a subshell, so `exit` and the exported AWS_* variables do not leak
# into the caller's interactive shell.
_ec2_sync() (
  local usage="Usage: ec2 sync [--watch] [--delete] [--dry-run] [--exclude PATTERN]... <source> <destination>
  One of source and destination is remote: <ssh-host>:<path>"

  local watch=0 delete=0 dry_run=0 src="" dst=""
  local -a rsync_args=(-az --partial -e "ssh -o ServerAliveInterval=10 -o ServerAliveCountMax=3")
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --watch) watch=1 ;;
      --delete) delete=1 ;;
      --dry-run) dry_run=1 ;;
      --exclude=*) rsync_args+=(--exclude "${1#--exclude=}") ;;
      --exclude)
        if [[ $# -lt 2 ]]; then
          printf "%sError: --exclude needs a pattern.%s\n%s\n" "${RED}" "${NC}" "$usage" >&2
          exit 1
        fi
        rsync_args+=(--exclude "$2")
        shift
        ;;
      -*)
        printf "%sError: Unknown option: %s%s\n%s\n" "${RED}" "$1" "${NC}" "$usage" >&2
        exit 1
        ;;
      *)
        if [[ -z "$src" ]]; then
          src="$1"
        elif [[ -z "$dst" ]]; then
          dst="$1"
        else
          printf "%sError: Too many arguments.%s\n%s\n" "${RED}" "${NC}" "$usage" >&2
          exit 1
        fi
        ;;
    esac
    shift
  done

  if [[ -z "$src" || -z "$dst" ]]; then
    printf "%s\n" "$usage" >&2
    exit 1
  fi

  if [[ "$watch" -eq 1 && "$dry_run" -eq 1 ]]; then
    printf "%sError: --watch and --dry-run do not work together: a dry run changes nothing, so the watch never ends.%s\n" \
      "${RED}" "${NC}" >&2
    exit 1
  fi

  local remote local_path direction
  if _ec2_is_remote "$src" && ! _ec2_is_remote "$dst"; then
    remote="$src"; local_path="$dst"; direction="pull"
  elif _ec2_is_remote "$dst" && ! _ec2_is_remote "$src"; then
    remote="$dst"; local_path="$src"; direction="push"
  else
    printf "%sError: Exactly one of source and destination must be remote (<ssh-host>:<path>).%s\n" \
      "${RED}" "${NC}" >&2
    exit 1
  fi

  if [[ "$direction" == "push" && ! -e "$local_path" ]]; then
    printf "%sError: Local path '%s' does not exist.%s\n" "${RED}" "$local_path" "${NC}" >&2
    exit 1
  fi

  [[ "$delete" -eq 1 ]] && rsync_args+=(--delete)
  [[ "$dry_run" -eq 1 ]] && rsync_args+=(--dry-run)

  local host="${remote%%:*}"
  local ssh_config instance_id
  _ec2_resolve_host "$host" ssh aws rsync
  _ec2_ensure_credentials "$ssh_config"
  local profile_name="${AWS_PROFILE:-default}"

  # Two syncs to one remote path write the same files, so one sync runs for
  # each remote path, in both directions. The key is the host and a checksum
  # of the path without trailing slashes, so /data and /data/ share a lock and
  # /a/b and /a_b do not. The lock file holds the pid of the running sync.
  local remote_path="${remote#*:}"
  while [[ "$remote_path" == */ ]]; do
    remote_path="${remote_path%/}"
  done
  local lock running
  lock=$(_ec2_lock_file "sync-${host}-$(printf '%s' "$remote_path" | cksum | cut -d' ' -f1)")
  running=$(_ec2_lock_holder "$lock")
  if [[ -n "$running" ]]; then
    printf "%sError: a sync for '%s' is already running (pid %s).%s\n" \
      "${RED}" "$remote" "$running" "${NC}" >&2
    printf "  Close it with Ctrl+C in its terminal, or run: kill %s\n" "$running" >&2
    exit 1
  fi
  _ec2_lock_write "$lock"
  trap 'rm -f "$lock"' EXIT
  trap 'rm -f "$lock"; printf "\n%sSync closed.%s\n" "${GRAY}" "${NC}"; exit 0' INT TERM

  printf "\n%sStarting EC2 sync (%s) via %s (%s, profile: %s)%s\n" \
    "${BOLD_GREEN}" "$direction" "$host" "$instance_id" "$profile_name" "${NC}"
  printf "  %s%s%s -> %s%s%s\n" "${CYAN}" "$src" "${NC}" "${BLUE}" "$dst" "${NC}"
  if [[ "$watch" -eq 1 ]]; then
    printf "  %sWatching: the sync runs again every 5 seconds. Press Ctrl+C to close.%s\n" "${GRAY}" "${NC}"
  fi
  printf "\n"

  # rsync exits 255 or 12 when the ssh link drops, 10 or 35 on a socket error,
  # and 30 on a timeout. A new try can fix these. Other codes, such as 23 for
  # a file that rsync cannot read, need a fix from the user, so they end the
  # sync. Exit 24 means a source file vanished during the transfer, which is
  # normal for a folder that changes. The wait starts at 5 seconds and doubles
  # up to 30. A try that ran for a minute resets it. Exit 255 is also the code
  # for a wrong key or a stopped instance, which a new try cannot fix, so the
  # sync gives up after 5 failed tries in a row.
  local wait_s=5 started rc fails=0
  while true; do
    started=$SECONDS
    rc=0
    rsync "${rsync_args[@]}" "$src" "$dst" || rc=$?
    case "$rc" in
      0 | 24)
        if [[ "$watch" -eq 0 ]]; then
          break
        fi
        wait_s=5
        fails=0
        sleep 5
        continue
        ;;
      10 | 12 | 30 | 35 | 255) ;;
      *)
        rm -f "$lock"
        exit "$rc"
        ;;
    esac
    if (( SECONDS - started >= 60 )); then
      wait_s=5
      fails=0
    fi
    fails=$(( fails + 1 ))
    if (( fails >= 5 )); then
      rm -f "$lock"
      printf "\n  %sGiving up after 5 failed tries (rsync exit %s). Check the instance, the SSM agent, and your key.%s\n" \
        "${RED}" "$rc" "${NC}" >&2
      exit "$rc"
    fi
    printf "\n  %sSync dropped (rsync exit %s). Reconnecting in %ss...%s\n" "${YELLOW}" "$rc" "$wait_s" "${NC}"
    sleep "$wait_s"
    wait_s=$(( wait_s * 2 > 30 ? 30 : wait_s * 2 ))
  done
)

# EC2 CLI function
ec2() {
  case "$1" in
    ls)
      # shellcheck disable=SC2016  # backticks are JMESPath literal syntax
      aws ec2 describe-instances \
        --query 'Reservations[].Instances[].{id: InstanceId, name: Tags[?Key==`Name`]|[0].Value, state: State.Name}' \
        | jq -r
      ;;

    ls-running)
      # shellcheck disable=SC2016
      aws ec2 describe-instances \
        --filters Name=instance-state-name,Values=running \
        --query 'Reservations[].Instances[].{id: InstanceId, name: Tags[?Key==`Name`]|[0].Value, state: State.Name}' \
        | jq -r
      ;;

    ls-stopped)
      # shellcheck disable=SC2016
      aws ec2 describe-instances \
        --filters Name=instance-state-name,Values=stopped \
        --query 'Reservations[].Instances[].{id: InstanceId, name: Tags[?Key==`Name`]|[0].Value, state: State.Name}' \
        | jq -r
      ;;

    session)
      if [[ $# -lt 2 ]]; then
        echo "Usage: ec2 session <instance-id>"
        return 1
      fi
      aws ssm start-session \
        --target "$2"
      ;;

    start)
      if [[ $# -lt 2 ]]; then
        echo "Usage: ec2 start <instance-id>"
        return 1
      fi
      echo "Starting instance $2..."
      aws ec2 start-instances \
        --instance-ids "$2" \
        --query 'StartingInstances[0].{InstanceId: InstanceId, PreviousState: PreviousState.Name, CurrentState: CurrentState.Name}' \
        --output table
      ;;

    stop)
      if [[ $# -lt 2 ]]; then
        echo "Usage: ec2 stop <instance-id>"
        return 1
      fi
      echo "Stopping instance $2..."
      aws ec2 stop-instances \
        --instance-ids "$2" \
        --query 'StoppingInstances[0].{InstanceId: InstanceId, PreviousState: PreviousState.Name, CurrentState: CurrentState.Name}' \
        --output table
      ;;

    restart)
      if [[ $# -lt 2 ]]; then
        echo "Usage: ec2 restart <instance-id>"
        return 1
      fi
      # An OS reboot, not a stop and start. reboot-instances prints nothing on
      # success, so report the result here.
      echo "Restarting instance $2..."
      aws ec2 reboot-instances \
        --instance-ids "$2" \
        && echo "Restart requested. The instance keeps its host and IP addresses."
      ;;

    port-forward)
      if [[ $# -lt 4 ]]; then
        echo "Usage: ec2 port-forward <remote-port> <local-port> <instance-id> [host]"
        echo ""
        echo "Examples:"
        echo "  # Forward to EC2 instance itself (e.g., web server)"
        echo "  ec2 port-forward 8080 8080 i-1234567890abcdef0"
        echo ""
        echo "  # Forward to remote service through EC2 (e.g., RDS)"
        echo "  ec2 port-forward 3306 3306 i-1234567890abcdef0 mydb.123.us-west-2.rds.amazonaws.com"
        return 1
      fi
      
      local remote_port="$2"
      local local_port="$3"
      local instance_id="$4"
      local host="$5"
      
      if [[ -z "$host" ]]; then
        # No host provided: forward to EC2 instance itself
        echo "Forwarding localhost:$local_port -> EC2 instance:$remote_port"
        aws ssm start-session \
          --document-name AWS-StartPortForwardingSession \
          --parameters "{\"portNumber\":[\"$remote_port\"], \"localPortNumber\":[\"$local_port\"]}" \
          --target "$instance_id"
      else
        # Host provided: forward to remote host through EC2
        echo "Forwarding localhost:$local_port -> $host:$remote_port (via EC2 instance)"
        aws ssm start-session \
          --document-name AWS-StartPortForwardingSessionToRemoteHost \
          --parameters "{\"host\":[\"$host\"], \"portNumber\":[\"$remote_port\"], \"localPortNumber\":[\"$local_port\"]}" \
          --target "$instance_id"
      fi
      ;;

    upload)
      if [[ $# -lt 3 ]]; then
        echo "Usage: ec2 upload <instance-id> <local-file> [remote-path] [port]"
        echo ""
        echo "Examples:"
        echo "  ec2 upload i-1234567890abcdef0 /local/file.txt /home/ec2-user/file.txt 8888"
        return 1
      fi

      local instance_id="$2"
      local file_to_send="$3"
      local remote_file_name="$4"
      local port="$5"

      "$SERVICES_DIR/_ec2_upload.sh" "$instance_id" "$file_to_send" "$remote_file_name" "$port"
      ;;

    tunnel)
      _ec2_tunnel "$2"
      ;;

    sync)
      shift
      _ec2_sync "$@"
      ;;

    *)
      cat << 'EOF'
Usage: ec2 <command> [options]

Commands:
  ls                        List all EC2 instances
  ls-running                List only running EC2 instances
  ls-stopped                List only stopped EC2 instances
  session <instance-id>     Start an SSM session to an instance
  start <instance-id>       Start an EC2 instance
  stop <instance-id>        Stop an EC2 instance
  restart <instance-id>     Restart (reboot) an EC2 instance (keeps its host and IPs)
  port-forward <remote-port> <local-port> <instance-id> [host]
                            Forward a port to local machine
                            - Without host: forwards from EC2 instance itself
                            - With host: forwards from remote service through EC2
  upload <instance-id> <local-file> [remote-path] [port]
                            Upload a file to an instance via SSM
  tunnel [ssh-host]         Open a reverse SSH tunnel over SSM, and reconnect
                            - Reads the instance and RemoteForward from ~/.ssh/config
                            - Default ssh-host: ec2-tunnel
  sync [options] <source> <destination>
                            Copy files with rsync between a local path and an instance
                            - One path is remote: <ssh-host>:<path> (an entry in ~/.ssh/config)
                            - Options: --watch (repeat every 5s), --delete, --dry-run,
                              --exclude PATTERN

Examples:
  ec2 ls
  ec2 ls-running
  ec2 ls-stopped
  ec2 session i-1234567890abcdef0
  ec2 start i-1234567890abcdef0
  ec2 stop i-1234567890abcdef0
  ec2 restart i-1234567890abcdef0
  ec2 port-forward 8080 8080 i-1234567890abcdef0
  ec2 port-forward 3306 3306 i-1234567890abcdef0 mydb.123456789012.us-west-2.rds.amazonaws.com
  ec2 upload i-1234567890abcdef0 /local/file.txt /home/ec2-user/file.txt 8888
  ec2 tunnel
  ec2 tunnel my-other-tunnel
EOF
      return 1
      ;;
  esac
}
