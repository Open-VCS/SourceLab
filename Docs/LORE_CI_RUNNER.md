# Run an exact Lore revision on a self-hosted worker

`sourcelab-runner` is an opt-in, standalone Linux worker. SourceLab does not
start it, provision its host or run a build inside the forge. One runner
instance serves one repository and reports one check context. It accepts a
signed, subscribed native branch tip event, verifies the immutable checkout
using stock Lore, and runs the operator's command in an isolated Docker
container. The exact result appears in SourceLab's revision statuses and can
be named as a [required web merge check](REQUIRED_REVISION_CHECKS.md).

## Before enabling it

- Use a **dedicated runner Linux VM**, not the SourceLab host or a shared
  machine, for code you do not fully trust. Run the worker as a dedicated
  non-root account. Prefer a dedicated rootless Docker
  daemon (Docker Engine 27+). Delegate the cgroup v2 CPU, memory, swap
  accounting and PID controllers: the runner refuses to start if Docker says
  it can't enforce these limits. Access to its socket is operator authority;
  SourceLab and build containers never receive it. Docker alone isn't a
  complete boundary against hostile code. Preload a verified image with
  `/bin/sh` and `cp`, and configure its local image ID or an image digest.
  Image pulls are never performed by the runner. The build has no network;
  vendor the build dependencies or bake them into the trusted image.
- Give the runner checkout and history disk its own quota or volume. Image
  jobs have CPU, memory, PID, workspace and wall-time limits; the native
  checkout runs on that dedicated host before Docker starts and requires
  physical disk space. The runner cannot infer a safe quota for a repository.
- Use the [stock Lore version](../config/lore.version) SourceLab ships. The
  web API must use HTTPS, and the native endpoint must use `lores://`. For
  a private CA, provide a PEM bundle trusted both for the forge HTTPS API
  and the Lore connection. Verify the two endpoints are yours before
  provisioning credentials. If the stock Lore environment advertises a
  separate authentication origin, set `lore_auth_url` to that exact origin;
  it defaults to `sourcelab_url`. An HTTP auth origin is permitted only for
  loopback development.
- In repository settings, create a **read-only repository Lore access token**
  and a separate **Revision status** credential for e.g. `ci/linux`. Use that
  status credential only for this runner, since the last accepted report for a
  context and revision wins. SourceLab re-verifies the revision against the
  requested native branch before admitting a report. Use `lore --json status`
  on a clone to obtain the native repository ID and active branch ID (the
  `repository` and `branch` fields of the `repositoryStatusRevision` event);
  `lore --json branch list` lists other branches. The SourceLab repository UUID
  is visible in the authenticated repository API response. Copy IDs, not names.
- Set a distinct high-entropy webhook secret and save all three values in
  readable-by-runner-only files (mode 0600). Do not share this webhook secret
  across endpoints. Use **Webhooks → Observed branch tip changed**. Use a
  public HTTPS endpoint as required by [Repository webhooks](REPOSITORY_WEBHOOKS.md)
  and reverse proxy only `POST /webhook` to this runner's loopback listener.
  Forward the body and SourceLab headers unchanged; apply a matching 16 KiB
  body limit. Do not proxy the state directory. SourceLab's ping can confirm
  authentication without running a job.

## Configure and start

From the SourceLab checkout: `go build -o sourcelab-runner ./cmd/sourcelab-runner`.
Set up a service supervisor on the worker host, then start it with
`./sourcelab-runner -config /etc/sourcelab-runner/runner.toml`.

Example `runner.toml` (replace IDs, paths, and the digest with your own):

```toml
listen = "127.0.0.1:9088"
state_directory = "/var/lib/sourcelab-runner/project"
sourcelab_url = "https://forge.example.org"
lore_url = "lores://forge.example.org:41337/team/project"
# lore_auth_url = "https://forge.example.org"
lore_binary = "/opt/lore/lore"
docker_binary = "/usr/bin/docker"
docker_socket = "/run/user/1000/docker.sock"
repository_id = "dfffa6d8-5cc3-4ff0-8bd1-3e7bd826328c"
lore_repository_id = "9b1bb63bf15042d08d14824c9213e5fd"
branches = ["dfffa6d85cc34ff08bd13e7bd826328c"]
webhook_secret_file = "/etc/sourcelab-runner/project/webhook"
lore_token_file = "/etc/sourcelab-runner/project/lore-token"
status_token_file = "/etc/sourcelab-runner/project/status-token"
# ca_file = "/etc/sourcelab-runner/trusted-ca.pem"
image = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
command = ["make", "test"]
timeout_seconds = 900
memory_mib = 2048
work_mib = 1024
cpus = 2
```

The configured command is an argument list. For a compound command use an
explicit shell, e.g. `["/bin/sh", "-ec", "make && make test"]`. SourceLab never
takes an image, command, URL, credentials or filesystem arguments from the
webhook or a pipeline YAML file. The container receives only a read-only
source mount without `.lore`, makes a writable copy in its private tmpfs,
runs as a non-root UID without added capabilities, and is disconnected from
external networks. It cannot receive host tokens, host config, or the daemon's
socket from the runner. Do not bake production credentials into an image.

## Logs, failures, and updates

- The status is attached to the **exact** Lore revision and does not move
  with the branch. See checkout and command output in
  `<state_directory>/<branch-id>-<revision>.log`; the adjacent JSON shows
  runner state, result, and report outcome. These private local files are not
  uploaded. Treat build output as untrusted text. Output is capped at 2 MiB
  per build. A rejected status can be diagnosed from the recorded HTTP status
  (for example, a revoked credential or a revision too far back in history).
- The first subscribed branch observation establishes a baseline rather than
  building history. Several pushes between scans can coalesce. This worker
  accepts 16 pending jobs, runs one at a time, and keeps up to 256 local
  records. At capacity it evicts finished records at least 24 hours old or
  rejects intake so SourceLab can retry. Within retained history, retries
  don't re-run the same pin. A new event does not cancel an older pinned job.
- The runner acknowledges only after persisting the job. It retries transient
  status submission errors separately, without rebuilding. If interrupted
  mid-build it cleans up that container on restart, then reports the result
  as cancelled rather than guessing or automatically re-executing it.
- Rotate file-based credentials in place with an atomic rename. Configuration
  changes require restarting this standalone runner, not SourceLab. Do not
  reuse the state directory with a different repository or endpoint. To
  revoke access, disable the webhook and revoke both credentials in
  SourceLab; a build that has already cloned may finish locally.
- This is not a repository-controlled workflow engine, a runner fleet, or an
  artifact store. It does not add web build logs, schedules, re-run buttons,
  or enforcement for direct native pushes.
