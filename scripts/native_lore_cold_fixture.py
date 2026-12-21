"""Private subprocess for the native cold-restore Go test; no deployment input."""
import contextlib
import hashlib
import json
import os
from pathlib import Path
import secrets
import shutil
import signal
import socket
import subprocess
import sys
import tarfile
import tempfile
import time

# Amazon's official linux/amd64 DynamoDB Local manifest, not a mutable tag.
IMAGE = "amazon/dynamodb-local@sha256:bc216b4351fab2299ed73511118405721ecc6e26d9a231344b08dc3e8bdddcaf"
BUCKET = "lore-cold-test"
SCHEMAS = {
    "cold-fragments": ("hash:B", "repository_context:B"),
    "cold-state": ("hash:B",),
    "cold-mutable": ("repository_id:B", "key:B"),
    "cold-locks": ("hash:B", "repositoryBranch:B"),
}
LOCK_INDEXES = {
    "owner-repo-branch": ("ownerId:S", "repositoryBranch:B"),
    "repo-branch": ("repository:B", "branch:B"),
    "repo-branch-description": ("repositoryBranch:B", "description:S"),
}


def schema(fields):
    return [{"AttributeName": field.split(":")[0], "KeyType": kind}
            for field, kind in zip(fields, ("HASH", "RANGE"))]


def tables():
    for name, keys in SCHEMAS.items():
        fields = set(keys)
        description = {"TableName": name, "KeySchema": schema(keys), "BillingMode": "PAY_PER_REQUEST"}
        if name == "cold-locks":
            description["GlobalSecondaryIndexes"] = []
            for index, index_keys in LOCK_INDEXES.items():
                fields.update(index_keys)
                description["GlobalSecondaryIndexes"].append({
                    "IndexName": index, "KeySchema": schema(index_keys), "Projection": {"ProjectionType": "ALL"},
                })
        description["AttributeDefinitions"] = [
            dict(zip(("AttributeName", "AttributeType"), field.split(":"))) for field in sorted(fields)]
        yield description


def validate_table(name, table):
    expected = next(t for t in tables() if t["TableName"] == name)
    attr = lambda seq: sorted((x["AttributeName"], x["AttributeType"]) for x in seq)
    def indexes(indexes):
        return {x["IndexName"]: (x["KeySchema"], x["Projection"]) for x in indexes}
    if (table["TableStatus"] != "ACTIVE" or table["KeySchema"] != expected["KeySchema"] or
        attr(table["AttributeDefinitions"]) != attr(expected["AttributeDefinitions"]) or
        indexes(table.get("GlobalSecondaryIndexes", [])) != indexes(expected.get("GlobalSecondaryIndexes", [])) or
        any(i["IndexStatus"] != "ACTIVE" for i in table.get("GlobalSecondaryIndexes", []))):
        raise RuntimeError(f"incorrect or inactive native schema for {name}")


def ports():
    with socket.socket() as s, socket.socket() as d:
        s.bind(("127.0.0.1", 0))
        d.bind(("127.0.0.1", 0))
        return s.getsockname()[1], d.getsockname()[1]


def reply(**values):
    print(json.dumps(values), flush=True)


def fixture():
    os.umask(0o077)
    if os.getuid() == 0 or os.getgid() == 0:
        raise RuntimeError("run only as an unprivileged fixture user")
    rustfs = Path(os.environ["SOURCELAB_TEST_RUSTFS"])
    if not rustfs.is_absolute() or not rustfs.is_file():
        raise RuntimeError("explicit RustFS binary is required")
    if not shutil.which("aws") or not shutil.which("docker") or not Path("/var/run/docker.sock").is_socket():
        raise RuntimeError("AWS CLI and a local Docker Unix socket are required; remote fixtures are not accepted")
    docker = ["docker", "--host", "unix:///var/run/docker.sock"]
    with tempfile.TemporaryDirectory(prefix="native-lore-cold-") as tmp:
        root = Path(tmp)
        access, secret = "sourcelabcoldlocal", secrets.token_hex(24)
        sp, dp = ports()
        endpoints = {"s3api": f"http://127.0.0.1:{sp}", "dynamodb": f"http://127.0.0.1:{dp}"}
        # Never inherit cloud accounts, endpoint overrides, remote Docker contexts or proxies.
        env = {"HOME": tmp, "PATH": os.environ["PATH"], "AWS_REGION": "us-east-1",
               "AWS_DEFAULT_REGION": "us-east-1", "AWS_EC2_METADATA_DISABLED": "true",
               "AWS_ACCESS_KEY_ID": access, "AWS_SECRET_ACCESS_KEY": secret, "AWS_PAGER": "",
               "AWS_MAX_ATTEMPTS": "1", "NO_PROXY": "127.0.0.1,localhost",
               "DOCKER_CONFIG": str(root / "docker-config")}
        name = "sourcelab-cold-" + secrets.token_hex(8)

        def invoke(args, **options):
            return subprocess.run(args, env=env, cwd=tmp, check=True, timeout=60, **options)

        def api(service, verb, *args):
            cmd = ["aws", "--endpoint-url", endpoints[service], "--cli-connect-timeout", "3",
                   "--cli-read-timeout", "10", "--output", "json", service, verb, *args]
            return json.loads(invoke(cmd, capture_output=True).stdout or b"{}")

        @contextlib.contextmanager
        def running(volume):
            volume.mkdir(exist_ok=True)
            (volume / "objects").mkdir(exist_ok=True)
            db_dir = volume / "tables"
            db_dir.mkdir(exist_ok=True)
            # Preserve Amazon's default non-root image user and readable JAR
            # home. Only grant its supplementary fixture group access to the
            # private bind mount; the enclosing host temp directory is 0700.
            db_dir.chmod(0o2770)
            run = subprocess.Popen([str(rustfs), "server", "--address", f"127.0.0.1:{sp}", str(volume / "objects")],
                cwd=tmp, env=dict(env, RUSTFS_ACCESS_KEY=access, RUSTFS_SECRET_KEY=secret,
                                  RUSTFS_CONSOLE_ENABLE="false", RUSTFS_REGION="us-east-1"),
                stdout=subprocess.DEVNULL, stderr=sys.stderr)
            container = False
            try:
                invoke(docker + ["run", "--detach", "--name", name, "--cap-drop=ALL",
                       "--security-opt=no-new-privileges", "--group-add", str(os.getgid()),
                       "--publish", f"127.0.0.1:{dp}:8000", "--mount", f"type=bind,src={volume}/tables,dst=/fixture",
                       IMAGE, "-jar", "DynamoDBLocal.jar", "-sharedDb", "-dbPath", "/fixture", "-disableTelemetry"],
                       stdout=subprocess.DEVNULL)
                container = True
                for attempt in range(60):
                    try:
                        api("s3api", "list-buckets")
                        api("dynamodb", "list-tables")
                        if run.poll() is not None:
                            raise RuntimeError("fixture RustFS process is not running")
                        break
                    except subprocess.CalledProcessError as exc:
                        state = invoke(docker + ["inspect", "-f", "{{.State.Status}}", name],
                                       capture_output=True).stdout.strip()
                        if state != b"running" or run.poll() is not None or attempt == 59:
                            # Only the private emulator can emit these logs. Redact even its
                            # generated credentials, and do not dump host/SDK environment.
                            diag = invoke(docker + ["logs", "--tail", "20", name], capture_output=True)
                            note = (diag.stdout + diag.stderr + (exc.stderr or b"")).decode(errors="replace")
                            print(note.replace(secret, "[redacted]").replace(access, "[redacted]"), file=sys.stderr)

                            raise RuntimeError("disposable S3/DynamoDB did not become ready")
                        time.sleep(0.25)
                yield
            finally:
                try:
                    if container:
                        invoke(docker + ["stop", "--time", "20", name], stdout=subprocess.DEVNULL)
                        exitcode = invoke(docker + ["inspect", "-f", "{{.State.ExitCode}}", name],
                                          capture_output=True).stdout.strip()
                        invoke(docker + ["rm", name], stdout=subprocess.DEVNULL)
                        if sys.exc_info()[0] is None and exitcode not in (b"0", b"143"):
                            raise RuntimeError("DynamoDB Local did not shut down gracefully")
                finally:
                    if run.poll() is None:
                        run.send_signal(signal.SIGTERM)
                        try:
                            run.wait(timeout=20)
                        except subprocess.TimeoutExpired:
                            run.kill()
                            run.wait()
                            raise RuntimeError("RustFS did not shut down gracefully")
                    if run.returncode not in (0, -signal.SIGTERM):
                        raise RuntimeError("RustFS exited unexpectedly")

        def inventory():
            items = api("s3api", "list-objects-v2", "--bucket", BUCKET).get("Contents", [])
            if not (0 < len(items) < 256):
                raise RuntimeError("missing or unexpected fixture fragment count")
            objects = {}
            for obj in items:
                key = obj["Key"]
                head = api("s3api", "head-object", "--bucket", BUCKET, "--key", key)
                objects[key] = [head["ETag"], head["ContentLength"], head["Metadata"]]
            if not any(head[2] for head in objects.values()):
                raise RuntimeError("no Lore fragment metadata on S3 objects")
            if set(api("dynamodb", "list-tables")["TableNames"]) != set(SCHEMAS):
                raise RuntimeError("unexpected physical tables")
            rows = {}
            for name in SCHEMAS:
                table = api("dynamodb", "describe-table", "--table-name", name)["Table"]
                validate_table(name, table)
                records = api("dynamodb", "scan", "--consistent-read", "--table-name", name)["Items"]
                if not (0 < len(records) < 1024):
                    raise RuntimeError(f"expected seeded records in {name}")
                rows[name] = sorted(json.dumps(r, sort_keys=True) for r in records)
            return objects, rows

        source, target = root / "source", root / "target"
        with running(source):
            api("s3api", "create-bucket", "--bucket", BUCKET)
            for table in tables():
                api("dynamodb", "create-table", "--cli-input-json", json.dumps(table))
            reply(phase="source", s3=endpoints["s3api"], ddb=endpoints["dynamodb"], access=access, secret=secret)
            if sys.stdin.readline().strip() != "cold-restore":
                return
            before = inventory()
        # Both backends and the forge have stopped before any copy; the target
        # process will never mount either of these source volumes.
        archive = root / "sealed.tar"
        for entry in source.rglob("*"):
            if entry.is_symlink() or not (entry.is_file() or entry.is_dir()):
                raise RuntimeError("unexpected physical fixture file")
        with tarfile.open(archive, "x") as tar:
            for item in ("objects", "tables"):
                tar.add(source / item, arcname=item)
        def archive_digest():
            with archive.open("rb") as f:
                return hashlib.file_digest(f, "sha256").hexdigest()
        digest = archive_digest()
        target.mkdir()
        with tarfile.open(archive) as tar:
            tar.extractall(target, filter="data")
        # Python's data extraction filter deliberately drops archive owners and
        # group-write bits. The target files now belong to the host fixture UID,
        # so grant only the daemon's fixture group access to the restored DB.
        # Source volumes and their archive are never chmod'ed for recovery.
        for item in (target / "tables").rglob("*"):
            if item.is_symlink() or not (item.is_file() or item.is_dir()):
                raise RuntimeError("unexpected restored emulator table file")
            item.chmod(0o2770 if item.is_dir() else 0o660)
        sealed = root / "sealed-source-not-mounted"
        source.rename(sealed)
        def sealed_files():
            out = {}
            for item in sealed.rglob("*"):
                if item.is_file():
                    with item.open("rb") as f:
                        out[item.relative_to(sealed)] = hashlib.file_digest(f, "sha256").digest()
            return out
        sealed_before = sealed_files()
        with running(target):
            if inventory() != before:
                raise RuntimeError("new physical stores lost fragment metadata, associations, branch state or locks")
            reply(phase="recovered", objects=len(before[0]), rows={k:len(v) for k,v in before[1].items()}, archive=digest)
            if sys.stdin.readline().strip() != "done":
                return
        if archive_digest() != digest or sealed_files() != sealed_before:
            raise RuntimeError("sealed original archive changed")
        reply(phase="done")


if __name__ == "__main__":
    fixture()
