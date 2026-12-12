# Upgrading to Teams identifiers

Teams are the top-level workspaces that own projects. Access groups are
assignments within a Team that grant selected repository access. Existing
Team slugs, repository URLs, native Lore IDs, assignments and memberships
stay the same.

1. Stop every VersionLab instance using the database, and back up the database
   and persistent data. Do not run old and new versions against the same
   database during this upgrade.
2. Start the new version. It renames the affected tables, columns and indexes
   before normal schema setup. Configuration v2 moves the existing
   access-group creation policy into the `teams` section and retains a backup
   of the previous file.
3. Check an existing Team, an assigned private repository and any shared
   runners. If startup reports both an old and a new table or column, leave
   the instance stopped and inspect the conflict from the backup. VersionLab
   never guesses which copy should win.

New instances need no upgrade steps. The standard Lore binaries and native
`lore://` URLs do not change.

## API clients and instance policy

Use `/api/v1/teams` for Teams, `/api/v1/teams/{team_id}/access-groups` for the
nested resource, and `/api/v1/admin/access-groups` for its admin inventory.
Use `team_id` for an owning Team, `access_group_id` for an access group, and
`access_group` for nested shared-runner scope. Update automation that consumes
the older preview endpoints or response fields. See the current OpenAPI
document for precise contracts. Queued webhook requests retain their original
payload so retries do not change the signed data.

`teams.allow_user_team_creation` controls top-level Team creation and
`teams.allow_user_access_group_creation` controls nested groups. Both default
to enabled. Their canonical environment overrides are
`VERSIONLAB_ALLOW_USER_TOP_LEVEL_TEAM_CREATION` and
`VERSIONLAB_ALLOW_USER_ACCESS_GROUP_CREATION`.
