# OCI Container Registry

SourceLab can authorize a dedicated [CNCF Distribution](https://distribution.github.io/distribution/) registry for Lore repositories. The registry is opt-in; SourceLab does not launch a registry or write your proxy configuration. The upstream registry stores OCI objects separately from SourceLab's database, native repositories, regular packages and backups.

## Configure the service

1. Choose a public HTTPS registry origin, for example `https://registry.example.com`, and an HTTPS SourceLab origin, for example `https://forge.example.com`. Point the registry origin at a reverse proxy that forwards `/v2/` to a **private** Distribution listener, preserving the original path, query and authentication headers. Use valid TLS certificates and size/time budgets appropriate to your uploads.
2. Generate a separate P-256 signing identity. This is a trust key for registry tokens, **not** either public HTTPS certificate. Keep the signing files on durable storage. Only the SourceLab runtime identity should be able to read the private key. Use absolute paths on the SourceLab container filesystem.

   ```sh
   umask 077
   openssl req -new -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 \
     -nodes -days 365 -subj /CN=sourcelab-oci \
     -addext keyUsage=critical,digitalSignature -addext basicConstraints=critical,CA:TRUE \
     -keyout registry-signing-key.pem -out registry-signing-cert.pem
   ```

   Keep the key at mode `0600` (or read-only `0400`) for SourceLab's non-root user. Give Distribution a copy of only the public certificate. Configure certificate rotation before expiry.

3. Configure the trusted Distribution service. Example for a non-root service behind a proxy on the same host; use a private listener appropriate to your network when the proxy is in a separate container. Provision a persistent storage directory writable by Distribution's unprivileged identity. Do not expose an unauthenticated or debug port.

   ```yaml
   version: 0.1
   storage:
     filesystem:
       rootdirectory: /var/lib/registry
   auth:
     token:
       realm: https://forge.example.com/api/v1/registry/token
       service: https://registry.example.com
       issuer: sourcelab-oci
       rootcertbundle: /etc/distribution/registry-signing-cert.pem
   http:
     addr: 127.0.0.1:5000
     host: https://registry.example.com
   ```

4. Set the public URL in `sourcelab.toml`, then add this section and restart SourceLab. The registry service string is case-sensitive and must match exactly; do not include a trailing slash.

   ```toml
   [registry]
   origin = "https://registry.example.com"
   signing_certificate_file = "/data/registry-signing-cert.pem"
   signing_key_file = "/data/registry-signing-key.pem"
   ```

   Environment overrides are `SOURCELAB_REGISTRY_ORIGIN`,
   `SOURCELAB_REGISTRY_SIGNING_CERTIFICATE_FILE` and
   `SOURCELAB_REGISTRY_SIGNING_KEY_FILE`. They are read at startup. Leave all
   registry values empty to disable the exchange and management routes.

5. Check that the registry origin answers and challenges for a Bearer token.
   `curl -i https://registry.example.com/v2/` should show the configured token
   realm and service. Do not expose a plaintext entry point for the token realm
   or permit proxy logging of credentials.

## Use the registry

A repository administrator can create or revoke credentials under **Repository settings → Access tokens → Container registry credentials**. Use its generated credential ID as the client username and the one-time secret as the password:

```sh
docker login registry.example.com --username YOUR_CREDENTIAL_ID
```

Enter the secret when prompted, or pass it via standard input from your secret store with `--password-stdin`. Never paste it in shell arguments. Use the image path displayed in settings, `registry.example.com/r/<repository-id>/<image>`. Pull-only credentials cannot upload. A pull-and-push credential cannot write an archived repository. A rename or transfer keeps the repository ID; a deleted and recreated repository gets a different ID and cannot read the old namespace.

Anonymous pulls require a public, active native repository, and respect instance authentication and required web policy. When required terms change, the credential owner must accept the current version before new registry tokens can be issued. Credentials expire after 1–30 days; revocation stops new exchanges. Already-issued access tokens carry a two-minute expiry claim. Distribution allows clock skew after that claim, so revocation does not immediately invalidate a bearer. For a registry write freeze, stop writers at the registry rather than relying on credential revocation. No credential grants catalog or delete access.

If authentication fails, compare the expected realm, service string and certificate, then check the credential expiry and the owner's current visibility, role and policy acceptance. If uploads fail, check the proxy's response to the registry's upload locations, timeouts and size limits.

## Inspect a known image

In **Repository settings → Access tokens → Inspect a container image**, enter
an image name relative to this repository (for example `build/tools`) and
a tag or manifest digest. SourceLab sends a HEAD request to its configured
registry using a short-lived pull-only token for that image. The result
includes the registry-reported manifest digest, media type and manifest or
index byte size if supplied. It does not download layers, enumerate images,
or show total image storage. Browser inspection requires repository
administration and current registry pull access.

The SourceLab service must be able to reach the registry's configured HTTPS
origin and trust its TLS certificate. Inspection does not follow redirects
or use an environment proxy.

## S3-compatible object storage

Configure S3 in Distribution, not in SourceLab's package settings. Give the registry's own credentials access only to its bucket or prefix and keep them out of SourceLab's TOML. For a trusted custom S3 endpoint:

```yaml
storage:
  s3:
    bucket: private-registry
    region: us-east-1
    regionendpoint: https://objects.example.com
    rootdirectory: /sourcelab-oci
    forcepathstyle: true
    secure: true
    skipverify: false
  redirect:
    disable: true
```

Provision credentials through Distribution's AWS credential chain. Mount the endpoint's trusted CA into the registry runtime as needed. Keep redirects disabled if your bucket endpoint is private. Follow the [Distribution S3 driver reference](https://distribution.github.io/distribution/storage-drivers/s3/) for other providers.

Back up registry storage separately. A SourceLab database backup preserves credential digests and repository identities but not the OCI contents. For an offline object-store recovery, stop all registry writers, snapshot or copy the complete object prefix, restore to a clean destination, then use the restored prefix with the matching SourceLab repository identities. Verify index and manifest digests, image bytes and authorization before returning traffic. The [disposable recovery drill](OCI_REGISTRY_QUALIFICATION.md) tests that workflow against RustFS; it is not an online snapshot or a backup of your deployment.

This integration does not expose registry-side garbage collection, immutable tags, usage reports or CI job credentials through SourceLab.
