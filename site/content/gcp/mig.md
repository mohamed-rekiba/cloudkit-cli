# MIG

`ck gcp mig` shows and changes managed instance groups (MIG). A MIG is a set of GCE instances that Google Cloud keeps at a target size.

## Browse

| Command | What it does |
|---|---|
| `ls` | List the groups: name, location, scope, target size, template, and whether the group is stable. |
| `describe [group]` | Show one group. With `-o json`, the output is the whole `gcloud` description. |
| `instances [group]` | List the instances of a group: name, status, health, action, and template. |

```sh
ck gcp mig ls
ck gcp mig describe my-mig
ck gcp mig describe my-mig -o json
ck gcp mig instances my-mig
```

## Change

| Command | What it does |
|---|---|
| `resize [group] <size>` | Change the target size. A smaller size deletes instances, in an order that `gcloud` picks. |
| `restart [group]` | Restart the instances, one batch at a time. |
| `recreate [group]` | Replace the instances, one batch at a time. |

```sh
ck gcp mig resize my-mig 5 --region us-central1 --wait
ck gcp mig restart my-mig --wait
ck gcp mig recreate my-mig --zone us-central1-a
```

With one argument, `resize` takes it as the size and shows a pick list of the groups. The size is a whole number, zero or more.

## The location of a group

A group sits in a region (regional) or in a zone (zonal). `ck` needs the location to call `gcloud`.

- With `--region` or `--zone` and a name, `ck` makes no lookup. It trusts the flag. The group size is then unknown to `ck`, so a question says `to 5 instances` and not `from 3 to 5`.
- With a name and no flag, `ck` looks the name up in every region and zone. When two locations hold a group of that name, `ck` shows a pick list.
- `--region` and `--zone` exclude each other. Use one.
- On `ls`, `--region` or `--zone` limits the list to that location.

## Wait

`resize`, `restart`, and `recreate` return when `gcloud` accepts the request. `--wait` waits until the group is stable. There is no time limit on the wait. Press Ctrl+C to stop waiting: the group still changes.

## Questions

`resize`, `restart`, and `recreate` ask first, and the default answer is no. The question names the group and its location, such as `Restart 3 instances of my-mig (regional us-central1)?`. `--yes` answers yes. Without a terminal and without `--yes`, the command fails and does nothing.

## Rights and needs

You need `gcloud` and a session. See [Login and sessions](login.md). Your account needs the rights of Google Cloud to list groups and to change them. `ck` does not check them.

## Explain it

`--explain` shows the `gcloud` command. With `--wait`, it also shows the `wait-until --stable` command. It asks nothing and changes nothing.

```sh
ck gcp mig resize my-mig 5 --region us-central1 --wait --explain
```

A name with `--region` or `--zone` makes no call. A name with no flag makes one read call to find the location.

## Fixes

| You see | Fix |
|---|---|
| `--region and --zone exclude each other` | Pass one of them. |
| `... is not a group name` | A group name has lowercase letters, digits, and dashes. |
| `... is not a size` | Pass a whole number, zero or more. |
| `name the group. There is no pick list without a terminal` | Name the group. Run `ck gcp mig ls` to see the names. |
| `There is no terminal to ask. Pass --yes to go on` | Add `--yes`. |
