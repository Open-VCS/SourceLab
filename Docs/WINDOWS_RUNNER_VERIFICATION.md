# Verify the dedicated Windows Runner

Run this opt-in integration test on a **disposable Windows amd64 VM**. Do not point it at an existing SourceLab instance or use a production runner account. The test starts fresh local SourceLab and Lore services on loopback, registers a dedicated runner and creates a private repository with disposable credentials.

## Prepare the fixture

- Use the Go version in SourceLab's `go.mod`. Build the Runner executable from the exact release candidate's checkout using `go build -o sourcelab-runner.exe ./cmd/sourcelab-runner`.
- Supply the stock Epic Windows Lore client and server at SourceLab's pin in [config/lore.version](../config/lore.version). Check both ZIPs against Epic's [release checksums](https://github.com/EpicGames/lore/releases/expanded_assets/v0.16.0) before extraction and put the verified `lore.exe` and `loreserver.exe` together as the SourceLab pair.
- Use the separate `lore.exe` from the exact installed Runner package as the worker client. The hosted fixture deliberately tests the installed Runner's pinned 0.15.0 client against SourceLab's 0.16.0 server, not a replacement worker or a relaxed Runner version check.
- Provision a separate local, non-administrative worker account using the dedicated Windows Runner's setup instructions. It must have batch logon rights and must not have privileged group membership or access to the operator's fixture credentials. Run the test as the supervised Runner operator with the permissions needed to launch a workload with the worker's primary token. The short-lived worker password file must be on local fixed NTFS and readable only by the operator, Administrators and SYSTEM. Do not put its contents in the command line or environment.
- Keep executables, temporary files and the worker password file on a local fixed NTFS drive, with no reparse points through their paths. Do not run this inside an additional Job Object whose policy prevents the Runner from assigning the Windows workload Job Object.
- Run from a fresh environment without existing `SOURCELAB_*` deployment settings or Lore credentials. Remove the disposable account and password file, or destroy the VM, afterwards.

In PowerShell in the SourceLab checkout, set these paths and the account name to the values in the VM:

```powershell
$env:SOURCELAB_TEST_WINDOWS_RUNNER = '1'
$env:SOURCELAB_TEST_WINDOWS_RUNNER_EXE = 'C:\test-tools\sourcelab-runner.exe'
$env:SOURCELAB_TEST_LORE = 'C:\test-tools\runner-install\bin\lore.exe'
$env:SOURCELAB_TEST_LORESERVER = 'C:\test-tools\source-lore\loreserver.exe'
$env:SOURCELAB_TEST_WINDOWS_WORKER_ACCOUNT = 'sl-test-worker'
$env:SOURCELAB_TEST_WINDOWS_WORKER_PASSWORD_FILE = 'C:\test-secrets\worker-password'
go test -count=1 -timeout=10m -v ./cmd/sourcelab -run '^TestOfficialLoreDedicatedWindowsRunner$'
```

The test must complete a branch job and a pull-request job using the standalone Runner's native executor. It advances the pull request's source branch before starting the second job, and requires that the job build the earlier, exact reviewed contents. Both workloads must run as the designated non-admin worker, without native checkout metadata or readable Runner/Lore/worker credential files. The service's job list must report success on the appropriate revision, branch and pull request, and the isolated workload directory must be cleaned up. Missing prerequisites fail the opted-in test rather than silently skipping it.

Cross-compilation and a build or package smoke test do not replace this runtime proof.

## Opt in to a repository-defined Windows pipeline

This is a separate **dedicated, trusted** worker mode. Existing dedicated jobs and Linux workers keep their current protocol. An older Windows worker cannot claim these jobs. The operator must provision a compatible Runner with an allowlist mapping each action name to an installed executable and fixed arguments. Never run untrusted repositories or share this host across tenants.

1. In the repository root, commit a `.sourcelab-ci.yml` file on the branch to be built. Protect the branch in **Repository → Branches**. The first version accepts 1–16 sequential actions. Each step contains one lowercase name matching `[a-z][a-z0-9_-]{0,31}`, without user-supplied arguments:

   ```yaml
   version: 1
   steps:
     - [build]
     - [cook]
     - [test]
     - [package]
   ```

2. In **Repository → Settings → Revision status → SourceLab runners**, set **Runner mode** to **Manual Windows pipeline**, choose the branch and check context, and select **Register runner**. For API clients, send **POST** `/api/v1/repos/{repo_id}/ci-runners` with `{"branch_id":"<32-character native branch ID>","context":"windows/build","expires_in_days":30,"pull_requests":false,"pipeline_protocol":"windows-dedicated-v1"}`. Keep the returned worker token private. Registration alone does **not** enqueue work.
3. Open **View jobs** for that registration. Compare the branch and full native revision, then select **Queue this revision**. If the branch changes, use **Refresh branch** and review the new revision before submitting. For API clients, send **POST** `/api/v1/repos/{repo_id}/ci-runners/{runner_id}/jobs` with `{"branch_id":"<same branch ID>","revision":"<64-character native revision>"}`. The first request returns 201 and a job ID. Repeating it returns the existing job for that revision. **GET** the same endpoint to check its state.
4. A matching worker claims this exact revision and verifies its pipeline file digest before executing configured actions. If the branch moves or loses protection before dispatch, the pending job is cancelled; it is not silently repinned. A stale running job cannot report success. If the branch advanced, queue the **new** revision explicitly.

No PR, push, schedule or shared-pool trigger is enabled by this registration. Repositories with managed CI variables are not eligible. Hosted outputs are off by default. Cache, DAGs and shared Windows isolation are not supported. A licensed Unreal installation and bounded workspace disk remain the operator's responsibility.

## Optional hosted logs and artifacts

To turn this on in **Repository → Settings → Revision status → SourceLab runners**, choose **Manual Windows pipeline** and select **Host build logs and artifacts** before registering. In **View jobs**, a successful run offers **View build log**, **Download artifacts**, and **Show checksum** so an administrator can compare the downloaded bytes.

For API clients, on a **new dedicated manual Windows registration**, include `"pipeline_output":"windows-attachments-v1"` alongside `"pipeline_protocol":"windows-dedicated-v1"`. In the operator's matching Runner configuration, use a fresh private state directory, enable both `publish_logs` and `publish_artifacts`, set `artifact_mib = 1` (up to 4) and `artifact_retained_mib = 16`. A nonmatching or older worker cannot take these jobs. A registration without this option runs normally without publishing anything.

The operator-installed final action writes its uncompressed TAR to the **existing** reserved workspace file `.sourcelab-output.tar`; do not replace the file. Publish at least one regular file. The Runner canonicalizes member names and metadata, and the server verifies its canonical USTAR format without extracting it. This channel holds a **64 KiB final text log** and at most **4 MiB for the complete archive**, including the TAR headers. It is for small reports or manifests, **not** packaged games. The existing repository outputs quota is 32 MiB, and receipts expire after seven days.

A successful run must publish both outputs on the same active lease, revision and plan. An eligible failed job can expose its log only. An unfinished, cancelled, retried, stale or revoked attempt exposes no new outputs. A repository administrator can select an available output from job history, or use **GET** `/api/v1/repos/{repo_id}/ci-runners/{runner_id}/jobs/{job_id}/output/log` or `/output/artifact` (same job path). For negotiated Windows jobs, check the body against `X-SourceLab-CI-Content-SHA256`; `X-SourceLab-CI-Revision` and `X-SourceLab-CI-Pipeline-Digest` identify what produced it. There is no live log streaming. An output from a previously finished eligible job remains attributable to that revision, not a later branch head.
