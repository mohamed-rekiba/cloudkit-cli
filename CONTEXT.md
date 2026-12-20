# Word list

The words that the docs, the help text, and the code comments of Cloud Kit use. Each word names one thing. Use it each time, and not the words after _Avoid_.

## The program

- **Cloud Kit**: the project. `ck` is its command. _Avoid_: CloudKit, the CLI, the tool.
- **cloud**: AWS, Google Cloud, or a cloud that a plugin adds. _Avoid_: provider, vendor.
- **plugin**: a program named `ck-cloud-<name>` that adds a cloud. _Avoid_: extension, add-on.
- **service**: a group of commands for one kind of cloud object: EC2 and ECS on AWS, GCE and MIG on Google Cloud. _Avoid_: module, product.
- **feature**: a job that works across a service, with its own setup: port forward, tunnel, sync. _Avoid_: capability.
- **instance**: one virtual machine: an EC2 instance or a GCE instance. _Avoid_: VM, server, host (a host is an SSH word, see host entry).

## Sessions

- **terminal**: one shell window or tab. Each terminal has its own session. _Avoid_: shell (when you mean the window), console.
- **session**: the profile or configuration that one terminal uses, and the variables that `ck` sets for it. _Avoid_: login, context.
- **profile**: an AWS profile of the AWS config file. _Avoid_: account (an account is the AWS account the profile signs in to).
- **configuration**: a gcloud configuration. _Avoid_: profile (on Google Cloud).
- **prompt hook**: the code that `ck shell install` adds to the shell, so the session of the terminal follows each `ck` command. _Avoid_: shell integration, hook script.
- **login**: the sign-in to the cloud, such as `aws sso login` or `gcloud auth login`. _Avoid_: auth (as a noun).

## Commands and lists

- **pick list**: the list that a terminal shows when a name is missing, so you pick one with the arrow keys. _Avoid_: menu, prompt, selector.
- **pick flag**: a flag that names a cloud object and shows a pick list when you give it with no value, such as `--rds` or `-c`. _Avoid_: optional flag.
- **lookup**: a call to the cloud that turns a name into what the command needs, such as the ID of an instance. _Avoid_: query, resolve.
- **pass-through**: `ck aws <words>` or `ck gcp <words>`, which runs the cloud tool with the session of the terminal. _Avoid_: proxy, wrapper.
- **rail**: the line on the left of stderr that shows the steps of a command. _Avoid_: progress bar, log.

## Explain

- **explain**: the global flag `--explain`. The command changes nothing, and shows what it would do. _Avoid_: dry run (that is the `--dry-run` flag of `host add`, `prepare`, and `sync`), preview.
- **native command**: the command of a cloud tool or a system tool that `ck` runs, such as `aws ssm start-session` or `rsync`. _Avoid_: raw command, underlying command.
- **note**: a line on stderr that says what `ck` would do when the step has no native command, such as a call of the AWS SDK. _Avoid_: message, comment.
- **fill-in rule**: under explain, a call to the cloud runs only when its answer goes into the native command. _Avoid_: offline mode.

## Connections

- **port forward**: a local port that reaches a port on an instance, or a host behind it, such as a database. `ck` runs it with `port-forward`. _Avoid_: tunnel (that is the reverse way), port mapping.
- **tunnel**: a port on the instance that reaches a port on your machine, with `ssh -R` over SSM or IAP. _Avoid_: reverse port forward, port forward.
- **sync**: a copy of files with `rsync`, to an instance, from an instance, or between two instances. _Avoid_: copy, transfer, upload.
- **relay folder**: the folder on your machine that a sync between two instances copies through. _Avoid_: temp folder, staging folder.
- **host entry**: a `Host` block of the SSH config file that `ck` writes for sync and tunnels. _Avoid_: SSH alias, SSH host.
- **key**: an SSH key pair. The private key stays on your machine. _Avoid_: credential, cert.
- **SSM**: AWS Systems Manager Session Manager, the way in to an EC2 instance with no open port. _Avoid_: Session Manager (alone), SSM agent (unless you mean the agent).
- **IAP**: Identity-Aware Proxy, the way in to a GCE instance with no public IP. _Avoid_: proxy.
- **reconnect loop**: the loop that starts a port forward, a tunnel, or a watched sync again after the link drops. _Avoid_: retry, keep-alive.
- **lock**: the file that stops a second tunnel or sync of the same host entry. _Avoid_: mutex, guard.

## Shell files

- **shell file**: the file `ck shell install` writes in the config folder of Cloud Kit. It holds the prompt hook and the completion. _Avoid_: shell script, init file.
- **startup file**: the file of your shell that runs at the start, such as `~/.zshrc`. `ck shell install` adds one marked line to it. _Avoid_: rc file, profile (a profile is an AWS word).

## Google Cloud

- **MIG**: a managed instance group: a set of GCE instances that Google Cloud keeps at a target size. `ck` runs it with `ck gcp mig`. _Avoid_: instance group (alone), autoscaler.
- **location**: the region of a regional MIG, or the zone of a zonal MIG. _Avoid_: place.
- **OS Login**: the Google Cloud setting that ties your Google account to an OS user and an SSH key on a GCE instance. _Avoid_: IAM login.
