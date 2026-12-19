# GCP instance groups

A managed instance group (MIG) lives in a region or a zone. Without `--region` or `--zone`, `ck` finds the place from the name.

```sh
ck gcp mig ls
ck gcp mig describe my-group
ck gcp mig instances my-group
```

With `-o json`, `describe` prints the whole `gcloud` description.

## Change a group

Each of these asks first. `--yes` answers yes. The default answer is no.

```sh
ck gcp mig resize my-group 5 --region us-central1 --wait
ck gcp mig restart my-group --wait
ck gcp mig recreate my-group --wait
```

| Command | What it does |
|---|---|
| `resize [group] <size>` | Change the target size. A smaller size deletes instances, in an order that `gcloud` picks. With one argument, the argument is the size and `ck` shows a list of groups. |
| `restart [group]` | Restart the instances, one batch at a time. |
| `recreate [group]` | Replace the instances, one batch at a time. |

`--wait` waits until the group is stable. Without it, the command returns when `gcloud` accepts the request.

## Instances in a group

Use the GCE commands for one instance: `ck gcp gce ls`, `ck gcp gce ssh my-instance --iap`, and `ck gcp gce port-forward`. See [SSH, tunnels, and port forwards](tunnels.md).
