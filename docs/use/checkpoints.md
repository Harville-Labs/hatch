# Checkpoints and forks

A checkpoint is a copy of a workspace's home directory at one moment. Start as many workspaces from it as your quota allows: set a project up once and give each of ten agents its own copy, or go back to before a change that went wrong.

Your administrator [turns checkpoints on](#turn-them-on). Without that, the tools below aren't listed.

| Step | Status |
|---|---|
| The tools save, list and delete only your own checkpoints, and a new workspace's home volume names the checkpoint | Tested by `internal/api` and `internal/control` unit tests |
| Admission refuses a workspace whose volume is copied from another user's checkpoint | Tested on kind by `prove_isolation` in `test/e2e/isolation.sh` |
| A storage driver takes the snapshot and fills the new volume from it | Not tested: kind's storage has no snapshots. Try it on your own storage before you rely on it |

## Save one

```json
{"workspace": "app", "name": "installed"}
```

`create_checkpoint` works on a running or a sleeping workspace. On a running one, hatch first asks it to flush its disk. The answer has a `warning` when that fails. Files a program is in the middle of writing are saved half-written, so stop a database first, or put the workspace to sleep.

It holds the home directory only. It doesn't hold running processes, files outside the home directory, or Docker's images, containers and volumes.

## Start workspaces from it

```json
{"name": "app-2", "fromCheckpoint": "installed", "wait": true}
```

- The home volume is at least as large as the one the checkpoint was taken of. A smaller `disk` is refused.
- `repo`, `branch` and `setup` are refused, because the home is already set up.
- `ready` in `list_checkpoints` says whether the storage driver has finished. A workspace made earlier starts once it has.
- The copy has everything the original's home had, its shell history and signed-in CLIs included. Tasks and commands of the original show up in it too.

To go back in time, make a new workspace from the checkpoint and delete the old one. A checkpoint can't be put back into a workspace that exists.

## Delete one

`delete_checkpoint` takes `{"name": "installed"}`. Workspaces started from it keep their files. Checkpoints outlive the workspace they were taken of, so delete the ones you no longer need.

You can keep 10, unless your administrator set another number. They don't count against your storage quota.

## Turn them on

You need a CSI storage driver that supports snapshots, the `snapshot.storage.k8s.io/v1` CRDs and the [snapshot controller](https://github.com/kubernetes-csi/external-snapshotter#usage). Many managed clusters ship them. Then name a `VolumeSnapshotClass` for the driver of your default StorageClass:

```yaml
workspaces:
  checkpoints:
    snapshotClassName: csi-snapshots
```

Use a class whose `deletionPolicy` is `Delete`, or deleted checkpoints keep taking up storage. If you uninstall hatch or delete a user, delete their `VolumeSnapshot` objects yourself: `kubectl -n hatch delete volumesnapshot -l hatch.harville.dev/owner=<user>`.
