# Signed preview packages

Go to **Server settings → Plugins → Browse signed preview packages**.
The catalog is local to the instance. An administrator can import a signed
file over HTTPS, but the catalog does not browse remote registries, load
third-party scripts, or give packages access to repositories.

1. Verify the publisher's Ed25519 public key through a trusted channel, then
   enter their name and public key under **Trust a publisher**.
2. Paste the publisher's JSON envelope under **Import a signed package**, or
   use **Import a signed package from HTTPS**, select a trusted publisher and
   enter the direct URL to the JSON envelope. VersionLab checks the selected
   key, signature, and manifest before registering it. A package cannot
   trust itself, install itself, or enable itself.
3. Find the verified package in **Packages**, choose **Install**, then
   **Enable**. Installing never enables it. Switch it off or uninstall it at
   any time without restarting. Uninstalling retains the signed catalog entry;
   **Remove from catalog** deletes it. To install another version of the same
   package from the same publisher, choose **Review version switch** on the
   imported version. Check the added and removed Markdown suffixes, then
   confirm. The old version remains in the catalog for rollback; use the
   same workflow to switch back. The new version keeps the old version’s
   enabled/disabled state. A stale review, revoked publisher, or conflict with
   an active suffix leaves the installed version and all active previews
   unchanged. Reload the catalog if another administrator changed it.
4. Revoke a key if you no longer trust it. This immediately disables all of
   its profiles on the server. Open repository pages see the updated profile
   list when the page becomes visible again or on navigation. Trusting that
   key again does not re-enable any package. After removing all of a revoked
   publisher’s packages, you can also remove the revoked key record.

Version 1 supports one specific capability: a custom suffix can add a
**Preview** tab to an authorized text file. The normal **Source** view remains
the default for those files. The preview uses VersionLab's existing Markdown
renderer. Repository ref, permissions, raw/download files, and rendering
safety restrictions are unchanged. It cannot read binary files, render
truncated files, load package code or assets, add CSS, or claim a built-in suffix.

## Authoring a package

Create a UTF-8 JSON manifest file named `manifest.json` in your project:

```json
{
  "schema_version": 1,
  "id": "studio-notes",
  "version": "1.0.0",
  "name": "Studio notes",
  "description": "Preview our .wikinote files as Markdown.",
  "hook": "markdown-extension",
  "extensions": ["wikinote"]
}
```

Use lowercase extension names (one to eight per profile, no leading dot),
a lowercase package ID, and an exact numeric version such as `1.0.0`.
Extensions already claimed by a different enabled profile cannot be enabled
twice. The same publisher/package/version cannot be overwritten with different
bytes while retained in the catalog; publish a new version for edits. An instance can import up to 64
packages, trust or retain up to 32 publisher keys, and enable up to 64
extension mappings.

Create and safeguard a dedicated Ed25519 signing key using OpenSSL 3 or
later. Do not commit the private key or send it to the instance:

```sh
umask 077
openssl genpkey -algorithm ED25519 -out preview-publisher.pem
```

For each version, generate `preview-package.json` with the exact manifest
bytes. The NUL-terminated prefix separates this signature use from other
protocols. Share the key in `public_key` through a trusted channel and
distribute the signed package separately:

```sh
set -eu
temp="$(mktemp)"
trap 'rm -f "$temp"' EXIT
{ printf 'VersionLab preview-plugin v1\000'; cat manifest.json; } >"$temp"
key="$(openssl pkey -in preview-publisher.pem -pubout -outform DER | tail -c 32 | od -An -v -tx1 | tr -d ' \n')"
signature="$(openssl pkeyutl -sign -rawin -inkey preview-publisher.pem -in "$temp" | od -An -v -tx1 | tr -d ' \n')"
jq -n --arg public_key "$key" --arg signature "$signature" \
  --arg manifest "$(base64 <manifest.json | tr -d '\r\n')" \
  '{public_key: $public_key, signature: $signature, manifest: $manifest}' > preview-package.json
```

The envelope is JSON with 64 hexadecimal public-key characters, 128
hexadecimal signature characters, and the standard base64 manifest (maximum
8 KiB decoded; 12 KiB envelope). The signature covers the original manifest
bytes, including whitespace. Keep the manifest alongside your source code;
share the signed envelope, not the private key.

To distribute a package by URL, serve the exact `preview-package.json` on
static public HTTPS hosting and share a versioned, direct file URL. It must
return HTTP 200 on port 443 without credentials, a query, a redirect or
compression. Use a new immutable version URL when the signed manifest changes.
Administrators can still paste the envelope if they do not want VersionLab to
contact the publisher.

VersionLab fetches only on the explicit admin action, with a 12 KiB envelope
limit, a short time limit, TLS hostname verification and a public IP check
at connection time. It does not send VersionLab cookies or credentials, use
ambient proxies, or contact private networks. The destination sees the
instance's outbound request. VersionLab does not store the URL or fetch it
again. This is not a public plugin directory, remote updater, or package
runtime.

For API clients, the administrator catalog includes `manifest_digest` for
each bundle. `POST /api/v1/admin/preview-catalog/packages/{target-id}/switch-version`
requires the normal administrator session and CSRF protection. Send the
reviewed `current_id`, `current_digest`, `target_digest`, and `enabled` (the
installed version's observed state). A successful switch returns 204; 409
means the state changed or the target cannot claim its suffixes. Reload and
review again instead of blindly retrying a stale request.
