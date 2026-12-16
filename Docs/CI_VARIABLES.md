# Repository CI/CD variables

Open **Repository → Settings → CI/CD variables** as a repository administrator.
Variables are available to manually queued Lore pipelines and scheduled
pipelines on protected Lore branches, on compatible shared Linux Docker
runners. A runner's existing scope, grant, tags and job lease
still govern assignment. This feature does not grant access to a repository
or replace its runner settings.

- **Variable:** pass the value as an environment variable inside the job.
- **File:** create a private temporary file and use its path as the job
  environment variable. The checkout and artifact directories are not used
  to deliver file variables.
- **Visible:** repository administrators can view the saved value.
- **Masked:** replace matching secret bytes in ordinary Runner output.
  Masking does not prevent the job, a job artifact, modified encodings, or
  malicious pipeline code from accessing or disclosing a secret.
- **Masked and hidden:** also omit the value from every management response.
  After saving, the value cannot be revealed. Rotate it by replacing it;
  hidden status cannot be downgraded on an existing variable.
- **Protect variable:** send only if the assigned exact Lore revision is the
  current native protected branch head at queue and checkout. Unverified
  metadata, historical revisions, tags, or missing protection do not qualify.
- **Expand variable reference:** the server resolves only `$NAME` and
  `${NAME}`; use `$$` for a literal dollar sign. Expansion never evaluates
  shell expressions or reads the server environment. References to undefined
  variables, cycles, file paths, or more restricted variables are rejected.

Variables are encrypted at rest with a purpose-separated key derived from the
persistent SourceLab signing key. Include that existing key with database
backups; rotating it without a compatible migration requires re-entering the
variables. The API and the audit log do not cache or record cleartext
mutations. Keep descriptions free of sensitive data.

Run code you trust. Scoping a secret to a protected branch does not sandbox
the code on that branch. Only connect runners you trust to execute jobs and
handle job credentials.

## Scope and runner upgrades

Update SourceLab and the Runner together before configuring variables. A
variable-enabled repository's queued pipeline jobs are not eligible for legacy
project runners, older shared runners, or unsupported executors. Branch
status workers and direct Git automation do not receive these values.
Definitions read at checkout are live, subject to the pinned branch
protection and the existing worker lease. A scheduled run still needs a current
protected head at checkout to receive protected values. An already running job cannot lose
a value that was previously delivered to it. Use a freshly queued pipeline
after rotating or changing policy.

Pipelines with [deployment approval](SOURCE_LAB_RUNNER_QUEUE.md) have a
separate restriction: SourceLab cannot queue or assign them while any managed
CI/CD variable is defined in the repository. This applies even if the gated
job does not use the variable. Adding a definition after queueing also blocks
new checkout and heartbeat requests for an approved attempt.

## Runner protocol v1

The worker POST endpoint remains `/api/v1/ci/pool-worker-job`. Compatible
workers request `variables_version: 1` in the shared claim, advertise
`executor: "docker"` and `os: "linux"`, and repeat that version only on
checkout. The server stores the negotiated protocol against the lease; the
claim response contains the version but no variable values. A successful
v1 checkout returns the unchanged assignment fields and a `variables`
array, including an explicit empty array. Values are only in this authenticated
lease-bound response, with `Cache-Control: private, no-store`.

Each entry has `key`, `value`, `kind` (`variable` or `file`), and
`mask` (boolean). The repository budget is at most 64 entries, up to 8 KiB of
UTF-8 per resolved value (no NUL), and 32 KiB total keys plus resolved
values. JSON escaping means the Runner must use a distinct bounded checkout
response decoder. Masked values require at least eight bytes after expansion.
