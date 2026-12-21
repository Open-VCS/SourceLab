package apidocs

// coverageSpecPaths documents routes that are registered by handlers but were
// absent from the baseline document. They are appended to the baseline in the
// same way as the team namespace and service-account path fragments. Each entry
// is derived from the handler's request and response contract.
const coverageSpecPaths = `
    "/api/v1/repos/{repo_id}/wiki-attachment": {
      "get": {
        "tags": ["repositories"],
        "summary": "Download an attachment from the current native wiki revision",
        "operationId": "downloadWikiAttachment",
        "parameters": [
          {"name": "repo_id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}},
          {"name": "path", "in": "query", "required": true, "schema": {"type": "string", "maxLength": 240}},
          {"name": "revision", "in": "query", "required": true, "schema": {"type": "string", "pattern": "^[a-fA-F0-9]{64}$"}}
        ],
        "responses": {
          "200": {"description": "A private, non-cacheable download of up to 16 MiB, never rendered inline.", "content": {"application/octet-stream": {"schema": {"type": "string", "format": "binary"}}}},
          "404": {"description": "The repository, active wiki or attachment cannot be read."},
          "409": {"description": "The displayed wiki revision is stale; refresh the wiki before retrying."},
          "413": {"description": "The attachment exceeds the web download limit."},
          "415": {"description": "The attachment was not verified as a regular file."},
          "422": {"description": "Invalid path or revision."},
          "503": {"description": "Native wiki storage is temporarily unavailable."}
        }
      }
    },
    "/api/v1/admin/preview-catalog": {
      "get": {"tags": ["admin"], "summary": "List trusted preview publishers and imported packages", "operationId": "listPreviewCatalog", "responses": {"200": {"description": "Preview catalog publishers and package versions."}, "401": {"description": "Authentication required."}, "403": {"description": "Administrator access required."}, "503": {"description": "Preview catalog temporarily unavailable."}}}
    },
    "/api/v1/admin/preview-catalog/publishers": {
      "post": {"tags": ["admin"], "summary": "Trust a preview publisher public key", "operationId": "trustPreviewPublisher", "parameters": [{"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["public_key", "name"], "properties": {"public_key": {"type": "string"}, "name": {"type": "string"}}}}}}, "responses": {"204": {"description": "Publisher trusted."}, "400": {"description": "Malformed request."}, "401": {"description": "Authentication required."}, "403": {"description": "Administrator access required."}, "409": {"description": "Publisher already recorded."}, "422": {"description": "Invalid publisher key."}}}
    },
    "/api/v1/admin/preview-catalog/publishers/{fingerprint}": {
      "delete": {"tags": ["admin"], "summary": "Revoke trust in a preview publisher", "operationId": "revokePreviewPublisher", "parameters": [{"$ref": "#/components/parameters/CSRFToken"}, {"name": "fingerprint", "in": "path", "required": true, "schema": {"type": "string"}}], "responses": {"204": {"description": "Publisher trust revoked."}, "401": {"description": "Authentication required."}, "403": {"description": "Administrator access required."}, "404": {"description": "Publisher not found."}}}
    },
    "/api/v1/admin/preview-catalog/publishers/{fingerprint}/record": {
      "delete": {"tags": ["admin"], "summary": "Forget a revoked preview publisher record", "operationId": "forgetPreviewPublisher", "parameters": [{"$ref": "#/components/parameters/CSRFToken"}, {"name": "fingerprint", "in": "path", "required": true, "schema": {"type": "string"}}], "responses": {"204": {"description": "Publisher record removed."}, "401": {"description": "Authentication required."}, "403": {"description": "Administrator access required."}, "404": {"description": "Publisher not found."}, "409": {"description": "Publisher is still trusted or packages reference it."}}}
    },
    "/api/v1/admin/preview-catalog/packages": {
      "post": {"tags": ["admin"], "summary": "Import a signed preview package envelope", "operationId": "importPreviewPackage", "parameters": [{"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "description": "Signed, data-only preview package envelope."}}}}, "responses": {"204": {"description": "Verified package added to the catalog."}, "400": {"description": "Malformed or oversized envelope."}, "401": {"description": "Authentication required."}, "403": {"description": "Administrator access and a trusted publisher are required."}, "409": {"description": "Package version or installation state conflicts."}, "422": {"description": "Invalid manifest, signature or publisher."}}}
    },
    "/api/v1/admin/preview-catalog/packages/{id}": {
      "patch": {"tags": ["admin"], "summary": "Install, enable, pause or remove a preview package", "operationId": "changePreviewPackage", "parameters": [{"$ref": "#/components/parameters/CSRFToken"}, {"name": "id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["action"], "properties": {"action": {"type": "string"}}}}}}, "responses": {"204": {"description": "Package state changed."}, "400": {"description": "Malformed request."}, "401": {"description": "Authentication required."}, "403": {"description": "Administrator access required."}, "404": {"description": "Package not found."}, "409": {"description": "Action conflicts with package state."}, "422": {"description": "Invalid action."}}}
    },
    "/api/v1/admin/preview-catalog/packages/{id}/switch-version": {
      "post": {"tags": ["admin"], "summary": "Switch an installed preview package to another version", "operationId": "switchPreviewPackageVersion", "parameters": [{"$ref": "#/components/parameters/CSRFToken"}, {"name": "id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "description": "Version review identifying the current package version."}}}}, "responses": {"204": {"description": "Package version switched."}, "400": {"description": "Malformed request."}, "401": {"description": "Authentication required."}, "403": {"description": "Administrator access required."}, "404": {"description": "Package or version not found."}, "409": {"description": "Version conflict or active installation."}, "422": {"description": "Invalid version review."}}}
    },
    "/api/v1/admin/default-labels": {
      "get": {"tags": ["admin"], "summary": "List the instance default issue labels", "operationId": "listDefaultLabels", "responses": {"200": {"description": "Default labels.", "content": {"application/json": {"schema": {"type": "array", "items": {"$ref": "#/components/schemas/Label"}}}}}, "401": {"description": "Authentication required."}, "403": {"description": "Administrator access required."}}},
      "post": {"tags": ["admin"], "summary": "Create an instance default issue label", "operationId": "createDefaultLabel", "parameters": [{"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"$ref": "#/components/schemas/LabelCreate"}}}}, "responses": {"201": {"description": "Default label created.", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Label"}}}}, "400": {"description": "Malformed request."}, "401": {"description": "Authentication required."}, "403": {"description": "Administrator access required."}, "409": {"description": "A default label with this name already exists."}, "422": {"description": "Invalid label name, colour or limit reached."}}}
    },
    "/api/v1/admin/default-labels/{label_id}": {
      "put": {"tags": ["admin"], "summary": "Replace an instance default issue label", "operationId": "updateDefaultLabel", "parameters": [{"$ref": "#/components/parameters/CSRFToken"}, {"name": "label_id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"$ref": "#/components/schemas/LabelUpdate"}}}}, "responses": {"200": {"description": "Default label updated.", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Label"}}}}, "400": {"description": "Malformed request."}, "401": {"description": "Authentication required."}, "403": {"description": "Administrator access required."}, "404": {"description": "Default label not found."}, "409": {"description": "A default label with this name already exists."}, "422": {"description": "Invalid label ID, name or colour."}}},
      "delete": {"tags": ["admin"], "summary": "Delete an instance default issue label", "operationId": "deleteDefaultLabel", "parameters": [{"$ref": "#/components/parameters/CSRFToken"}, {"name": "label_id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}], "responses": {"204": {"description": "Default label deleted."}, "401": {"description": "Authentication required."}, "403": {"description": "Administrator access required."}, "404": {"description": "Default label not found."}, "422": {"description": "Invalid label ID."}}}
    },
    "/api/v1/instance/announcements": {
      "get": {"tags": ["system"], "summary": "List current instance announcements for the caller's audience", "operationId": "listVisibleAnnouncements", "responses": {"200": {"description": "At most five active announcements; anonymous callers receive only public rows."}, "500": {"description": "Announcement storage unavailable."}}}
    },
    "/api/v1/admin/announcements": {
      "get": {"tags": ["admin"], "summary": "List instance announcements for administration", "operationId": "listAnnouncements", "parameters": [{"name": "offset", "in": "query", "required": false, "schema": {"type": "integer", "minimum": 0}}], "responses": {"200": {"description": "Announcement page with items and next_offset."}, "400": {"description": "Invalid page offset."}, "401": {"description": "Authentication required."}, "403": {"description": "Administrator access required."}, "500": {"description": "Announcement storage unavailable."}}},
      "post": {"tags": ["admin"], "summary": "Create an instance announcement", "operationId": "createAnnouncement", "parameters": [{"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["title", "message", "audience", "severity", "dismissible"], "properties": {"title": {"type": "string", "maxLength": 120}, "message": {"type": "string", "maxLength": 1200}, "audience": {"type": "string", "enum": ["public", "signed_in"]}, "severity": {"type": "string", "enum": ["info", "warning", "critical"]}, "dismissible": {"type": "boolean"}, "starts_at": {"type": "string", "format": "date-time"}, "ends_at": {"type": "string", "format": "date-time", "nullable": true}}}}}}, "responses": {"201": {"description": "Announcement created."}, "400": {"description": "Malformed request."}, "401": {"description": "Authentication required."}, "403": {"description": "Administrator access required."}, "422": {"description": "Invalid title, message, audience, severity or window."}}}
    },
    "/api/v1/admin/announcements/{id}": {
      "put": {"tags": ["admin"], "summary": "Update an instance announcement", "operationId": "updateAnnouncement", "parameters": [{"$ref": "#/components/parameters/CSRFToken"}, {"name": "id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["revision", "title", "message", "audience", "severity", "dismissible"], "properties": {"revision": {"type": "string", "format": "uuid"}, "title": {"type": "string", "maxLength": 120}, "message": {"type": "string", "maxLength": 1200}, "audience": {"type": "string", "enum": ["public", "signed_in"]}, "severity": {"type": "string", "enum": ["info", "warning", "critical"]}, "dismissible": {"type": "boolean"}, "starts_at": {"type": "string", "format": "date-time"}, "ends_at": {"type": "string", "format": "date-time", "nullable": true}}}}}}, "responses": {"200": {"description": "Announcement updated."}, "400": {"description": "Malformed request or missing revision."}, "401": {"description": "Authentication required."}, "403": {"description": "Administrator access required."}, "404": {"description": "Announcement not found."}, "409": {"description": "Announcement changed or was removed."}, "422": {"description": "Invalid announcement fields."}}},
      "delete": {"tags": ["admin"], "summary": "Delete an instance announcement", "operationId": "deleteAnnouncement", "parameters": [{"$ref": "#/components/parameters/CSRFToken"}, {"name": "id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}, {"name": "If-Match", "in": "header", "required": true, "schema": {"type": "string"}}], "responses": {"204": {"description": "Announcement deleted."}, "400": {"description": "Missing or invalid revision."}, "401": {"description": "Authentication required."}, "403": {"description": "Administrator access required."}, "404": {"description": "Announcement not found."}, "409": {"description": "Announcement changed or was removed."}}}
    },
    "/api/v1/admin/access-groups": {
      "get": {"tags": ["admin"], "summary": "List instance access groups and their ownership state", "operationId": "listInstanceTeams", "parameters": [{"name": "q", "in": "query", "required": false, "schema": {"type": "string", "maxLength": 128}}, {"name": "after", "in": "query", "required": false, "schema": {"type": "string", "format": "uuid"}}], "responses": {"200": {"description": "Access group page with items and next_after."}, "400": {"description": "Invalid search or page cursor."}, "401": {"description": "Authentication required."}, "403": {"description": "Administrator access required."}}}
    },
    "/api/v1/admin/access-groups/{access_group_id}/history": {
      "get": {
        "tags": ["admin"],
        "summary": "List recorded administrative changes to an access group",
        "operationId": "getInstanceAccessGroupHistory",
        "description": "Requires an active instance administrator. Returns only renames, ownership transfers and repairs recorded through instance administration for this exact access group, newest first. Ordinary Team-level changes are not included. No historical names, owner memberships, contact information or repository contents are returned. Available in read-only mode.",
        "security": [{"sessionCookie": []}],
        "parameters": [
          {"name": "access_group_id", "in": "path", "required": true, "description": "UUID of the access group.", "schema": {"type": "string", "format": "uuid"}},
          {"name": "before", "in": "query", "description": "Use next_before from the previous page for the same access group. Omit it for the newest changes.", "schema": {"type": "string", "format": "uuid"}}
        ],
        "responses": {
          "200": {
            "description": "Up to 25 entries for the selected group. An empty group history returns an empty items array.",
            "headers": {"Cache-Control": {"schema": {"type": "string", "example": "private, no-store"}}},
            "content": {"application/json": {"schema": {
              "type": "object",
              "additionalProperties": false,
              "required": ["items", "next_before"],
              "properties": {
                "items": {"type": "array", "maxItems": 25, "items": {
                  "type": "object",
                  "additionalProperties": false,
                  "required": ["id", "action", "occurred_at", "actor_id", "actor_username"],
                  "properties": {
                    "id": {"type": "string", "format": "uuid", "description": "Stable audit entry ID; used to break timestamp ties."},
                    "action": {"type": "string", "enum": ["rename", "transfer_owner", "repair_owner"]},
                    "occurred_at": {"type": "string", "format": "date-time", "description": "When the recorded change occurred, in UTC."},
                    "actor_id": {"type": "string", "format": "uuid", "description": "Stable ID of the administrator who made the change, even if the account was since removed."},
                    "actor_username": {"type": "string", "nullable": true, "description": "Current username, not a historical label. Null for missing accounts or legacy email-shaped usernames."}
                  }
                }},
                "next_before": {"type": "string", "format": "uuid", "nullable": true, "description": "Cursor scoped to this access group. Null if there are no older entries."}
              }
            }}}
          },
          "400": {"description": "The cursor is not a UUID or does not identify a recorded, supported change in this access group.", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},
          "401": {"description": "An authenticated web session is required.", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},
          "403": {"description": "Instance administrator access is required.", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},
          "404": {"description": "The access group ID is malformed or the group does not exist.", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},
          "500": {"description": "Unable to read access group history.", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}
        }
      }
    },
    "/api/v1/admin/access-groups/{access_group_id}/owners": {
      "get": {"tags": ["admin"], "summary": "List active owner candidates for an instance access group", "operationId": "instanceTeamOwnerOptions", "parameters": [{"name": "access_group_id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}], "responses": {"200": {"description": "Owner candidates and the current access group revision."}, "401": {"description": "Authentication required."}, "403": {"description": "Administrator access required."}, "404": {"description": "Access group not found."}}}
    },
    "/api/v1/admin/access-groups/{access_group_id}": {
      "patch": {"tags": ["admin"], "summary": "Rename an instance access group or replace its owner", "operationId": "updateInstanceTeam", "parameters": [{"$ref": "#/components/parameters/CSRFToken"}, {"name": "access_group_id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["revision"], "properties": {"revision": {"type": "string", "format": "uuid"}, "name": {"type": "string", "maxLength": 80}, "owner_membership_id": {"type": "string", "format": "uuid"}}, "oneOf": [{"required": ["name"]}, {"required": ["owner_membership_id"]}]}}}}, "responses": {"200": {"description": "Updated access group."}, "400": {"description": "Missing revision or ambiguous change."}, "401": {"description": "Authentication required."}, "403": {"description": "Administrator access required."}, "404": {"description": "Access group not found."}, "409": {"description": "Access group changed; reload before saving."}, "422": {"description": "Invalid team name or owner."}}}
    },
    "/api/v1/repos/{repo_id}/file-lock": {
      "get": {"tags": ["browse"], "summary": "Read the native file lock for a revision and path", "operationId": "getRepositoryFileLock", "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"name": "branch", "in": "query", "required": true, "schema": {"type": "string", "pattern": "^[a-f0-9]{32}$"}}, {"name": "revision", "in": "query", "required": true, "schema": {"type": "string", "pattern": "^[a-f0-9]{64}$"}}, {"name": "path", "in": "query", "required": true, "schema": {"type": "string", "maxLength": 1024}}], "responses": {"200": {"description": "Current lock state and caller capabilities."}, "401": {"description": "Authentication required."}, "404": {"description": "Repository not found."}, "409": {"description": "Native file locks unavailable."}, "422": {"description": "Invalid branch, revision or path."}, "503": {"description": "File lock service busy or unavailable."}}},
      "post": {"tags": ["browse"], "summary": "Acquire or release a native file lock", "operationId": "changeRepositoryFileLock", "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["action", "branch", "revision", "path"], "properties": {"action": {"type": "string", "enum": ["acquire", "release"]}, "branch": {"type": "string", "pattern": "^[a-f0-9]{32}$"}, "revision": {"type": "string", "pattern": "^[a-f0-9]{64}$"}, "path": {"type": "string", "maxLength": 1024}}}}}}, "responses": {"200": {"description": "Updated lock state."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository write access required."}, "404": {"description": "Repository not found."}, "409": {"description": "Native file locks unavailable."}, "422": {"description": "Invalid lock action, branch, revision or path."}, "503": {"description": "File lock service busy or unavailable."}}}
    },
    "/api/v1/teams/{team_id}/project-board": {
      "get": {"tags": ["issues"], "summary": "Read independently planned cards in the team project board", "operationId": "getTeamProjectBoard", "parameters": [{"$ref": "#/components/parameters/TeamNamespaceID"}], "responses": {"200": {"description": "Board revision, capabilities and visible cards."}, "401": {"description": "Authentication required."}, "404": {"description": "Active team membership required."}}},
      "patch": {"tags": ["issues"], "summary": "Add, move or remove a team project board card", "operationId": "editTeamProjectBoard", "parameters": [{"$ref": "#/components/parameters/TeamNamespaceID"}, {"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["revision", "operation"], "additionalProperties": false, "properties": {"revision": {"type": "integer", "minimum": 0}, "operation": {"type": "string", "enum": ["add", "move", "remove", "remove_unavailable"]}, "issue_id": {"type": "string", "format": "uuid"}, "lane": {"type": "string", "enum": ["todo", "in_progress", "done"]}}}}}}, "responses": {"200": {"description": "Updated board."}, "401": {"description": "Authentication required."}, "403": {"description": "Active team owner required."}, "404": {"description": "Issue not available in this team."}, "409": {"description": "Board changed, already contains the issue, or is full."}, "422": {"description": "Invalid board edit."}}}
    },
    "/api/v1/teams/{team_id}/project-board/issues": {
      "get": {"tags": ["issues"], "summary": "Find visible team issues not already on the project board", "operationId": "findTeamProjectBoardIssues", "parameters": [{"$ref": "#/components/parameters/TeamNamespaceID"}, {"name": "q", "in": "query", "required": true, "schema": {"type": "string", "maxLength": 256}}], "responses": {"200": {"description": "Up to 30 issue candidates."}, "400": {"description": "Invalid search."}, "401": {"description": "Authentication required."}, "403": {"description": "Active team owner required."}}}
    },
    "/api/v1/teams/{team_id}/issue-board": {
      "get": {"tags": ["issues"], "summary": "Read issue board cards across accessible team repositories", "operationId": "getTeamIssueBoard", "parameters": [{"name": "team_id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}, {"name": "page", "in": "query", "schema": {"type": "integer", "minimum": 1, "maximum": 10000}}], "responses": {"200": {"description": "A page of cards and whether more are available."}, "400": {"description": "Invalid page."}, "401": {"description": "Authentication required."}, "404": {"description": "Team not found or caller not an active member."}}}
    },
    "/api/v1/repos/{repo_id}/issue-board": {
      "get": {"tags": ["issues"], "summary": "Read the repository issue board", "operationId": "getIssueBoard", "parameters": [{"$ref": "#/components/parameters/RepoID"}], "responses": {"200": {"description": "Board revision, edit capability, limit and cards."}, "404": {"description": "Repository or board not found."}, "422": {"description": "Invalid repository ID."}}},
      "patch": {"tags": ["issues"], "summary": "Change issue board cards", "operationId": "changeIssueBoard", "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["revision", "operation", "issue_id"], "properties": {"revision": {"type": "integer", "minimum": 0}, "operation": {"type": "string", "enum": ["add", "move", "up", "down", "remove"]}, "issue_id": {"type": "string", "format": "uuid"}, "lane": {"type": "string", "enum": ["todo", "in_progress", "done"]}}}}}}, "responses": {"200": {"description": "Updated board."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository write access required."}, "409": {"description": "Board or issue changed, or capacity reached."}, "422": {"description": "Invalid board change."}}}
    },
    "/api/v1/repos/{repo_id}/ci-runners": {
      "get": {"tags": ["repositories"], "summary": "List active CI runner registrations for a repository", "operationId": "listCIRunners", "parameters": [{"$ref": "#/components/parameters/RepoID"}], "responses": {"200": {"description": "Active runner registrations."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository administration required."}, "503": {"description": "Runner registry unavailable."}}},
      "post": {"tags": ["repositories"], "summary": "Register a CI runner for an exact branch and check context", "operationId": "registerCIRunner", "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["branch_id", "context", "expires_in_days"], "properties": {"branch_id": {"type": "string", "pattern": "^[a-f0-9]{32}$"}, "context": {"type": "string"}, "expires_in_days": {"type": "integer", "minimum": 1, "maximum": 365}, "pull_requests": {"type": "boolean"}, "pipeline_protocol": {"type": "string", "enum": ["windows-dedicated-v1"], "description": "Optional dedicated manual Windows mode. pull_requests must be false. Registration creates no job automatically."}, "pipeline_output": {"type": "string", "enum": ["windows-attachments-v1"], "description": "Optional, only together with windows-dedicated-v1. Requires the paired worker to opt in; no silent fallback."}}}}}}, "responses": {"201": {"description": "Runner registration with its one-time token."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository administration required."}, "409": {"description": "Active repository, context or capacity conflict."}, "422": {"description": "Invalid branch, context or expiry."}, "429": {"description": "Lore verification busy."}}}
    },
    "/api/v1/repos/{repo_id}/ci-runners/{runner_id}": {
      "delete": {"tags": ["repositories"], "summary": "Revoke a CI runner registration", "operationId": "revokeCIRunner", "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"$ref": "#/components/parameters/CSRFToken"}, {"name": "runner_id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}], "responses": {"204": {"description": "Runner revoked."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository administration required."}, "404": {"description": "Active runner not found."}}}
    },
    "/api/v1/repos/{repo_id}/ci-runners/{runner_id}/jobs": {
      "get": {"tags": ["repositories"], "summary": "List recent CI jobs for a runner", "operationId": "listCIJobs", "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"name": "runner_id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}], "responses": {"200": {"description": "Recent jobs with output availability."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository administration required."}, "404": {"description": "Active runner not found."}, "503": {"description": "CI job store unavailable."}}},
      "post": {
        "tags": [
          "repositories"
        ],
        "summary": "Manually queue the reviewed protected branch revision on a dedicated Windows runner",
        "operationId": "queueWindowsRunnerPipeline",
        "description": "No push or pull request auto-queue. Requires a compatible dedicated registration and an exact protected native branch tip in an active repository without managed CI variables. A replay returns the existing job without queuing another.",
        "security": [
          {
            "sessionCookie": [],
            "csrfToken": []
          }
        ],
        "parameters": [
          {
            "$ref": "#/components/parameters/RepoID"
          },
          {
            "in": "path",
            "name": "runner_id",
            "required": true,
            "schema": {
              "type": "string",
              "format": "uuid"
            }
          },
          {
            "$ref": "#/components/parameters/CSRFToken"
          }
        ],
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": {
                "type": "object",
                "additionalProperties": false,
                "required": [
                  "branch_id",
                  "revision"
                ],
                "properties": {
                  "branch_id": {
                    "type": "string",
                    "pattern": "^[a-f0-9]{32}$"
                  },
                  "revision": {
                    "type": "string",
                    "pattern": "^[a-f0-9]{64}$"
                  }
                }
              }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Idempotent replay: existing job for this registration and revision.",
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/WindowsRunnerQueueReceipt"
                }
              }
            }
          },
          "201": {
            "description": "New protected Windows job queued.",
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/WindowsRunnerQueueReceipt"
                }
              }
            }
          },
          "400": {
            "description": "Malformed request."
          },
          "401": {
            "description": "Authentication required."
          },
          "403": {
            "description": "Repository administrator and writable instance required."
          },
          "404": {
            "description": "Repository or matching dedicated registration not found/active, or .sourcelab-ci.yml is missing at the pinned revision."
          },
          "413": {
            "description": "The pinned .sourcelab-ci.yml exceeds the 32 KiB limit."
          },
          "415": {
            "description": "The pinned .sourcelab-ci.yml cannot be verified as a regular file."
          },
          "409": {
            "description": "The branch changed, is not protected, the repository is ineligible, or capacity was reached. Review rather than submitting a different revision automatically."
          },
          "422": {
            "description": "An invalid pin or plan; expected version 1 with 1 to 16 single-name operator actions."
          },
          "429": {
            "description": "Native verification is busy."
          },
          "503": {
            "description": "Cannot verify native state or access the job store."
          }
        }
      }
    },
    "/api/v1/repos/{repo_id}/ci-runners/{runner_id}/jobs/{job_id}/output/{kind}": {
      "get": {"tags": ["repositories"], "summary": "Read a stored CI job log or artifact", "operationId": "readCIJobOutput", "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"name": "runner_id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}, {"name": "job_id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}, {"name": "kind", "in": "path", "required": true, "schema": {"type": "string", "enum": ["log", "artifact"]}}], "responses": {"200": {"description": "Stored output bytes. After negotiated Windows attempts succeed, both outputs are available; eligible failures expose only the final log. Windows response metadata below is verified on every download.", "headers": {"X-SourceLab-CI-Revision": {"schema": {"type": "string", "pattern": "^[a-f0-9]{64}$"}}, "X-SourceLab-CI-Pipeline-Digest": {"schema": {"type": "string", "pattern": "^[a-f0-9]{64}$"}}, "X-SourceLab-CI-Content-SHA256": {"schema": {"type": "string", "pattern": "^[a-f0-9]{64}$"}}, "Content-Length": {"schema": {"type": "integer"}}}}, "401": {"description": "Authentication required."}, "403": {"description": "Repository administration required."}, "404": {"description": "Unknown, expired, not yet finished, revoked or otherwise ineligible output."}, "429": {"description": "Output transfer busy."}, "503": {"description": "Output invalid or temporarily unavailable."}}}
    },
    "/api/v1/repos/{repo_id}/ci-runners/{runner_id}/jobs/{job_id}/{action}": {
      "post": {"tags": ["repositories"], "summary": "Retry or cancel a CI job", "operationId": "mutateCIJob", "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"$ref": "#/components/parameters/CSRFToken"}, {"name": "runner_id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}, {"name": "job_id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}, {"name": "action", "in": "path", "required": true, "schema": {"type": "string", "enum": ["retry", "cancel"]}}], "responses": {"204": {"description": "Job action accepted."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository administration required."}, "404": {"description": "Runner, job or action not found."}, "409": {"description": "Job state no longer allows the action."}}}
    },
    "/api/v1/ci/runner-job": {
      "post": {"tags": ["repositories"], "summary": "Claim, heartbeat or finish a CI job with a runner credential", "operationId": "ciWorker", "parameters": [{"name": "X-SourceLab-Windows-Pipeline", "in": "header", "schema": {"type": "string", "enum": ["1"]}, "description": "Required on claim, heartbeat and finish for a windows-dedicated-v1 registration; omit it for legacy registrations. No downgrade is allowed."}, {"name": "X-SourceLab-Windows-Output", "in": "header", "schema": {"type": "string", "enum": ["windows-attachments-v1"]}, "description": "Required only on an explicitly enabled Windows output registration; must be absent for legacy and local-only registrations."}], "security": [{"revisionStatusBearer": []}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["action"], "properties": {"action": {"type": "string", "enum": ["claim", "heartbeat", "finish"]}, "id": {"type": "string", "format": "uuid"}, "lease": {"type": "string", "format": "uuid"}, "result": {"type": "string", "enum": ["success", "failure", "cancelled"]}}}}}}, "responses": {"200": {"description": "Claimed job details. Windows assignments carry pipeline_protocol and the lowercase pipeline_digest for the pinned revision. output_capability is empty unless explicitly negotiated as windows-attachments-v1."}, "204": {"description": "No job is available or the action completed."}, "401": {"description": "Valid runner credential required."}, "409": {"description": "Capability or lease mismatch, stale or unprotected revision, or missing eligible receipts for success."}, "422": {"description": "Invalid job action."}, "503": {"description": "CI queue temporarily unavailable."}}}
    },
    "/api/v1/ci/runner-job/{job_id}/output/{kind}": {
      "put": {"tags": ["repositories"], "summary": "Upload a bounded CI job log or artifact", "operationId": "uploadCIJobOutput", "security": [{"revisionStatusBearer": []}], "parameters": [{"name": "job_id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}, {"name": "kind", "in": "path", "required": true, "schema": {"type": "string", "enum": ["log", "artifact"]}}, {"name": "X-SourceLab-CI-Lease", "in": "header", "required": true, "schema": {"type": "string", "format": "uuid"}}, {"name": "X-SourceLab-Windows-Pipeline", "in": "header", "schema": {"type": "string", "enum": ["1"]}, "description": "Required for Windows output."}, {"name": "X-SourceLab-Windows-Output", "in": "header", "schema": {"type": "string", "enum": ["windows-attachments-v1"]}, "description": "Required only on an explicitly enabled Windows output registration; must be absent for legacy and local-only registrations."}, {"name": "X-SourceLab-CI-Revision", "in": "header", "schema": {"type": "string", "pattern": "^[a-f0-9]{64}$"}, "description": "Required for Windows output. Must match the immutable native revision in the claim."}, {"name": "X-SourceLab-CI-Pipeline-Digest", "in": "header", "schema": {"type": "string", "pattern": "^[a-f0-9]{64}$"}, "description": "Required for Windows output. Must match the exact plan digest in the claim."}], "requestBody": {"required": true, "content": {"application/octet-stream": {"schema": {"type": "string", "format": "binary"}}}}, "responses": {"204": {"description": "Output stored."}, "400": {"description": "Incomplete output."}, "401": {"description": "Valid runner credential required."}, "403": {"description": "Runner no longer has access."}, "404": {"description": "Job output not found."}, "413": {"description": "Declared size limit (64 KiB log, 4 MiB TAR) or 32 MiB repository quota exceeded."}, "429": {"description": "Output transfer busy."}, "409": {"description": "Changed lease, revision, pipeline, capabilities, or previously stored different output."}, "422": {"description": "Negotiated Windows output is empty after text sanitization or is not a nonempty canonical USTAR archive."}, "503": {"description": "Could not verify or store output."}}}
    },
    "/api/v1/ci/pool-worker-job/{job_id}/output/{kind}": {
      "put": {"tags": ["repositories"], "summary": "Publish bounded output for an active negotiated shared Docker lease", "operationId": "uploadCIPoolDAGOutput", "parameters": [{"name": "job_id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}, {"name": "kind", "in": "path", "required": true, "schema": {"type": "string", "enum": ["log", "artifact"]}}, {"name": "X-SourceLab-CI-Lease", "in": "header", "required": true, "schema": {"type": "string", "format": "uuid"}}], "responses": {"204": {"description": "Output recorded."}, "401": {"description": "Valid shared runner credential required."}, "409": {"description": "Lease changed, prerequisites failed, or different output already recorded."}, "413": {"description": "Output limit or repository quota exceeded."}, "429": {"description": "Concurrent output transfer limit reached."}}}
    },
    "/api/v1/ci/pool-worker-job/{job_id}/cache": {"get":{"tags":["repositories"],"summary":"Read cache bytes for a current version 3 worker lease","operationId":"readCIPipelineCache","parameters":[{"name":"job_id","in":"path","required":true,"schema":{"type":"string","format":"uuid"}},{"name":"X-SourceLab-CI-Lease","in":"header","required":true,"schema":{"type":"string","format":"uuid"}}],"security":[{"revisionStatusBearer":[]}],"responses":{"200":{"description":"Canonical cache archive with SHA-256.","headers":{"X-SourceLab-Cache-SHA256":{"schema":{"type":"string"}}},"content":{"application/octet-stream":{"schema":{"type":"string","format":"binary"}}}},"204":{"description":"Cache miss or successful immutable publish."},"403":{"description":"Exact cache lease no longer authorized."},"429":{"description":"Cache transfer or native verification is busy."}}},"put":{"tags":["repositories"],"summary":"Publish immutable cache bytes for a current version 3 worker lease","operationId":"saveCIPipelineCache","parameters":[{"name":"job_id","in":"path","required":true,"schema":{"type":"string","format":"uuid"}},{"name":"X-SourceLab-CI-Lease","in":"header","required":true,"schema":{"type":"string","format":"uuid"}},{"name":"X-SourceLab-Cache-SHA256","in":"header","required":true,"schema":{"type":"string","pattern":"^[a-f0-9]{64}$"}}],"security":[{"revisionStatusBearer":[]}],"requestBody":{"required":true,"content":{"application/octet-stream":{"schema":{"type":"string","format":"binary"}}}},"responses":{"204":{"description":"Cache miss or successful immutable publish."},"403":{"description":"Exact cache lease no longer authorized."},"429":{"description":"Cache transfer or native verification is busy."},"400":{"description":"Invalid cache metadata or checksum."},"409":{"description":"Cache quota reached."},"413":{"description":"Cache archive exceeds one MiB."}}}},
    "/api/v1/ci/pool-worker-job": {
      "post": {"tags": ["repositories"], "summary": "Claim, report or release a shared CI pool job", "operationId": "dispatchCIPoolWorker", "security": [{"revisionStatusBearer": []}], "description": "Accepts repository pool runner credentials (sl_pool_runner_) and shared pool runner credentials (sl_shared_runner_).", "responses": {"200": {"description": "Claimed pool run."}, "204": {"description": "No run available or action completed."}, "401": {"description": "Valid pool runner credential required."}, "409": {"description": "Run lease or grant no longer valid."}, "422": {"description": "Invalid worker action."}, "503": {"description": "CI pool temporarily unavailable."}}}
    },
    "/api/v1/repos/{repo_id}/ci-concurrency": {
      "get": {"tags": ["repositories"], "summary": "Read repository CI lease concurrency", "operationId": "readCIRepositoryConcurrency", "parameters": [{"$ref": "#/components/parameters/RepoID"}], "responses": {"200": {"description": "Configured maximum active leases; zero means no additional repository limit."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository administration required."}, "409": {"description": "Active managed native repository required."}}},
      "put": {"tags": ["repositories"], "summary": "Set repository CI lease concurrency", "operationId": "saveCIRepositoryConcurrency", "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["max_active"], "properties": {"max_active": {"type": "integer", "minimum": 0, "maximum": 64}, "expected_max_active": {"type": "integer", "minimum": 0, "maximum": 64, "description": "If provided, replace the limit only when its current value matches (0 means unlimited)."}}}}}}, "responses": {"200": {"description": "Limit saved; existing leases are unchanged."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository administration required."}, "409": {"description": "Active managed native repository required, or expected_max_active no longer matches; the limit was not changed."}, "422": {"description": "Invalid limit."}}}
    },
    "/api/v1/repos/{repo_id}/ci-pool-runners": {
      "get": {"tags": ["repositories"], "summary": "List project CI pool runners", "operationId": "listCIPoolRunners", "parameters": [{"$ref": "#/components/parameters/RepoID"}], "responses": {"200": {"description": "Active project pool runners."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository administration required."}, "503": {"description": "Runner registry unavailable."}}},
      "post": {"tags": ["repositories"], "summary": "Register a project CI pool runner", "operationId": "registerCIPoolRunner", "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["name", "expires_in_days"], "properties": {"name": {"type": "string", "maxLength": 80}, "expires_in_days": {"type": "integer", "minimum": 1, "maximum": 365}}}}}}, "responses": {"201": {"description": "Runner registration with its one-time token."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository administration required."}, "409": {"description": "Active repository required or runner capacity reached."}, "422": {"description": "Invalid runner name or expiry."}}}
    },
    "/api/v1/repos/{repo_id}/ci-pool-runners/{runner_id}": {
      "delete": {"tags": ["repositories"], "summary": "Revoke a project CI pool runner", "operationId": "revokeCIPoolRunner", "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"$ref": "#/components/parameters/CSRFToken"}, {"name": "runner_id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}], "responses": {"204": {"description": "Runner revoked and active attempts released."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository administration required."}, "404": {"description": "Active project runner not found."}}}
    },
    "/api/v1/repos/{repo_id}/ci-pipelines": {
      "get": {"tags": ["repositories"], "summary": "List manual CI pipelines for a repository", "operationId": "listCIPoolRuns", "parameters": [{"$ref": "#/components/parameters/RepoID"}], "responses": {"200": {"description": "An array of up to 30 newest manual pipeline runs. Use the history endpoint for older results."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository administration required."}, "503": {"description": "Pipeline store unavailable."}}},
      "post": {"tags": ["repositories"], "summary": "Queue a manual CI pipeline at an exact branch revision", "operationId": "createCIPoolRun", "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["branch_id", "revision"], "properties": {"branch_id": {"type": "string", "pattern": "^[a-f0-9]{32}$"}, "revision": {"type": "string", "pattern": "^[a-f0-9]{64}$"}, "tags": {"type": "array", "items": {"type": "string"}}, "executor": {"type": "string", "enum": ["docker", "kubernetes"]}, "parallel": {"type": "boolean", "description": "Opt in to isolated named jobs on compatible repository-scoped shared Docker runners."}, "cache": {"type": "boolean", "description": "Require the cache-capable worker protocol for an exact version 3 plan; parallel must also be enabled."}}}}}}, "responses": {"201": {"description": "Pipeline queued."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository administration required."}, "409": {"description": "Active repository required, queue full, or variable policy conflict."}, "422": {"description": "Invalid branch, revision, tags or executor."}, "429": {"description": "Lore verification busy."}}}
    },
    "/api/v1/repos/{repo_id}/ci-pipeline-schedule": {
      "get": {"tags": ["repositories"], "summary": "Read a repository CI pipeline schedule", "operationId": "readCIPipelineSchedule", "parameters": [{"$ref": "#/components/parameters/RepoID"}], "responses": {"200": {"description": "The protected branch, interval, optional parallel and cache modes, pause state, occurrence cursor, and latest result; null if not scheduled. When paused, next_at is retained but no occurrence is scheduled."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository administration required."}, "409": {"description": "Active managed repository required."}}},
      "put": {"tags": ["repositories"], "summary": "Save a recurring pipeline for a protected Lore branch", "operationId": "saveCIPipelineSchedule", "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["branch_id", "interval_minutes"], "properties": {"branch_id": {"type": "string", "pattern": "^[a-f0-9]{32}$"}, "interval_minutes": {"type": "integer", "minimum": 15, "maximum": 10080}, "parallel": {"type": "boolean", "description": "Opt in to named Docker jobs. Omission preserves the existing parallel mode or defaults to serial for a new schedule. Disabling parallel mode clears cache access."}, "cache": {"type": "boolean", "description": "Require a version 3 cache plan and a compatible shared Linux Docker runner on this protected branch. Requires parallel mode and no managed CI/CD variables. Defaults off and is preserved when omitted on same-branch parallel edits."}}}}}}, "responses": {"200": {"description": "Schedule saved; identical input does not reset the clock."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository administration required."}, "409": {"description": "Active managed repository required; parallel schedules require shared Docker support and cached schedules prohibit managed CI/CD variables."}, "422": {"description": "Invalid interval, unverified protected branch, or cache mode without parallel jobs."}, "429": {"description": "Native verification busy."}}},
      "patch": {"tags": ["repositories"], "summary": "Pause or resume a recurring pipeline schedule", "operationId": "setCIPipelineSchedulePaused", "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["paused"], "additionalProperties": false, "properties": {"paused": {"type": "boolean"}}}}}}, "responses": {"200": {"description": "Schedule updated without changing its settings, owner, last attempt, or existing runs. Resuming starts a new interval without catch-up."}, "400": {"description": "Invalid request."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository administration required."}, "404": {"description": "No schedule exists."}, "409": {"description": "Active managed repository and, when resuming, eligible schedule owner required."}, "422": {"description": "Pause state is required."}}},
      "delete": {"tags": ["repositories"], "summary": "Remove a recurring pipeline schedule", "operationId": "removeCIPipelineSchedule", "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"$ref": "#/components/parameters/CSRFToken"}], "responses": {"204": {"description": "Schedule removed without changing queued or finished runs."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository administration required."}}}
    },
    "/api/v1/repos/{repo_id}/ci-pipeline-plan": {
      "get": {"tags": ["repositories"], "summary": "Validate a pipeline file at an exact native branch revision", "operationId": "previewCIPipeline", "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"name": "branch", "in": "query", "required": true, "schema": {"type": "string", "pattern": "^[a-f0-9]{32}$"}}, {"name": "revision", "in": "query", "required": true, "schema": {"type": "string", "pattern": "^[a-f0-9]{64}$"}}], "responses": {"200": {"description": "Validated protocol version and stage and job structure. No pipeline is queued and no step arguments are returned."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository administration required."}, "404": {"description": "Pipeline definition or repository not found."}, "409": {"description": "Active managed repository required."}, "413": {"description": "Pipeline definition exceeds 32 KiB."}, "415": {"description": "Pipeline definition is not a regular file."}, "422": {"description": "The selected revision or YAML definition could not be validated."}, "429": {"description": "Native verification capacity reached."}, "503": {"description": "Native pipeline definition could not be read."}}}
    },
    "/api/v1/repos/{repo_id}/ci-pipelines/{run_id}/jobs": {
      "get": {"tags": ["repositories"], "summary": "Inspect logical jobs in an opted-in parallel pipeline", "operationId": "listCIPoolDAGJobs", "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"name": "run_id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}], "responses": {"200": {"description": "Ordered job states, dependencies, and attempt counts. Does not contain leases or runner credentials."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository administration required."}, "404": {"description": "Parallel pipeline not found."}, "503": {"description": "Job view unavailable."}}}
    },
    "/api/v1/repos/{repo_id}/ci-pipelines/{run_id}/jobs/{job_name}/output/{kind}": {
      "get": {"tags": ["repositories"], "summary": "Read a completed parallel job log or artifact", "operationId": "readCIPoolDAGOutput", "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"name": "run_id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}, {"name": "job_name", "in": "path", "required": true, "schema": {"type": "string", "maxLength": 32}}, {"name": "kind", "in": "path", "required": true, "schema": {"type": "string", "enum": ["log", "artifact"]}}], "responses": {"200": {"description": "Plain-text log or opaque downloadable artifact."}, "403": {"description": "Repository administration required."}, "404": {"description": "Output unavailable, expired, superseded or hidden."}, "429": {"description": "Concurrent output transfer limit reached."}, "503": {"description": "Output store unavailable."}}}
    },
    "/api/v1/repos/{repo_id}/ci-pipeline-history": {
      "get": {"tags": ["repositories"], "summary": "Page through retained manual CI pipelines", "operationId": "listCIPoolRunHistory", "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"name": "before", "in": "query", "schema": {"type": "string", "maxLength": 72}, "description": "Opaque next_before cursor from the preceding page."}], "responses": {"200": {"description": "An items array of up to 30 runs, latest first, an optional next_before cursor, and dispatch_paused when instance policy pauses new assignments."}, "400": {"description": "Invalid page cursor."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository administration required."}, "503": {"description": "Pipeline store unavailable."}}}
    },
    "/api/v1/repos/{repo_id}/ci-pipelines/{run_id}/cancel": {
      "post": {"tags": ["repositories"], "summary": "Cancel a queued or running manual CI pipeline", "operationId": "cancelCIPoolRun", "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"$ref": "#/components/parameters/CSRFToken"}, {"name": "run_id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}], "responses": {"200": {"description": "Cancelled pipeline run."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository administration required."}, "404": {"description": "Pipeline not found."}, "409": {"description": "Pipeline already finished."}}}
    },
    "/api/v1/repos/{repo_id}/ci-pipelines/{run_id}/retry": {
      "post": {"tags": ["repositories"], "summary": "Retry a failed or cancelled pipeline at its exact Lore revision", "operationId": "retryCIPoolRun", "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"$ref": "#/components/parameters/CSRFToken"}, {"name": "run_id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}], "responses": {"200": {"description": "Active retry already exists."}, "201": {"description": "New pipeline queued; original run retained."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository administration required."}, "404": {"description": "Pipeline not found."}, "409": {"description": "Pipeline is not retryable, or current queue policy prevents admission."}, "422": {"description": "Original pin or executor could not be verified."}, "429": {"description": "Lore verification busy."}, "503": {"description": "Pipeline store or native verification unavailable."}}}
    },
    "/api/v1/repos/{repo_id}/ci-shared-runner-grants": {
      "get": {"tags": ["repositories"], "summary": "List shared runner grants and available teams for a repository", "operationId": "listCISharedRunnerGrants", "parameters": [{"$ref": "#/components/parameters/RepoID"}], "responses": {"200": {"description": "Shared runner grants and eligible team access groups."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository administration required."}}},
      "post": {"tags": ["repositories"], "summary": "Grant a shared runner pool to a repository", "operationId": "createCISharedRunnerGrant", "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["scope"], "properties": {"scope": {"type": "string", "enum": ["instance", "team"]}, "scope_id": {"type": "string", "format": "uuid"}}}}}}, "responses": {"201": {"description": "Grant created."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository administration required."}, "422": {"description": "Invalid scope or team."}}}
    },
    "/api/v1/repos/{repo_id}/ci-shared-runner-grants/{grant_id}": {
      "delete": {"tags": ["repositories"], "summary": "Revoke a shared runner grant from a repository", "operationId": "deleteCISharedRunnerGrant", "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"$ref": "#/components/parameters/CSRFToken"}, {"name": "grant_id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}], "responses": {"204": {"description": "Grant revoked."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository administration required."}, "404": {"description": "Grant not found."}}}
    },
    "/api/v1/repos/{repo_id}/webhooks": {
      "get": {"tags": ["repositories"], "summary": "List repository webhook endpoints and available events", "operationId": "listRepositoryWebhooks", "parameters": [{"$ref": "#/components/parameters/RepoID"}], "responses": {"200": {"description": "Webhook endpoints, available events and dropped counts. Includes delivery_pause_reason: empty for enabled, instance_policy for paused delivery, or instance_read_only."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository administration required."}, "503": {"description": "Webhook signing key unavailable."}}},
      "post": {"tags": ["repositories"], "summary": "Create a repository webhook endpoint", "operationId": "createRepositoryWebhook", "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["url", "secret", "events"], "properties": {"url": {"type": "string", "format": "uri"}, "secret": {"type": "string", "minLength": 32, "maxLength": 256, "writeOnly": true}, "events": {"type": "array", "items": {"type": "string"}}}}}}}, "responses": {"201": {"description": "Endpoint created without its signing secret."}, "400": {"description": "Malformed request."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository administration and an active repository required."}, "409": {"description": "Endpoint capacity reached or branch observation unavailable."}, "422": {"description": "Invalid URL, secret or subscription."}, "503": {"description": "Webhook signing key unavailable."}}}
    },
    "/api/v1/repos/{repo_id}/webhooks/{hook}/deliveries": {
      "get": {"tags": ["repositories"], "summary": "List recent webhook delivery outcomes", "operationId": "listRepositoryWebhookDeliveries", "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"name": "hook", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}], "responses": {"200": {"description": "Delivery outcomes without payloads or signing secrets. Includes delivery_pause_reason: empty for enabled, instance_policy for paused delivery, or instance_read_only."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository administration required."}, "404": {"description": "Webhook not found."}}}
    },
    "/api/v1/repos/{repo_id}/webhooks/{hook}/ping": {
      "post": {"tags": ["repositories"], "summary": "Queue a signed webhook test delivery", "operationId": "pingRepositoryWebhook", "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"$ref": "#/components/parameters/CSRFToken"}, {"name": "hook", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}], "responses": {"202": {"description": "Test delivery queued."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository administration required."}, "404": {"description": "Webhook not found."}, "409": {"description": "Endpoint paused or queue full."}}}
    },
    "/api/v1/repos/{repo_id}/webhooks/{hook}/deliveries/{delivery}/retry": {
      "post": {"tags": ["repositories"], "summary": "Queue another attempt of a webhook delivery", "operationId": "retryRepositoryWebhookDelivery", "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"$ref": "#/components/parameters/CSRFToken"}, {"name": "hook", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}, {"name": "delivery", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}], "responses": {"202": {"description": "Retry queued with the original delivery ID and payload."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository administration required."}, "404": {"description": "Delivery not found."}, "409": {"description": "Delivery is not eligible for retry."}}}
    },
    "/api/v1/repos/{repo_id}/metadata": {
      "get": {"tags": ["repositories"], "summary": "Read repository metadata with a scoped metadata token", "operationId": "readScopedRepositoryMetadata", "security": [{"revisionStatusBearer": []}], "parameters": [{"$ref": "#/components/parameters/RepoID"}], "responses": {"200": {"description": "Public repository metadata.", "content": {"application/json": {"schema": {"type": "object", "required": ["id", "owner", "slug", "description", "visibility", "created_at"], "properties": {"id": {"type": "string", "format": "uuid"}, "owner": {"type": "string"}, "slug": {"type": "string"}, "description": {"type": "string"}, "visibility": {"type": "string"}, "lore_repository_id": {"type": "string"}, "lore_remote_url": {"type": "string"}, "created_at": {"type": "string"}}}}}}, "401": {"description": "Valid repository metadata token required."}, "503": {"description": "Metadata temporarily unavailable."}}}
    },
    "/api/v1/repos/{repo_id}/metadata-tokens": {
      "get": {"tags": ["repositories"], "summary": "List repository metadata tokens", "operationId": "listRepositoryMetadataTokens", "parameters": [{"$ref": "#/components/parameters/RepoID"}], "responses": {"200": {"description": "Metadata tokens and whether more can be created."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository administration required."}, "503": {"description": "Token store unavailable."}}},
      "post": {"tags": ["repositories"], "summary": "Create a repository metadata token", "operationId": "createRepositoryMetadataToken", "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["name", "expires_in_days"], "properties": {"name": {"type": "string", "maxLength": 100}, "expires_in_days": {"type": "integer", "minimum": 1, "maximum": 365}}}}}}, "responses": {"201": {"description": "Token metadata with the raw token, returned only once."}, "401": {"description": "Authentication required."}, "403": {"description": "Active repository administrator required."}, "409": {"description": "Active token capacity reached or repository inactive."}, "422": {"description": "Invalid name or expiry."}}}
    },
    "/api/v1/repos/{repo_id}/metadata-tokens/{token_id}": {
      "delete": {"tags": ["repositories"], "summary": "Revoke a repository metadata token", "operationId": "revokeRepositoryMetadataToken", "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"$ref": "#/components/parameters/CSRFToken"}, {"name": "token_id", "in": "path", "required": true, "schema": {"type": "string"}}], "responses": {"204": {"description": "Token revoked."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository administration required."}, "404": {"description": "Active metadata token not found."}}}
    },
    "/api/v1/repos/{repo_id}/revision-status-identities": {
      "get": {"tags": ["repositories"], "summary": "List CI service identities that report revision status", "operationId": "listCIServiceIdentities", "parameters": [{"$ref": "#/components/parameters/RepoID"}], "responses": {"200": {"description": "CI service identities including disabled entries."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository administration required."}, "503": {"description": "Identity store unavailable."}}},
      "post": {"tags": ["repositories"], "summary": "Create a CI service identity", "operationId": "createCIServiceIdentity", "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["name"], "properties": {"name": {"type": "string", "maxLength": 48, "pattern": "^[a-z0-9][a-z0-9_-]*$"}}}}}}, "responses": {"201": {"description": "CI service identity created."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository administration required."}, "409": {"description": "Active repository required, identity limit reached, or name reserved."}, "422": {"description": "Invalid identity name."}}}
    },
    "/api/v1/repos/{repo_id}/revision-status-identities/{identity_id}/disable": {
      "post": {"tags": ["repositories"], "summary": "Disable a CI service identity", "operationId": "disableCIServiceIdentity", "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"$ref": "#/components/parameters/CSRFToken"}, {"name": "identity_id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}], "responses": {"204": {"description": "Identity disabled."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository administration required."}, "404": {"description": "CI service identity not found."}, "409": {"description": "Identity already disabled."}}}
    },
    "/api/v1/user/work/pulls/{id}/prepared-code-owner-approval": {
      "post": {"tags": ["workqueue"], "summary": "Approve the exact prepared direct merge as an eligible Code Owner", "operationId": "approvePreparedCodeOwnerMerge", "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}, {"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "additionalProperties": false, "required": ["base_revision", "head_revision", "merge_revision"], "properties": {"base_revision": {"type": "string", "pattern": "^[a-fA-F0-9]{64}$"}, "head_revision": {"type": "string", "pattern": "^[a-fA-F0-9]{64}$"}, "merge_revision": {"type": "string", "pattern": "^[a-fA-F0-9]{64}$"}}}}}}, "responses": {"204": {"description": "The approval was recorded. The merge candidate is unchanged."}, "400": {"description": "Invalid exact prepared revisions."}, "401": {"description": "Authentication required."}, "403": {"description": "Caller is not an applicable Code Owner."}, "404": {"description": "No eligible prepared direct merge."}, "409": {"description": "The candidate, permissions or approval changed."}, "503": {"description": "The pinned rules or live branch tips could not be verified."}}}
    },
    "/api/v1/user/work/pulls/{id}/people/code-owner-suggestions": {
      "get": {
        "tags": ["work"],
        "operationId": "suggestCodeOwners",
        "summary": "Suggest eligible reviewers from CODEOWNERS at the pinned target",
        "parameters": [
          {"name": "id", "in": "path", "required": true, "schema": {"type": "string"}},
          {"name": "base_revision", "in": "query", "required": true, "schema": {"type": "string"}},
          {"name": "head_revision", "in": "query", "required": true, "schema": {"type": "string"}}
        ],
        "responses": {
          "200": {"description": "Whether the rules file was present, and the eligible reviewer candidates. No assignments are changed."},
          "401": {"description": "Sign-in required."},
          "403": {"description": "Repository write access required."},
          "404": {"description": "Pull request unavailable."},
          "409": {"description": "Pull request is closed or reviewed pins no longer match."},
          "503": {"description": "Could not verify a complete pinned comparison or supported CODEOWNERS file."}
        }
      }
    },
    "/api/v1/teams/{team_id}/issue-defaults": {
      "get": {"tags": ["teams"], "summary": "Inspect the initial issue setting for new team repositories", "operationId": "getTeamIssueDefaults", "parameters": [{"$ref": "#/components/parameters/TeamNamespaceID"}], "responses": {"200": {"description": "Team override, instance default and effective issue default."}, "401": {"description": "Authentication required."}, "403": {"description": "Active team owner required."}}},
      "put": {"tags": ["teams"], "summary": "Set or reset the initial issue setting for new team repositories", "operationId": "updateTeamIssueDefaults", "parameters": [{"$ref": "#/components/parameters/TeamNamespaceID"}, {"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["default"], "additionalProperties": false, "properties": {"default": {"type": "string", "enum": ["inherit", "enabled", "disabled"]}}}}}}, "responses": {"200": {"description": "Updated default. Existing repositories remain unchanged."}, "401": {"description": "Authentication required."}, "403": {"description": "Active team owner required."}, "422": {"description": "Invalid default."}}}
    },
    "/api/v1/teams/{team_id}/repository-quota": {
      "get": {"tags": ["teams"], "summary": "Inspect the shared Team repository quota", "operationId": "getTeamRepositoryQuota", "parameters": [{"$ref": "#/components/parameters/TeamNamespaceID"}], "responses": {"200": {"description": "Applicability, Team and instance limits, effective limit and used slots."}, "401": {"description": "Authentication required."}, "403": {"description": "Active Team owner required."}}},
      "put": {"tags": ["teams"], "summary": "Set or reset the shared Team repository quota", "operationId": "updateTeamRepositoryQuota", "parameters": [{"$ref": "#/components/parameters/TeamNamespaceID"}, {"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["limit"], "additionalProperties": false, "properties": {"limit": {"type": "integer", "minimum": 0, "maximum": 100000, "description": "Zero removes the local limit; the instance cap continues to apply."}}}}}}, "responses": {"200": {"description": "Updated Team quota and effective limit."}, "401": {"description": "Authentication required."}, "403": {"description": "Active shared Team owner required."}, "422": {"description": "Invalid quota."}}}
    },
    "/api/v1/teams/{team_id}/visibility-defaults": {
      "get": {"tags": ["teams"], "summary": "Inspect the initial visibility for new team repositories", "operationId": "getTeamVisibilityDefaults", "parameters": [{"$ref": "#/components/parameters/TeamNamespaceID"}], "responses": {"200": {"description": "Team override, instance default and effective visibility default."}, "401": {"description": "Authentication required."}, "403": {"description": "Active team owner required."}}},
      "put": {"tags": ["teams"], "summary": "Set or reset the initial visibility for new team repositories", "operationId": "updateTeamVisibilityDefaults", "parameters": [{"$ref": "#/components/parameters/TeamNamespaceID"}, {"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["default"], "additionalProperties": false, "properties": {"default": {"type": "string", "enum": ["inherit", "public", "private"]}}}}}}, "responses": {"200": {"description": "Updated default. Existing repositories remain unchanged."}, "401": {"description": "Authentication required."}, "403": {"description": "Active team owner required."}, "422": {"description": "Invalid default."}}}
    },
    "/api/v1/teams/{team_id}/issue-intake": {
      "get": {"tags": ["teams"], "summary": "Inspect the Team policy for accepting new issues", "operationId": "getTeamIssueIntake", "parameters": [{"$ref": "#/components/parameters/TeamNamespaceID"}], "responses": {"200": {"description": "Team setting, instance restriction and effective issue intake policy."}, "401": {"description": "Authentication required."}, "403": {"description": "Active team owner required."}}},
      "put": {"tags": ["teams"], "summary": "Pause new issues for the Team or inherit the instance policy", "operationId": "updateTeamIssueIntake", "parameters": [{"$ref": "#/components/parameters/TeamNamespaceID"}, {"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["policy"], "additionalProperties": false, "properties": {"policy": {"type": "string", "enum": ["inherit", "paused"]}}}}}}, "responses": {"200": {"description": "Updated intake policy. Existing issues and comments remain available."}, "401": {"description": "Authentication required."}, "403": {"description": "Active team owner required."}, "422": {"description": "Invalid intake policy."}}}
    },
    "/api/v1/teams/{team_id}/mirroring-policy": {
      "get": {"tags": ["teams"], "summary": "Inspect the Team policy for managed repository mirroring", "operationId": "getTeamMirroringPolicy", "parameters": [{"$ref": "#/components/parameters/TeamNamespaceID"}], "responses": {"200": {"description": "Team setting, instance restriction and effective managed mirroring policy."}, "401": {"description": "Authentication required."}, "403": {"description": "Active team owner required."}}},
      "put": {"tags": ["teams"], "summary": "Pause managed mirroring for the Team or inherit the instance policy", "operationId": "updateTeamMirroringPolicy", "parameters": [{"$ref": "#/components/parameters/TeamNamespaceID"}, {"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["policy"], "additionalProperties": false, "properties": {"policy": {"type": "string", "enum": ["inherit", "paused"]}}}}}}, "responses": {"200": {"description": "Updated mirroring policy. Destinations, mappings and job history are preserved."}, "401": {"description": "Authentication required."}, "403": {"description": "Active team owner required."}, "422": {"description": "Invalid mirroring policy."}}}
    },
    "/api/v1/teams/{team_id}/deletion-policy": {
      "get": {
        "tags": ["teams"], "summary": "Inspect the Team policy for managed repository deletion", "operationId": "getTeamDeletionPolicy",
        "parameters": [{"$ref": "#/components/parameters/TeamNamespaceID"}],
        "responses": {
          "200": {"description": "policy is the local choice (inherit or paused); instance_deletion and effective_deletion are open or paused. When applicable is false, the personal namespace has no Team override.", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/TeamManagedDeletionPolicy"}}}},
          "401": {"description": "Authentication required."},
          "403": {"description": "Active Team owner required."},
          "404": {"description": "Invalid Team ID."}
        }
      },
      "put": {
        "tags": ["teams"], "summary": "Pause managed repository deletion for a shared Team or restore inheritance", "operationId": "updateTeamDeletionPolicy",
        "parameters": [{"$ref": "#/components/parameters/TeamNamespaceID"}, {"$ref": "#/components/parameters/CSRFToken"}],
        "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["policy"], "additionalProperties": false, "properties": {"policy": {"$ref": "#/components/schemas/TeamPauseOverride"}}}}}},
        "responses": {
          "200": {"description": "Saved policy, instance_deletion, effective_deletion and applicable. Restoring inheritance cannot override an instance pause.", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/TeamManagedDeletionPolicy"}}}},
          "401": {"description": "Authentication required."},
          "403": {"description": "Active Team owner, valid CSRF protection and a writable instance required."},
          "404": {"description": "Invalid Team ID."},
          "422": {"description": "Invalid request body or policy, or this namespace is not a shared Team."}
        }
      }
    },
    "/api/v1/teams/{team_id}/merge-governance": {
      "get": {"tags": ["teams"], "summary": "Read team merge governance", "operationId": "getTeamMergeGovernance", "parameters": [{"$ref": "#/components/parameters/TeamNamespaceID"}], "responses": {"200": {"description": "Local, inherited and effective approval minimums, exact source revision rules, discussion and Code Owner requirements, source branch retention, and external check context lists."}, "401": {"description": "Authentication required."}, "403": {"description": "Team management permission required."}, "404": {"description": "Team not found."}}},
      "put": {"tags": ["teams"], "summary": "Set Team web-merge rules", "operationId": "updateTeamMergeGovernance", "parameters": [{"$ref": "#/components/parameters/TeamNamespaceID"}, {"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "minProperties": 1, "additionalProperties": false, "properties": {"minimum_approvals": {"type": "integer", "minimum": 0, "maximum": 20}, "require_merge_head_revision": {"type": "boolean", "description": "Require an exact source revision; false inherits the instance rule."}, "retain_merge_source_branch": {"type": "boolean", "description": "Keep the source branch during a SourceLab merge. False inherits the instance rule."}, "require_resolved_merge_threads": {"type": "boolean", "description": "Require all published inline review discussions to be resolved; false inherits the instance rule."}, "require_code_owner_approval": {"type": "boolean", "description": "Require Code Owner approval coverage; false inherits the instance rule."}, "required_check_contexts": {"type": "array", "uniqueItems": true, "maxItems": 20, "items": {"type": "string", "maxLength": 80}, "description": "Team-added contexts. An empty array removes only the Team requirements."}}}}}}, "responses": {"200": {"description": "Updated governance view."}, "400": {"description": "Malformed request."}, "401": {"description": "Authentication required."}, "403": {"description": "Team management permission required."}, "404": {"description": "Team not found."}, "422": {"description": "Approval count outside 0–20."}}}
    },
    "/api/v1/teams/{team_id}/projects/{project_id}/repository-creation-policy": {
      "get": {"tags": ["projects"], "summary": "Read the project repository creation policy", "operationId": "getProjectRepositoryCreationPolicy", "parameters": [{"$ref": "#/components/parameters/TeamNamespaceID"}, {"$ref": "#/components/parameters/ProjectID"}], "responses": {"200": {"description": "Allowed access group, eligible members and permitted membership IDs."}, "401": {"description": "Authentication required."}, "403": {"description": "Project management permission required."}, "404": {"description": "Project not found."}}},
      "put": {"tags": ["projects"], "summary": "Replace the project repository creation policy", "operationId": "updateProjectRepositoryCreationPolicy", "parameters": [{"$ref": "#/components/parameters/TeamNamespaceID"}, {"$ref": "#/components/parameters/ProjectID"}, {"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["allowed_membership_ids"], "properties": {"access_group_id": {"type": "string", "format": "uuid"}, "revision": {"type": "string", "format": "uuid"}, "allowed_membership_ids": {"type": "array", "items": {"type": "string", "format": "uuid"}}}}}}}, "responses": {"204": {"description": "Policy saved."}, "400": {"description": "Malformed request."}, "401": {"description": "Authentication required."}, "403": {"description": "Project management permission required."}, "404": {"description": "Project not found."}, "409": {"description": "Policy revision changed."}, "422": {"description": "Invalid access group or membership selection."}}}
    },
    "/api/v1/teams/{team_id}/access-groups/{access_group_id}/name": {
      "patch": {"tags": ["teams"], "summary": "Rename a team that the caller owns", "operationId": "renameOwnedAccessGroup", "parameters": [{"$ref": "#/components/parameters/TeamNamespaceID"}, {"$ref": "#/components/parameters/CSRFToken"}, {"name": "access_group_id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["name", "revision"], "properties": {"name": {"type": "string", "maxLength": 80}, "revision": {"type": "string", "format": "uuid"}}}}}}, "responses": {"200": {"description": "Renamed team."}, "400": {"description": "Malformed request."}, "401": {"description": "Authentication required."}, "403": {"description": "Only the team owner may rename it."}, "409": {"description": "Team changed or was removed."}, "422": {"description": "Invalid team name or revision."}}}
    },
    "/api/v1/user/work/pulls/{id}/review-threads/{thread}/suggestion": {
      "get": {"tags": ["work"], "summary": "Read a review thread's suggested replacement", "operationId": "getReviewSuggestion", "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}, {"name": "thread", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}], "responses": {"200": {"description": "Suggestion text and caller capabilities."}, "401": {"description": "Authentication required."}, "404": {"description": "Pull request or thread not visible."}}},
      "post": {"tags": ["work"], "summary": "Suggest a replacement for a review thread", "operationId": "createReviewSuggestion", "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}, {"name": "thread", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}, {"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["replacement"], "properties": {"replacement": {"type": "string", "maxLength": 16384}}}}}}, "responses": {"201": {"description": "Suggestion created."}, "401": {"description": "Authentication required."}, "403": {"description": "Only the current review thread author may suggest a replacement."}, "404": {"description": "Pull request or thread not visible."}, "409": {"description": "Suggestion already exists or reviewed source changed."}, "422": {"description": "Invalid replacement or unsupported file."}, "503": {"description": "Native review operation busy."}}}
    },
    "/api/v1/user/work/pulls/{id}/review-threads/{thread}/suggestion/apply": {
      "post": {"tags": ["work"], "summary": "Apply a review thread suggestion to the pull request source", "operationId": "applyReviewSuggestion", "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}, {"name": "thread", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}, {"$ref": "#/components/parameters/CSRFToken"}], "responses": {"200": {"description": "Suggestion applied with the resulting revision."}, "401": {"description": "Authentication required."}, "403": {"description": "Repository write access required."}, "404": {"description": "Pull request or thread not visible."}, "409": {"description": "Suggestion unavailable or reviewed source is stale."}, "503": {"description": "Native review operation busy."}}}
    },
`
