# Upgrading an existing SourceLab installation to VersionLab

The rebrand does not move repositories, alter their Lore addresses, change
UID/GID 1000:1000, or create a new database on purpose. Back up the
configuration, database, Lore storage, repository workspaces and separately
managed secrets before upgrading. Stop the old instance before starting the new
one with the **same** data mounts, public URLs, signing key and TLS material.
Do not start old and new containers concurrently against the same data.

- New images use `ghcr.io/open-vcs/versionlab`; the `dev` and `latest`
  channels still correspond to the main and stable branches. Wait until the
  intended channel has published before changing your image reference.
- Fresh installs use `/data/versionlab.toml`, `/data/versionlab.db` and
  `/home/versionlab`. If the new default config file is absent, VersionLab
  uses the existing `/data/sourcelab.toml` rather than creating a second
  file. The database URL inside it is preserved. A pre-TOML deployment with
  an existing default SQLite database is also detected.
- `VERSIONLAB_*` environment variables replace `SOURCELAB_*`. The old
  names, including secret-file forms, still work; the new names take
  precedence. The old server and CLI executable names and packaged paths are
  image aliases for existing health checks and mounts.
- Browser sessions and existing Lore credentials can continue on the same
  origin. New sessions use the new cookie names. Existing authentication and
  signing keys, encrypted variables, mirror secrets and signature namespaces
  are kept compatible. In-progress sign-in prompts may need to be restarted.
- New Team README repositories are named `.versionlab` and
  `.versionlab-private`. The matching historical repositories still work
  and are subject to the same visibility rules; the new names take precedence
  if both exist. Do not rename native repositories just to update the brand.
- Restore accepts archive manifests from either naming scheme; older
  archives are not modified. New archives use the new prefix. Previously
  verified backup files are not removed based solely on their filename.
- Existing Runner deployments can keep using their current release and
  credentials. The separate [runner repository](https://github.com/Open-VCS/sourcelab-runner)
  is not moved by this server upgrade. Keep its `sourcelab_url` TOML key
  and its `.sourcelab-ci.yml` pipeline filename until the Runner is upgraded
  separately. The server rename does not change that executable’s contracts.
- If you ingest metrics, update dashboard and alert selectors to the
  `versionlab_` prefix. For webhooks, transition to the `X-VersionLab-*`
  headers; matching old headers are also sent during the transition.

Historical identifiers are used only where needed to interpret persisted
state, carry forward existing deployments or refer to unmoved infrastructure.
