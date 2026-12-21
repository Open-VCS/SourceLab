package apidocs

// openAPISpecJSON is the OpenAPI 3 description of the routes actually
// registered by internal/{authapi,deviceapi,projectapi,issueapi,repoapi} plus the health
// and diagnostics handlers owned by cmd/sourcelab. It is kept as a checked-in
// JSON document so the served description can be inspected and diffed.
const openAPISpecJSON = `{
  "openapi": "3.0.3",
  "info": {
    "title": "SourceLab API",
    "version": "0.1.0",
    "description": "SourceLab web API. Browser authentication uses the HttpOnly sourcelab_session cookie. Personal API tokens only authenticate explicitly scoped repository GET operations. Unsafe requests also require the X-CSRF-Token header (or _csrf query parameter) matching the sourcelab_csrf cookie, and an Origin header accepted by the configured allowed origins. Reads of public repositories (metadata, tree, file, history, compare, README, issues, labels, and milestones) are available anonymously; private repositories remain concealed with 404 for callers without a view grant, and writes always require authentication."
  },
  "servers": [
    { "url": "/" }
  ],
  "security": [
    { "sessionCookie": [] }
  ],
  "tags": [
    { "name": "auth", "description": "Registration, login, session, and managed Lore tokens." },
    { "name": "teams", "description": "Teams, memberships, and access groups." },
    { "name": "projects", "description": "Projects inside teams." },
    { "name": "repositories", "description": "Repository metadata and collaborators." },
    { "name": "work", "description": "Authenticated dashboard, personal queues, and Lore pull request collaboration." },
    { "name": "issues", "description": "Issues, comments, and pull requests." },
    { "name": "browse", "description": "Repository tree, file, history, README, and commit." },
    { "name": "admin", "description": "Instance administration. Every route requires a non-suspended administrator account." },
    { "name": "system", "description": "Health, readiness, and diagnostics." },
    { "name": "docs", "description": "This API description." }
  ],
  "components": {
    "securitySchemes": {
      "labelBotBearer": { "type": "http", "scheme": "bearer", "description": "One expiring key for adding one explicitly approved label to an exact issue in one repository." },
      "teamReportingBearer": { "type": "http", "scheme": "bearer", "description": "Read-only Team reporting token for an explicit set of existing repositories." },
      "personalAPIBearer": { "type": "http", "scheme": "bearer", "description": "A human-user token bound to one repository, with independently granted read scopes. Never creates a session or authenticates Lore." },
      "revisionStatusBearer": { "type": "http", "scheme": "bearer", "description": "One-time-issued SourceLab credential restricted to revision-status reporting for a repository and check context." },
      "sessionCookie": {
        "type": "apiKey",
        "in": "cookie",
        "name": "sourcelab_session",
        "description": "HttpOnly session cookie issued by /api/v1/auth/register and /api/v1/auth/login. Unsafe requests additionally require the X-CSRF-Token header and an allowed Origin."
      },
      "csrfToken": {
        "type": "apiKey",
        "in": "header",
        "name": "X-CSRF-Token",
        "description": "Synchronizer token from the sourcelab_csrf cookie. Required for POST, PUT, PATCH, and DELETE requests authenticated with the session cookie."
      }
    },
    "parameters": {
      "PublicCodeBranch": {
        "name": "code_branch", "in": "query",
        "description": "Opt into the shared live Code view on a repository advertising public_code_cache. Use default or a full lowercase native branch ID. If provided, revision must be the current exact tip (409 if moved). Unmarked historical requests keep their original semantics. Current authorization is always checked; no cache data or ACL is shared through HTTP intermediaries.",
        "schema": {"type": "string", "pattern": "^(default|[0-9a-f]{32})$"}
      },
      "CSRFToken": {
        "name": "X-CSRF-Token",
        "in": "header",
        "required": true,
        "description": "CSRF token matching the sourcelab_csrf cookie.",
        "schema": { "type": "string" }
      },
      "TeamNamespaceID": {
        "name": "team_id",
        "in": "path",
        "required": true,
        "schema": { "type": "string", "format": "uuid" }
      },
      "MembershipID": {
        "name": "membership_id",
        "in": "path",
        "required": true,
        "schema": { "type": "string", "format": "uuid" }
      },
      "ProjectID": {
        "name": "project_id",
        "in": "path",
        "required": true,
        "schema": { "type": "string", "format": "uuid" }
      },
      "RepoID": {
        "name": "repo_id",
        "in": "path",
        "required": true,
        "schema": { "type": "string", "format": "uuid" }
      },
      "UserID": {
        "name": "user_id",
        "in": "path",
        "required": true,
        "schema": { "type": "string", "format": "uuid" }
      },
      "IssueID": {
        "name": "issue_id",
        "in": "path",
        "required": true,
        "schema": { "type": "string", "format": "uuid" }
      },
      "CommentID": {
        "name": "comment_id",
        "in": "path",
        "required": true,
        "schema": { "type": "string", "format": "uuid" }
      },
      "LoreTokenID": {
        "name": "id",
        "in": "path",
        "required": true,
        "schema": { "type": "string", "format": "uuid" }
      },
      "Owner": {
        "name": "owner",
        "in": "path",
        "required": true,
        "description": "Username of the repository owner.",
        "schema": { "type": "string" }
      },
      "Slug": {
        "name": "slug",
        "in": "path",
        "required": true,
        "description": "Repository slug.",
        "schema": { "type": "string" }
      },
      "Page": {
        "name": "page",
        "in": "query",
        "required": false,
        "schema": { "type": "integer", "minimum": 1, "default": 1 }
      },
      "PerPage": {
        "name": "per_page",
        "in": "query",
        "required": false,
        "schema": { "type": "integer", "minimum": 1, "maximum": 100, "default": 20 }
      },
      "IssueState": {
        "name": "state",
        "in": "query",
        "required": false,
        "schema": { "type": "string", "enum": ["open", "closed"] }
      },
      "IssueSearch": {
        "name": "q",
        "in": "query",
        "required": false,
        "description": "Case-insensitive substring match on issue title or body.",
        "schema": { "type": "string", "maxLength": 256 }
      },
      "IssueLabelsFilter": {
        "name": "labels",
        "in": "query",
        "required": false,
        "description": "Comma-separated label IDs. An issue must carry every listed label.",
        "schema": { "type": "string", "maxLength": 1024 }
      },
      "IssueMilestoneFilter": {
        "name": "milestone",
        "in": "query",
        "required": false,
        "description": "Milestone ID, or none for issues without a milestone.",
        "schema": { "type": "string" }
      },
      "IssueAssigneeFilter": {
        "name": "assignee",
        "in": "query",
        "required": false,
        "description": "User ID, or none for issues without an assignee.",
        "schema": { "type": "string" }
      },
      "IssueSort": {
        "name": "sort",
        "in": "query",
        "required": false,
        "schema": { "type": "string", "enum": ["created", "title"], "default": "created" }
      },
      "IssueOrder": {
        "name": "order",
        "in": "query",
        "required": false,
        "schema": { "type": "string", "enum": ["asc", "desc"], "default": "desc" }
      },
      "BrowsePath": {
        "name": "path",
        "in": "query",
        "required": false,
        "description": "Repository-relative forward-slash path.",
        "schema": { "type": "string" }
      },
      "Revision": {
        "name": "revision",
        "in": "query",
        "required": false,
        "description": "Revision hash. When omitted, the latest revision is resolved and returned so responses stay reproducible.",
        "schema": { "type": "string" }
      },
      "Download": {
        "name": "download",
        "in": "query",
        "required": false,
        "description": "Set to 1 to serve the raw file as an attachment.",
        "schema": { "type": "string", "enum": ["1"] }
      },
      "HistoryLimit": {
        "name": "limit",
        "in": "query",
        "required": false,
        "schema": { "type": "integer", "minimum": 1, "maximum": 200, "default": 50 }
      }
    },
    "schemas": {
      "WindowsRunnerQueueReceipt": {
        "type": "object",
        "additionalProperties": false,
        "required": [
          "id",
          "revision",
          "state"
        ],
        "properties": {
          "id": {
            "type": "string",
            "format": "uuid"
          },
          "revision": {
            "type": "string",
            "pattern": "^[a-f0-9]{64}$"
          },
          "state": {
            "type": "string",
            "enum": [
              "queued",
              "running",
              "success",
              "failure",
              "cancelled"
            ]
          }
        }
      },
      "EmailVerificationStatus": {"type": "object", "required": ["available", "verified", "pending"], "properties": {"available": {"type": "boolean"}, "verified": {"type": "boolean", "description": "SourceLab has verified the current login address; a previous address does not qualify."}, "pending": {"type": "boolean", "description": "An unexpired code can be submitted for the current address."}, "reason": {"type": "string", "description": "Safe explanation when verification is not available."}}},
      "AccessGroup": {"type": "object", "required": ["id", "name", "revision", "membership_ids", "repository_ids"], "properties": {"id": {"type": "string", "format": "uuid"}, "name": {"type": "string", "minLength": 1, "maxLength": 80, "description": "A trimmed name of up to 80 UTF-8 bytes."}, "revision": {"type": "string", "format": "uuid"}, "membership_ids": {"type": "array", "uniqueItems": true, "maxItems": 500, "items": {"type": "string", "format": "uuid"}}, "repository_ids": {"type": "array", "uniqueItems": true, "maxItems": 500, "items": {"type": "string", "format": "uuid"}}}},
      "AccessGroupRepository": {"type": "object", "required": ["id", "project", "slug", "generation"], "properties": {"id": {"type": "string", "format": "uuid"}, "project": {"type": "string"}, "slug": {"type": "string"}, "generation": {"type": "integer", "format": "int64", "minimum": 0}}},
      "AccessGroupWrite": {"type": "object", "additionalProperties": false, "required": ["name"], "properties": {"name": {"type": "string", "minLength": 1, "maxLength": 80, "description": "A trimmed name of up to 80 UTF-8 bytes."}, "revision": {"type": "string", "format": "uuid", "description": "Required on replacement, omitted on creation."}, "membership_ids": {"type": "array", "uniqueItems": true, "maxItems": 500, "items": {"type": "string", "format": "uuid"}}, "repositories": {"type": "array", "maxItems": 500, "items": {"type": "object", "required": ["id", "generation"], "properties": {"id": {"type": "string", "format": "uuid"}, "generation": {"type": "integer", "format": "int64", "minimum": 0}}}}}},
      "RepositoryRelease": {
        "type": "object",
        "required": [
          "id",
          "title",
          "notes",
          "version",
          "branch_id",
          "branch_name",
          "revision",
          "created_at",
          "updated_at"
        ],
        "properties": {
          "title": {
            "type": "string",
            "minLength": 1,
            "maxLength": 200
          },
          "notes": {
            "type": "string",
            "maxLength": 49152
          },
          "id": {
            "type": "string",
            "format": "uuid"
          },
          "version": {
            "type": "string",
            "maxLength": 64
          },
          "branch_id": {
            "type": "string"
          },
          "branch_name": {
            "type": "string"
          },
          "revision": {
            "type": "string"
          },
          "created_at": {
            "type": "string",
            "format": "date-time"
          },
          "updated_at": {
            "type": "string",
            "format": "date-time"
          },
          "download_url": {
            "type": "string"
          }
        }
      },
      "RepositoryModerationReport": {
        "type": "object",
        "oneOf": [{"required": ["repository_id", "repository_path"]}, {"required": ["profile_username"]}],
        "required": [
          "id",
          "category",
          "reason",
          "status",
          "created_at",
          "resolved_at"
        ],
        "properties": {
          "profile_username": {"type": "string", "description": "Public username at report time, only for profile reports; repository fields are absent in this case."},
          "resolved_by_username": {"type": "string", "description": "Current username of the reviewing account. Omitted for open reports and when the recorded reviewer is unavailable."},
          "id": {
            "type": "string",
            "format": "uuid"
          },
          "repository_id": {
            "type": "string",
            "format": "uuid"
          },
          "repository_path": {
            "type": "string"
          },
          "category": {
            "type": "string",
            "enum": [
              "spam",
              "abuse",
              "malware",
              "other"
            ]
          },
          "reason": {
            "type": "string",
            "maxLength": 2000
          },
          "status": {
            "type": "string",
            "enum": [
              "open",
              "resolved",
              "dismissed"
            ]
          },
          "created_at": {
            "type": "string",
            "format": "date-time"
          },
          "resolved_at": {
            "type": [
              "string",
              "null"
            ],
            "format": "date-time"
          }
        }
      },
      "WorkbenchBranch": {
        "type": "object",
        "required": ["id", "name", "category", "revision", "current"],
        "properties": {"id": {"type": "string"}, "name": {"type": "string"}, "category": {"type": "string"}, "revision": {"type": "string"}, "current": {"type": "boolean"}, "created_at": {"type": "string", "format": "date-time"}}
      },
      "Error": {
        "type": "object",
        "required": ["error"],
        "properties": {
          "error": { "type": "string" }
        }
      },
      "User": {
        "type": "object",
        "required": ["id", "username", "email", "is_admin", "created_at"],
        "properties": {
          "appearance": {"type":"object","properties":{"theme":{"type":"string"},"scheme":{"enum":["","system","light","dark"]},"motion":{"enum":["","full","reduced","disabled"]}}},
          "id": { "type": "string", "format": "uuid" },
          "username": { "type": "string" },
          "email": { "type": "string", "format": "email" },
          "is_admin": { "type": "boolean", "description": "True when the account is an instance administrator." },
          "created_at": { "type": "string", "format": "date-time" }
        }
      },
      "AuthResponse": {
        "type": "object",
        "required": ["user"],
        "properties": {
          "user": { "$ref": "#/components/schemas/User" }
        }
      },
      "RegisterRequest": {
        "type": "object",
        "required": ["username", "email", "password"],
        "properties": {
          "username": { "type": "string" },
          "email": { "type": "string", "format": "email" },
          "password": { "type": "string", "format": "password" },
          "invite_code": { "type": "string", "minLength": 43, "maxLength": 43, "writeOnly": true, "description": "Email-bound registration invitation." }
        }
      },
      "LoginRequest": {
        "type": "object",
        "required": ["email", "password"],
        "properties": {
          "email": { "type": "string", "format": "email" },
          "password": { "type": "string", "format": "password" },
          "mfa_code": { "type": "string", "maxLength": 35 }
        }
      },
      "LoreToken": {
        "type": "object",
        "required": ["id", "name", "scopes", "created_at", "expires_at"],
        "properties": {
          "id": { "type": "string", "format": "uuid" },
          "name": { "type": "string" },
          "scopes": { "type": "string", "example": "lore:read lore:write" },
          "created_at": { "type": "string", "format": "date-time" },
          "expires_at": { "type": "string", "format": "date-time" },
          "last_used_at": { "type": "string", "format": "date-time", "nullable": true },
          "revoked_at": { "type": "string", "format": "date-time", "nullable": true }
        }
      },
      "CreateLoreTokenRequest": {
        "type": "object",
        "required": ["name", "scopes", "expires_in_days"],
        "properties": {
          "name": { "type": "string", "minLength": 1, "maxLength": 255 },
          "scopes": { "type": "string", "example": "lore:read lore:write" },
          "expires_in_days": { "type": "integer", "enum": [30, 90, 365] }
        }
      },
      "CreateLoreTokenResponse": {
        "type": "object",
        "required": ["id", "name", "token", "scopes", "expires_at", "remote_url"],
        "properties": {
          "id": { "type": "string", "format": "uuid" },
          "name": { "type": "string" },
          "token": { "type": "string", "description": "Raw JWT, returned only once." },
          "scopes": { "type": "string" },
          "expires_at": { "type": "string", "format": "date-time" },
          "remote_url": { "type": "string" },
          "auth_url": { "type": "string", "description": "Externally advertised Lore auth URL for CLI login." }
        }
      },
      "DeviceAuthorization": {
        "type": "object",
        "required": ["user_code", "client_id", "scopes", "status", "expires_at"],
        "properties": {
          "user_code": { "type": "string", "example": "ABCD-EFGH" },
          "client_id": { "type": "string", "example": "sourcelab" },
          "scopes": { "type": "array", "items": { "type": "string", "enum": ["lore:read", "lore:write"] } },
          "status": { "type": "string", "enum": ["pending", "approved", "denied", "consumed", "expired"] },
          "expires_at": { "type": "string", "format": "date-time" },
          "approval_blocked_reason": { "type": "string", "description": "Instance policy reason when present; the request cannot be approved or redeemed while disabled." }
        }
      },
      "DeviceDecisionRequest": {
        "type": "object",
        "required": ["user_code"],
        "properties": {
          "user_code": { "type": "string", "example": "ABCD-EFGH" }
        }
      },
      "DeviceDecision": {
        "type": "object",
        "required": ["user_code", "status"],
        "properties": {
          "user_code": { "type": "string", "example": "ABCD-EFGH" },
          "status": { "type": "string", "enum": ["approved", "denied"] }
        }
      },
      "TeamNamespace": {
        "type": "object",
        "required": ["id", "slug", "name", "created_at"],
        "properties": {
          "id": { "type": "string", "format": "uuid" },
          "slug": { "type": "string" },
          "name": { "type": "string" },
          "created_at": { "type": "string", "format": "date-time" }
        }
      },
      "TeamNamespaceWrite": {
        "type": "object",
        "required": ["slug", "name"],
        "properties": {
          "slug": { "type": "string", "minLength": 1, "maxLength": 255 },
          "name": { "type": "string", "minLength": 1, "maxLength": 255 }
        }
      },
      "Membership": {
        "type": "object",
        "required": ["id", "team_id", "user_id", "role", "created_at"],
        "properties": {
          "id": { "type": "string", "format": "uuid" },
          "team_id": { "type": "string", "format": "uuid" },
          "user_id": { "type": "string", "format": "uuid" },
          "username": { "type": "string", "description": "Account username when available. Email addresses are not included." },
          "role": { "type": "string", "enum": ["guest", "reporter", "developer", "maintainer", "owner"] },
          "created_at": { "type": "string", "format": "date-time" }
        }
      },
      "MembershipCreate": {
        "type": "object",
        "required": ["role"],
        "oneOf": [{ "required": ["user_id"] }, { "required": ["username"] }],
        "properties": {
          "username": { "type": "string", "description": "Exact username of an existing active SourceLab account." },
          "user_id": { "type": "string", "format": "uuid" },
          "role": { "type": "string", "enum": ["guest", "reporter", "developer", "maintainer"] }
        }
      },
      "MembershipUpdate": {
        "type": "object",
        "required": ["role"],
        "properties": {
          "role": { "type": "string", "enum": ["guest", "reporter", "developer", "maintainer"] }
        }
      },
      "Project": {
        "type": "object",
        "required": ["id", "team_id", "slug", "name", "created_at"],
        "properties": {
          "id": { "type": "string", "format": "uuid" },
          "team_id": { "type": "string", "format": "uuid" },
          "slug": { "type": "string" },
          "name": { "type": "string" },
          "created_at": { "type": "string", "format": "date-time" }
        }
      },
      "ProjectWrite": {
        "type": "object",
        "required": ["slug", "name"],
        "properties": {
          "slug": { "type": "string", "minLength": 1, "maxLength": 255 },
          "name": { "type": "string", "minLength": 1, "maxLength": 255 }
        }
      },
      "Repository": {
        "type": "object",
        "required": ["id", "project_id", "slug", "description", "website", "topics", "visibility", "archived", "issues_enabled", "pulls_enabled", "provisioning_state", "lore_remote_name", "created_at", "owner"],
        "properties": {
          "public_code_cache": {"type":"boolean","description":"The live Code APIs support a shared public, hook-refreshed projection of this repository."},
          "id": { "type": "string", "format": "uuid" },
          "project_id": { "type": "string", "format": "uuid" },
          "slug": { "type": "string" },
          "description": { "type": "string" },
          "website": { "type": "string", "maxLength": 2048, "description": "Optional HTTP(S) website, or the empty string." },
          "topics": { "type": "array", "maxItems": 20, "items": { "type": "string", "maxLength": 30 } },
          "visibility": { "type": "string", "enum": ["public", "private"] },
          "template_available": { "type": "boolean", "description": "True when this active public Lore repository is explicitly shared as a template." },
          "archived": { "type": "boolean" },
          "issues_enabled": { "type": "boolean" },
          "pulls_enabled": { "type": "boolean" },
          "provisioning_state": { "type": "string", "enum": ["provisioning", "active", "failed", "deleting"] },
          "lore_remote_name": { "type": "string" },
          "lore_remote_url": { "type": "string", "nullable": true },
          "created_at": { "type": "string", "format": "date-time" },
          "owner": { "type": "string" }
        }
      },
      "RepositoryCreate": {
        "type": "object",
        "required": ["slug"],
        "properties": {
          "slug": { "type": "string", "minLength": 1, "maxLength": 255 },
          "visibility": { "type": "string", "enum": ["public", "private"], "description": "Defaults to the instance's default_repository_visibility when omitted. Creating a public repository may require instance administrator access." },
          "description": { "type": "string", "maxLength": 350 },
          "template": { "$ref": "#/components/schemas/RepositoryTemplatePin", "description": "Copy the selected template files rather than generate a README or license. The selection and current sharing are verified again before publication." },
          "initialize_readme": { "type": "boolean", "default": false, "description": "Commit a README.md on the initial Lore branch." },
          "license": { "type": "string", "enum": ["", "MIT", "Apache-2.0", "GPL-3.0-only"], "default": "", "description": "Write the selected SPDX license to LICENSE in the initial commit. Empty omits it." }
        }
      },
      "RepositoryTemplatePin": {
        "type": "object",
        "required": ["repository_id", "native_id", "generation", "branch", "revision"],
        "properties": {
          "repository_id": { "type": "string", "format": "uuid" },
          "native_id": { "type": "string", "pattern": "^[0-9a-f]{32}$" },
          "generation": { "type": "string", "format": "uuid" },
          "branch": { "type": "string", "pattern": "^[0-9a-f]{32}$" },
          "revision": { "type": "string", "pattern": "^[0-9a-f]{64}$" }
        }
      },
      "RepositoryTemplateSharingChange": {
        "type": "object",
        "required": ["enabled", "generation"],
        "properties": {
          "enabled": { "type": "boolean" },
          "generation": { "oneOf": [{ "type": "string", "format": "uuid" }, { "type": "string", "enum": [""] }], "description": "Exact generation from the last read; empty when sharing is disabled." }
        }
      },
      "RepositoryTemplateSharing": {
        "allOf": [
          { "$ref": "#/components/schemas/RepositoryTemplateSharingChange" },
          {
            "type": "object", "required": ["available", "read_only"],
            "properties": {
              "available": { "type": "boolean", "description": "Whether this source is eligible to be shared." },
              "read_only": { "type": "boolean", "description": "Whether instance mode prevents changing the setting." }
            }
          }
        ]
      },
      "RepositoryUpdate": {
        "type": "object",
        "properties": {
          "slug": { "type": "string", "minLength": 1, "maxLength": 255 },
          "description": { "type": "string", "maxLength": 350 },
          "website": { "type": "string", "maxLength": 2048, "description": "Absolute HTTP(S) URL without credentials, or the empty string to clear." },
          "topics": { "type": "array", "maxItems": 20, "items": { "type": "string", "maxLength": 30 }, "description": "Lowercased and deduplicated on save. Use an empty array to clear." },
          "visibility": { "type": "string", "enum": ["public", "private"] },
          "archived": { "type": "boolean" },
          "issues_enabled": { "type": "boolean" },
          "pause_new_issues": { "type": "boolean", "description": "True pauses new issues in the repository; false restores inherited policy. Existing issues remain available." },
          "pulls_enabled": { "type": "boolean" }
        }
      },
      "RepositoryCustomProperties": {
        "type": "object", "required": ["revision", "properties"], "additionalProperties": false,
        "properties": {
          "revision": { "type": "string", "pattern": "^[0-9a-f]{64}$", "description": "Opaque version token from the last read." },
          "properties": {
            "type": "array", "maxItems": 20,
            "items": {
              "type": "object", "required": ["name", "value"], "additionalProperties": false,
              "properties": {
                "name": { "type": "string", "maxLength": 40, "pattern": "^[A-Za-z][A-Za-z0-9_. -]{0,39}$", "description": "Trimmed on save; unique ignoring case." },
                "value": { "oneOf": [{ "type": "string", "maxLength": 250 }, { "type": "number", "minimum": -9007199254740991, "maximum": 9007199254740991 }, { "type": "boolean" }], "description": "Reader-visible metadata, not a secret store." }
              }
            }
          }
        }
      },
      "RepositoryPermissions": {
        "type": "object",
        "required": ["can_view", "can_write", "can_admin", "can_create_issue", "archived", "issues_enabled", "pulls_enabled"],
        "properties": {
          "can_view": { "type": "boolean" },
          "can_write": { "type": "boolean" },
          "can_admin": { "type": "boolean" },
          "can_create_issue": { "type": "boolean", "description": "The caller has an issue creation grant, issues are enabled, the repository is not archived, and issue intake is not paused. Instance-wide read-only mode still applies." },
          "can_comment_on_issue": { "type": "boolean", "description": "Can comment on and close or reopen existing issues, independently of the new issue intake policy." },
          "issue_creation_restriction": { "type": "string", "description": "Optional reason an instance, Team, or repository intake policy pauses new issue submissions. A disabled issue feature is reported separately by issues_enabled." },
          "archived": { "type": "boolean" },
          "issues_enabled": { "type": "boolean" },
          "pulls_enabled": { "type": "boolean" }
        }
      },
      "RepositoryLanguages": {
        "type": "object",
        "required": ["revision", "bytes", "groups"],
        "properties": {
          "revision": { "type": "string", "pattern": "^[0-9a-f]{64}$" },
          "bytes": { "type": "integer", "minimum": 0, "description": "Total recognised source bytes." },
          "groups": { "type": "array", "maxItems": 7, "items": { "type": "object",
            "required": ["name", "bytes"], "properties": {
              "name": { "type": "string" }, "bytes": { "type": "integer", "minimum": 1 }
            }
          } }
        }
      },
      "RepositoryUsage": {
        "type": "object",
        "required": ["branch", "revision", "measured_at", "bytes", "files", "excluded_entries", "groups"],
        "properties": {
          "branch": { "type": "string", "description": "Name of the native Lore default branch." },
          "revision": { "type": "string", "pattern": "^[0-9a-fA-F]{64}$" },
          "measured_at": { "type": "string", "format": "date-time" },
          "bytes": { "type": "integer", "minimum": 0, "description": "Logical bytes of regular tracked files at the measured revision, not physical server storage." },
          "files": { "type": "integer", "minimum": 0 },
          "excluded_entries": { "type": "integer", "minimum": 0, "description": "Lore links or symlinks excluded from the measurement." },
          "file_types": {
            "type": "object",
            "required": ["measurement_id", "page", "pages", "total", "groups"],
            "properties": {
              "measurement_id": { "type": "string", "format": "uuid", "description": "Short-lived identifier for the same pinned scan on this server." },
              "page": { "type": "integer", "minimum": 1 },
              "pages": { "type": "integer", "minimum": 1 },
              "total": { "type": "integer", "minimum": 0, "description": "Number of distinct extension groups across all pages." },
              "groups": {
                "type": "array",
                "maxItems": 20,
                "items": {
                  "type": "object",
                  "required": ["extension", "bytes", "files"],
                  "properties": {
                    "extension": { "type": "string", "description": "Lowercase final suffix, including the dot. Empty denotes no extension." },
                    "bytes": { "type": "integer", "minimum": 0 },
                    "files": { "type": "integer", "minimum": 1 }
                  }
                }
              }
            }
          },
          "groups": {
            "type": "array",
            "maxItems": 6,
            "items": {
              "type": "object",
              "required": ["kind", "name", "bytes", "files"],
              "properties": {
                "kind": { "type": "string", "enum": ["directory", "root", "other"] },
                "name": { "type": "string", "description": "Top-level directory name, empty for root and other." },
                "bytes": { "type": "integer", "minimum": 0 },
                "files": { "type": "integer", "minimum": 0 }
              }
            }
          }
        }
      },
      "PullMergeChecklistItem": {
        "type": "object",
        "required": ["key", "status", "detail"],
        "properties": {
          "key": { "type": "string", "enum": ["pull_state", "source_revision", "target_revision", "approvals", "change_requests", "review_discussions", "required_revision_checks", "code_owner_approval", "previous_attempt", "native_conflicts"] },
          "status": { "type": "string", "enum": ["passed", "failed", "unavailable", "not_checked", "pending"] },
          "detail": { "type": "string" }
        }
      },
      "RepositoryPullSettings": {
        "type": "object",
        "required": ["pull_max_commits", "pull_commit_policy", "pulls_enabled", "minimum_approvals", "invalidate_approvals_on_source_refresh", "merge_message_template", "required_check_contexts", "required_check_policy", "require_merge_head_revision", "merge_head_revision_policy", "require_resolved_merge_threads", "merge_discussion_policy", "retain_merge_source_branch", "merge_source_branch_policy", "require_code_owner_approval", "code_owner_approval_policy"],
        "additionalProperties": false,
        "properties": {
          "invalidate_approvals_on_source_refresh": { "type": "boolean", "default": true },
          "require_code_owner_approval": { "type": "boolean", "description": "Require approvals from each applicable pinned CODEOWNERS rule; false inherits the parent scopes." },
          "code_owner_approval_policy": { "type": "object", "required": ["instance", "team", "effective"], "properties": { "instance": {"type":"boolean"}, "team": {"type":"boolean"}, "effective": {"type":"boolean"} } },
          "require_merge_head_revision": { "type": "boolean", "default": false, "description": "Repository requirement; false inherits the parent scopes." },
          "approval_policy": { "type": "object", "required": ["instance", "team", "effective"], "properties": { "instance": {"type":"integer"}, "team": {"type":"integer"}, "effective": {"type":"integer"} } },
          "require_resolved_merge_threads": { "type": "boolean", "default": false, "description": "Repository requirement; false inherits the parent scopes." },
          "retain_merge_source_branch": { "type": "boolean", "default": false, "description": "Repository retention requirement; false inherits the parent scopes." },
          "merge_source_branch_policy": { "type": "object", "required": ["instance", "team", "effective"], "properties": { "instance": {"type":"boolean"}, "team": {"type":"boolean"}, "effective": {"type":"boolean"} } },
          "merge_discussion_policy": { "type": "object", "required": ["instance", "team", "effective"], "properties": { "instance": {"type":"boolean"}, "team": {"type":"boolean"}, "effective": {"type":"boolean"} } },
          "merge_head_revision_policy": { "type": "object", "required": ["instance", "team", "effective"], "properties": { "instance": {"type":"boolean"}, "team": {"type":"boolean"}, "effective": {"type":"boolean"} } },
          "pulls_enabled": { "type": "boolean", "default": true },
          "pull_commit_policy": { "type": "object", "required": ["instance", "team", "repository", "effective"], "properties": {
            "instance": { "type": "integer", "minimum": 0, "maximum": 1000 },
            "team": { "type": "integer", "minimum": 0, "maximum": 1000 },
            "repository": { "type": "integer", "minimum": 0, "maximum": 1000 },
            "effective": { "type": "integer", "minimum": 0, "maximum": 1000 }
          } },
          "pull_max_commits": { "type": "integer", "minimum": 0, "maximum": 1000, "description": "Local maximum source-only commits; zero inherits." },
          "minimum_approvals": { "type": "integer", "minimum": 0, "maximum": 20, "default": 0, "description": "Number of distinct current participants (other than the author) who must approve a SourceLab web merge." },
          "required_check_policy": {
            "type": "object",
            "required": ["instance", "team", "effective"],
            "properties": {
              "instance": { "type": "array", "uniqueItems": true, "maxItems": 20, "items": { "type": "string", "maxLength": 80 } },
              "team": { "type": "array", "uniqueItems": true, "maxItems": 20, "items": { "type": "string", "maxLength": 80 } },
              "effective": { "type": "array", "uniqueItems": true, "maxItems": 60, "items": { "type": "string", "maxLength": 80 } }
            }
          },
          "required_check_contexts": { "type": "array", "uniqueItems": true, "maxItems": 20, "items": { "type": "string", "maxLength": 80 }, "description": "Repository-added checks. Empty removes only the repository requirements." },
          "merge_message_template": { "type": "string", "maxLength": 1000, "default": "", "description": "Default message for new SourceLab web merges. Blank uses the built-in message. Variables: %{title}, %{id}, %{source_branch}, %{target_branch}." }
        }
      },
      "RepositoryPullSettingsUpdate": {
        "type": "object",
        "minProperties": 1,
        "additionalProperties": false,
        "properties": {
          "invalidate_approvals_on_source_refresh": { "type": "boolean" },
          "retain_merge_source_branch": { "type": "boolean", "description": "Keep the source branch during a SourceLab merge. False removes the repository requirement without overriding a parent." },
          "require_resolved_merge_threads": { "type": "boolean", "description": "Require resolved inline discussions. False removes the repository rule without overriding a parent." },
          "require_code_owner_approval": { "type": "boolean", "description": "Require approvals from each applicable pinned CODEOWNERS rule." },
          "require_merge_head_revision": { "type": "boolean", "description": "Require an exact reviewed source revision; false removes the repository requirement without overriding a parent." },
          "pulls_enabled": { "type": "boolean", "default": true },
          "pull_max_commits": { "type": "integer", "minimum": 0, "maximum": 1000, "description": "Local maximum source-only commits; zero removes this scope’s limit." },
          "minimum_approvals": { "type": "integer", "minimum": 0, "maximum": 20, "default": 0, "description": "Number of distinct current participants (other than the author) who must approve a SourceLab web merge." },
          "required_check_contexts": { "type": "array", "uniqueItems": true, "maxItems": 20, "items": { "type": "string", "maxLength": 80 }, "description": "Repository-added checks. An empty array removes these local requirements without overriding inherited rules." },
          "merge_message_template": { "type": "string", "maxLength": 1000, "default": "", "description": "Default message for new SourceLab web merges. Blank uses the built-in message. Variables: %{title}, %{id}, %{source_branch}, %{target_branch}." }
        }
      },
      "RepositorySettings": {
        "type": "object",
        "required": ["repository", "owner", "collaborators", "storage", "default_branch_supported", "managed_deletion_allowed", "issue_intake"],
        "properties": {
          "repository": {
            "type": "object",
            "properties": {
              "id": { "type": "string", "format": "uuid" },
              "project_id": { "type": "string", "format": "uuid" },
              "slug": { "type": "string" },
              "description": { "type": "string" },
              "website": { "type": "string", "maxLength": 2048 },
              "topics": { "type": "array", "maxItems": 20, "items": { "type": "string", "maxLength": 30 } },
              "visibility": { "type": "string", "enum": ["public", "private"] },
              "archived": { "type": "boolean" },
              "issues_enabled": { "type": "boolean" },
              "pulls_enabled": { "type": "boolean" },
              "provisioning_state": { "type": "string" },
              "lore_remote_name": { "type": "string" },
              "lore_remote_url": { "type": "string", "nullable": true },
              "created_at": { "type": "string", "format": "date-time" }
            }
          },
          "owner": {
            "type": "object",
            "properties": {
              "id": { "type": "string", "format": "uuid" },
              "username": { "type": "string" }
            }
          },
          "collaborators": { "type": "array", "items": { "$ref": "#/components/schemas/Collaborator" } },
          "storage": {
            "type": "object",
            "properties": {
              "storage_bytes": { "type": "integer", "minimum": 0 },
              "revision_count": { "type": "integer", "minimum": 0 },
              "latest_revision": { "type": "string" },
              "stats_available": { "type": "boolean" }
            }
          },
          "default_branch_supported": { "type": "boolean", "description": "False because stock Lore v0.15.0 exposes no supported default-branch API." },
          "managed_deletion_allowed": { "type": "boolean", "description": "True if the instance and owning shared Team allow managed deletion and the instance is writable. Caller authorization is checked separately." },
          "managed_deletion_pause_scope": { "type": "string", "enum": ["instance", "team"], "description": "Omitted when no policy pauses managed deletion. Instance policy or read-only mode takes precedence over the owning shared Team pause." },
          "team_requires_private": { "type": "boolean", "default": false, "description": "If true, the owning Team blocks changes from private to public. Existing public repositories are unchanged." },
          "issue_intake": {
            "type": "object",
            "required": ["repository_paused"],
            "properties": {
              "repository_paused": { "type": "boolean" },
              "inherited_restriction": { "type": "string", "description": "Reason imposed by instance or Team policy, if any." },
              "effective_restriction": { "type": "string", "description": "Current reason new issues are paused, if any." }
            }
          }
        }
      },
      "TeamPauseOverride": {
        "type": "string",
        "enum": ["inherit", "paused"],
        "description": "Local Team choice. Inherit removes the Team pause; it never lifts an instance restriction."
      },
      "TeamManagedDeletionPolicy": {
        "type": "object",
        "required": ["policy", "instance_deletion", "effective_deletion", "applicable"],
        "properties": {
          "policy": { "$ref": "#/components/schemas/TeamPauseOverride" },
          "instance_deletion": { "type": "string", "enum": ["open", "paused"], "description": "Instance managed-deletion setting, independent of read-only mode." },
          "effective_deletion": { "type": "string", "enum": ["open", "paused"], "description": "Paused if the instance or applicable Team setting pauses managed deletion. Open is not a permission grant; read-only mode and repository authorization still apply." },
          "applicable": { "type": "boolean", "description": "True for shared Teams. For a personal namespace the policy is inherit and cannot be changed." }
        }
      },
      "TeamRepositoryVisibility": {
        "type": "object",
        "required": ["default", "instance_visibility", "effective_visibility"],
        "properties": {
          "default": { "type": "string", "enum": ["inherit", "public", "private"] },
          "instance_visibility": { "type": "string", "enum": ["public", "private"] },
          "effective_visibility": { "type": "string", "enum": ["public", "private"] },
          "require_private": { "type": "boolean", "default": false }
        }
      },
      "RepositoryTransfer": {
        "type": "object",
        "properties": {
          "user_id": { "type": "string", "format": "uuid" },
          "username": { "type": "string" }
        }
      },
      "RepositoryDelete": {
        "type": "object",
        "required": ["confirm"],
        "properties": {
          "confirm": { "type": "string", "description": "The full repository name." }
        }
      },
      "UserSummary": {
        "type": "object",
        "required": ["id", "username"],
        "properties": {
          "id": { "type": "string", "format": "uuid" },
          "username": { "type": "string" }
        }
      },
      "Collaborator": {
        "type": "object",
        "required": ["id", "repository_id", "user_id", "username", "role", "created_at"],
        "properties": {
          "id": { "type": "string", "format": "uuid" },
          "repository_id": { "type": "string", "format": "uuid" },
          "user_id": { "type": "string", "format": "uuid" },
          "username": { "type": "string" },
          "role": { "type": "string", "enum": ["read", "write", "admin"] },
          "created_at": { "type": "string", "format": "date-time" }
        }
      },
      "CollaboratorCreate": {
        "type": "object",
        "required": ["user_id", "role"],
        "properties": {
          "user_id": { "type": "string", "format": "uuid" },
          "role": { "type": "string", "enum": ["read", "write", "admin"] }
        }
      },
      "CollaboratorRoleUpdate": {
        "type": "object",
        "required": ["role"],
        "properties": {
          "role": { "type": "string", "enum": ["read", "write", "admin"] }
        }
      },
      "TreeEntry": {
        "type": "object",
        "required": ["path", "kind"],
        "properties": {
          "path": { "type": "string" },
          "kind": { "type": "string", "enum": ["file", "dir"] }
        }
      },
      "TreeResponse": {
        "type": "object",
        "required": ["entries", "revision"],
        "properties": {
          "entries": { "type": "array", "items": { "$ref": "#/components/schemas/TreeEntry" } },
          "revision": { "type": "string" },
          "verified_revision": { "type": "string", "pattern": "^[0-9a-f]{64}$", "description": "Immutable revision reported by the Lore tree, when known." }
        }
      },
      "FileResponse": {
        "type": "object",
        "required": ["content", "is_binary", "path", "revision", "size", "truncated", "mime"],
        "properties": {
          "content": { "type": "string", "description": "Bounded text preview. Binary files report a placeholder; text over 1 MiB is truncated." },
          "is_binary": { "type": "boolean" },
          "path": { "type": "string" },
          "revision": { "type": "string", "description": "Immutable revision hash the content was read from, usable as a permalink." },
          "size": { "type": "integer", "format": "int64", "description": "Full file size in bytes." },
          "truncated": { "type": "boolean", "description": "True when content is a truncated preview of a larger text file." },
          "mime": { "type": "string", "description": "Safe MIME type; text is always text/plain and only supported raster images report an image type." }
        }
      },
      "AssetMetadataResponse": {
        "type": "object",
        "required": ["view", "path", "revision", "size", "preview_plugin"],
        "properties": {
          "view": { "type": "string", "enum": ["asset-metadata"] },
          "path": { "type": "string" },
          "revision": { "type": "string", "pattern": "^[a-f0-9]{64}$" },
          "size": { "type": "integer", "format": "int64", "minimum": 0 },
          "preview_plugin": { "type": "string", "enum": ["raster", "media", "glb"], "description": "Candidate viewer suggested by the filename only, not verified MIME or binary content." }
        }
      },
      "HistoryEntry": {
        "type": "object",
        "required": ["revision", "summary"],
        "properties": {
          "revision": { "type": "string" },
          "summary": { "type": "string" }
        }
      },
      "CompareFile": {
        "type": "object",
        "required": ["path", "action", "patch", "binary", "additions", "deletions"],
        "properties": {
          "path": { "type": "string" },
          "action": { "type": "string", "enum": ["add", "delete", "keep", "move"] },
          "patch": { "type": "string", "description": "Unified two-way patch, empty when a display limit omits it." },
          "patch_omitted": { "type": "string", "enum": ["file_bytes", "diff_lines"], "description": "Instance display limit that omitted the entire patch." },
          "binary": { "type": "boolean" },
          "additions": { "type": "integer" },
          "deletions": { "type": "integer" }
        }
      },
      "CompareResponse": {
        "type": "object",
        "required": ["base", "head", "files", "files_changed", "additions", "deletions"],
        "properties": {
          "base": { "type": "string" },
          "head": { "type": "string" },
          "files": { "type": "array", "items": { "$ref": "#/components/schemas/CompareFile" } },
          "files_changed": { "type": "integer", "description": "Total changed files before instance display limits." },
          "files_omitted": { "type": "integer", "description": "Changed files that could not be shown because of the instance web diff file limit." },
          "additions": { "type": "integer" },
          "deletions": { "type": "integer" }
        }
      },
      "HistoryResponse": {
        "type": "object",
        "required": ["entries", "has_more", "total"],
        "properties": {
          "entries": { "type": "array", "items": { "$ref": "#/components/schemas/HistoryEntry" } },
          "has_more": { "type": "boolean" },
          "total": { "type": "integer", "description": "Latest revision number on the branch." }
        }
      },
      "ReadmeResponse": {
        "type": "object",
        "required": ["content", "path"],
        "properties": {
          "content": { "type": "string" },
          "path": { "type": "string" },
          "revision": { "type": "string", "description": "Lore revision used to read the README, when available." }
        }
      },
      "CommitRequest": {
        "type": "object",
        "required": ["message", "files"],
        "properties": {
          "message": { "type": "string", "minLength": 1 },
          "files": { "type": "array", "items": { "type": "string" } }
        }
      },
      "CommitResponse": {
        "type": "object",
        "required": ["revision", "message"],
        "properties": {
          "revision": { "type": "string" },
          "message": { "type": "string" }
        }
      },
      "Issue": {
        "type": "object",
        "required": ["id", "repository_id", "title", "body", "state", "author_id", "created_at", "updated_at"],
        "properties": {
          "id": { "type": "string", "format": "uuid" },
          "number": { "type": "integer", "minimum": 1, "description": "Stable display number within this repository and work type. Resource URLs use id." },
          "repository_id": { "type": "string", "format": "uuid" },
          "title": { "type": "string" },
          "body": { "type": "string" },
          "state": { "type": "string", "enum": ["open", "closed"] },
          "author_id": { "type": "string", "format": "uuid" },
          "author_username": { "type": "string", "description": "Username of the author; empty when the account no longer exists." },
          "created_at": { "type": "string", "format": "date-time" },
          "updated_at": { "type": "string", "format": "date-time" },
          "closed_at": { "type": "string", "format": "date-time", "nullable": true },
          "labels": { "type": "array", "items": { "$ref": "#/components/schemas/IssueLabelSummary" } },
          "milestone": { "allOf": [{ "$ref": "#/components/schemas/IssueMilestoneSummary" }], "nullable": true },
          "assignees": { "type": "array", "items": { "$ref": "#/components/schemas/IssueAssigneeSummary" } },
          "comments_count": { "type": "integer", "minimum": 0 },
          "can_close": { "type": "boolean", "description": "Whether the current viewer has permission to close or reopen this issue. Included in issue detail responses." },
          "can_delete": { "type": "boolean", "description": "Whether the current viewer has permission to delete this issue. Included in issue detail responses. Instance read-only mode still prevents mutations." }
        }
      },
      "IssueCreate": {
        "type": "object",
        "required": ["title", "body"],
        "properties": {
          "title": { "type": "string", "minLength": 1, "maxLength": 255 },
          "body": { "type": "string" },
          "label_ids": { "type": "array", "maxItems": 100, "items": { "type": "string", "format": "uuid" } },
          "milestone_id": { "type": "string", "format": "uuid", "nullable": true },
          "assignee_ids": { "type": "array", "maxItems": 100, "items": { "type": "string", "format": "uuid" } }
        }
      },
      "IssueUpdate": {
        "type": "object",
        "required": ["title", "body", "state"],
        "properties": {
          "title": { "type": "string", "minLength": 1, "maxLength": 255 },
          "body": { "type": "string" },
          "state": { "type": "string", "enum": ["open", "closed"] }
        }
      },
      "Comment": {
        "type": "object",
        "required": ["id", "issue_id", "body", "created_at"],
        "properties": {
          "id": { "type": "string", "format": "uuid" },
          "issue_id": { "type": "string", "format": "uuid" },
          "author_username": { "type": "string", "description": "Public username of the comment author, omitted if the account is unavailable." },
          "body": { "type": "string" },
          "created_at": { "type": "string", "format": "date-time" }
        }
      },
      "CommentCreate": {
        "type": "object",
        "required": ["body"],
        "properties": {
          "body": { "type": "string", "minLength": 1 }
        }
      },
      "CommentUpdate": {
        "type": "object",
        "required": ["body"],
        "properties": {
          "body": { "type": "string", "minLength": 1 }
        }
      },
      "PullRequest": {
        "type": "object",
        "required": ["id", "repository_id", "title", "description", "state", "author_id", "source_branch", "target_branch", "created_at", "updated_at"],
        "properties": {
          "id": { "type": "string", "format": "uuid" },
          "number": { "type": "integer", "minimum": 1, "description": "Stable display number within this repository and work type. Resource URLs use id." },
          "repository_id": { "type": "string", "format": "uuid" },
          "title": { "type": "string" },
          "description": { "type": "string" },
          "state": { "type": "string" },
          "author_id": { "type": "string", "format": "uuid" },
          "source_branch": { "type": "string" },
          "target_branch": { "type": "string" },
          "created_at": { "type": "string", "format": "date-time" },
          "updated_at": { "type": "string", "format": "date-time" }
        }
      },
      "IssuePage": {
        "type": "object",
        "required": ["items", "total", "page", "per_page", "total_pages"],
        "properties": {
          "items": { "type": "array", "items": { "$ref": "#/components/schemas/Issue" } },
          "total": { "type": "integer" },
          "page": { "type": "integer" },
          "per_page": { "type": "integer" },
          "total_pages": { "type": "integer" }
        }
      },
      "Label": {
        "type": "object",
        "required": ["id", "repository_id", "name", "color", "description", "created_at"],
        "properties": {
          "id": { "type": "string", "format": "uuid" },
          "repository_id": { "type": "string", "format": "uuid" },
          "name": { "type": "string", "maxLength": 64 },
          "color": { "type": "string", "pattern": "^#[0-9a-f]{6}$" },
          "description": { "type": "string", "maxLength": 255 },
          "created_at": { "type": "string", "format": "date-time" }
        }
      },
      "LabelCreate": {
        "type": "object",
        "required": ["name", "color"],
        "properties": {
          "name": { "type": "string", "minLength": 1, "maxLength": 64 },
          "color": { "type": "string", "pattern": "^#[0-9a-fA-F]{6}$" },
          "description": { "type": "string", "maxLength": 255 }
        }
      },
      "LabelUpdate": {
        "type": "object",
        "required": ["name", "color"],
        "properties": {
          "name": { "type": "string", "minLength": 1, "maxLength": 64 },
          "color": { "type": "string", "pattern": "^#[0-9a-fA-F]{6}$" },
          "description": { "type": "string", "maxLength": 255 }
        }
      },
      "Milestone": {
        "type": "object",
        "required": ["id", "repository_id", "title", "description", "due_date", "state", "created_at", "closed_at"],
        "properties": {
          "id": { "type": "string", "format": "uuid" },
          "repository_id": { "type": "string", "format": "uuid" },
          "title": { "type": "string", "maxLength": 255 },
          "description": { "type": "string", "maxLength": 4096 },
          "due_date": { "type": "string", "format": "date-time", "nullable": true },
          "state": { "type": "string", "enum": ["open", "closed"] },
          "created_at": { "type": "string", "format": "date-time" },
          "closed_at": { "type": "string", "format": "date-time", "nullable": true },
          "progress": {
            "type": "object",
            "description": "Current counts of linked issues. Present on the repository milestone list.",
            "required": ["closed", "total"],
            "properties": {
              "closed": { "type": "integer", "minimum": 0 },
              "total": { "type": "integer", "minimum": 0 }
            }
          }
        }
      },
      "MilestoneCreate": {
        "type": "object",
        "required": ["title"],
        "properties": {
          "title": { "type": "string", "minLength": 1, "maxLength": 255 },
          "description": { "type": "string", "maxLength": 4096 },
          "due_date": { "type": "string", "nullable": true, "description": "RFC 3339 timestamp or YYYY-MM-DD date." },
          "state": { "type": "string", "enum": ["open", "closed"], "default": "open" }
        }
      },
      "MilestoneUpdate": {
        "type": "object",
        "required": ["title", "state"],
        "properties": {
          "title": { "type": "string", "minLength": 1, "maxLength": 255 },
          "description": { "type": "string", "maxLength": 4096 },
          "due_date": { "type": "string", "nullable": true, "description": "RFC 3339 timestamp or YYYY-MM-DD date. Omit or null to clear." },
          "state": { "type": "string", "enum": ["open", "closed"] }
        }
      },
      "IssueLabels": {
        "type": "object",
        "required": ["labels"],
        "properties": {
          "labels": { "type": "array", "items": { "$ref": "#/components/schemas/Label" } }
        }
      },
      "IssueLabelsUpdate": {
        "type": "object",
        "required": ["label_ids"],
        "properties": {
          "label_ids": { "type": "array", "maxItems": 100, "items": { "type": "string", "format": "uuid" } }
        }
      },
      "IssueMilestone": {
        "type": "object",
        "required": ["milestone"],
        "properties": {
          "milestone": { "allOf": [{ "$ref": "#/components/schemas/Milestone" }], "nullable": true }
        }
      },
      "IssueMilestoneUpdate": {
        "type": "object",
        "required": ["milestone_id"],
        "properties": {
          "milestone_id": { "type": "string", "format": "uuid", "nullable": true }
        }
      },
      "IssueLabelSummary": {
        "type": "object",
        "required": ["id", "name", "color"],
        "properties": {
          "id": { "type": "string", "format": "uuid" },
          "name": { "type": "string" },
          "color": { "type": "string", "pattern": "^#[0-9a-f]{6}$" }
        }
      },
      "IssueMilestoneSummary": {
        "type": "object",
        "required": ["id", "title", "state"],
        "properties": {
          "id": { "type": "string", "format": "uuid" },
          "title": { "type": "string" },
          "state": { "type": "string", "enum": ["open", "closed"] }
        }
      },
      "IssueAssigneeSummary": {
        "type": "object",
        "required": ["id", "username"],
        "properties": {
          "id": { "type": "string", "format": "uuid" },
          "username": { "type": "string" }
        }
      },
      "IssueAssignees": {
        "type": "object",
        "required": ["assignees"],
        "properties": {
          "assignees": { "type": "array", "items": { "$ref": "#/components/schemas/IssueAssigneeSummary" } }
        }
      },
      "IssueAssigneesUpdate": {
        "type": "object",
        "required": ["assignee_ids"],
        "properties": {
          "assignee_ids": { "type": "array", "maxItems": 100, "items": { "type": "string", "format": "uuid" } }
        }
      },
      "CommentPage": {
        "type": "object",
        "required": ["items", "total", "page", "per_page", "total_pages"],
        "properties": {
          "items": { "type": "array", "items": { "$ref": "#/components/schemas/Comment" } },
          "total": { "type": "integer" },
          "page": { "type": "integer" },
          "per_page": { "type": "integer" },
          "total_pages": { "type": "integer" }
        }
      },
      "HealthResponse": {
        "type": "object",
        "required": ["status", "version"],
        "properties": {
          "status": { "type": "string", "example": "healthy" },
          "version": { "type": "string" },
          "revision": { "type": "string", "description": "Source commit of this build, or unknown for an unlabelled local build." }
        }
      },
      "ReadyComponent": {
        "type": "object",
        "required": ["name", "status"],
        "properties": {
          "name": { "type": "string" },
          "status": { "type": "string", "enum": ["ready", "not_ready"] },
          "message": { "type": "string" }
        }
      },
      "ReadyResponse": {
        "type": "object",
        "required": ["status", "version", "components"],
        "properties": {
          "status": { "type": "string", "enum": ["healthy", "unhealthy"] },
          "version": { "type": "string" },
          "revision": { "type": "string", "description": "Source commit of this build, or unknown for an unlabelled local build." },
          "components": { "type": "array", "items": { "$ref": "#/components/schemas/ReadyComponent" } }
        }
      },
      "DiagnosticsResponse": {
        "type": "object",
        "required": ["version", "database", "lore_integration"],
        "properties": {
          "version": { "type": "string" },
          "database": {
            "type": "object",
            "properties": {
              "backend": { "type": "string" },
              "migration_state": { "type": "string" },
              "pool_size": { "type": "integer" }
            }
          },
          "lore_integration": {
            "type": "object",
            "properties": {
              "status": { "type": "string", "enum": ["available", "not_configured"] },
              "message": { "type": "string" }
            }
          }
        }
      },
      "InstanceProfile": {
        "type": "object",
        "required": ["name", "allow_public_registration", "allow_invitation_registration", "allow_user_repository_creation", "allow_user_team_creation", "allow_user_access_group_creation", "allow_user_public_visibility", "default_repository_visibility"],
        "properties": {
          "minimum_password_length": { "type": "integer", "minimum": 8, "maximum": 128, "description": "Minimum Unicode code points for newly written local passwords." },
          "name": { "type": "string", "description": "Public name of this SourceLab instance." },
          "read_only": { "type": "boolean", "description": "Whether the running instance permits browsing and sign-in but blocks repository and collaboration writes." },
          "color_scheme": {"enum":["light","dark","system"]},
          "motion": {"type":"object","properties":{"level":{"enum":["full","reduced","disabled"]},"override":{"type":"boolean"}}},
          "themes": {"type":"object","description":"Enabled theme IDs, default ID, enforcement flag and validated custom token sets. Omitted for the built-in defaults."},
          "landing_mode": { "type": "string", "enum": ["sign_in", "product_showcase", "explore_repositories", "custom_markdown"] },
          "landing_markdown": { "type": "string", "description": "Published only in Custom Markdown mode." },
          "allow_public_registration": { "type": "boolean" },
          "allow_invitation_registration": { "type": "boolean" },
          "allow_user_public_visibility": { "type": "boolean", "description": "Whether non-instance-administrators may create a public repository or change a private repository to public, subject to existing project and repository permissions." },
          "allow_user_repository_creation": { "type": "boolean", "description": "Whether the instance permits eligible non-administrators to create repositories." },
          "allow_user_team_creation": { "type": "boolean", "description": "Whether ordinary signed-in users may create top-level Teams." },
          "allow_user_access_group_creation": { "type": "boolean", "description": "Whether eligible Team owners who are not instance admins may create Access groups." },
          "default_repository_visibility": { "type": "string", "enum": ["public", "private"] },
          "icon_url": { "type": "string", "description": "Versioned same-origin image URL when a custom instance icon is configured." }
        }
      },
      "ConfigurationValue": {
        "oneOf": [
          { "type": "string" },
          { "type": "boolean" },
          { "type": "integer", "format": "int64" },
          { "type": "array", "items": { "type": "string" } }
        ]
      },
      "ConfigurationSetting": {
        "type": "object",
        "required": ["key", "section", "label", "description", "type", "source", "editable", "sensitive", "restart_required", "restart_pending"],
        "properties": {
          "key": { "type": "string", "description": "Canonical dotted TOML key, for example instance.name." },
          "section": { "type": "string" },
          "label": { "type": "string" },
          "description": { "type": "string" },
          "type": { "type": "string", "enum": ["string", "boolean", "integer", "list"] },
          "value": { "$ref": "#/components/schemas/ConfigurationValue" },
          "default": { "$ref": "#/components/schemas/ConfigurationValue" },
          "constraints": { "type": "string" },
          "choices": { "type": "array", "items": { "type": "string" }, "description": "Allowed values for a setting with a fixed set of choices." },
          "source": { "type": "string", "enum": ["default", "toml", "environment"] },
          "environment": { "type": "string", "description": "Name of the environment override, never its secret value." },
          "editable": { "type": "boolean" },
          "read_only_reason": { "type": "string", "description": "Operator guidance for a locked setting. Does not disclose secret values." },
          "sensitive": { "type": "boolean", "description": "Sensitive settings omit value and default even for administrators." },
          "restart_required": { "type": "boolean" },
          "restart_pending": { "type": "boolean", "description": "A saved value will not take effect until SourceLab restarts." }
        }
      },
      "InstanceConfiguration": {
        "type": "object",
        "required": ["revision", "settings"],
        "properties": {
          "revision": { "type": "string", "description": "Opaque revision to supply with the next PATCH." },
          "settings": { "type": "array", "items": { "$ref": "#/components/schemas/ConfigurationSetting" } },
          "warnings": { "type": "array", "items": { "type": "string" } }
        }
      },
      "InstanceConfigurationHistory": {
        "type": "object",
        "required": ["entries"],
        "properties": {
          "entries": {
            "type": "array",
            "maxItems": 25,
            "items": {
              "type": "object",
              "required": ["id", "actor_id", "source", "outcome", "setting_keys", "occurred_at"],
              "properties": {
                "id": { "type": "string", "pattern": "^[1-9][0-9]*$" },
                "actor_id": { "type": "string" },
                "actor_username": { "type": "string", "description": "Current username if the account still exists." },
                "source": { "type": "string", "enum": ["configuration_api", "compatibility_api"] },
                "outcome": { "type": "string", "enum": ["saved", "pending", "unconfirmed"] },
                "setting_keys": { "type": "array", "minItems": 1, "items": { "type": "string" } },
                "occurred_at": { "type": "string", "format": "date-time" }
              }
            }
          },
          "next_before": { "type": "string", "pattern": "^[1-9][0-9]*$" }
        }
      },
      "InstanceConfigurationUpdate": {
        "type": "object",
        "required": ["revision", "changes"],
        "additionalProperties": false,
        "properties": {
          "revision": { "type": "string", "minLength": 1 },
          "changes": {
            "type": "object",
            "description": "Dotted setting keys and typed values. Only editable settings may be submitted.",
            "additionalProperties": { "$ref": "#/components/schemas/ConfigurationValue" }
          }
        }
      },
      "AdminBackupStatus": {
        "type": "object",
        "required": ["enabled", "scope", "mode", "runner", "result", "message", "archive", "last_attempt_at", "last_success_at", "next_run_at"],
        "properties": {
          "enabled": { "type": "boolean" },
          "scope": { "type": "string", "enum": ["database", "full"] },
          "mode": { "type": "string", "enum": ["full", "incremental"] },
          "runner": { "type": "string", "enum": ["online", "offline_host"] },
          "result": { "type": "string", "enum": ["never", "running", "failed", "verified"], "description": "Last journaled outcome. Running means an attempt started and has not recorded completion." },
          "attempt_activity": { "type": "string", "enum": ["lock_held", "no_runner", "unknown"], "description": "Runner lock observation for an unfinished attempt. It does not verify worker health, backup bytes or recoverability." },
          "message": { "type": "string" },
          "archive": { "type": "string", "description": "Last verified archive basename or restic snapshot ID." },
          "last_attempt_at": { "type": "string", "format": "date-time", "nullable": true },
          "last_success_at": { "type": "string", "format": "date-time", "nullable": true },
          "archive_presence": { "type": "string", "enum": ["matches_record", "missing", "changed", "unavailable", "not_checked"], "description": "Metadata check of the previously verified full archive against the configured destination; not a fresh integrity check. Omitted for incremental runs and when no success is recorded." },
          "next_run_at": { "type": "string", "format": "date-time", "nullable": true }
        }
      },
      "AdminSettings": {
        "type": "object",
        "required": ["instance_name", "allow_public_registration", "require_authentication", "default_repository_visibility"],
        "properties": {
          "instance_name": { "type": "string" },
          "allow_public_registration": { "type": "boolean", "description": "When false, self-service registration requires an enabled, valid invitation, or is refused." },
          "require_authentication": { "type": "boolean", "description": "When true, SourceLab requires authentication for anonymous browsing." },
          "default_repository_visibility": { "type": "string", "enum": ["public", "private"], "description": "Visibility applied when a repository is created without an explicit value." }
        }
      },
      "AdminSettingsUpdate": {
        "type": "object",
        "properties": {
          "instance_name": { "type": "string", "minLength": 1, "maxLength": 120 },
          "allow_public_registration": { "type": "boolean" },
          "require_authentication": { "type": "boolean" },
          "default_repository_visibility": { "type": "string", "enum": ["public", "private"] }
        }
      },
      "AdminUser": {
        "type": "object",
        "required": ["id", "username", "email", "is_admin", "suspended", "owned_repository_count", "created_at"],
        "properties": {
          "id": { "type": "string", "format": "uuid" },
          "username": { "type": "string" },
          "email": { "type": "string", "format": "email" },
          "is_admin": { "type": "boolean" },
          "suspended": { "type": "boolean" },
          "owned_repository_count": { "type": "integer", "description": "Repositories owned by the user. A non-zero count blocks deletion until they are transferred or deleted." },
          "created_at": { "type": "string", "format": "date-time" }
        }
      },
      "AdminUserList": {
        "type": "object",
        "required": ["users", "total", "page", "per_page"],
        "properties": {
          "users": { "type": "array", "items": { "$ref": "#/components/schemas/AdminUser" } },
          "total": { "type": "integer" },
          "page": { "type": "integer" },
          "per_page": { "type": "integer" }
        }
      },
      "AdminUserCreate": {
        "type": "object",
        "required": ["username", "email", "password"],
        "properties": {
          "username": { "type": "string", "minLength": 1, "maxLength": 255 },
          "email": { "type": "string", "format": "email", "maxLength": 255 },
          "password": { "type": "string", "format": "password" },
          "is_admin": { "type": "boolean", "default": false }
        }
      },
      "AdminUserUpdate": {
        "type": "object",
        "properties": {
          "is_admin": { "type": "boolean", "description": "Promote or demote. The last active administrator cannot be demoted." },
          "suspended": { "type": "boolean", "description": "Suspend or unsuspend. Suspension deletes sessions and revokes managed Lore tokens. The last active administrator cannot be suspended." }
        }
      },
      "AdminResourceUsage": {
        "type": "object",
        "nullable": true,
        "required": ["sampled_at", "scope", "cpu_percent", "memory_bytes", "memory_limit_bytes", "http_response_bytes_per_second", "storage"],
        "properties": {
          "sampled_at": { "type": "string", "format": "date-time" },
          "scope": { "type": "string", "enum": ["linux_cgroup_v2", "sourcelab_process", "unavailable"] },
          "cpu_percent": { "type": "number", "minimum": 0, "nullable": true, "description": "100 represents one fully used logical CPU. Null before two comparable samples or if unavailable." },
          "http_response_bytes_per_second": { "type": "number", "minimum": 0, "nullable": true, "description": "Completed SourceLab HTTP response body bytes per second; excludes native Lore and network overhead." },
          "memory_bytes": { "type": "integer", "format": "int64", "minimum": 0, "nullable": true },
          "memory_limit_bytes": { "type": "integer", "format": "int64", "minimum": 0, "nullable": true },
          "storage": {
            "type": "object",
            "nullable": true,
            "description": "Filesystem that backs the configured Lore data path. Includes unrelated data on that filesystem, and does not attribute physical storage to individual repositories.",
            "required": ["capacity_bytes", "used_bytes", "available_bytes"],
            "properties": {
              "capacity_bytes": { "type": "integer", "format": "int64", "minimum": 0 },
              "used_bytes": { "type": "integer", "format": "int64", "minimum": 0 },
              "available_bytes": { "type": "integer", "format": "int64", "minimum": 0 }
            }
          }
        }
      },
      "CIVariable": {
        "type": "object",
        "required": ["key", "kind", "visibility", "protected", "expand"],
        "properties": {
          "key": { "type": "string", "pattern": "^[A-Z_][A-Z0-9_]{0,127}$" },
          "kind": { "type": "string", "enum": ["variable", "file"] },
          "visibility": { "type": "string", "enum": ["visible", "masked", "masked_and_hidden"] },
          "protected": { "type": "boolean" },
          "expand": { "type": "boolean" },
          "description": { "type": "string", "maxLength": 512 },
          "value": { "type": "string", "description": "Never returned for a masked and hidden variable." }
        }
      },
      "AdminStats": {
        "type": "object",
        "required": ["version", "sampled_at", "users", "admins", "active_admins", "suspended_users", "teams", "access_groups", "repositories", "public_repositories", "private_repositories", "archived_repositories", "issues", "open_issues", "pull_requests", "open_pull_requests", "active_package_versions", "package_payload_bytes", "database", "lore", "resource_usage", "repository_usage"],
        "properties": {
          "version": { "type": "string" },
          "sampled_at": { "type": "string", "format": "date-time" },
          "active_admins": { "type": "integer", "minimum": 0, "description": "Instance administrators who are not suspended." },

          "access_groups": { "type": "integer", "minimum": 0, "description": "Repository access groups." },
          "teams": { "type": "integer", "minimum": 0, "description": "Top-level teams, excluding automatically generated personal namespaces." },
          "public_repositories": { "type": "integer", "minimum": 0 },
          "private_repositories": { "type": "integer", "minimum": 0 },
          "archived_repositories": { "type": "integer", "minimum": 0, "description": "Archived repositories are also counted under their visibility." },
          "open_issues": { "type": "integer", "minimum": 0 },
          "open_pull_requests": { "type": "integer", "minimum": 0 },
          "active_package_versions": { "type": "integer", "minimum": 0 },
          "package_payload_bytes": { "type": "integer", "format": "int64", "minimum": 0, "description": "Logical uploaded size of active package versions, not storage used on disk." },
          "resource_usage": { "$ref": "#/components/schemas/AdminResourceUsage" },
          "repository_usage": {
            "type": "object",
            "description": "Measured current default-branch tracked bytes, not physical usage. Excludes scans older than 24 hours; includes private repositories.",
            "required": ["eligible_count", "measured_count", "stale_count", "top_repositories"],
            "properties": {
              "eligible_count": { "type": "integer", "minimum": 0 },
              "measured_count": { "type": "integer", "minimum": 0 },
              "stale_count": { "type": "integer", "minimum": 0 },
              "top_repositories": {
                "type": "array",
                "maxItems": 10,
                "items": {
                  "type": "object",
                  "required": ["id", "slug", "logical_bytes", "measured_at", "archived"],
                  "properties": {
                    "id": { "type": "string" },
                    "slug": { "type": "string" },
                    "namespace": { "type": "string" },
                    "logical_bytes": { "type": "integer", "format": "int64", "minimum": 0 },
                    "measured_at": { "type": "string", "format": "date-time" },
                    "archived": { "type": "boolean" }
                  }
                }
              }
            }
          },
          "users": { "type": "integer" },
          "admins": { "type": "integer" },
          "suspended_users": { "type": "integer" },
          "repositories": { "type": "integer" },
          "issues": { "type": "integer" },
          "pull_requests": { "type": "integer" },
          "database": {
            "type": "object",
            "required": ["backend"],
            "properties": { "backend": { "type": "string" } }
          },
          "lore": {
            "type": "object",
            "required": ["status", "version", "message"],
            "properties": {
              "status": { "type": "string", "enum": ["available", "not_configured"] },
              "version": { "type": "string" },
              "message": { "type": "string" }
            }
          }
        }
      }
    }
  },
  "paths": {
    "/api/v1/repos/{repo_id}/icon": {
      "get": {
        "summary": "Read the custom raster icon for a viewable repository.",
        "parameters": [ { "$ref": "#/components/parameters/RepoID" } ],
        "responses": {
          "200": { "description": "The raster icon.", "content": { "image/png": { "schema": { "type": "string", "format": "binary" } }, "image/jpeg": { "schema": { "type": "string", "format": "binary" } } } },
          "404": { "description": "No custom icon or repository not visible." }
        }
      },
      "put": {
        "summary": "Replace the repository icon as a repository administrator.",
        "security": [ { "sessionCookie": [] } ],
        "parameters": [ { "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/CSRFToken" } ],
        "requestBody": { "required": true, "content": { "application/json": { "schema": { "type": "object", "required": [ "icon" ], "properties": { "icon": { "type": "string", "description": "Base64 PNG or JPEG data URI, up to 64 KiB decoded and 512 by 512 pixels." } } } } } },
        "responses": {
          "200": { "description": "The new icon version.", "content": { "application/json": { "schema": { "type": "object", "required": ["icon_version"], "properties": { "icon_version": { "type": "string" } } } } } },
          "403": { "description": "Repository administrator permission is required." },
          "422": { "description": "Unsupported, corrupt, or oversized image." }
        }
      },
      "delete": {
        "summary": "Reset the repository icon to its default initials.",
        "security": [ { "sessionCookie": [] } ],
        "parameters": [ { "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/CSRFToken" } ],
        "responses": {
          "200": { "description": "An empty icon version, indicating default initials.", "content": { "application/json": { "schema": { "type": "object", "required": ["icon_version"], "properties": { "icon_version": { "type": "string" } } } } } },
          "403": { "description": "Repository administrator permission is required." }
        }
      }
    },
    "/api/v1/repos/{repo_id}/releases": {
      "get": {
        "summary": "List releases for a readable repository.",
        "parameters": [
          {
            "$ref": "#/components/parameters/RepoID"
          },
          {
            "name": "limit",
            "in": "query",
            "required": false,
            "schema": {
              "type": "integer",
              "minimum": 0,
              "maximum": 50,
              "default": 20
            }
          },
          {
            "name": "offset",
            "in": "query",
            "required": false,
            "schema": {
              "type": "integer",
              "minimum": 0
            }
          },
          {
            "name": "id",
            "in": "query",
            "required": false,
            "schema": {
              "type": "string",
              "format": "uuid"
            }
          }
        ],
        "responses": {
          "200": {
            "description": "Matching releases and current publishing permissions.",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "required": [
                    "releases",
                    "total",
                    "can_edit",
                    "can_publish"
                  ],
                  "properties": {
                    "releases": {
                      "type": "array",
                      "items": {
                        "$ref": "#/components/schemas/RepositoryRelease"
                      }
                    },
                    "total": {
                      "type": "integer",
                      "minimum": 0
                    },
                    "can_edit": {
                      "type": "boolean"
                    },
                    "can_publish": {
                      "type": "boolean"
                    }
                  }
                }
              }
            }
          },
          "404": {
            "description": "Repository or record not found.",
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/Error"
                }
              }
            }
          },
          "422": {
            "description": "Invalid input or pagination.",
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/Error"
                }
              }
            }
          }
        }
      },
      "post": {
        "summary": "Publish a release pinned to a verified Lore branch revision.",
        "parameters": [
          {
            "$ref": "#/components/parameters/RepoID"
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
                "required": [
                  "title",
                  "version",
                  "branch_id",
                  "revision"
                ],
                "properties": {
                  "title": {
                    "type": "string",
                    "minLength": 1,
                    "maxLength": 200
                  },
                  "notes": {
                    "type": "string",
                    "maxLength": 49152
                  },
                  "version": {
                    "type": "string",
                    "minLength": 1,
                    "maxLength": 64
                  },
                  "branch_id": {
                    "type": "string"
                  },
                  "revision": {
                    "type": "string"
                  }
                }
              }
            }
          }
        },
        "security": [
          {
            "sessionCookie": []
          }
        ],
        "responses": {
          "201": {
            "description": "Published release.",
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/RepositoryRelease"
                }
              }
            }
          },
          "400": {
            "description": "Invalid JSON.",
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/Error"
                }
              }
            }
          },
          "401": {
            "description": "A session is required.",
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/Error"
                }
              }
            }
          },
          "403": {
            "description": "Permission denied.",
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/Error"
                }
              }
            }
          },
          "404": {
            "description": "Repository or record not found.",
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/Error"
                }
              }
            }
          },
          "409": {
            "description": "The record, repository or selected revision changed.",
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/Error"
                }
              }
            }
          },
          "422": {
            "description": "Invalid input or pagination.",
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/Error"
                }
              }
            }
          }
        }
      }
    },
    "/api/v1/repos/{repo_id}/releases/{release_id}": {
      "patch": {
        "summary": "Edit a release title and notes without changing its version or revision.",
        "parameters": [
          {
            "$ref": "#/components/parameters/RepoID"
          },
          {
            "name": "release_id",
            "in": "path",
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
                "required": [
                  "title"
                ],
                "properties": {
                  "title": {
                    "type": "string",
                    "minLength": 1,
                    "maxLength": 200
                  },
                  "notes": {
                    "type": "string",
                    "maxLength": 49152
                  }
                }
              }
            }
          }
        },
        "security": [
          {
            "sessionCookie": []
          }
        ],
        "responses": {
          "200": {
            "description": "Updated release.",
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/RepositoryRelease"
                }
              }
            }
          },
          "400": {
            "description": "Invalid JSON.",
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/Error"
                }
              }
            }
          },
          "401": {
            "description": "A session is required.",
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/Error"
                }
              }
            }
          },
          "403": {
            "description": "Permission denied.",
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/Error"
                }
              }
            }
          },
          "404": {
            "description": "Repository or record not found.",
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/Error"
                }
              }
            }
          },
          "409": {
            "description": "The record, repository or selected revision changed.",
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/Error"
                }
              }
            }
          },
          "422": {
            "description": "Invalid input or pagination.",
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/Error"
                }
              }
            }
          }
        }
      }
    },
    "/api/v1/repos/{repo_id}/report": {
      "post": {
        "summary": "Report a readable repository privately to instance administrators.",
        "parameters": [
          {
            "$ref": "#/components/parameters/RepoID"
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
                "required": [
                  "category",
                  "reason"
                ],
                "properties": {
                  "category": {
                    "type": "string",
                    "enum": [
                      "spam",
                      "abuse",
                      "malware",
                      "other"
                    ]
                  },
                  "reason": {
                    "type": "string",
                    "minLength": 10,
                    "maxLength": 2000
                  }
                }
              }
            }
          }
        },
        "security": [
          {
            "sessionCookie": []
          }
        ],
        "responses": {
          "204": {
            "description": "Report accepted."
          },
          "400": {
            "description": "Invalid JSON.",
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/Error"
                }
              }
            }
          },
          "401": {
            "description": "A session is required.",
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/Error"
                }
              }
            }
          },
          "403": {
            "description": "Permission denied.",
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/Error"
                }
              }
            }
          },
          "404": {
            "description": "Repository or record not found.",
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/Error"
                }
              }
            }
          },
          "409": {
            "description": "The record, repository or selected revision changed.",
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/Error"
                }
              }
            }
          },
          "422": {
            "description": "Invalid input or pagination.",
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/Error"
                }
              }
            }
          },
          "429": {
            "description": "Report rate limit reached.",
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/Error"
                }
              }
            }
          }
        }
      }
    },
    "/api/v1/admin/teams": {
      "get": {
        "tags": ["admin"],
        "summary": "List the instance-wide Teams directory",
        "operationId": "listInstanceTeamDirectory",
        "description": "Only active instance administrators may list shared Teams. Personal namespaces, membership identities and repository contents are not exposed. Results follow canonical slug order, up to 25 per request.",
        "parameters": [
          { "name": "q", "in": "query", "schema": { "type": "string", "maxLength": 128 }, "description": "Literal substring of Team name or slug." },
          { "name": "after", "in": "query", "schema": { "type": "string", "maxLength": 255 }, "description": "Pass next_after from the previous page." }
        ],
        "responses": {
          "200": {
            "description": "Team directory page; a null next_after means the end.",
            "content": { "application/json": { "schema": {
              "type": "object",
              "required": ["items", "next_after"],
              "properties": {
                "next_after": { "type": "string", "nullable": true },
                "items": { "type": "array", "maxItems": 25, "items": {
                  "type": "object",
                  "required": ["id", "name", "slug", "active_member_count", "active_owner_count", "repository_count"],
                  "properties": {
                    "id": { "type": "string" },
                    "name": { "type": "string" },
                    "slug": { "type": "string" },
                    "active_member_count": { "type": "integer", "minimum": 0 },
                    "active_owner_count": { "type": "integer", "minimum": 0 },
                    "repository_count": { "type": "integer", "minimum": 0, "description": "Provisioned repositories including archived ones." }
                  }
                }}
              }
            }}}
          },
          "400": { "description": "Invalid search or cursor." },
          "401": { "description": "Sign-in required." },
          "403": { "description": "Instance administrator access required." }
        }
      }
    },
    "/api/v1/admin/repositories": {
      "get": {
        "tags": ["admin"],
        "summary": "List instance-wide repository administration metadata",
        "operationId": "listInstanceRepositoryInventory",
        "parameters": [
          { "name": "q", "in": "query", "schema": { "type": "string", "maxLength": 255 } },
          { "name": "team_id", "in": "query", "schema": { "type": "string", "format": "uuid" }, "description": "Filter by the exact repository-owning Team ID." },
          { "name": "visibility", "in": "query", "schema": { "type": "string", "enum": ["public", "private"] } },
          { "name": "state", "in": "query", "schema": { "type": "string", "enum": ["active", "archived", "unavailable"] } },
          { "name": "after", "in": "query", "schema": { "type": "string" }, "description": "Opaque next_after from the previous page." }
        ],
        "responses": {
          "200": { "description": "Administration metadata for public and private repositories. Does not grant access to repository contents." },
          "400": { "description": "Invalid search filter or cursor." },
          "401": { "description": "Sign-in required." },
          "403": { "description": "Instance administrator access required." }
        }
      }
    },
    "/api/v1/admin/repositories/{repo_id}/archived": {
      "put": {
        "tags": ["admin"],
        "summary": "Archive or unarchive an active instance repository",
        "operationId": "setInstanceRepositoryArchived",
        "parameters": [{ "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/CSRFToken" }],
        "requestBody": { "required": true, "content": { "application/json": { "schema": { "type": "object", "required": ["archived"], "properties": { "archived": { "type": "boolean" } } } } } },
        "responses": {
          "204": { "description": "Operation complete. Archiving removes team repository grants and writes an audit event; unarchiving does not restore grants." },
          "401": { "description": "Sign-in required." },
          "403": { "description": "Instance administrator access required." },
          "404": { "description": "Active repository not found." }
        }
      }
    },
    "/api/v1/admin/repositories/{repo_id}/issues/{issue_id}/close": {
      "post": {
        "tags": ["admin"],
        "summary": "Close an issue by exact UUID without granting repository access",
        "operationId": "closeInstanceRepositoryIssue",
        "parameters": [{ "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/IssueID" }, { "$ref": "#/components/parameters/CSRFToken" }],
        "responses": {
          "204": { "description": "No content; issue is closed. No issue details are returned." },
          "401": { "description": "Sign-in required." },
          "403": { "description": "Instance administrator, valid origin and CSRF required; denied on read-only instances." },
          "404": { "description": "No matching issue in the selected active repository with issues enabled." }
        }
      }
    },
    "/api/v1/admin/repositories/{repo_id}/issues/{issue_id}": {
      "delete": {
        "tags": ["admin"],
        "summary": "Permanently delete an issue by exact UUID without granting repository access",
        "operationId": "deleteInstanceRepositoryIssue",
        "parameters": [{ "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/IssueID" }, { "$ref": "#/components/parameters/CSRFToken" }],
        "responses": {
          "204": { "description": "No content; issue is deleted. No issue details are returned." },
          "401": { "description": "Sign-in required." },
          "403": { "description": "Instance administrator, valid origin and CSRF required; denied on read-only instances." },
          "404": { "description": "No matching issue in the selected active repository with issues enabled." }
        }
      }
    },
    "/api/v1/admin/repository-reports": {
      "get": {
        "summary": "List abuse reports without exposing reporter identity.",
        "description": "Defaults to repository reports for compatibility. Set target to all or profile to include reports about public user profiles.",
        "parameters": [
          {"name": "target", "in": "query", "schema": {"type": "string", "enum": ["all", "repository", "profile"], "default": "repository"}},
          {
            "name": "status",
            "in": "query",
            "required": false,
            "schema": {
              "type": "string",
              "enum": [
                "open",
                "resolved",
                "dismissed"
              ]
            }
          },
          {
            "name": "after",
            "in": "query",
            "required": false,
            "schema": {
              "type": "string"
            }
          }
        ],
        "security": [
          {
            "sessionCookie": []
          }
        ],
        "responses": {
          "200": {
            "description": "The moderation page and an optional cursor.",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "required": [
                    "items",
                    "next_after"
                  ],
                  "properties": {
                    "items": {
                      "type": "array",
                      "items": {
                        "$ref": "#/components/schemas/RepositoryModerationReport"
                      }
                    },
                    "next_after": {
                      "type": [
                        "string",
                        "null"
                      ]
                    }
                  }
                }
              }
            }
          },
          "401": {
            "description": "A session is required.",
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/Error"
                }
              }
            }
          },
          "403": {
            "description": "Permission denied.",
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/Error"
                }
              }
            }
          },
          "422": {
            "description": "Invalid input or pagination.",
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/Error"
                }
              }
            }
          }
        }
      }
    },
    "/api/v1/admin/repository-reports/{report_id}": {
      "patch": {
        "summary": "Resolve or dismiss an abuse report.",
        "parameters": [
          {
            "name": "report_id",
            "in": "path",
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
                "required": [
                  "status"
                ],
                "properties": {
                  "status": {
                    "type": "string",
                    "enum": [
                      "resolved",
                      "dismissed"
                    ]
                  }
                }
              }
            }
          }
        },
        "security": [
          {
            "sessionCookie": []
          }
        ],
        "responses": {
          "204": {
            "description": "Moderation decision saved."
          },
          "400": {
            "description": "Invalid JSON.",
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/Error"
                }
              }
            }
          },
          "401": {
            "description": "A session is required.",
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/Error"
                }
              }
            }
          },
          "403": {
            "description": "Permission denied.",
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/Error"
                }
              }
            }
          },
          "404": {
            "description": "Repository or record not found.",
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/Error"
                }
              }
            }
          },
          "409": {
            "description": "The record, repository or selected revision changed.",
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/Error"
                }
              }
            }
          },
          "422": {
            "description": "Invalid input or pagination.",
            "content": {
              "application/json": {
                "schema": {
                  "$ref": "#/components/schemas/Error"
                }
              }
            }
          }
        }
      }
    },
    "/health": {
      "get": {
        "tags": ["system"],
        "summary": "Liveness probe",
        "operationId": "getHealth",
        "security": [],
        "responses": {
          "200": {
            "description": "The process is running.",
            "content": { "application/json": { "schema": { "$ref": "#/components/schemas/HealthResponse" } } }
          }
        }
      }
    },
    "/ready": {
      "get": {
        "tags": ["system"],
        "summary": "Readiness probe",
        "operationId": "getReady",
        "security": [],
        "responses": {
          "200": {
            "description": "Database and Lore are ready.",
            "content": { "application/json": { "schema": { "$ref": "#/components/schemas/ReadyResponse" } } }
          },
          "503": {
            "description": "A component is not ready.",
            "content": { "application/json": { "schema": { "$ref": "#/components/schemas/ReadyResponse" } } }
          }
        }
      }
    },
    "/api/v1/diagnostics": {
      "get": {
        "tags": ["system"],
        "summary": "Build, database, and Lore integration diagnostics",
        "operationId": "getDiagnostics",
        "responses": {
          "200": {
            "description": "Diagnostics snapshot.",
            "content": { "application/json": { "schema": { "$ref": "#/components/schemas/DiagnosticsResponse" } } }
          },
          "401": {
            "description": "Authentication required.",
            "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } }
          },
          "500": {
            "description": "The database is unavailable.",
            "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } }
          }
        }
      }
    },
    "/api-docs/openapi.json": {
      "get": {
        "tags": ["docs"],
        "summary": "OpenAPI 3 document",
        "operationId": "getOpenAPIDocument",
        "security": [],
        "responses": {
          "200": {
            "description": "OpenAPI document.",
            "content": { "application/json": { "schema": { "type": "object" } } }
          }
        }
      }
    },
    "/api-docs/ui": {
      "get": {
        "tags": ["docs"],
        "summary": "Redirect to the API browser",
        "operationId": "getApiDocsUIRedirect",
        "security": [],
        "responses": {
          "301": { "description": "Redirects to /api-docs/ui/." }
        }
      }
    },
    "/api-docs/ui/": {
      "get": {
        "tags": ["docs"],
        "summary": "Self-contained API browser",
        "operationId": "getApiDocsUI",
        "security": [],
        "responses": {
          "200": {
            "description": "Embedded HTML/JS page that renders the OpenAPI document.",
            "content": { "text/html": { "schema": { "type": "string" } } }
          }
        }
      }
    },
    "/api/v1/auth/register": {
      "post": {
        "tags": ["auth"],
        "summary": "Register a user and start a session",
        "operationId": "register",
        "description": "The request must carry an allowed Origin header. On success the sourcelab_session and sourcelab_csrf cookies are set.",
        "security": [],
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/RegisterRequest" } } }
        },
        "responses": {
          "201": {
            "description": "User created and session started.",
            "content": { "application/json": { "schema": { "$ref": "#/components/schemas/AuthResponse" } } }
          },
          "400": { "description": "Malformed body or missing fields.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Invalid credentials.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Origin not allowed, registration disabled, an instance email policy denied the address, or a valid invitation is needed.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "409": { "description": "Username or email already exists.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "500": { "description": "Internal error.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/auth/oidc": {
      "get": {"tags": ["auth"], "summary":"Get external web sign-in availability and caller-owned link status", "operationId":"webOIDCStatus", "security":[], "responses":{"200":{"description":"OIDC availability, link state and, for an authorized browser, its pending step."}}}
    },
    "/api/v1/auth/oidc/start": {
      "post": {"tags": ["auth"], "summary":"Start external web sign-in or link an existing account", "operationId":"webOIDCStart", "security":[], "description":"Same-origin POST. Linking also requires a local session, CSRF token, password and any configured local MFA.","responses":{"200":{"description":"Verified provider authorization URL for this browser."},"404":{"description":"External sign-in disabled."},"429":{"description":"Authentication rate limit."},"503":{"description":"Provider unavailable."}}}
    },
    "/api/v1/auth/oidc/callback": {
      "get": {"tags": ["auth"], "summary":"Verify the browser-bound OIDC authorization response", "operationId":"webOIDCCallback", "security":[], "parameters":[{"name":"state","in":"query","schema":{"type":"string"}},{"name":"code","in":"query","schema":{"type":"string"}}], "responses":{"303":{"description":"Continue or recover in the same-origin sign-in page."}}}
    },
    "/api/v1/auth/oidc/complete": {
      "post": {"tags": ["auth"], "summary":"Complete a verified external web sign-in or account link", "operationId":"webOIDCComplete", "security":[], "description":"Same-origin POST, requiring a pending browser proof. Local MFA applies at sign-in; linking requires the original authenticated session and its CSRF token.","responses":{"204":{"description":"Completed."},"401":{"description":"Invalid or expired proof, or local MFA required."},"429":{"description":"Authentication rate limit."}}}
    },
    "/api/v1/auth/oidc/unlink": {
      "post": {"tags": ["auth"], "summary":"Remove the linked external identity and revoke its SourceLab sessions", "operationId":"webOIDCUnlink", "parameters":[{"$ref":"#/components/parameters/CSRFToken"}], "responses":{"204":{"description":"External identity and derived local sessions removed."},"401":{"description":"Local password and applicable MFA reauthentication required."},"404":{"description":"No external identity linked."}}}
    },
    "/api/v1/auth/login": {
      "post": {
        "tags": ["auth"],
        "summary": "Log in and start a session",
        "operationId": "login",
        "description": "The request must carry an allowed Origin header. On success the sourcelab_session and sourcelab_csrf cookies are set.",
        "security": [],
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/LoginRequest" } } }
        },
        "responses": {
          "200": {
            "description": "Authenticated.",
            "content": { "application/json": { "schema": { "$ref": "#/components/schemas/AuthResponse" } } }
          },
          "400": { "description": "Malformed body.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Invalid credentials.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Origin not allowed, or the account is suspended.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "413": { "description": "Sign-in request exceeds 16 KiB.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "429": {
            "description": "Too many sign-in attempts. Retry after the given number of seconds.",
            "headers": { "Retry-After": { "schema": { "type": "integer", "minimum": 1 } } },
            "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } }
          },
          "500": { "description": "Internal error.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/auth/credentials": {"get": {"tags": ["auth"], "operationId": "getAccountCredentialStatus", "summary": "Get local sign-in settings and factor requirement for the current account", "responses": {"200": {"description": "Account credential capabilities.", "content": {"application/json": {"schema": {"type": "object", "required": ["has_local_password", "requires_factor"], "properties": {"has_local_password": {"type": "boolean"}, "requires_factor": {"type": "boolean"}}}}}}, "401": {"description": "Authentication required."}}}, "patch": {"tags": ["auth"], "operationId": "updateAccountCredentials", "summary": "Change the current account’s local email or password", "description": "Requires current local password and enrolled factor. Rotates the current browser session and revokes all other browser sessions without changing its expiry or linked-provider binding, and does not revoke independent native automation tokens.", "parameters": [{"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["current_password"], "additionalProperties": false, "properties": {"current_password": {"type": "string", "format": "password"}, "code": {"type": "string", "description": "Current authenticator or unused recovery code, required when two-factor authentication is enabled."}, "email": {"type": "string", "format": "email", "maxLength": 254, "description": "Local sign-in identifier. Changing it clears any verification; no email is sent."}, "new_password": {"type": "string", "format": "password", "minLength": 12, "description": "At most 1024 UTF-8 bytes."}}, "oneOf": [{"required": ["email"]}, {"required": ["new_password"]}]}}}}, "responses": {"200": {"description": "Saved; returns the current user and replacement session cookies."}, "400": {"description": "Malformed request."}, "401": {"description": "Authentication, password, or factor proof refused."}, "403": {"description": "Origin or CSRF validation failed."}, "409": {"description": "Unavailable login email or no local password."}, "422": {"description": "Invalid or unchanged input."}, "429": {"description": "Attempt budget reached."}}}},
    "/api/v1/auth/email-verification": {"get": {"tags": ["auth"], "operationId": "getEmailVerificationStatus", "summary": "Read mailbox verification status for your current account", "responses": {"200": {"description": "Current verification state.", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/EmailVerificationStatus"}}}}, "401": {"description": "Authentication required."}}}},
    "/api/v1/auth/email-verification/request": {"post": {"tags": ["auth"], "operationId": "requestEmailVerificationCode", "summary": "Send an expiring code to your current login email", "description": "Requires an authenticated session from the instance public origin. No recipient override is accepted. No sign-in, registration, or notification settings change.", "parameters": [{"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "additionalProperties": false}}}}, "responses": {"202": {"description": "The relay accepted the message; not proof of inbox delivery.", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/EmailVerificationStatus"}}}}, "400": {"description": "Invalid JSON request."}, "401": {"description": "Authentication required."}, "403": {"description": "Public-origin or CSRF validation failed, or the instance disallows verification."}, "409": {"description": "Email already verified or eligibility changed before SMTP."}, "422": {"description": "The current address is not a valid mailbox."}, "429": {"description": "A send cooldown is active.", "headers": {"Retry-After": {"schema": {"type": "integer", "minimum": 1}}}}, "502": {"description": "Relay acceptance could not be confirmed. No automatic resend."}}}},
    "/api/v1/auth/email-verification/confirm": {"post": {"tags": ["auth"], "operationId": "confirmEmailVerificationCode", "summary": "Confirm your current login email with its one-time code", "description": "Codes expire after 15 minutes and become invalid after the account email changes, a replacement code is sent, or six incorrect attempts.", "parameters": [{"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "additionalProperties": false, "required": ["code"], "properties": {"code": {"type": "string", "minLength": 43, "maxLength": 43, "writeOnly": true}}}}}}, "responses": {"200": {"description": "Current address verified.", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/EmailVerificationStatus"}}}}, "400": {"description": "Invalid JSON request."}, "401": {"description": "Authentication required."}, "403": {"description": "Public-origin or CSRF validation failed, or the instance disallows verification."}, "422": {"description": "Incorrect, expired, exhausted, or superseded code."}}}},
    "/api/v1/auth/passkeys/status": {"get": {"tags": ["auth"],"operationId": "passkeyAvailability","summary": "Check whether WebAuthn is available at the configured public origin","description": "Public; does not disclose enrolled credentials.","responses": {"200": {"description": "Completed."},"401": {"description": "Authentication or proof refused."},"403": {"description": "Origin or CSRF validation failed."},"429": {"description": "Attempt budget reached."}}}},
    "/api/v1/auth/passkeys": {"get": {"tags": ["auth"],"operationId": "listPasskeys","summary": "List the signed-in account’s passkey names and usage timestamps","description": "Requires an authenticated browser session.","responses": {"200": {"description": "Completed."},"401": {"description": "Authentication or proof refused."},"403": {"description": "Origin or CSRF validation failed."},"429": {"description": "Attempt budget reached."}}}},
    "/api/v1/auth/passkeys/enroll/start": {"post": {"tags": ["auth"],"operationId": "beginPasskeyEnrollment","summary": "Begin passkey enrollment with current password and enrolled factor","description": "Returns browser options and a short-lived, session-bound challenge cookie.","responses": {"200": {"description": "Completed."},"401": {"description": "Authentication or proof refused."},"403": {"description": "Origin or CSRF validation failed."},"429": {"description": "Attempt budget reached."}},"parameters": [{"$ref": "#/components/parameters/CSRFToken"}]}},
    "/api/v1/auth/passkeys/enroll/finish": {"post": {"tags": ["auth"],"operationId": "finishPasskeyEnrollment","summary": "Verify and save a new passkey","description": "Pass the WebAuthn registration response as credential; the enrollment challenge is single-use.","responses": {"201": {"description": "Completed."},"401": {"description": "Authentication or proof refused."},"403": {"description": "Origin or CSRF validation failed."},"429": {"description": "Attempt budget reached."}},"parameters": [{"$ref": "#/components/parameters/CSRFToken"}]}},
    "/api/v1/auth/passkeys/login/start": {"post": {"tags": ["auth"],"operationId": "beginPasskeyLogin","summary": "Begin browser passkey sign-in","description": "Returns discoverable WebAuthn options and a short-lived challenge cookie.","responses": {"200": {"description": "Completed."},"401": {"description": "Authentication or proof refused."},"403": {"description": "Origin or CSRF validation failed."},"429": {"description": "Attempt budget reached."}}}},
    "/api/v1/auth/passkeys/login/finish": {"post": {"tags": ["auth"],"operationId": "finishPasskeyLogin","summary": "Verify a passkey and create a browser session","description": "Pass credential and optional code. An enrolled authenticator or recovery code is still required.","responses": {"200": {"description": "Completed."},"401": {"description": "Authentication or proof refused."},"403": {"description": "Origin or CSRF validation failed."},"429": {"description": "Attempt budget reached."}}}},
    "/api/v1/auth/passkeys/{id}/remove": {"post": {"tags": ["auth"],"operationId": "removePasskey","summary": "Remove an owned passkey using fresh account proof","description": "Requires current password and enrolled factor. Does not sign out existing sessions.","responses": {"204": {"description": "Completed."},"401": {"description": "Authentication or proof refused."},"403": {"description": "Origin or CSRF validation failed."},"429": {"description": "Attempt budget reached."}},"parameters": [{"name": "id","in": "path","required": true,"schema": {"type": "string","pattern": "^[a-f0-9]{64}$"}},{"$ref": "#/components/parameters/CSRFToken"}]}},
    "/api/v1/auth/totp": {"get": {"tags": ["auth"], "operationId": "webTotpStatus", "responses": {"200": {"description": "Completed."}, "401": {"description": "Authentication or second-factor proof refused."}}}},
    "/api/v1/auth/totp/setup": {"post": {"tags": ["auth"], "operationId": "webTotpSetup", "responses": {"200": {"description": "Completed."}, "401": {"description": "Authentication or second-factor proof refused."}, "403": {"description": "Origin or CSRF validation failed."}, "409": {"description": "Setup unavailable, expired, or changed."}, "429": {"description": "Attempt budget reached."}}, "parameters": [{"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["password"], "properties": {"password": {"type": "string", "format": "password"}, "code": {"type": "string", "maxLength": 35}}}}}}}},
    "/api/v1/auth/totp/confirm": {"post": {"tags": ["auth"], "operationId": "webTotpConfirm", "responses": {"200": {"description": "Completed."}, "401": {"description": "Authentication or second-factor proof refused."}, "403": {"description": "Origin or CSRF validation failed."}, "409": {"description": "Setup unavailable, expired, or changed."}, "429": {"description": "Attempt budget reached."}}, "parameters": [{"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["password", "code"], "properties": {"password": {"type": "string", "format": "password"}, "code": {"type": "string", "maxLength": 35}}}}}}}},
    "/api/v1/auth/totp/disable": {"post": {"tags": ["auth"], "operationId": "webTotpDisable", "responses": {"204": {"description": "Completed."}, "401": {"description": "Authentication or second-factor proof refused."}, "403": {"description": "Origin or CSRF validation failed."}, "409": {"description": "Setup unavailable, expired, or changed."}, "429": {"description": "Attempt budget reached."}}, "parameters": [{"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["password", "code"], "properties": {"password": {"type": "string", "format": "password"}, "code": {"type": "string", "maxLength": 35}}}}}}}},
    "/api/v1/auth/me": {
      "get": {
        "tags": ["auth"],
        "summary": "Current user",
        "operationId": "getCurrentUser",
        "responses": {
          "200": {
            "description": "Authenticated user.",
            "content": { "application/json": { "schema": { "$ref": "#/components/schemas/AuthResponse" } } }
          },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "The account is suspended.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "500": { "description": "Internal error.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/auth/logout": {
      "post": {
        "tags": ["auth"],
        "summary": "Log out and clear the session",
        "operationId": "logout",
        "parameters": [ { "$ref": "#/components/parameters/CSRFToken" } ],
        "responses": {
          "204": { "description": "Session deleted and cookies cleared." },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "CSRF or Origin validation failed.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/auth/personal-api-tokens": {
      "get": { "tags": ["auth"], "operationId": "listPersonalAPITokens", "summary": "List your personal API token metadata", "security": [{"sessionCookie": []}],
        "responses": {"200": {"description": "Token IDs, repository IDs, names, scopes, expiry and revocation dates. Never contains a token secret."}, "401": {"description": "Session required."}} },
      "post": { "tags": ["auth"], "operationId": "createPersonalAPIToken", "summary": "Issue a personal API token for one repository", "security": [{"sessionCookie": [], "csrfToken": []}],
        "requestBody": {"required":true,"content":{"application/json":{"schema":{"type":"object","additionalProperties":false,"required":["name","repository_id","scopes","expires_in_days"],"properties":{
          "name":{"type":"string","minLength":1,"maxLength":100},"repository_id":{"type":"string","format":"uuid"},
          "scopes":{"type":"array","minItems":1,"uniqueItems":true,"items":{"type":"string","enum":["repository:read","issues:read","pull_requests:read"]}},
          "expires_in_days":{"type":"integer","minimum":1,"maximum":90}
        }}}}},
        "responses": {"201": {"description": "Token metadata and one-time token secret."}, "401": {"description": "Session required."}, "403": {"description":"Origin, CSRF or required Terms check failed."}, "404": {"description": "Repository not visible."}, "409": {"description":"Active token limit reached."}, "422": {"description":"Invalid options."}} }
    },
    "/api/v1/auth/personal-api-tokens/{token_id}": {
      "delete": { "tags": ["auth"], "operationId": "revokePersonalAPIToken", "summary": "Permanently revoke a personal API token you issued", "security": [{"sessionCookie": [], "csrfToken": []}],
        "parameters": [{"name":"token_id","in":"path","required":true,"schema":{"type":"string","format":"uuid"}}],
        "responses": {"204": {"description":"Revoked or already revoked."}, "401": {"description":"Session required."}, "403": {"description":"Origin, CSRF or required Terms check failed."}, "404": {"description":"Token not found."}} }
    },
    "/api/v1/auth/lore-tokens": {
      "get": {
        "tags": ["auth"],
        "summary": "List managed Lore tokens",
        "operationId": "listLoreTokens",
        "responses": {
          "200": {
            "description": "Token metadata (never raw tokens).",
            "content": { "application/json": { "schema": { "type": "array", "items": { "$ref": "#/components/schemas/LoreToken" } } } }
          },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      },
      "post": {
        "tags": ["auth"],
        "summary": "Create a managed Lore token",
        "operationId": "createLoreToken",
        "parameters": [ { "$ref": "#/components/parameters/CSRFToken" } ],
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/CreateLoreTokenRequest" } } }
        },
        "responses": {
          "201": {
            "description": "Token created. The raw token is returned only once.",
            "content": { "application/json": { "schema": { "$ref": "#/components/schemas/CreateLoreTokenResponse" } } }
          },
          "400": { "description": "Malformed body.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "CSRF validation failed.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid token parameters.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/auth/lore-tokens/{id}": {
      "delete": {
        "tags": ["auth"],
        "summary": "Revoke a managed Lore token",
        "operationId": "revokeLoreToken",
        "parameters": [
          { "$ref": "#/components/parameters/LoreTokenID" },
          { "$ref": "#/components/parameters/CSRFToken" }
        ],
        "responses": {
          "204": { "description": "Token revoked." },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Token not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid token ID.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/auth/device": {
      "get": {
        "tags": ["auth"],
        "summary": "Review a pending device authorization",
        "description": "Browser approval step for RFC 8628 device login. Requires a signed-in SourceLab session; the response never includes device code hashes, approving user IDs, or token metadata.",
        "operationId": "getDeviceAuthorization",
        "parameters": [
          {
            "name": "user_code",
            "in": "query",
            "required": true,
            "description": "User code shown by the native Lore client, with or without the display hyphen.",
            "schema": { "type": "string" }
          }
        ],
        "responses": {
          "200": {
            "description": "Current authorization state and requested scopes.",
            "content": { "application/json": { "schema": { "$ref": "#/components/schemas/DeviceAuthorization" } } }
          },
          "400": { "description": "Missing user_code.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Unknown device code.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "410": { "description": "Device code expired.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/auth/device/approve": {
      "post": {
        "tags": ["auth"],
        "summary": "Approve a device authorization",
        "description": "Binds the pending device authorization to the signed-in user.",
        "operationId": "approveDeviceAuthorization",
        "parameters": [ { "$ref": "#/components/parameters/CSRFToken" } ],
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/DeviceDecisionRequest" } } }
        },
        "responses": {
          "200": {
            "description": "Device authorization approved.",
            "content": { "application/json": { "schema": { "$ref": "#/components/schemas/DeviceDecision" } } }
          },
          "400": { "description": "Malformed body or missing user_code.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Device approval disabled by instance policy, Origin not allowed, or CSRF validation failed.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Unknown device code.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "409": { "description": "Device code was already approved or denied.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "410": { "description": "Device code expired.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/auth/device/deny": {
      "post": {
        "tags": ["auth"],
        "summary": "Deny a device authorization",
        "description": "Rejects the pending device authorization. The polling client receives access_denied.",
        "operationId": "denyDeviceAuthorization",
        "parameters": [ { "$ref": "#/components/parameters/CSRFToken" } ],
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/DeviceDecisionRequest" } } }
        },
        "responses": {
          "200": {
            "description": "Device authorization denied.",
            "content": { "application/json": { "schema": { "$ref": "#/components/schemas/DeviceDecision" } } }
          },
          "400": { "description": "Malformed body or missing user_code.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Origin not allowed or CSRF validation failed.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Unknown device code.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "409": { "description": "Device code was already approved or denied.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "410": { "description": "Device code expired.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/lore/oidc/device": {
      "post": {
        "tags": ["auth"],
        "summary": "Start an OIDC device authorization",
        "description": "RFC 8628 device authorization for native Lore clients. Served on the Lore auth listener, not the session-cookie API.",
        "operationId": "authorizeLoreDevice",
        "security": [],
        "requestBody": {
          "required": true,
          "content": {
            "application/x-www-form-urlencoded": {
              "schema": {
                "type": "object",
                "required": ["client_id"],
                "properties": {
                  "client_id": { "type": "string" },
                  "scope": { "type": "string", "example": "lore:read lore:write" }
                }
              }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Device and user codes; the device code is returned only once.",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "required": ["device_code", "user_code", "verification_uri", "verification_uri_complete", "expires_in", "interval"],
                  "properties": {
                    "device_code": { "type": "string" },
                    "user_code": { "type": "string" },
                    "verification_uri": { "type": "string" },
                    "verification_uri_complete": { "type": "string" },
                    "expires_in": { "type": "integer", "example": 600 },
                    "interval": { "type": "integer", "example": 5 }
                  }
                }
              }
            }
          },
          "400": { "description": "Invalid scope or malformed body.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Unknown client_id.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/lore/oidc/token": {
      "post": {
        "tags": ["auth"],
        "summary": "Poll an OIDC device authorization",
        "description": "Device code grant. While pending it returns authorization_pending or slow_down; after approval it returns a Lore access token exactly once.",
        "operationId": "exchangeLoreDeviceCode",
        "security": [],
        "requestBody": {
          "required": true,
          "content": {
            "application/x-www-form-urlencoded": {
              "schema": {
                "type": "object",
                "required": ["grant_type", "client_id", "device_code"],
                "properties": {
                  "grant_type": { "type": "string", "enum": ["urn:ietf:params:oauth:grant-type:device_code"] },
                  "client_id": { "type": "string" },
                  "device_code": { "type": "string" }
                }
              }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Approved device login.",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "required": ["access_token", "token_type", "expires_in"],
                  "properties": {
                    "access_token": { "type": "string" },
                    "token_type": { "type": "string", "example": "Bearer" },
                    "expires_in": { "type": "integer" },
                    "scope": { "type": "string" }
                  }
                }
              }
            }
          },
          "400": { "description": "authorization_pending, slow_down, expired_token, access_denied, invalid_grant, or a parameter error.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Unknown client_id.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/lore/oidc/revoke": {
      "post": {
        "tags": ["auth"],
        "summary": "Revoke a Lore token",
        "description": "RFC 7009 revocation by JWT or JTI. Unknown tokens still return success.",
        "operationId": "revokeLoreOIDCToken",
        "security": [],
        "requestBody": {
          "required": true,
          "content": {
            "application/x-www-form-urlencoded": {
              "schema": {
                "type": "object",
                "properties": {
                  "client_id": { "type": "string" },
                  "token": { "type": "string" },
                  "jti": { "type": "string" }
                }
              }
            }
          }
        },
        "responses": {
          "200": { "description": "Revocation processed." },
          "400": { "description": "Missing token or JTI.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/team-profiles/{slug}": {
      "get": {
        "tags": ["teams"],
        "summary": "Open a team member workspace or public profile",
        "operationId": "getTeamNamespaceProfile",
        "security": [{}, { "sessionCookie": [] }],
        "parameters": [
          { "name": "slug", "in": "path", "required": true, "schema": { "type": "string" } },
          { "name": "view", "in": "query", "schema": { "type": "string", "enum": ["public"] }, "description": "Preview the public profile as a member." },
          { "name": "offset", "in": "query", "schema": { "type": "integer", "minimum": 0 } }
        ],
        "responses": {
          "200": { "description": "Workspace identity or public repository page; only the applicable view's README repository reference is returned." },
          "404": { "description": "Missing or unpublished team for a non-member." },
          "422": { "description": "Invalid view or offset." }
        }
      }
    },
    "/api/v1/teams/{team_id}/profile-visibility": {
      "put": {
        "tags": ["teams"],
        "summary": "Publish or unpublish the team profile as its owner",
        "operationId": "setTeamNamespaceProfileVisibility",
        "parameters": [{ "$ref": "#/components/parameters/TeamNamespaceID" }, { "$ref": "#/components/parameters/CSRFToken" }],
        "requestBody": { "required": true, "content": { "application/json": { "schema": { "type": "object", "required": ["published"], "properties": { "published": { "type": "boolean" } } } } } },
        "responses": {
          "204": { "description": "Visibility updated; no repository permissions changed." },
          "401": { "description": "Sign-in required." },
          "403": { "description": "Not a team owner." },
          "422": { "description": "Missing or invalid visibility choice." }
        }
      }
    },
    "/api/v1/teams": {
      "get": {
        "tags": ["teams"],
        "summary": "List the caller's teams",
        "operationId": "listTeamNamespaces",
        "parameters": [{ "name": "ownership", "in": "query", "schema": { "type": "string", "enum": ["owned"] }, "description": "Restrict results to teams the caller owns." }],
        "responses": {
          "200": {
            "description": "Teams the caller belongs to.",
            "content": { "application/json": { "schema": { "type": "array", "items": { "$ref": "#/components/schemas/TeamNamespace" } } } }
          },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      },
      "post": {
        "tags": ["teams"],
        "summary": "Create a team",
        "operationId": "createTeamNamespace",
        "parameters": [ { "$ref": "#/components/parameters/CSRFToken" } ],
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/TeamNamespaceWrite" } } }
        },
        "responses": {
          "201": { "description": "Team created.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/TeamNamespace" } } } },
          "400": { "description": "Malformed body.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "409": { "description": "Team slug is already in use." },
          "422": { "description": "Invalid slug or name.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/teams/{team_id}": {
      "get": {
        "tags": ["teams"],
        "summary": "Get a team",
        "operationId": "getTeamNamespace",
        "parameters": [ { "$ref": "#/components/parameters/TeamNamespaceID" } ],
        "responses": {
          "200": { "description": "Team.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/TeamNamespace" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Not a member.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Team not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid team ID.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      },
      "put": {
        "tags": ["teams"],
        "summary": "Update a team",
        "operationId": "updateTeamNamespace",
        "parameters": [ { "$ref": "#/components/parameters/TeamNamespaceID" }, { "$ref": "#/components/parameters/CSRFToken" } ],
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/TeamNamespaceWrite" } } }
        },
        "responses": {
          "200": { "description": "Updated team.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/TeamNamespace" } } } },
          "400": { "description": "Malformed body.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Team not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      },
      "delete": {
        "tags": ["teams"],
        "summary": "Delete a team",
        "operationId": "deleteTeamNamespace",
        "parameters": [ { "$ref": "#/components/parameters/TeamNamespaceID" }, { "$ref": "#/components/parameters/CSRFToken" } ],
        "responses": {
          "204": { "description": "Team deleted." },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Team not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/teams/{team_id}/members": {
      "get": {
        "tags": ["teams"],
        "summary": "List memberships",
        "operationId": "listMemberships",
        "parameters": [ { "$ref": "#/components/parameters/TeamNamespaceID" } ],
        "responses": {
          "200": { "description": "Memberships.", "content": { "application/json": { "schema": { "type": "array", "items": { "$ref": "#/components/schemas/Membership" } } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      },
      "post": {
        "tags": ["teams"],
        "summary": "Add a membership",
        "operationId": "addMembership",
        "parameters": [ { "$ref": "#/components/parameters/TeamNamespaceID" }, { "$ref": "#/components/parameters/CSRFToken" } ],
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/MembershipCreate" } } }
        },
        "responses": {
          "201": { "description": "Membership created.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Membership" } } } },
          "400": { "description": "Malformed body or unknown role.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "No active account matches." },
          "409": { "description": "A concurrent request already added this membership." },
          "422": { "description": "Invalid account identifier or role, or existing membership." }
        }
      }
    },
    "/api/v1/teams/{team_id}/members/{membership_id}": {
      "put": {
        "tags": ["teams"],
        "summary": "Update a membership role",
        "operationId": "updateMembershipRole",
        "parameters": [
          { "$ref": "#/components/parameters/TeamNamespaceID" },
          { "$ref": "#/components/parameters/MembershipID" },
          { "$ref": "#/components/parameters/CSRFToken" }
        ],
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/MembershipUpdate" } } }
        },
        "responses": {
          "200": { "description": "Updated membership.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Membership" } } } },
          "400": { "description": "Malformed body or unknown role.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Membership not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      },
      "delete": {
        "tags": ["teams"],
        "summary": "Remove a membership",
        "operationId": "removeMembership",
        "parameters": [
          { "$ref": "#/components/parameters/TeamNamespaceID" },
          { "$ref": "#/components/parameters/MembershipID" },
          { "$ref": "#/components/parameters/CSRFToken" }
        ],
        "responses": {
          "204": { "description": "Membership removed." },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Membership not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/teams/{team_id}/access-groups": {
      "get": {"tags": ["teams"], "summary": "List access groups for a team and eligible repositories", "operationId": "listAccessGroups", "parameters": [{"$ref": "#/components/parameters/TeamNamespaceID"}], "responses": {"200": {"description": "List access groups for a team and eligible repositories", "content": {"application/json": {"schema": {"type": "object", "required": ["access_groups", "repositories"], "properties": {"access_groups": {"type": "array", "items": {"$ref": "#/components/schemas/AccessGroup"}}, "repositories": {"type": "array", "items": {"$ref": "#/components/schemas/AccessGroupRepository"}}}}}}}, "400": {"description": "Malformed request.", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}, "401": {"description": "Authentication or valid mutation session required.", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}, "403": {"description": "Only team owners may manage access groups.", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}, "409": {"description": "Duplicate name or stale/ineligible selection; no changes were saved.", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}, "422": {"description": "Invalid inputs.", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}}},
      "post": {"tags": ["teams"], "summary": "Create an access group for a team", "operationId": "createAccessGroup", "parameters": [{"$ref": "#/components/parameters/TeamNamespaceID"}, {"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"$ref": "#/components/schemas/AccessGroupWrite"}}}}, "responses": {"201": {"description": "Create an access group for a team", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/AccessGroup"}}}}, "400": {"description": "Malformed request.", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}, "401": {"description": "Authentication or valid mutation session required.", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}, "403": {"description": "Only team owners may manage access groups.", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}, "409": {"description": "Duplicate name or stale/ineligible selection; no changes were saved.", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}, "422": {"description": "Invalid inputs.", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}}}
    },
    "/api/v1/teams/{team_id}/access-groups/{access_group_id}": {
      "put": {"tags": ["teams"], "summary": "Replace a team name and grants atomically", "operationId": "replaceAccessGroup", "parameters": [{"$ref": "#/components/parameters/TeamNamespaceID"}, {"name": "access_group_id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}, {"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"allOf": [{"$ref": "#/components/schemas/AccessGroupWrite"}, {"type": "object", "required": ["revision"]}]}}}}, "responses": {"200": {"description": "Replace a team name and grants atomically", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/AccessGroup"}}}}, "400": {"description": "Malformed request.", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}, "401": {"description": "Authentication or valid mutation session required.", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}, "403": {"description": "Only team owners may manage access groups.", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}, "409": {"description": "Duplicate name or stale/ineligible selection; no changes were saved.", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}, "422": {"description": "Invalid inputs.", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}}},
      "delete": {"tags": ["teams"], "summary": "Delete a team and revoke its grants", "operationId": "deleteAccessGroup", "parameters": [{"$ref": "#/components/parameters/TeamNamespaceID"}, {"name": "access_group_id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}, {"name": "revision", "in": "query", "required": true, "schema": {"type": "string", "format": "uuid"}}, {"$ref": "#/components/parameters/CSRFToken"}], "responses": {"204": {"description": "Delete a team and revoke its grants"}, "400": {"description": "Malformed request.", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}, "401": {"description": "Authentication or valid mutation session required.", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}, "403": {"description": "Only team owners may manage access groups.", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}, "409": {"description": "Duplicate name or stale/ineligible selection; no changes were saved.", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}, "422": {"description": "Invalid inputs.", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}}}
    },
    "/api/v1/teams/{org}/webhooks": {
      "get":{"tags":["teams"],"operationId":"listTeamNamespaceWebhooks","summary":"List signed release webhooks for an owned team","parameters":[{"name":"org","in":"path","required":true,"schema":{"type":"string","format":"uuid"}}],"responses":{"200":{"description":"Webhook endpoints and event names, without secrets. Includes delivery_pause_reason: empty for enabled, instance_policy for paused delivery, or instance_read_only."},"404":{"description":"Team webhook management unavailable."}}},
      "post":{"tags":["teams"],"operationId":"createTeamNamespaceWebhook","summary":"Add a team release webhook","parameters":[{"$ref":"#/components/parameters/CSRFToken"},{"name":"org","in":"path","required":true,"schema":{"type":"string","format":"uuid"}}],"requestBody":{"required":true,"content":{"application/json":{"schema":{"type":"object","required":["url","secret"],"properties":{"url":{"type":"string","format":"uri"},"secret":{"type":"string","minLength":32,"maxLength":256,"writeOnly":true},"events":{"type":"array","items":{"type":"string","enum":["release.published"]}}}}}}},"responses":{"201":{"description":"Endpoint created, without its secret."},"404":{"description":"Team webhook management unavailable."},"409":{"description":"Endpoint limit reached."},"422":{"description":"Invalid URL, signing secret or subscription."}}}
    },
    "/api/v1/teams/{org}/webhooks/{hook}": {
      "delete":{"tags":["teams"],"operationId":"deleteTeamNamespaceWebhook","summary":"Remove a team webhook and its queue","parameters":[{"$ref":"#/components/parameters/CSRFToken"},{"name":"org","in":"path","required":true,"schema":{"type":"string","format":"uuid"}},{"name":"hook","in":"path","required":true,"schema":{"type":"string","format":"uuid"}}],"responses":{"204":{"description":"Removed."},"404":{"description":"Webhook not found."}}}
    },
    "/api/v1/teams/{org}/webhooks/{hook}/deliveries": {
      "get":{"tags":["teams"],"operationId":"listTeamNamespaceWebhookDeliveries","summary":"List recent team delivery outcomes","parameters":[{"name":"org","in":"path","required":true,"schema":{"type":"string","format":"uuid"}},{"name":"hook","in":"path","required":true,"schema":{"type":"string","format":"uuid"}}],"responses":{"200":{"description":"Delivery outcomes without payloads or signing secrets. Includes delivery_pause_reason: empty for enabled, instance_policy for paused delivery, or instance_read_only."},"404":{"description":"Webhook not found."}}}
    },
    "/api/v1/teams/{org}/webhooks/{hook}/ping": {
      "post":{"tags":["teams"],"operationId":"pingTeamNamespaceWebhook","summary":"Queue a signed test delivery","parameters":[{"$ref":"#/components/parameters/CSRFToken"},{"name":"org","in":"path","required":true,"schema":{"type":"string","format":"uuid"}},{"name":"hook","in":"path","required":true,"schema":{"type":"string","format":"uuid"}}],"responses":{"202":{"description":"Queued."},"404":{"description":"Webhook not found."},"409":{"description":"Endpoint paused or queue full."}}}
    },
    "/api/v1/teams/{org}/webhooks/{hook}/deliveries/{delivery}/retry": {
      "post":{"tags":["teams"],"operationId":"retryTeamNamespaceWebhookDelivery","summary":"Queue one additional attempt of the same delivery","parameters":[{"$ref":"#/components/parameters/CSRFToken"},{"name":"org","in":"path","required":true,"schema":{"type":"string","format":"uuid"}},{"name":"hook","in":"path","required":true,"schema":{"type":"string","format":"uuid"}},{"name":"delivery","in":"path","required":true,"schema":{"type":"string","format":"uuid"}}],"responses":{"202":{"description":"Queued with the original delivery ID and payload."},"404":{"description":"Delivery not found."},"409":{"description":"Delivery is not eligible for retry."}}}
    },
    "/api/v1/teams/{team_id}/projects": {
      "get": {
        "tags": ["projects"],
        "summary": "List projects in a team",
        "operationId": "listProjects",
        "parameters": [ { "$ref": "#/components/parameters/TeamNamespaceID" } ],
        "responses": {
          "200": { "description": "Projects.", "content": { "application/json": { "schema": { "type": "array", "items": { "$ref": "#/components/schemas/Project" } } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      },
      "post": {
        "tags": ["projects"],
        "summary": "Create a project",
        "operationId": "createProject",
        "parameters": [ { "$ref": "#/components/parameters/TeamNamespaceID" }, { "$ref": "#/components/parameters/CSRFToken" } ],
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/ProjectWrite" } } }
        },
        "responses": {
          "201": { "description": "Project created.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Project" } } } },
          "400": { "description": "Malformed body.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid slug or name.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/teams/{team_id}/projects/{project_id}": {
      "get": {
        "tags": ["projects"],
        "summary": "Get a project",
        "operationId": "getProject",
        "parameters": [ { "$ref": "#/components/parameters/TeamNamespaceID" }, { "$ref": "#/components/parameters/ProjectID" } ],
        "responses": {
          "200": { "description": "Project.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Project" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Project not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      },
      "put": {
        "tags": ["projects"],
        "summary": "Update a project",
        "operationId": "updateProject",
        "parameters": [ { "$ref": "#/components/parameters/TeamNamespaceID" }, { "$ref": "#/components/parameters/ProjectID" }, { "$ref": "#/components/parameters/CSRFToken" } ],
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/ProjectWrite" } } }
        },
        "responses": {
          "200": { "description": "Updated project.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Project" } } } },
          "400": { "description": "Malformed body.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Project not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      },
      "delete": {
        "tags": ["projects"],
        "summary": "Delete a project",
        "operationId": "deleteProject",
        "parameters": [ { "$ref": "#/components/parameters/TeamNamespaceID" }, { "$ref": "#/components/parameters/ProjectID" }, { "$ref": "#/components/parameters/CSRFToken" } ],
        "responses": {
          "204": { "description": "Project deleted." },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Project not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/user/projects": {
      "get": {
        "tags": ["projects"],
        "summary": "List the caller's projects across teams",
        "operationId": "listUserProjects",
        "responses": {
          "200": { "description": "Projects.", "content": { "application/json": { "schema": { "type": "array", "items": { "$ref": "#/components/schemas/Project" } } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/teams/{team_id}/visibility-defaults": {
      "parameters": [
        { "name": "team_id", "in": "path", "required": true, "schema": { "type": "string", "format": "uuid" } }
      ],
      "get": {
        "tags": ["projects"],
        "summary": "Inspect Team repository visibility",
        "operationId": "getTeamRepositoryVisibility",
        "responses": {
          "200": { "description": "Team default, instance default, effective default and Team restriction.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/TeamRepositoryVisibility" } } } },
          "401": { "description": "Authentication required." },
          "403": { "description": "Only active Team owners can inspect this policy." }
        }
      },
      "put": {
        "tags": ["projects"],
        "summary": "Update Team repository visibility",
        "description": "Supply the default, the privacy restriction, or both. Existing repository visibility is unchanged. Instance-wide restrictions continue to apply.",
        "operationId": "updateTeamRepositoryVisibility",
        "requestBody": { "required": true, "content": { "application/json": { "schema": {
          "type": "object",
          "minProperties": 1,
          "additionalProperties": false,
          "properties": {
            "default": { "type": "string", "enum": ["inherit", "public", "private"] },
            "require_private": { "type": "boolean" }
          }
        } } } },
        "responses": {
          "200": { "description": "Updated visibility policy.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/TeamRepositoryVisibility" } } } },
          "401": { "description": "Authentication required." },
          "403": { "description": "Only active Team owners can change this policy." },
          "422": { "description": "Invalid visibility policy." }
        }
      }
    },
    "/api/v1/user/repository-destinations": {
      "get": {
        "tags": ["projects"],
        "summary": "List projects where the caller can create repositories",
        "description": "Includes ordinary projects where the caller is a maintainer or owner and governed projects where the caller has a named creation grant. Only callers permitted by instance policy may load destinations or initialize a first personal project.",
        "operationId": "listRepositoryDestinations",
        "responses": {
          "200": { "description": "Available destinations.", "content": { "application/json": { "schema": { "type": "array", "items": {
            "allOf": [
              { "$ref": "#/components/schemas/Project" },
              { "type": "object", "required": ["team_name", "team_slug", "personal_default"], "properties": {
                "team_name": { "type": "string" },
                "team_slug": { "type": "string" },
                "personal_default": { "type": "boolean" },
                "default_visibility": { "type": "string", "enum": ["public", "private"], "description": "Effective initial visibility, subject to instance publication authorization." },
                "require_private": { "type": "boolean", "default": false, "description": "The owning Team enforces private visibility for newly published repositories." }
              } }
            ]
          } } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Instance policy does not permit this caller to create repositories.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "500": { "description": "Internal error.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/user/default-project": {
      "get": {
        "tags": ["projects"],
        "summary": "Get or create the caller's default project",
        "operationId": "getOrCreateDefaultProject",
        "responses": {
          "200": { "description": "Existing or newly created default project.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Project" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "500": { "description": "Internal error.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/projects/{project_id}/repos": {
      "get": {
        "tags": ["repositories"],
        "summary": "List repositories in a project",
        "operationId": "listProjectRepositories",
        "security": [ {}, { "sessionCookie": [] } ],
        "parameters": [ { "$ref": "#/components/parameters/ProjectID" } ],
        "responses": {
          "200": { "description": "Public repositories, plus private ones the caller may view.", "content": { "application/json": { "schema": { "type": "array", "items": { "$ref": "#/components/schemas/Repository" } } } } },
          "422": { "description": "Invalid project ID.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      },
      "post": {
        "tags": ["repositories"],
        "summary": "Create a repository",
        "operationId": "createRepository",
        "parameters": [ { "$ref": "#/components/parameters/ProjectID" }, { "$ref": "#/components/parameters/CSRFToken" } ],
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/RepositoryCreate" } } }
        },
        "responses": {
          "201": { "description": "Repository provisioned.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Repository" } } } },
          "400": { "description": "Malformed body.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "409": { "description": "Repository slug or template selection conflicts with current state.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid repository options, unsupported license, or template combined with separate initial files.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "413": { "description": "The selected template exceeds its byte or path limit." },
          "502": { "description": "Native initialization failed; the repository was not published.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "503": { "description": "Lore integration unavailable.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "507": { "description": "Insufficient space for native template staging." }
        }
      }
    },
    "/api/v1/repos/by-path/{owner}/{slug}": {
      "get": {
        "tags": ["repositories"],
        "summary": "Get a repository by owner and slug",
        "operationId": "getRepositoryByPath",
        "security": [ {}, { "sessionCookie": [] } ],
        "parameters": [ { "$ref": "#/components/parameters/Owner" }, { "$ref": "#/components/parameters/Slug" } ],
        "responses": {
          "200": { "description": "Repository.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Repository" } } } },
          "404": { "description": "Repository not found or not visible.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/repos/{repo_id}": {
      "get": {
        "tags": ["repositories"],
        "summary": "Get a repository",
        "operationId": "getRepository",
        "x-personal-api-scope": "repository:read",
        "security": [ {}, { "sessionCookie": [] }, { "personalAPIBearer": [] } ],
        "parameters": [ { "$ref": "#/components/parameters/RepoID" } ],
        "responses": {
          "200": { "description": "Repository.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Repository" } } } },
          "404": { "description": "Repository not found or not visible.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid repository ID.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      },
      "patch": {
        "tags": ["repositories"],
        "summary": "Update a repository",
        "operationId": "updateRepository",
        "parameters": [ { "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/CSRFToken" } ],
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/RepositoryUpdate" } } }
        },
        "responses": {
          "200": { "description": "Updated repository.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Repository" } } } },
          "400": { "description": "Malformed body.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Repository not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid slug or visibility.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      },
      "delete": {
        "tags": ["repositories"],
        "summary": "Delete a repository",
        "operationId": "deleteRepository",
        "parameters": [ { "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/CSRFToken" } ],
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/RepositoryDelete" } } }
        },
        "responses": {
          "204": { "description": "Repository deleted." },
          "400": { "description": "Malformed body.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions, read-only instance, or managed repository deletion paused by the instance or owning shared Team.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Repository not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "The confirmation name does not match.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "502": { "description": "Native Lore deletion failed; the repository row is preserved for retry.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/repos/{repo_id}/open-counts": {
      "get": {
        "tags": ["repositories"],
        "summary": "Count visible open issues and pull requests in one repository",
        "operationId": "getRepositoryNavigationCounts",
        "parameters": [{"$ref": "#/components/parameters/RepoID"}],
        "responses": {
          "200": {
            "description": "Open counts for readable repositories, with null for disabled features.",
            "content": {"application/json": {"schema": {
              "type": "object",
              "required": ["open_issues", "open_pull_requests"],
              "properties": {
                "open_issues": {"type": "integer", "minimum": 0, "nullable": true},
                "open_pull_requests": {"type": "integer", "minimum": 0, "nullable": true}
              }
            }}}
          },
          "404": {"description": "Repository is not available to this viewer."},
          "422": {"description": "Invalid repository ID."}
        }
      }
    },
    "/api/v1/repos/{repo_id}/permissions": {
      "get": {
        "tags": ["repositories"],
        "summary": "Get the caller's repository permissions",
        "operationId": "getRepositoryPermissions",
        "parameters": [ { "$ref": "#/components/parameters/RepoID" } ],
        "responses": {
          "200": { "description": "Effective permissions and feature flags.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/RepositoryPermissions" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Repository not found or not visible.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid repository ID.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/repos/{repo_id}/access-tokens": {
      "parameters": [ { "$ref": "#/components/parameters/RepoID" } ],
      "get": {
        "tags": ["repositories"],
        "summary": "List repository-scoped native Lore token metadata",
        "description": "Requires repository administration. The bearer credential is never included.",
        "operationId": "listRepositoryAccessTokens",
        "responses": {
          "200": { "description": "Token metadata, whether native token creation is available, and max_expiry_days (the current instance maximum)." },
          "401": { "description": "Authentication required." },
          "403": { "description": "Repository administration permission required." },
          "404": { "description": "Repository not found." }
        }
      },
      "post": {
        "tags": ["repositories"],
        "summary": "Create a repository-scoped native Lore access token",
        "description": "Requires repository administration. Returns a signed bearer only this once; it is restricted to the repository and cannot authenticate to this web API.",
        "operationId": "createRepositoryAccessToken",
        "parameters": [ { "$ref": "#/components/parameters/CSRFToken" } ],
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": {
                "type": "object",
                "required": ["name", "expires_in_days"],
                "properties": {
                  "name": { "type": "string", "minLength": 1, "maxLength": 100 },
                  "expires_in_days": { "type": "integer", "minimum": 1, "maximum": 365, "description": "Must not exceed the current max_expiry_days from GET." },
                  "mode": { "type": "string", "enum": ["read", "mirror_write"], "default": "read" }
                }
              }
            }
          }
        },
        "responses": {
          "201": { "description": "Token metadata and one-time bearer in the token field." },
          "401": { "description": "Authentication required." },
          "403": { "description": "Repository administration permission required." },
          "404": { "description": "Repository not found." },
          "409": { "description": "Native repository access is unavailable." },
          "422": { "description": "Invalid token name, expiry or repository ID." }
        }
      }
    },
    "/api/v1/repos/{repo_id}/access-tokens/{token_id}": {
      "delete": {
        "tags": ["repositories"],
        "summary": "Revoke a repository-scoped native Lore token",
        "operationId": "revokeRepositoryAccessToken",
        "parameters": [
          { "$ref": "#/components/parameters/RepoID" },
          { "$ref": "#/components/parameters/CSRFToken" },
          { "name": "token_id", "in": "path", "required": true, "schema": { "type": "string", "format": "uuid" } }
        ],
        "responses": {
          "204": { "description": "Revoked." },
          "401": { "description": "Authentication required." },
          "403": { "description": "Repository administration permission required." },
          "404": { "description": "Repository or active token not found." }
        }
      }
    },
    "/api/v1/repos/{repo_id}/audit-log": {
      "get": {
        "tags": ["repositories"],
        "summary": "List recorded repository administration events",
        "operationId": "getRepositoryAuditLog",
        "parameters": [
          { "name": "repo_id", "in": "path", "required": true, "schema": { "type": "string", "format": "uuid" } },
          { "name": "offset", "in": "query", "schema": { "type": "integer", "minimum": 0, "maximum": 10000 } }
        ],
        "responses": {
          "200": { "description": "Newest events first; requires current repository administration permission.", "content": { "application/json": { "schema": {
            "type": "object", "required": ["items", "next_offset"], "properties": {
              "items": { "type": "array", "items": { "type": "object", "required": ["id", "action", "actor_id", "actor_kind", "actor", "occurred_at"], "properties": {
                "id": { "type": "string", "format": "uuid" }, "action": { "type": "string" }, "actor_id": { "type": "string", "format": "uuid" },
                "actor_kind": { "type": "string", "enum": ["user", "bot"] },
                "actor": { "type": "string", "description": "Current username, empty for a deleted account, or a label bot's name at the time of the event." },
                "issue_id": { "type": "string", "format": "uuid", "description": "Exact issue acted on by a label bot, when recorded." },
                "label_id": { "type": "string", "format": "uuid", "description": "Exact label added by a label bot, when recorded." },
                "occurred_at": { "type": "string", "format": "date-time" }
              } } },
              "next_offset": { "type": "integer", "nullable": true }
            }
          } } } },
          "400": { "description": "Invalid page offset." },
          "401": { "description": "Authentication required." },
          "403": { "description": "Repository administration permission required." },
          "404": { "description": "Repository not found." },
          "422": { "description": "Invalid repository ID." }
        }
      }
    },
    "/api/v1/repos/{repo_id}/packages": {
      "parameters": [ { "$ref": "#/components/parameters/RepoID" } ],
      "get": {
        "tags": ["repositories"],
        "summary": "List repository package versions",
        "operationId": "listRepositoryPackages",
        "parameters": [
          { "name": "limit", "in": "query", "schema": { "type": "integer", "minimum": 0, "maximum": 50, "default": 20 }, "description": "Use zero to request only the total and permissions." },
          { "name": "offset", "in": "query", "schema": { "type": "integer", "minimum": 0, "maximum": 256 } },
          { "name": "id", "in": "query", "schema": { "type": "string", "format": "uuid" }, "description": "Return only a specific package version." }
        ],
        "responses": {
          "200": { "description": "Package version metadata and download URLs, total, publishing permission, and maximum file size. Never includes the file bytes." },
          "404": { "description": "Repository is not visible or the requested package version does not exist." }
        }
      },
      "post": {
        "tags": ["repositories"],
        "summary": "Publish an immutable generic repository package version",
        "operationId": "publishRepositoryPackage",
        "parameters": [ { "$ref": "#/components/parameters/CSRFToken" } ],
        "requestBody": {
          "required": true,
          "content": { "multipart/form-data": { "schema": {
            "type": "object",
            "required": ["name", "version", "file"],
            "properties": {
              "name": { "type": "string", "maxLength": 64 },
              "version": { "type": "string", "maxLength": 64 },
              "file": { "type": "string", "format": "binary", "description": "One non-empty file, up to 8 MiB." }
            }
          } } }
        },
        "responses": {
          "201": { "description": "Published package metadata, SHA-256 digest and download URL." },
          "401": { "description": "Authentication required." },
          "403": { "description": "Repository administration permission required." },
          "404": { "description": "Repository is not visible." },
          "409": { "description": "Version already exists, repository is read-only, or quota is exhausted." },
          "413": { "description": "Upload exceeds the allowed size." },
          "422": { "description": "Invalid package form." }
        }
      }
    },
    "/api/v1/repos/{repo_id}/packages/{package_id}": {
      "delete": {
        "tags": ["repositories"],
        "summary": "Remove a package payload while reserving its immutable version",
        "operationId": "removeRepositoryPackage",
        "parameters": [
          { "$ref": "#/components/parameters/RepoID" },
          { "$ref": "#/components/parameters/CSRFToken" },
          { "name": "package_id", "in": "path", "required": true, "schema": { "type": "string", "format": "uuid" } }
        ],
        "responses": {
          "204": { "description": "File removed. That package name and version cannot be re-used." },
          "401": { "description": "Authentication required." },
          "403": { "description": "Repository administration permission required." },
          "404": { "description": "Repository or package not found." },
          "409": { "description": "Repository is read-only." }
        }
      }
    },
    "/api/v1/repos/{repo_id}/package-download": {
      "get": {
        "tags": ["repositories"],
        "summary": "Download an integrity-verified package file as an attachment",
        "operationId": "downloadRepositoryPackage",
        "parameters": [
          { "$ref": "#/components/parameters/RepoID" },
          { "name": "id", "in": "query", "required": true, "schema": { "type": "string", "format": "uuid" } }
        ],
        "responses": {
          "200": { "description": "Package file attachment.", "content": { "application/octet-stream": { "schema": { "type": "string", "format": "binary" } } } },
          "206": { "description": "Requested byte range of the integrity-verified attachment." },
          "404": { "description": "Repository or package is not visible." },
          "503": { "description": "Package file unavailable or could not be verified." }
        }
      }
    },
    "/api/v1/repository-templates": {
      "get": {
        "tags": ["repositories"],
        "summary": "Find shared public repository templates",
        "operationId": "listRepositoryTemplates",
        "parameters": [
          { "name": "q", "in": "query", "schema": { "type": "string", "maxLength": 100 }, "description": "Optional literal name or owner search." },
          { "name": "after", "in": "query", "schema": { "type": "string", "maxLength": 292 }, "description": "The next_after cursor from the previous page (up to ten items per page)." }
        ],
        "responses": {
          "200": { "description": "Public routing metadata only. Use the exact template selection endpoint before sending a creation request.", "content": { "application/json": { "schema": {
            "type": "object", "required": ["items", "next_after"], "properties": {
              "items": { "type": "array", "items": { "type": "object", "required": ["id", "owner", "slug"], "properties": {
                "id": { "type": "string", "format": "uuid" }, "owner": { "type": "string" }, "slug": { "type": "string" }
              } } },
              "next_after": { "type": ["string", "null"] }
            }
          } } } },
          "400": { "description": "Invalid search or cursor." },
          "401": { "description": "Authentication required." },
          "403": { "description": "Instance policy does not permit the account to create repositories." },
          "503": { "description": "Native repository templates are unavailable." }
        }
      }
    },
    "/api/v1/repos/{repo_id}/template": {
      "get": {
        "tags": ["repositories"],
        "summary": "Read the exact default revision of a shared public template",
        "operationId": "getRepositoryTemplate",
        "parameters": [{ "$ref": "#/components/parameters/RepoID" }],
        "responses": {
          "200": { "description": "Pinned source selection.", "content": { "application/json": { "schema": { "allOf": [
            { "$ref": "#/components/schemas/RepositoryTemplatePin" },
            { "type": "object", "required": ["owner", "slug"], "properties": { "owner": { "type": "string" }, "slug": { "type": "string" } } }
          ] } } } },
          "401": { "description": "Authentication required." },
          "403": { "description": "Instance is read-only." },
          "404": { "description": "No currently shared public template is visible to this account." },
          "409": { "description": "Sharing changed or the default branch has no verified revision." },
          "422": { "description": "Invalid repository ID." },
          "429": { "description": "Native verification capacity is busy." },
          "503": { "description": "The exact native template revision could not be verified." }
        }
      }
    },
    "/api/v1/repos/{repo_id}/template-sharing": {
      "get": {
        "tags": ["repositories"],
        "summary": "Read template sharing settings",
        "operationId": "getRepositoryTemplateSharing",
        "parameters": [{ "$ref": "#/components/parameters/RepoID" }],
        "responses": {
          "200": { "description": "Current repository template sharing settings.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/RepositoryTemplateSharing" } } } },
          "401": { "description": "Authentication required." },
          "403": { "description": "Repository administration required." },
          "404": { "description": "Repository not found or not visible." },
          "422": { "description": "Invalid repository ID." }
        }
      },
      "put": {
        "tags": ["repositories"],
        "summary": "Enable or revoke explicit public template sharing",
        "operationId": "putRepositoryTemplateSharing",
        "parameters": [{ "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/CSRFToken" }],
        "requestBody": { "required": true, "content": { "application/json": { "schema": { "$ref": "#/components/schemas/RepositoryTemplateSharingChange" } } } },
        "responses": {
          "200": { "description": "Current repository template sharing settings.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/RepositoryTemplateSharing" } } } },
          "400": { "description": "Malformed request." },
          "401": { "description": "Authentication required." },
          "403": { "description": "Repository administration required or instance is read-only." },
          "404": { "description": "Repository not found or not visible." },
          "409": { "description": "Sharing has changed or the repository is not eligible." },
          "422": { "description": "Invalid repository ID or sharing selection." }
        }
      }
    },
    "/api/v1/repos/{repo_id}/settings": {
      "get": {
        "tags": ["repositories"],
        "summary": "Get repository administration settings",
        "operationId": "getRepositorySettings",
        "parameters": [ { "$ref": "#/components/parameters/RepoID" },
          { "name": "include_storage", "in": "query", "schema": { "type": "boolean", "default": true }, "description": "Set false to skip the legacy workspace probe. Use /usage to measure the pinned default-branch tree." } ],
        "responses": {
          "200": { "description": "Settings, collaborators, owner, and storage statistics.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/RepositorySettings" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Repository not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/repos/{repo_id}/languages": {
      "get": {
        "tags": ["browse"],
        "summary": "Measure languages at an immutable Lore revision",
        "description": "Requires repository read access. Measures recognised filenames by logical file size; unknown and non-source extensions are excluded.",
        "operationId": "getRepositoryLanguages",
        "security": [],
        "parameters": [{"$ref": "#/components/parameters/PublicCodeBranch"},  { "$ref": "#/components/parameters/RepoID" },
          { "name": "revision", "in": "query", "required": true, "schema": { "type": "string", "pattern": "^[0-9a-fA-F]{64}$" } } ],
        "responses": {
          "200": { "description": "Recognised source bytes partitioned by language.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/RepositoryLanguages" } } } },
          "404": { "description": "Repository not found or private.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "409": { "description": "Repository is not provisioned.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid repository ID or revision.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "503": { "description": "No verifiable measurement is available or scans are busy.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/repos/{repo_id}/watch": {
      "get": {
        "tags": ["repositories"],
        "summary": "Get repository watcher count and current viewer status",
        "operationId": "getRepositoryWatch",
        "security": [],
        "parameters": [ { "$ref": "#/components/parameters/RepoID" } ],
        "responses": { "200": { "description": "An aggregate watcher count and whether the current caller is watching." }, "404": { "description": "Repository not found or private." } }
      },
      "put": {
        "tags": ["repositories"],
        "summary": "Watch a readable repository for new SourceLab web collaboration",
        "operationId": "watchRepository",
        "parameters": [ { "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/CSRFToken" } ],
        "responses": { "200": { "description": "The caller is watching. No notifications are backfilled." }, "401": { "description": "Authentication required." }, "404": { "description": "Repository not found or private." } }
      },
      "delete": {
        "tags": ["repositories"],
        "summary": "Unwatch a repository and clear its notifications from the caller's inbox",
        "operationId": "unwatchRepository",
        "parameters": [ { "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/CSRFToken" } ],
        "responses": { "200": { "description": "The caller is not watching." }, "401": { "description": "Authentication required." }, "404": { "description": "Repository not found or private." } }
      }
    },
    "/api/v1/user/work/email-notification-preferences": {"get": {"tags": ["work"], "operationId": "getIssueEmailPreference", "summary": "Read your private watched issue email preference", "responses": {"200": {"description": "Current private email preference.", "content": {"application/json": {"schema": {"type": "object", "required": ["issue_opened", "verified", "can_enable", "can_disable"], "properties": {"issue_opened": {"type": "boolean"}, "verified": {"type": "boolean"}, "can_enable": {"type": "boolean"}, "can_disable": {"type": "boolean"}, "reason": {"type": "string"}}}}}}, "401": {"description": "Authentication required."}, "503": {"description": "Could not load preferences."}}}},
    "/api/v1/user/work/email-notification-preferences/issue-opened": {"put": {"tags": ["work"], "operationId": "setIssueEmailPreference", "summary": "Opt in or out of future new-issue email", "description": "Off by default and separate from in-app preferences. Enabling requires a verified current address and instance opt-in. No historical events are queued.", "parameters": [{"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["enabled"], "additionalProperties": false, "properties": {"enabled": {"type": "boolean"}}}}}}, "responses": {"200": {"description": "Current private email preference.", "content": {"application/json": {"schema": {"type": "object", "required": ["issue_opened", "verified", "can_enable", "can_disable"], "properties": {"issue_opened": {"type": "boolean"}, "verified": {"type": "boolean"}, "can_enable": {"type": "boolean"}, "can_disable": {"type": "boolean"}, "reason": {"type": "string"}}}}}}, "400": {"description": "Expected an enabled boolean."}, "401": {"description": "Authentication required."}, "403": {"description": "Permission or origin/CSRF denied, or writes paused."}, "409": {"description": "Email is paused or address is not verified."}, "503": {"description": "Could not save preferences."}}}},
    "/api/v1/user/work/notification-preferences": {"get":{"tags":["work"],"operationId":"getNotificationPreferences","summary":"Read your in-app watched-repository notification preferences","responses":{"200":{"description":"All categories are enabled by default.","content":{"application/json":{"schema":{"type":"object","required":["enabled"],"properties":{"enabled":{"type":"object","required":["issues","pull_requests","reviews"],"properties":{"issues":{"type":"boolean"},"pull_requests":{"type":"boolean"},"reviews":{"type":"boolean"}}}}}}}},"401":{"description":"Authentication required."}}}},
    "/api/v1/user/work/notification-preferences/{category}": {"put":{"tags":["work"],"operationId":"setNotificationPreference","summary":"Save one private in-app notification preference","parameters":[{"name":"category","in":"path","required":true,"schema":{"type":"string","enum":["issues","pull_requests","reviews"]}},{"$ref":"#/components/parameters/CSRFToken"}],"requestBody":{"required":true,"description":"Enable or hide this notification category without deleting read marks.","content":{"application/json":{"schema":{"type":"object","required":["enabled"],"properties":{"enabled":{"type":"boolean"}}}}}},"responses":{"200":{"description":"The saved preference.","content":{"application/json":{"schema":{"type":"object","required":["enabled"],"properties":{"enabled":{"type":"boolean"}}}}}},"400":{"description":"Expected an enabled boolean."},"401":{"description":"Valid session and CSRF required."},"404":{"description":"Unknown category."}}}},
    "/api/v1/user/work/notifications": {
      "get": {
        "tags": ["repositories"],
        "summary": "List in-app notifications for watched repositories",
        "description": "Only SourceLab web issues, pull requests and supported discussion events from other users. Current read access is required.",
        "operationId": "getRepositoryNotifications",
        "parameters": [ { "name": "offset", "in": "query", "schema": { "type": "integer", "minimum": 0, "maximum": 5000 } } ],
        "responses": { "200": { "description": "A page of notifications with per-item read status." }, "401": { "description": "Authentication required." } }
      }
    },
    "/api/v1/user/work/notifications/{kind}/{event_id}/read": {
      "put": {
        "tags": ["repositories"],
        "summary": "Mark a notification as read",
        "operationId": "markRepositoryNotificationRead",
        "parameters": [
          { "name": "kind", "in": "path", "required": true, "schema": { "type": "string" } },
          { "name": "event_id", "in": "path", "required": true, "schema": { "type": "string", "format": "uuid" } },
          { "$ref": "#/components/parameters/CSRFToken" }
        ],
        "responses": { "204": { "description": "Notification marked as read." }, "401": { "description": "Authentication required." }, "404": { "description": "Notification is not visible to the caller." } }
      }
    },
    "/api/v1/repos/{repo_id}/custom-properties": {
      "parameters": [{ "$ref": "#/components/parameters/RepoID" }],
      "get": {
        "tags": ["repositories"], "summary": "Read repository-defined custom properties", "operationId": "getCustomProperties",
        "description": "Visible to anyone who can read the repository.",
        "responses": {
          "200": { "description": "Properties and revision token.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/RepositoryCustomProperties" } } } },
          "404": { "description": "Repository not found or not readable." }
        }
      },
      "put": {
        "tags": ["repositories"], "summary": "Replace repository-defined custom properties", "operationId": "replaceCustomProperties",
        "description": "Requires repository administration rights and a current revision token. Administrators can edit metadata on archived repositories.",
        "parameters": [{ "$ref": "#/components/parameters/CSRFToken" }],
        "requestBody": { "required": true, "content": { "application/json": { "schema": { "$ref": "#/components/schemas/RepositoryCustomProperties" } } } },
        "responses": {
          "200": { "description": "Saved properties and new revision token.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/RepositoryCustomProperties" } } } },
          "400": { "description": "Malformed payload." },
          "401": { "description": "Session authorization required." },
          "403": { "description": "Repository administration required." },
          "404": { "description": "Repository not found." },
          "409": { "description": "Properties or access changed while editing. Fetch a fresh snapshot." },
          "422": { "description": "Invalid property name, value, or count." }
        }
      }
    },
    "/api/v1/repos/{repo_id}/usage": {
      "get": {
        "tags": ["repositories"],
        "summary": "Measure tracked file usage at the Lore default branch tip",
        "description": "Repository administrators only. Without query parameters, measure fresh tree metadata from a pinned revision. Pass measurement and page together to read another file-type page from the same scan without rescanning. Does not download file contents or alter the repository.",
        "operationId": "getRepositoryUsage",
        "parameters": [
          { "$ref": "#/components/parameters/RepoID" },
          { "name": "measurement", "in": "query", "schema": { "type": "string", "format": "uuid" }, "description": "Use the prior response's file_types.measurement_id with page." },
          { "name": "page", "in": "query", "schema": { "type": "integer", "minimum": 1 }, "description": "One-based file type page for that measurement." }
        ],
        "responses": {
          "200": { "description": "Logical bytes and file counts by location and by file type.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/RepositoryUsage" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Repository administration permission required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Repository not found or measurement no longer available.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "409": { "description": "Repository is not provisioned.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid repository ID or usage page parameters.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "503": { "description": "No measurable revision or the scan is unavailable.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/repos/{repo_id}/activity": {
      "get": {
        "tags": ["repositories"],
        "summary": "Get daily repository contributions and commit contributors",
        "description": "Repository administrators only. Returns the last 30 UTC dates including today. Commit totals and contributors use the same deduplicated Lore revisions reachable from reported active branches, independently of how the revisions were created. Branch discovery is eventually consistent. Older consumers can still read web_commits; it is not the native total. A bounded cache fills asynchronously and unavailable/incomplete counts are null.",
        "operationId": "getRepositoryActivity",
        "parameters": [{ "$ref": "#/components/parameters/RepoID" }],
        "responses": {
          "200": { "description": "Private, non-cacheable activity counts.", "content": { "application/json": { "schema": {
            "type": "object", "required": ["observed_at", "days", "commit_activity"], "properties": {
              "observed_at": {"type": "string", "format": "date-time"},
              "commit_activity": {
                "type": "object", "required": ["state", "checked_at", "branch_count", "contributors"], "properties": {
                  "state": {"type": "string", "enum": ["collecting", "observed", "incomplete", "unavailable"]},
                  "checked_at": {"type": "string", "format": "date-time", "nullable": true},
                  "branch_count": {"type": "integer", "minimum": 1, "nullable": true},
                  "contributors": {"type": "array", "items": {
                    "type": "object", "required": ["kind", "label", "count"], "properties": {
                      "kind":{"type":"string","enum":["verified","recorded","unknown"]},
                      "label":{"type":"string"}, "count":{"type":"integer","minimum":1}
                    }
                  }}
                }
              },
              "days": {"type": "array", "minItems": 30, "maxItems": 30, "items": {
                "type": "object", "required": ["date", "web_commits", "commits", "issues_opened", "pulls_opened"], "properties": {
                  "date": {"type": "string", "format": "date"},
                  "web_commits": {"type": "integer", "minimum": 0},
                  "commits": {"type": "integer", "minimum": 0, "nullable": true},
                  "issues_opened": {"type": "integer", "minimum": 0, "nullable": true},
                  "pulls_opened": {"type": "integer", "minimum": 0, "nullable": true}
                }
              }}
            }
          } } } },
          "401": { "description": "Authentication required." },
          "403": { "description": "Repository administration required." },
          "404": { "description": "Repository activity unavailable to this caller." },
          "422": { "description": "Invalid repository ID." },
          "503": { "description": "Temporary failure reading activity." }
        }
      }
    },
    "/api/v1/repos/{repo_id}/archive": {
      "post": {
        "tags": ["repositories"],
        "summary": "Archive a repository",
        "operationId": "archiveRepository",
        "parameters": [ { "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/CSRFToken" } ],
        "responses": {
          "200": { "description": "Archived repository.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Repository" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Repository not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/repos/{repo_id}/unarchive": {
      "post": {
        "tags": ["repositories"],
        "summary": "Unarchive a repository",
        "operationId": "unarchiveRepository",
        "parameters": [ { "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/CSRFToken" } ],
        "responses": {
          "200": { "description": "Unarchived repository.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Repository" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Repository not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/repos/{repo_id}/transfer": {
      "post": {
        "tags": ["repositories"],
        "summary": "Transfer repository ownership",
        "operationId": "transferRepository",
        "parameters": [ { "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/CSRFToken" } ],
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/RepositoryTransfer" } } }
        },
        "responses": {
          "200": { "description": "Repository with the new owner.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Repository" } } } },
          "400": { "description": "Malformed body.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Repository or target user not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "409": { "description": "The target owner already has a repository with this name.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid target user.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/user/profile": {"get": {"tags": ["repositories"], "operationId": "getMyProfile", "summary": "Get your private profile and owned repositories", "responses": {"200": {"description": "Owner view, including personal private repositories.", "content": {"application/json": {"schema": {"type": "object", "additionalProperties": true, "properties": {"display_name": {"type": "string", "maxLength": 80}, "bio": {"type": "string", "maxLength": 320}, "readme": {"type": "string", "description": "Markdown, maximum 16 KiB"}, "published": {"type": "boolean", "default": false}, "username": {"type": "string"}, "repositories": {"type": "array", "items": {"type": "object", "properties": {"id": {"type": "string"}, "slug": {"type": "string"}, "description": {"type": "string"}, "visibility": {"type": "string"}, "archived": {"type": "boolean"}, "icon_version": {"type": "string"}}}}, "joined": {"type": "string", "format": "date-time"}}}}}}, "401": {"description": "Authentication required."}}}, "put": {"tags": ["repositories"], "operationId": "updateMyProfile", "summary": "Replace your personal profile and publishing preference", "responses": {"200": {"description": "Profile content saved.", "content": {"application/json": {"schema": {"type": "object", "additionalProperties": false, "properties": {"display_name": {"type": "string", "maxLength": 80}, "bio": {"type": "string", "maxLength": 320}, "readme": {"type": "string", "description": "Markdown, maximum 16 KiB"}, "published": {"type": "boolean", "default": false}}}}}}, "400": {"description": "Invalid body."}, "401": {"description": "Authentication required."}, "403": {"description": "CSRF or origin validation failed."}, "422": {"description": "Invalid name, bio or README."}}, "parameters": [{"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "additionalProperties": false, "properties": {"display_name": {"type": "string", "maxLength": 80}, "bio": {"type": "string", "maxLength": 320}, "readme": {"type": "string", "description": "Markdown, maximum 16 KiB"}, "published": {"type": "boolean", "default": false}}}}}}}},
    "/api/v1/users/{username}/profile/report": {
      "post": {
        "summary": "Privately report a public profile",
        "description": "Requires a signed-in active account. Unpublished, suspended and nonexistent targets return the same 404. Shares the repository report quota and review queue; does not notify or modify the target.",
        "parameters": [{"name": "username", "in": "path", "required": true, "schema": {"type": "string"}}, {"$ref": "#/components/parameters/CSRFToken"}],
        "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["category", "reason"], "properties": {"category": {"type": "string", "enum": ["spam", "abuse", "malware", "other"]}, "reason": {"type": "string", "minLength": 10, "maxLength": 2000}}}}}},
        "responses": {"204": {"description": "Report recorded."}, "400": {"description": "Invalid body."}, "401": {"description": "Sign-in required."}, "403": {"description": "Active account and CSRF required."}, "404": {"description": "Profile unavailable."}, "409": {"description": "An open report already exists for this account and target."}, "422": {"description": "Self report or invalid category/context."}, "429": {"description": "Submission quota reached."}}
      }
    },
    "/api/v1/users/{username}/profile": {"get": {"tags": ["repositories"], "operationId": "getPublicProfile", "summary": "Get an opted-in named profile and public repositories", "responses": {"200": {"description": "Published profile, without email, account dates or private repositories.", "content": {"application/json": {"schema": {"type": "object", "additionalProperties": true, "properties": {"display_name": {"type": "string", "maxLength": 80}, "bio": {"type": "string", "maxLength": 320}, "readme": {"type": "string", "description": "Markdown, maximum 16 KiB"}, "published": {"type": "boolean", "default": false}, "username": {"type": "string"}, "repositories": {"type": "array", "items": {"type": "object", "properties": {"id": {"type": "string"}, "slug": {"type": "string"}, "description": {"type": "string"}, "visibility": {"type": "string"}, "archived": {"type": "boolean"}, "icon_version": {"type": "string"}}}}}}}}}, "404": {"description": "Profile unavailable."}, "401": {"description": "Instance requires authentication."}}, "parameters": [{"name": "username", "in": "path", "required": true, "schema": {"type": "string"}}]}},
    "/api/v1/users/search": {
      "get": {
        "tags": ["repositories"],
        "summary": "Search registered users for collaborator management",
        "operationId": "searchUsers",
        "parameters": [
          { "name": "query", "in": "query", "required": false, "schema": { "type": "string", "maxLength": 100 } }
        ],
        "responses": {
          "200": { "description": "Matching users.", "content": { "application/json": { "schema": { "type": "array", "items": { "$ref": "#/components/schemas/UserSummary" } } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/user/appearance": {"put":{"tags":["auth"],"operationId":"saveAppearance","summary":"Save account theme, color scheme and motion preferences","requestBody":{"required":true,"content":{"application/json":{"schema":{"type":"object","properties":{"theme":{"type":"string"},"scheme":{"enum":["","system","dark","light"]},"motion":{"enum":["","full","disabled","reduced"]}}}}}},"responses":{"200":{"description":"Saved account appearance"},"422":{"description":"Invalid or disallowed appearance"}}}},
    "/api/v1/search/repositories": {
      "get": {
        "tags": ["repositories"],
        "summary": "Search repositories by slug, description, or owner username",
        "operationId": "searchRepositories",
        "security": [ {}, { "sessionCookie": [] } ],
        "parameters": [
          { "name": "scope", "in": "query", "schema": { "type": "string", "enum": ["public"] }, "description": "List only active public repositories, including when q is empty." },
          { "name": "q", "in": "query", "required": false, "description": "Case-insensitive search term matched against repository slug, description, and owner username. Empty returns no results unless scope is public.", "schema": { "type": "string", "maxLength": 100 } },
          { "name": "limit", "in": "query", "required": false, "schema": { "type": "integer", "minimum": 1, "maximum": 50, "default": 20 } },
          { "name": "offset", "in": "query", "required": false, "schema": { "type": "integer", "minimum": 0, "maximum": 500, "default": 0 } }
        ],
        "responses": {
          "200": { "description": "Public repositories, plus private repositories the caller may view.", "content": { "application/json": { "schema": { "type": "array", "items": { "$ref": "#/components/schemas/Repository" } } } } },
          "422": { "description": "Invalid limit or offset.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/search/work": {"get":{"tags":["repositories"],"operationId":"searchRepositoryWork","summary":"Search readable issues or pull requests across repositories","description":"Matches literal text, case-insensitively. Active public issues can be searched without signing in. Pull requests require a valid session. Totals and results contain only work the caller can read; disabled features and deleted pull requests are excluded.","security":[{},{"sessionCookie":[]}],"parameters":[{"name":"kind","in":"query","required":true,"schema":{"type":"string","enum":["issue","pull"]},"description":"The result type."},{"name":"q","in":"query","required":false,"schema":{"type":"string","maxLength":100},"description":"Issue titles and bodies, or pull request titles, descriptions, and branch names. Empty terms return no results."},{"name":"page","in":"query","required":false,"schema":{"type":"integer","minimum":1,"default":1},"description":"Numbered page, starting at one."},{"name":"per_page","in":"query","required":false,"schema":{"type":"integer","minimum":1,"maximum":100},"description":"Page size; defaults to the instance repository work page size."}],"responses":{"200":{"description":"Page of matching work summaries and its visible total.","content":{"application/json":{"schema":{"type":"object","required":["items","total","page","per_page","total_pages"],"properties":{"items":{"type":"array","items":{"type":"object","required":["id","title","state","repository","href"],"properties":{"id":{"type":"string","format":"uuid"},"number":{"type":"integer","minimum":1},"title":{"type":"string"},"state":{"type":"string"},"draft":{"type":"boolean"},"repository":{"type":"string"},"href":{"type":"string","description":"Repository-scoped relative item URL."}}}},"total":{"type":"integer","minimum":0},"page":{"type":"integer","minimum":1},"per_page":{"type":"integer","minimum":1},"total_pages":{"type":"integer","minimum":0}}}}}},"400":{"description":"Invalid result kind, query, or paging values."},"401":{"description":"Sign-in required to search pull requests."}}}},
    "/api/v1/user/repos": {
      "get": {
        "tags": ["repositories"],
        "summary": "List repositories across the caller's teams",
        "operationId": "listUserRepositories",
        "responses": {
          "200": { "description": "Repositories.", "content": { "application/json": { "schema": { "type": "array", "items": { "$ref": "#/components/schemas/Repository" } } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/repos/{repo_id}/collaborators": {
      "get": {
        "tags": ["repositories"],
        "summary": "List repository collaborators",
        "operationId": "listCollaborators",
        "parameters": [ { "$ref": "#/components/parameters/RepoID" } ],
        "responses": {
          "200": { "description": "Collaborators.", "content": { "application/json": { "schema": { "type": "array", "items": { "$ref": "#/components/schemas/Collaborator" } } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Repository not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      },
      "post": {
        "tags": ["repositories"],
        "summary": "Add a repository collaborator",
        "operationId": "addCollaborator",
        "parameters": [ { "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/CSRFToken" } ],
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/CollaboratorCreate" } } }
        },
        "responses": {
          "201": { "description": "Collaborator added.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Collaborator" } } } },
          "400": { "description": "Malformed body.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Repository not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "409": { "description": "User is already a collaborator.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid user ID or role.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/repos/{repo_id}/collaborators/{user_id}": {
      "patch": {
        "tags": ["repositories"],
        "summary": "Update a repository collaborator role",
        "operationId": "updateCollaborator",
        "parameters": [ { "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/UserID" }, { "$ref": "#/components/parameters/CSRFToken" } ],
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/CollaboratorRoleUpdate" } } }
        },
        "responses": {
          "200": { "description": "Updated collaborator.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Collaborator" } } } },
          "400": { "description": "Malformed body.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Collaborator not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid role.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      },
      "delete": {
        "tags": ["repositories"],
        "summary": "Remove a repository collaborator",
        "operationId": "removeCollaborator",
        "parameters": [ { "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/UserID" }, { "$ref": "#/components/parameters/CSRFToken" } ],
        "responses": {
          "204": { "description": "Collaborator removed." },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Repository not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid repository or user ID.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/repos/{repo_id}/last-changes": {
      "get": {
        "tags": ["browse"],
        "summary": "Read verified per-path last changes for a pinned Lore directory",
        "operationId": "getLastChanges",
        "security": [],
        "parameters": [{"$ref": "#/components/parameters/PublicCodeBranch"},
          { "$ref": "#/components/parameters/RepoID" },
          { "$ref": "#/components/parameters/BrowsePath" },
          { "name": "revision", "in": "query", "required": true, "schema": { "type": "string", "pattern": "^[0-9a-fA-F]{64}$" } },
          { "name": "cursor", "in": "query", "schema": { "type": "string", "format": "uuid" }, "description": "Opaque token to resume the same directory and revision." },
          { "name": "offset", "in": "query", "schema": { "type": "integer", "minimum": 0, "maximum": 4096 }, "description": "Number of entries already received; used with a cursor." }
        ],
        "responses": {
          "200": { "description": "A verified batch of last changes. Keep requesting while a cursor is present. If complete is false without a cursor, remaining rows could not be verified.", "content": { "application/json": { "schema": {
            "type": "object", "required": ["revision", "changes", "complete"],
            "properties": {
              "revision": { "type": "string" },
              "complete": { "type": "boolean" },
              "cursor": { "type": "string", "format": "uuid" },
              "changes": { "type": "array", "maxItems": 4096, "items": { "type": "object",
                "required": ["path", "revision", "summary"], "properties": {
                  "path": { "type": "string" }, "revision": { "type": "string" },
                  "summary": { "type": "string" }, "committed_at": { "type": "string", "format": "date-time" }
                }
              } }
            }
          } } } },
          "404": { "description": "Repository not found or private." },
          "409": { "description": "Repository is not provisioned." },
          "410": { "description": "Continuation expired." },
          "422": { "description": "Invalid repository ID, path or revision." },
          "503": { "description": "Native history unavailable or scan busy." }
        }
      }
    },
    "/api/v1/repos/{repo_id}/overview-traffic": {
      "get": {
        "tags": ["repositories"],
        "operationId": "getRepositoryOverviewTraffic",
        "summary": "Get opt-in aggregate web overview response counts",
        "description": "Repository administrator only. Counts are best effort, batched and limited to 14 UTC dates. Dates without saved counts are omitted. Does not count distinct visitors, rendered pages or Lore clones.",
        "parameters": [{ "$ref": "#/components/parameters/RepoID" }],
        "responses": {
          "200": { "description": "Selection/recording state and private aggregate counts.", "content": { "application/json": { "schema": {
            "type": "object", "required": ["selected", "recording", "through", "days"], "properties": {
              "selected": {"type": "boolean"}, "recording": {"type": "boolean"}, "through": {"type": "string", "format": "date"},
              "days": {"type": "array", "maxItems": 14, "items": { "type": "object", "required": ["date", "reads"], "properties": {
                "date": {"type": "string", "format": "date"}, "reads": {"type": "integer", "minimum": 1}
              } }}
            }
          } } } },
          "401": {"description": "Sign-in required."},
          "403": {"description": "Repository administrator required."},
          "404": {"description": "Repository unavailable to this caller."},
          "503": {"description": "Counts temporarily unavailable."}
        }
      }
    },
    "/api/v1/repos/{repo_id}/tree": {
      "get": {
        "tags": ["browse"],
        "summary": "List a repository tree",
        "operationId": "getTree",
        "security": [],
        "parameters": [{"$ref": "#/components/parameters/PublicCodeBranch"},  { "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/BrowsePath" }, { "$ref": "#/components/parameters/Revision" } ],
        "responses": {
          "200": { "description": "Tree entries.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/TreeResponse" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Repository not found or private.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid repository ID or path.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "503": { "description": "Lore integration unavailable.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/repos/{repo_id}/file": {
      "get": {
        "tags": ["browse"],
        "summary": "Read a repository file",
        "operationId": "getFile",
        "security": [],
        "parameters": [{"$ref": "#/components/parameters/PublicCodeBranch"},  { "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/BrowsePath" }, { "$ref": "#/components/parameters/Revision" }, { "name": "view", "in": "query", "description": "Opt in to metadata only for a supported filename at an exact, verified repository-owned revision. Other requests keep the original content response.", "schema": { "type": "string", "enum": ["asset-metadata"] } } ],
        "responses": {
          "200": { "description": "File contents (binary files are abbreviated, text over 1MB is truncated), or opt-in pinned asset metadata without reading bytes.", "content": { "application/json": { "schema": { "oneOf": [{ "$ref": "#/components/schemas/FileResponse" }, { "$ref": "#/components/schemas/AssetMetadataResponse" }] } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Repository not found or private.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid repository ID or file path.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "503": { "description": "Lore integration unavailable.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/repos/{repo_id}/raw": {
      "get": {
        "tags": ["browse"],
        "summary": "Read or download a repository file's raw bytes",
        "operationId": "getRawFile",
        "security": [],
        "parameters": [{"$ref": "#/components/parameters/PublicCodeBranch"},  { "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/BrowsePath" }, { "$ref": "#/components/parameters/Revision" }, { "$ref": "#/components/parameters/Download" }, { "name": "preview", "in": "query", "description": "Preview modes require the live raster plugin and a full revision. image: ordinary raster file view; raster: PNG/JPEG comparison. Omit for ordinary raw data or downloads.", "schema": { "type": "string", "enum": ["image", "raster"] } } ],
        "responses": {
          "200": { "description": "Raw file bytes. Text is served as text/plain, supported raster images with their image type, other binaries as application/octet-stream; X-Content-Type-Options is always nosniff.", "content": { "application/octet-stream": { "schema": { "type": "string", "format": "binary" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Repository not found or private, or the selected preview plugin is disabled.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid repository ID or file path.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "503": { "description": "Lore integration unavailable.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/repos/{repo_id}/branches": {
      "parameters": [{"$ref": "#/components/parameters/PublicCodeBranch"}, {"$ref": "#/components/parameters/RepoID"}],
      "get": {"tags": ["work"], "summary": "List native branches visible to the caller", "operationId": "listRepositoryBranches", "responses": {"200": {"description": "Readable native branches", "content": {"application/json": {"schema": {"type": "object", "required": ["branches"], "properties": {"branches": {"type": "array", "items": {"$ref": "#/components/schemas/WorkbenchBranch"}}, "push_updates": {"type": "boolean", "description": "Optional authenticated native push watch capability."}}}}}}, "404": {"description": "Repository not available."}}},
      "post": {"tags": ["work"], "summary": "Publish a new Lore branch from a pinned source tip", "operationId": "publishRepositoryBranch", "parameters": [{"$ref": "#/components/parameters/CSRFToken"}],
        "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["name", "from", "revision"], "properties": {"name": {"type": "string", "maxLength": 128}, "from": {"type": "string", "pattern": "^[a-fA-F0-9]{32}$"}, "revision": {"type": "string", "pattern": "^[a-fA-F0-9]{64}$"}}}}}},
        "responses": {"201": {"description": "Confirmed native branch", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/WorkbenchBranch"}}}}, "401": {"description": "Sign-in required."}, "403": {"description": "Write permission or remote publication is unavailable."}, "404": {"description": "Repository not available."}, "409": {"description": "Source moved, duplicate branch, or native publication did not confirm."}, "422": {"description": "Invalid branch options."}, "503": {"description": "Native Lore is unavailable."}}
      }
    },
    "/api/v1/repos/{repo_id}/branch-catalog": {
      "get": {"tags": ["work"], "summary": "List readable Lore branches and the native default", "operationId": "getRepositoryBranchCatalog", "parameters": [{"$ref": "#/components/parameters/PublicCodeBranch"}, {"$ref": "#/components/parameters/RepoID"}, {"name": "include", "in": "query", "schema": {"type": "string"}, "description": "Check this exact native branch ID if absent from the cached list."}],
        "responses": {"200": {"description": "Native branch catalog", "content": {"application/json": {"schema": {"type": "object", "required": ["branches","default_id","can_publish"], "properties": {"branches": {"type": "array", "items": {"$ref": "#/components/schemas/WorkbenchBranch"}}, "default_id": {"type": "string", "description": "Native default branch ID; empty when unknown."}, "push_updates":{"type":"boolean","description":"Whether this signed-in caller can wait for native push hints; not a content or permission cache."}, "can_publish": {"type": "boolean", "description": "Whether a native remote is configured, not caller authorization."}}}}}}, "404": {"description": "Repository not available."}, "503": {"description": "Native Lore is unavailable."}}
      }
    },
    "/api/v1/repos/{repo_id}/branches/{branch_id}/tip": {
      "get": {"tags": ["work"], "summary": "Read metadata for a specific native branch revision", "operationId": "getRepositoryBranchTip", "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"name": "branch_id", "in": "path", "required": true, "schema": {"type": "string"}}, {"name": "revision", "in": "query", "required": true, "schema": {"type": "string"}}],
        "responses": {"200": {"description": "Pinned revision metadata", "content": {"application/json": {"schema": {"type": "object", "required": ["revision","summary","committed_at"], "properties": {"revision": {"type": "string"}, "summary": {"type": "string"}, "committed_at": {"type": "string", "description": "RFC3339 timestamp or empty if unavailable."}}}}}}, "404": {"description": "Repository not available."}, "422": {"description": "Invalid branch ID or revision."}, "503": {"description": "Native metadata is unavailable."}}
      }
    },
    "/api/v1/repos/{repo_id}/branches/{branch_id}/updates": {
      "get": {"tags": ["work"], "summary": "Wait briefly for a verified native branch update", "operationId": "waitRepositoryBranchUpdate",
        "description": "Requires a browser session and current repository and native branch readability. An opt-in, process-local hint; clients must retain ordinary catalog refresh. The returned tip is read from the official native server under the caller's identity, not from hook data.",
        "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"name": "branch_id", "in": "path", "required": true, "schema": {"type": "string", "pattern": "^[0-9a-fA-F]{32}$"}}, {"name": "cursor", "in": "query", "schema": {"type": "string", "format": "uuid"}, "description": "Opaque cursor from the most recent verified update."}],
        "responses": {"200": {"description": "Verified current branch and opaque update cursor", "content": {"application/json": {"schema": {"type": "object", "required": ["branch", "cursor"], "properties": {"branch": {"$ref": "#/components/schemas/WorkbenchBranch"}, "cursor": {"type": "string", "format": "uuid"}}}}}}, "204": {"description": "No verified update, or the optional watcher is busy."}, "401": {"description": "Browser session required."}, "404": {"description": "Repository not accessible."}, "410": {"description": "The optional watcher is unavailable for this repository."}, "422": {"description": "Invalid reference or cursor."}, "429": {"description": "Watcher admission is saturated. Retry after 15 seconds."}}
      }
    },
    "/api/v1/repos/{repo_id}/branches/{branch_id}/actions": {
      "get": {"tags": ["work"], "summary": "Read native branch protection and bounded revision divergence", "operationId": "getRepositoryBranchActions",
        "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"name": "branch_id", "in": "path", "required": true, "schema": {"type": "string"}}, {"name": "revision", "in": "query", "required": true, "schema": {"type": "string"}}, {"name": "base_branch", "in": "query", "schema": {"type": "string"}}, {"name": "base", "in": "query", "schema": {"type": "string"}}],
        "responses": {"200": {"description": "Unavailable fields are null; counts use both parents of merge revisions.", "content": {"application/json": {"schema": {"type": "object", "required": ["protected","counts"], "properties": {"protected": {"type": "boolean", "nullable": true}, "counts": {"type": "object", "nullable": true, "required": ["behind","ahead"], "properties": {"behind": {"type": "integer", "minimum": 0}, "ahead": {"type": "integer", "minimum": 0}}}}}}}}, "404": {"description": "Repository not available."}, "422": {"description": "Invalid branch or revision pins."}}
      }
    },
    "/api/v1/repos/{repo_id}/branches/{branch_id}/protection": {
      "put": { "tags": ["work"], "summary": "Set stock Lore branch protection by immutable branch ID", "operationId": "setNativeBranchProtection",
        "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"$ref": "#/components/parameters/CSRFToken"}, {"name": "branch_id", "in": "path", "required": true, "schema": {"type": "string", "pattern": "^[0-9a-fA-F]{32}$"}}],
        "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["revision","protected","expected_protected"], "properties": {"revision": {"type": "string", "pattern": "^[0-9a-fA-F]{64}$"}, "protected": {"type": "boolean"}, "expected_protected": {"type": "boolean"}, "confirm_unprotect": {"type": "boolean", "description": "Must be true when requesting protected=false."}}}}}},
        "responses": { "200": {"description": "Protection verified from Lore.", "content": {"application/json": {"schema": {"type": "object", "required": ["protected"], "properties": {"protected": {"type": "boolean"}}}}}}, "401": {"description": "Authentication required."}, "403": {"description": "Active managed repository and administrative permission required."}, "404": {"description": "Repository not visible."}, "409": {"description": "Branch or current policy changed, or Lore did not accept the change."}, "422": {"description": "Invalid selection or missing confirmation."}, "503": {"description": "Native credentials or resulting state could not be verified."}}
      }
    },
    "/api/v1/repos/{repo_id}/branches/{branch_id}/archive": {
      "post": {"tags": ["work"], "summary": "Archive a native branch without deleting its revisions", "operationId": "archiveRepositoryBranch",
        "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"$ref": "#/components/parameters/CSRFToken"}, {"name": "branch_id", "in": "path", "required": true, "schema": {"type": "string"}}],
        "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["revision"], "properties": {"revision": {"type": "string"}}}}}},
        "responses": {"204": {"description": "Lore confirms the branch is archived or was already archived."}, "403": {"description": "Repository administration required."}, "409": {"description": "Branch is default, protected, unavailable or moved."}, "503": {"description": "Native state could not be verified."}}
      }
    },
    "/api/v1/repos/{repo_id}/branches/{branch_id}/snapshot": {
      "get": {"tags": ["browse"], "summary": "Download a bounded ZIP snapshot at a pinned Lore branch revision", "operationId": "downloadRepositoryBranchSnapshot",
        "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"name": "branch_id", "in": "path", "required": true, "schema": {"type": "string"}}, {"name": "revision", "in": "query", "required": true, "schema": {"type": "string"}}],
        "responses": {"200": {"description": "ZIP snapshot", "content": {"application/zip": {"schema": {"type": "string", "format": "binary"}}}}, "404": {"description": "Repository not available."}, "409": {"description": "Snapshot has an unsupported tree or is not available."}, "413": {"description": "Snapshot exceeds ZIP preparation bounds."}, "503": {"description": "Snapshot could not be read or staged."}}
      }
    },
    "/api/v1/repos/{repo_id}/glb-preview": {
      "get": {
        "tags": ["browse"],
        "summary": "Load a size-bounded pinned GLB for isolated geometry preview (requires the GLB plugin)",
        "operationId": "getGLBPreview",
        "security": [],
        "parameters": [
          { "$ref": "#/components/parameters/RepoID" },
          { "name": "path", "in": "query", "required": true, "schema": { "type": "string" } },
          { "name": "revision", "in": "query", "required": true, "schema": { "type": "string", "pattern": "^[a-fA-F0-9]{64}$" } }
        ],
        "responses": {
          "200": { "description": "Model bytes for browser admission in the isolated viewer." },
          "404": { "description": "Repository or tracked file unavailable, linked path, or GLB preview is disabled." },
          "413": { "description": "Model exceeds the 8 MiB preview limit." },
          "415": { "description": "GLB container is not supported." },
          "422": { "description": "Invalid repository, path or full revision." },
          "503": { "description": "Preview temporarily unavailable." }
        }
      }
    },
    "/api/v1/repos/{repo_id}/media-preview": {
      "get": {
        "tags": ["browse"],
        "summary": "Play a tracked WAV or WebM file at an immutable Lore revision (requires the media plugin)",
        "operationId": "getMediaPreview",
        "security": [],
        "parameters": [
          { "$ref": "#/components/parameters/RepoID" },
          { "name": "path", "in": "query", "required": true, "schema": { "type": "string" } },
          { "name": "revision", "in": "query", "required": true, "schema": { "type": "string", "pattern": "^[a-fA-F0-9]{64}$" } },
          { "name": "Range", "in": "header", "description": "Optional single bytes range.", "schema": { "type": "string" } }
        ],
        "responses": {
          "200": { "description": "Pinned WAV or WebM bytes." },
          "206": { "description": "A single range of pinned WAV or WebM bytes." },
          "404": { "description": "Repository or tracked file not visible, linked path, or media preview is disabled." },
          "413": { "description": "File exceeds the 32 MiB playback limit." },
          "415": { "description": "Unsupported media or mismatched bytes." },
          "416": { "description": "Range is unavailable or multipart." },
          "422": { "description": "Invalid repository ID, revision, or path." },
          "503": { "description": "Native read or preview slot is temporarily unavailable." }
        }
      }
    },
    "/api/v1/repos/{repo_id}/unreal-metadata-preview": {
      "get": {
        "tags": ["browse"],
        "summary": "Load a bounded editor package from an exact Lore revision (requires the Unreal preview plugin)",
        "operationId": "getUnrealMetadataPreview",
        "security": [],
        "parameters": [
          { "$ref": "#/components/parameters/RepoID" },
          { "name": "path", "in": "query", "required": true, "schema": { "type": "string" } },
          { "name": "revision", "in": "query", "required": true, "schema": { "type": "string", "pattern": "^[a-fA-F0-9]{64}$" } }
        ],
        "responses": {
          "200": { "description": "Pinned Unreal editor package bytes for isolated browser decoding.", "content": { "application/octet-stream": { "schema": { "type": "string", "format": "binary" } } } },
          "404": { "description": "Repository or tracked file is not visible, linked path, or preview is disabled." },
          "413": { "description": "File exceeds the 4 MiB preview limit." },
          "415": { "description": "File does not match an Unreal package envelope." },
          "422": { "description": "Invalid repository ID, full revision or path." },
          "503": { "description": "Native read or preview slot is temporarily unavailable." }
        }
      }
    },
    "/api/v1/repos/{repo_id}/code-search": {
      "get": {
        "tags": ["repositories"],
        "summary": "Read the requester’s pinned code index status or search it",
        "operationId": "searchRepositoryCode",
        "description": "Does not build an index. Requires sign-in and current repository read access on the exact live Lore branch tip. If q is supplied, search is literal and case-sensitive, limited to 50 indexed files with the first matching source line per file.",
        "parameters": [
          {"$ref":"#/components/parameters/RepoID"},
          {"name":"branch_id","in":"query","required":true,"schema":{"type":"string","pattern":"^[0-9a-fA-F]{32}$"}},
          {"name":"revision","in":"query","required":true,"schema":{"type":"string","pattern":"^[0-9a-fA-F]{64}$"}},
          {"name":"folder","in":"query","description":"Optional repository-relative ordinary folder, maximum eight levels. Use the same scope as the build.","schema":{"type":"string","maxLength":256}},
          {"name":"q","in":"query","description":"Optional single-line literal. Omit to check index status without searching.","schema":{"type":"string","minLength":3,"maxLength":128}}
        ],
        "responses": {
          "200":{"description":"Private index status and coverage; with q, also bounded matching files and a truncation flag.","content":{"application/json":{"schema":{"type":"object","required":["stage","revision","folder","coverage"],"properties":{
            "stage":{"type":"string","enum":["missing","building","ready","failed"]},"revision":{"type":"string","pattern":"^[0-9a-f]{64}$"},
            "folder":{"type":"string","description":"Normalized folder scope, empty for the repository root."},
            "coverage":{"type":"object","required":["indexed","source_bytes","excluded","limited"],"properties":{"indexed":{"type":"integer","minimum":0},"source_bytes":{"type":"integer","minimum":0},"excluded":{"type":"integer","minimum":0},"limited":{"type":"integer","minimum":0}}},
            "items":{"type":"array","maxItems":50,"items":{"type":"object","required":["path","line","text"],"properties":{"path":{"type":"string"},"line":{"type":"integer","minimum":1},"text":{"type":"string","description":"Plain source snippet, not HTML."}}}},
            "truncated":{"type":"boolean"}
          }}}}},
          "401":{"description":"Sign-in required."},"404":{"description":"Repository or native read scope unavailable."},"409":{"description":"The tip moved, or a search was requested before its index was ready."},"422":{"description":"Invalid pin, query, or unsupported repository."},"429":{"description":"Search has reached its request budget; retry shortly."},"503":{"description":"Code search is unavailable."}
        }
      }
    },
    "/api/v1/repos/{repo_id}/code-search/build": {
      "post": {
        "tags":["repositories"],
        "summary":"Start an asynchronous per-requester index for a verified Lore branch tip",
        "operationId":"buildRepositoryCodeSearch",
        "description":"Indexes ordinary UTF-8 repository text only: at most 300 files and 4 MiB of source, with a 128 KiB per-file limit. Linked and unsupported content is excluded. Indexes expire after 15 minutes. Repeated requests for the same live pin and folder reuse its build or ready index.",
        "parameters":[{"$ref":"#/components/parameters/RepoID"},{"$ref":"#/components/parameters/CSRFToken"}],
        "requestBody":{"required":true,"content":{"application/json":{"schema":{"type":"object","required":["branch_id","revision"],"additionalProperties":false,"properties":{
          "branch_id":{"type":"string","pattern":"^[0-9a-fA-F]{32}$"},"revision":{"type":"string","pattern":"^[0-9a-fA-F]{64}$"},
          "folder":{"type":"string","maxLength":256,"description":"Optional repository-relative ordinary folder, maximum eight levels."}
        }}}}},
        "responses":{
          "202":{"description":"Index status for the admitted revision; poll GET code-search without q for coverage or progress."},
          "400":{"description":"Malformed request."},"401":{"description":"Sign-in required."},"404":{"description":"Repository or native read scope unavailable."},"409":{"description":"The active branch no longer has this exact revision."},"422":{"description":"Invalid pin or unsupported repository."},"429":{"description":"The worker or native request budget is busy."},"503":{"description":"Code search is unavailable."}
        }
      }
    },
    "/api/v1/repos/{repo_id}/find-files": {
      "get": {"tags": ["work"],"summary": "Find paths in the tracked Lore tree","operationId": "findRepositoryFiles","parameters": [{"$ref": "#/components/parameters/PublicCodeBranch"}, {"$ref": "#/components/parameters/RepoID"},{"name": "q","in": "query","schema": {"type": "string"}},{"name": "revision","in": "query","schema": {"type": "string"}}],"responses": {"200": {"description": "Find paths in the tracked Lore tree","content": {"application/json": {"schema": {"type": "object","required": ["items","truncated"],"properties": {"items": {"type": "array","items": {"type": "object","required": ["path","kind"],"properties": {"path": {"type": "string"},"kind": {"type": "string"}}}},"truncated": {"type": "boolean"}}}}}},"401": {"description": "Sign-in required."},"403": {"description": "Insufficient permissions."},"404": {"description": "Repository or pull request not found."}}}
    },
    "/api/v1/repos/{repo_id}/star": {
      "get": {"tags": ["work"],"summary": "Read repository star count and viewer status","operationId": "getRepositoryStar","parameters": [{"$ref": "#/components/parameters/RepoID"}],"responses": {"200": {"description": "Read repository star count and viewer status","content": {"application/json": {"schema": {"type": "object","required": ["starred","count"],"properties": {"starred": {"type": "boolean"},"count": {"type": "integer","minimum": 0}}}}}},"401": {"description": "Sign-in required."},"403": {"description": "Insufficient permissions."},"404": {"description": "Repository or pull request not found."}}}
    },
    "/api/v1/repos/{repo_id}/history": {
      "get": {
        "tags": ["browse"],
        "summary": "List repository history",
        "operationId": "getHistory",
        "security": [],
        "parameters": [{"$ref": "#/components/parameters/PublicCodeBranch"},  { "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/HistoryLimit" } ],
        "responses": {
          "200": { "description": "History entries.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/HistoryResponse" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Repository not found or private.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid repository ID or limit.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "503": { "description": "Lore integration unavailable.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/repos/{repo_id}/commit-details": {
      "get": {
        "tags": ["browse"],
        "summary": "Read a verified Lore commit and its changes against a recorded parent",
        "operationId": "getRepositoryCommitChanges",
        "security": [],
        "parameters": [
          { "$ref": "#/components/parameters/RepoID" },
          { "name": "revision", "in": "query", "required": true, "schema": { "type": "string", "pattern": "^[a-fA-F0-9]{64}$" } },
          { "name": "branch", "in": "query", "description": "Optional live branch hint for managed public repositories. The server verifies commit ancestry; this parameter grants no access.", "schema": { "type": "string", "pattern": "^(default|[a-f0-9]{32})$" } },
          { "name": "parent", "in": "query", "schema": { "type": "integer", "enum": [1, 2], "default": 1 } }
        ],
        "responses": {
          "200": { "description": "Exact commit metadata, native comparison against the chosen parent, initial file additions, or an explicit message when changes cannot be shown." },
          "404": { "description": "Commit or repository unavailable to the reader." },
          "409": { "description": "The public branch changed while loading. Retry." },
          "422": { "description": "Invalid repository, full revision, or parent." },
          "503": { "description": "Lore integration, storage, or commit lookup temporarily unavailable." }
        }
      }
    },
    "/api/v1/repos/{repo_id}/compare": {
      "get": {
        "tags": ["browse"],
        "summary": "Compare two revisions",
        "operationId": "getCompare",
        "security": [],
        "parameters": [
          { "$ref": "#/components/parameters/RepoID" },
          { "name": "base", "in": "query", "required": true, "description": "Source revision hash.", "schema": { "type": "string" } },
          { "name": "head", "in": "query", "required": false, "description": "Target revision hash; defaults to the latest revision.", "schema": { "type": "string" } },
          { "name": "review_hunks", "in": "query", "description": "Include old/new hunk start and count metadata for review gutters.", "schema": { "type": "boolean" } }
        ],
        "responses": {
          "200": { "description": "Two-way unified diff between the revisions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/CompareResponse" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Repository not found or private.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "413": { "description": "Comparison exceeds the renderable size.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid repository ID or revision.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "503": { "description": "Lore integration unavailable.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/repos/{repo_id}/readme": {
      "get": {
        "tags": ["browse"],
        "summary": "Read the README of a repository or folder",
        "operationId": "getReadme",
        "security": [],
        "parameters": [{"$ref": "#/components/parameters/PublicCodeBranch"},
          { "$ref": "#/components/parameters/RepoID" },
          { "name": "path", "in": "query", "description": "Repository-relative folder. Omit for the root README.", "schema": { "type": "string" } },
          { "name": "revision", "in": "query", "description": "Read at this Lore revision.", "schema": { "type": "string" } }
        ],
        "responses": {
          "200": { "description": "README contents.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/ReadmeResponse" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Repository not found or private, or README absent.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid folder path or revision.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "503": { "description": "Lore integration unavailable.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/repos/{repo_id}/commit": {
      "post": {
        "tags": ["browse"],
        "summary": "Commit files through the web surface",
        "operationId": "commitFiles",
        "parameters": [ { "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/CSRFToken" } ],
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/CommitRequest" } } }
        },
        "responses": {
          "200": { "description": "Commit recorded and pushed.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/CommitResponse" } } } },
          "400": { "description": "Malformed body.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions to push.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid repository ID, message, or file path.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "503": { "description": "Lore integration or credential unavailable.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/repos/{repo_id}/issues": {
      "get": {
        "tags": ["issues"],
        "summary": "List repository issues",
        "operationId": "listRepositoryIssues",
        "description": "Defaults to the instance repository work page size (20 unless configured). An explicit per_page still overrides the default.",
        "x-personal-api-scope": "issues:read",
        "security": [ {}, { "sessionCookie": [] }, { "personalAPIBearer": [] } ],
        "parameters": [ { "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/IssueState" }, { "$ref": "#/components/parameters/IssueSearch" }, { "name": "number", "in": "query", "schema": { "type": "integer", "format": "int64", "minimum": 1 }, "description": "Filter by the exact repository issue number." }, { "$ref": "#/components/parameters/IssueLabelsFilter" }, { "$ref": "#/components/parameters/IssueMilestoneFilter" }, { "$ref": "#/components/parameters/IssueAssigneeFilter" }, { "$ref": "#/components/parameters/IssueSort" }, { "$ref": "#/components/parameters/IssueOrder" }, { "$ref": "#/components/parameters/Page" }, { "$ref": "#/components/parameters/PerPage" } ],
        "responses": {
          "200": { "description": "Paginated issues.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/IssuePage" } } } },
          "400": { "description": "Invalid pagination or additive filter value.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Repository not found or private.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid repository ID.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      },
      "post": {
        "tags": ["issues"],
        "summary": "Create an issue",
        "operationId": "createIssue",
        "description": "Creates an issue and any supplied labels, assignees and milestone atomically. Setting relations requires repository write permission. Archived repositories do not accept new issues. The instance-wide intake policy can also pause new issues without disabling the repository issue feature.",
        "parameters": [ { "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/CSRFToken" } ],
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/IssueCreate" } } }
        },
        "responses": {
          "201": { "description": "Issue created.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Issue" } } } },
          "400": { "description": "Malformed body or missing field.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "409": { "description": "Issues are disabled for the repository or new issues are paused by instance or Team policy.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid repository ID or title.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/repos/{repo_id}/issues/{issue_id}": {
      "get": {
        "tags": ["issues"],
        "summary": "Get an issue",
        "operationId": "getIssue",
        "x-personal-api-scope": "issues:read",
        "security": [ {}, { "sessionCookie": [] }, { "personalAPIBearer": [] } ],
        "parameters": [ { "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/IssueID" } ],
        "responses": {
          "200": { "description": "Issue.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Issue" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Issue not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid issue ID.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      },
      "patch": {
        "tags": ["issues"],
        "summary": "Update an issue",
        "operationId": "updateIssue",
        "parameters": [ { "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/IssueID" }, { "$ref": "#/components/parameters/CSRFToken" } ],
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/IssueUpdate" } } }
        },
        "responses": {
          "200": { "description": "Updated issue.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Issue" } } } },
          "400": { "description": "Malformed body, missing field, or invalid state.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Issue not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid issue ID or title.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      },
      "delete": {
        "tags": ["issues"],
        "summary": "Delete an issue",
        "operationId": "deleteIssue",
        "description": "The issue author, authorized repository administrators and instance administrators who can already view the repository may delete an issue. Archived repositories, disabled issues and instance read-only mode prevent deletion.",
        "parameters": [ { "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/IssueID" }, { "$ref": "#/components/parameters/CSRFToken" } ],
        "responses": {
          "204": { "description": "Issue deleted." },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Issue not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid issue ID.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/repos/{repo_id}/issues/{issue_id}/close": {
      "post": {
        "tags": ["issues"],
        "summary": "Close an issue",
        "operationId": "closeIssue",
        "parameters": [ { "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/IssueID" }, { "$ref": "#/components/parameters/CSRFToken" } ],
        "responses": {
          "200": { "description": "Closed issue.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Issue" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Issue not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid issue ID.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/repos/{repo_id}/issues/{issue_id}/reopen": {
      "post": {
        "tags": ["issues"],
        "summary": "Reopen an issue",
        "operationId": "reopenIssue",
        "parameters": [ { "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/IssueID" }, { "$ref": "#/components/parameters/CSRFToken" } ],
        "responses": {
          "200": { "description": "Reopened issue.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Issue" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Issue not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid issue ID.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/user/issues": {
      "get": {
        "tags": ["issues"],
        "summary": "List issues authored by the caller",
        "operationId": "listUserIssues",
        "responses": {
          "200": { "description": "Issues.", "content": { "application/json": { "schema": { "type": "array", "items": { "$ref": "#/components/schemas/Issue" } } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/issues/{issue_id}/comments": {
      "get": {
        "tags": ["issues"],
        "summary": "List comments on an issue",
        "operationId": "listIssueComments",
        "security": [],
        "parameters": [ { "$ref": "#/components/parameters/IssueID" }, { "$ref": "#/components/parameters/Page" }, { "$ref": "#/components/parameters/PerPage" } ],
        "responses": {
          "200": { "description": "Paginated comments.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/CommentPage" } } } },
          "400": { "description": "Invalid pagination.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Issue not found or repository private.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid issue ID.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      },
      "post": {
        "tags": ["issues"],
        "summary": "Create a comment",
        "operationId": "createComment",
        "parameters": [ { "$ref": "#/components/parameters/IssueID" }, { "$ref": "#/components/parameters/CSRFToken" } ],
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/CommentCreate" } } }
        },
        "responses": {
          "201": { "description": "Comment created.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Comment" } } } },
          "400": { "description": "Malformed body or missing field.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid issue ID or empty body.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/comments/{comment_id}": {
      "get": {
        "tags": ["issues"],
        "summary": "Get a comment",
        "operationId": "getComment",
        "security": [],
        "parameters": [ { "$ref": "#/components/parameters/CommentID" } ],
        "responses": {
          "200": { "description": "Comment.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Comment" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Comment not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid comment ID.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      },
      "patch": {
        "tags": ["issues"],
        "summary": "Update a comment",
        "operationId": "updateComment",
        "parameters": [ { "$ref": "#/components/parameters/CommentID" }, { "$ref": "#/components/parameters/CSRFToken" } ],
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/CommentUpdate" } } }
        },
        "responses": {
          "200": { "description": "Updated comment.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Comment" } } } },
          "400": { "description": "Malformed body or missing field.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Comment not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid comment ID or empty body.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      },
      "delete": {
        "tags": ["issues"],
        "summary": "Delete a comment",
        "operationId": "deleteComment",
        "parameters": [ { "$ref": "#/components/parameters/CommentID" }, { "$ref": "#/components/parameters/CSRFToken" } ],
        "responses": {
          "204": { "description": "Comment deleted." },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Comment not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid comment ID.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/preview-plugins": {
      "get": {
        "tags": ["system"],
        "summary": "List live availability of bundled preview plugins",
        "operationId": "getPreviewPluginAvailability",
        "security": [],
        "responses": {
          "200": { "description": "Public, uncached feature metadata. No configuration or account data is exposed.", "content": { "application/json": { "schema": { "type": "object", "required": ["plugins"], "properties": { "plugins": { "type": "array", "items": { "type": "object", "required": ["id", "name", "description", "enabled"], "properties": { "id": { "type": "string" }, "name": { "type": "string" }, "description": { "type": "string" }, "enabled": { "type": "boolean" } } } } } } } } }
        }
      }
    },
    "/api/v1/markdown-embeds": {
      "get": {
        "tags": ["system"],
        "summary": "Read effective Markdown embed permissions",
        "operationId": "getMarkdownEmbedAvailability",
        "responses": {
          "200": { "description": "Effective availability of each fixed provider.", "content": { "application/json": { "schema": { "type": "object", "required": ["youtube", "figma"], "properties": { "youtube": { "type": "boolean" }, "figma": { "type": "boolean" } } } } } },
          "401": { "description": "Authentication is required by this instance." }
        }
      }
    },
    "/api/v1/markdown-embeds/{provider}/{kind}/{id}": {
      "get": {
        "tags": ["system"],
        "summary": "Open a user-initiated, permitted Markdown embed",
        "operationId": "openMarkdownEmbed",
        "parameters": [
          { "name": "provider", "in": "path", "required": true, "schema": { "type": "string", "enum": ["youtube", "figma"] } },
          { "name": "kind", "in": "path", "required": true, "schema": { "type": "string", "enum": ["video", "design", "board", "proto"] } },
          { "name": "id", "in": "path", "required": true, "schema": { "type": "string", "maxLength": 64 } }
        ],
        "responses": {
          "307": { "description": "Uncached fixed-provider redirect. This endpoint does not fetch provider content." },
          "401": { "description": "Authentication is required by this instance." },
          "404": { "description": "Provider or media identifier not accepted, or disabled by instance policy." }
        }
      }
    },
    "/api/v1/instance": {
      "get": {
        "tags": ["system"],
        "summary": "Read public instance information",
        "operationId": "getInstanceProfile",
        "description": "Public name and policies needed to render the SourceLab sign-in and repository creation screens. No credentials or internal settings are returned.",
        "security": [],
        "responses": {
          "200": { "description": "Public instance information.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/InstanceProfile" } } } }
        }
      }
    },
    "/api/v1/instance/registration-welcome": {
      "get": {
        "tags": ["system"],
        "summary": "Read the public sign-up welcome message",
        "operationId": "getRegistrationWelcome",
        "security": [],
        "responses": {
          "200": { "description": "Public Markdown, empty when self-service registration is closed or no message is configured.", "content": { "application/json": { "schema": { "type": "object", "required": ["markdown"], "properties": { "markdown": { "type": "string", "maxLength": 16384 } } } } } },
          "503": { "description": "Registration policy unavailable." }
        }
      }
    },
    "/api/v1/instance/icon": {
      "get": {
        "tags": ["system"],
        "summary": "Read the configured instance icon",
        "operationId": "getInstanceIcon",
        "security": [],
        "parameters": [
          { "name": "v", "in": "query", "schema": { "type": "string" }, "description": "Optional version from the instance profile; stale versions return 404." },
          { "name": "size", "in": "query", "schema": { "type": "integer", "enum": [192, 512] }, "description": "Optional square PNG size for web app icons." }
        ],
        "responses": {
          "200": { "description": "Configured image.", "content": {
            "image/png": { "schema": { "type": "string", "format": "binary" } },
            "image/jpeg": { "schema": { "type": "string", "format": "binary" } }
          } },
          "404": { "description": "No custom icon exists, or the requested version or size is unavailable." }
        }
      }
    },
    "/api/v1/admin/configuration": {
      "get": {
        "tags": ["admin"],
        "summary": "Read the instance configuration",
        "operationId": "getInstanceConfiguration",
        "description": "Returns configured settings, their defaults, source and restart status. Sensitive values are omitted. Environment overrides cannot be edited.",
        "responses": {
          "200": { "description": "Configuration and revision.", "headers": { "Cache-Control": { "schema": { "type": "string", "example": "no-store" } } }, "content": { "application/json": { "schema": { "$ref": "#/components/schemas/InstanceConfiguration" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Administrator access required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      },
      "patch": {
        "tags": ["admin"],
        "summary": "Save instance configuration changes",
        "operationId": "updateInstanceConfiguration",
        "description": "Validates and atomically saves a batch of TOML changes. Settings marked for restart remain pending; other changes apply immediately.",
        "parameters": [ { "$ref": "#/components/parameters/CSRFToken" } ],
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/InstanceConfigurationUpdate" } } }
        },
        "responses": {
          "200": { "description": "Configuration after saving.", "headers": { "Cache-Control": { "schema": { "type": "string", "example": "no-store" } } }, "content": { "application/json": { "schema": { "$ref": "#/components/schemas/InstanceConfiguration" } } } },
          "400": { "description": "Malformed request body.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Administrator access, allowed Origin, and CSRF validation required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "409": { "description": "Stale revision or concurrent edit. Reload the current configuration and retry.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Unknown or invalid setting, or a setting that is not editable.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "500": { "description": "Unable to save the configuration.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "503": { "description": "Audit log unavailable; no configuration write was attempted.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/admin/configuration/history": {
      "get": {
        "tags": ["admin"],
        "summary": "List instance configuration changes",
        "operationId": "getInstanceConfigurationHistory",
        "description": "Lists validated web/API setting changes and their write outcomes, newest first. Never includes values or secrets. Direct TOML and environment edits are not recorded.",
        "parameters": [
          { "name": "before", "in": "query", "description": "Use next_before from the previous page to read older changes.", "schema": { "type": "string", "pattern": "^[1-9][0-9]*$" } },
          { "name": "outcome", "in": "query", "schema": { "type": "string", "enum": ["saved", "pending", "unconfirmed"] } },
          { "name": "from", "in": "query", "description": "First included UTC date.", "schema": { "type": "string", "format": "date" } },
          { "name": "through", "in": "query", "description": "Last included UTC date.", "schema": { "type": "string", "format": "date" } }
        ],
        "responses": {
          "200": { "description": "Up to 25 audit entries and an optional cursor.", "headers": { "Cache-Control": { "schema": { "type": "string", "example": "no-store" } } }, "content": { "application/json": { "schema": { "$ref": "#/components/schemas/InstanceConfigurationHistory" } } } },
          "400": { "description": "Invalid history cursor or filter.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Administrator access required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "500": { "description": "Unable to read configuration change history.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/admin/system-hooks": {
      "get": { "tags": ["admin"], "operationId": "listSystemHooks", "summary": "List instance-wide webhook endpoints without secrets", "responses": { "200": { "description": "System hooks and the supported event list. Includes delivery_pause_reason: empty for enabled, instance_policy for paused delivery, or instance_read_only." }, "403": { "description": "Instance administrator required." }, "503": { "description": "Webhook service unavailable." } } },
      "post": {
        "tags": ["admin"], "operationId": "createSystemHook", "summary": "Subscribe an HTTPS endpoint to public repository releases",
        "parameters": [{ "$ref": "#/components/parameters/CSRFToken" }],
        "requestBody": { "required": true, "content": { "application/json": { "schema": { "type": "object", "required": ["url", "secret"], "properties": { "url": { "type": "string", "format": "uri" }, "secret": { "type": "string", "writeOnly": true }, "events": { "type": "array", "items": { "type": "string", "enum": ["release.published"] } } } } } } },
        "responses": { "201": { "description": "Created endpoint, without the signing secret." }, "403": { "description": "Instance administrator and CSRF token required." }, "409": { "description": "Endpoint capacity reached." }, "422": { "description": "Invalid endpoint, secret or event configuration." } }
      }
    },
    "/api/v1/admin/system-hooks/{hook}": {
      "delete": { "tags": ["admin"], "operationId": "deleteSystemHook", "summary": "Delete a system hook and its delivery history", "parameters": [{ "name": "hook", "in": "path", "required": true, "schema": { "type": "string", "format": "uuid" } }, { "$ref": "#/components/parameters/CSRFToken" }], "responses": { "204": { "description": "Removed." }, "404": { "description": "System hook not found." } } }
    },
    "/api/v1/admin/system-hooks/{hook}/deliveries": {
      "get": { "tags": ["admin"], "operationId": "listSystemHookDeliveries", "summary": "List recent delivery outcomes without payloads", "parameters": [{ "name": "hook", "in": "path", "required": true, "schema": { "type": "string", "format": "uuid" } }], "responses": { "200": { "description": "Recent delivery outcomes. Includes delivery_pause_reason: empty for enabled, instance_policy for paused delivery, or instance_read_only." }, "404": { "description": "System hook not found." } } }
    },
    "/api/v1/admin/system-hooks/{hook}/ping": {
      "post": { "tags": ["admin"], "operationId": "pingSystemHook", "summary": "Queue a signed test delivery", "parameters": [{ "name": "hook", "in": "path", "required": true, "schema": { "type": "string", "format": "uuid" } }, { "$ref": "#/components/parameters/CSRFToken" }], "responses": { "202": { "description": "Test delivery queued." }, "409": { "description": "Hook paused or queue full." } } }
    },
    "/api/v1/admin/system-hooks/{hook}/deliveries/{delivery}/retry": {
      "post": { "tags": ["admin"], "operationId": "retrySystemHookDelivery", "summary": "Request one retry for an eligible system hook delivery", "parameters": [{ "name": "hook", "in": "path", "required": true, "schema": { "type": "string", "format": "uuid" } }, { "name": "delivery", "in": "path", "required": true, "schema": { "type": "string", "format": "uuid" } }, { "$ref": "#/components/parameters/CSRFToken" }], "responses": { "202": { "description": "Retry queued." }, "409": { "description": "No eligible retry." } } }
    },
    "/api/v1/admin/backups": {
      "get": {
        "tags": ["admin"],
        "summary": "Read scheduled backup status",
        "operationId": "getAdminBackupStatus",
        "description": "Read the scheduled backup policy status and last verified recovery point without revealing credentials or absolute paths.",
        "responses": {
          "200": { "description": "Backup status.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/AdminBackupStatus" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Administrator access required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "503": { "description": "Backup status unavailable.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/admin/backups/database": {
      "get": {
        "tags": ["admin"],
        "summary": "Read automatic database backup status",
        "operationId": "getAdminDatabaseBackupStatus",
        "description": "Read the independent online database backup policy status and last verified database recovery point without revealing credentials or absolute paths.",
        "responses": {
          "200": { "description": "Backup status.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/AdminBackupStatus" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Administrator access required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "503": { "description": "Backup status unavailable.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/admin/settings": {
      "get": {
        "tags": ["admin"],
        "summary": "Read instance settings",
        "operationId": "getAdminSettings",
        "description": "Compatibility view of the four original instance settings. Use /api/v1/admin/configuration for the full schema and source metadata.",
        "responses": {
          "200": { "description": "Current settings.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/AdminSettings" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Administrator access required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      },
      "patch": {
        "tags": ["admin"],
        "summary": "Update instance settings",
        "operationId": "updateAdminSettings",
        "description": "Compatibility endpoint that saves the same TOML settings as /api/v1/admin/configuration. Environment-managed values are read-only. Changes take effect on the next request; disabling public registration does not affect sign-in for existing accounts.",
        "parameters": [ { "$ref": "#/components/parameters/CSRFToken" } ],
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/AdminSettingsUpdate" } } }
        },
        "responses": {
          "200": { "description": "Updated settings.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/AdminSettings" } } } },
          "400": { "description": "Malformed body.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Administrator access or CSRF validation required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "409": { "description": "Configuration changed concurrently. Reload it and retry.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid setting value or environment-managed setting.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/admin/registration-invitations": {
      "get": {"tags": ["admin"], "summary": "List account invitations without codes or digests", "operationId": "listRegistrationInvitations", "parameters": [{"name": "before", "in": "query", "schema": {"type": "string", "format": "uuid"}}], "responses": {"200": {"description": "Paginated invitation metadata and current policy flags."}, "401": {"description": "Sign-in required."}, "403": {"description": "Administrator access required."}}},
      "post": {"tags": ["admin"], "summary": "Issue an email-bound 24-hour registration invitation", "operationId": "createRegistrationInvitation", "parameters": [{"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["email"], "additionalProperties": false, "properties": {"email": {"type": "string", "format": "email"}}}}}}, "responses": {"201": {"description": "Issued a single-use invitation. The raw code appears only in this response. No mail is sent."}, "409": {"description": "Invitation registration disabled."}, "422": {"description": "Invalid sign-in email."}}}
    },
    "/api/v1/admin/registration-invitations/{invite_id}": {
      "delete": {"tags": ["admin"], "summary": "Revoke an active account registration invitation", "operationId": "revokeRegistrationInvitation", "parameters": [{"name": "invite_id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}, {"$ref": "#/components/parameters/CSRFToken"}], "responses": {"204": {"description": "Revoked without changing any existing account."}, "409": {"description": "Invitation not active."}}}
    },
    "/api/v1/admin/users": {
      "get": {
        "tags": ["admin"],
        "summary": "List user accounts",
        "operationId": "listAdminUsers",
        "parameters": [
          { "name": "query", "in": "query", "required": false, "schema": { "type": "string" }, "description": "Case-insensitive substring match on username or email." },
          { "$ref": "#/components/parameters/Page" },
          { "name": "per_page", "in": "query", "required": false, "schema": { "type": "integer", "minimum": 1, "maximum": 200, "default": 50 } }
        ],
        "responses": {
          "200": { "description": "User page.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/AdminUserList" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Administrator access required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      },
      "post": {
        "tags": ["admin"],
        "summary": "Create a user account",
        "operationId": "createAdminUser",
        "description": "Usable when public registration is disabled. The password is hashed with the same Argon2id parameters as registration.",
        "parameters": [ { "$ref": "#/components/parameters/CSRFToken" } ],
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/AdminUserCreate" } } }
        },
        "responses": {
          "201": { "description": "Created account.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/AdminUser" } } } },
          "400": { "description": "Malformed body.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Administrator access or CSRF validation required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "409": { "description": "Username or email already exists.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Missing or invalid fields.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/admin/users/{user_id}": {
      "patch": {
        "tags": ["admin"],
        "summary": "Promote, demote, suspend, or unsuspend a user",
        "operationId": "updateAdminUser",
        "description": "Removing the last active administrator is refused with 409. Suspension deletes the account's sessions and revokes managed Lore tokens.",
        "parameters": [ { "$ref": "#/components/parameters/UserID" }, { "$ref": "#/components/parameters/CSRFToken" } ],
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/AdminUserUpdate" } } }
        },
        "responses": {
          "200": { "description": "Updated account.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/AdminUser" } } } },
          "400": { "description": "Malformed body.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Administrator access or CSRF validation required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "User not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "409": { "description": "Refused because it would remove the last active administrator.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid user ID or no fields supplied.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      },
      "delete": {
        "tags": ["admin"],
        "summary": "Delete a user account",
        "operationId": "deleteAdminUser",
        "description": "Requires the current administrator password, enrolled authenticator or recovery code, and the exact target username. Self-deletion is refused. Deletes sessions, managed Lore tokens, memberships, and collaborator rows. Accounts that own repositories are refused with 409 until those repositories are transferred or deleted. Authored issues, comments, and pull requests are retained as historical records.",
        "parameters": [ { "$ref": "#/components/parameters/UserID" }, { "$ref": "#/components/parameters/CSRFToken" } ],
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "type": "object", "additionalProperties": false, "required": ["confirmation", "current_password"], "properties": {
            "confirmation": { "type": "string", "minLength": 1, "description": "Exact current username of the target account." },
            "current_password": { "type": "string", "format": "password", "writeOnly": true },
            "code": { "type": "string", "writeOnly": true, "description": "Current authenticator or recovery code when the acting administrator has MFA enabled." }
          } } } }
        },
        "responses": {
          "204": { "description": "Account deleted." },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Administrator access or CSRF validation required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "User not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "409": { "description": "Refused because the user owns repositories or is the last active administrator.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid user ID.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },

    "/api/v1/admin/users/{user_id}/display-name": {
      "patch": {
        "tags": ["admin"],
        "summary": "Edit a user's display-only profile name",
        "operationId": "updateAdminUserDisplayName",
        "description": "Changes only the display name, preserving the username, login, existing profile content and publication state.",
        "parameters": [{"$ref": "#/components/parameters/UserID"}, {"$ref": "#/components/parameters/CSRFToken"}],
        "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["display_name"], "additionalProperties": false, "properties": {"display_name": {"type": "string", "maxLength": 80}}}}}},
        "responses": {"204": {"description": "Display name saved."}, "400": {"description": "Invalid JSON."}, "401": {"description": "Sign-in required."}, "403": {"description": "Administrator access and CSRF are required."}, "404": {"description": "Account not found."}, "422": {"description": "Invalid target or display name."}}
      }
    },
    "/api/v1/admin/users/{user_id}/credentials": {
      "get": {
        "tags": ["admin"],
        "summary": "Read available user security actions",
        "operationId": "getAdminUserCredentialCapabilities",
        "parameters": [{"$ref": "#/components/parameters/UserID"}],
        "responses": {"200": {"description": "Only capability flags and authenticator presence; never credentials.", "content": {"application/json": {"schema": {"type": "object", "properties": {"target_is_actor": {"type": "boolean"}, "actor_can_reauthenticate": {"type": "boolean"}, "actor_requires_factor": {"type": "boolean"}, "target_has_local_password": {"type": "boolean"}, "target_has_web_factor": {"type": "boolean"}, "target_linked_provider": {"type": "boolean"}}}}}}, "401": {"description": "Sign-in required."}, "403": {"description": "Administrator access required."}, "404": {"description": "Account not found."}, "409": {"description": "Use personal security settings to manage your own credentials."}}
      },
      "patch": {
        "tags": ["admin"],
        "summary": "Change one account security setting with fresh administrator proof",
        "description": "SourceLab can rename a username, replace a local password or login email, or disable its authenticator. Only username changes are allowed for the acting administrator. Renames preserve existing sessions, Lore clone addresses, and linked providers. Other successful actions revoke the target browser sessions and managed Lore tokens.",
        "operationId": "updateAdminUserCredentials",
        "parameters": [{"$ref": "#/components/parameters/UserID"}, {"$ref": "#/components/parameters/CSRFToken"}],
        "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["current_password"], "additionalProperties": false, "properties": {"current_password": {"type": "string", "writeOnly": true, "format": "password"}, "code": {"type": "string", "writeOnly": true}, "username": {"type": "string", "minLength": 2, "maxLength": 39}, "email": {"type": "string", "format": "email"}, "new_password": {"type": "string", "writeOnly": true, "format": "password"}, "disable_totp": {"type": "boolean"}}}}}},
        "responses": {"204": {"description": "Security action completed."}, "400": {"description": "Invalid JSON."}, "401": {"description": "Invalid or missing administrator proof."}, "403": {"description": "Administrator access and CSRF are required."}, "404": {"description": "Account not found."}, "409": {"description": "Conflicting or unsupported security change."}, "422": {"description": "Invalid security action or values."}, "429": {"description": "Proof attempts rate-limited."}}
      }
    },
    "/api/v1/repos/{repo_id}/wiki": {
      "get": {
        "tags": ["repositories"],
        "summary": "Read a pinned Markdown page and bounded wiki index",
        "operationId": "getWikiHome",
        "parameters": [{"name":"repo_id","in":"path","required":true,"schema":{"type":"string","format":"uuid"}}, {"name":"page","in":"query","required":false,"description":"A literal Markdown path within the wiki, default Home.md.","schema":{"type":"string","maxLength":240}}, {"name":"history","in":"query","required":false,"description":"Set to 1 to include recent first-parent changes to this exact path.","schema":{"type":"string","enum":["1"]}}, {"name":"revision_only","in":"query","description":"Set to 1 to read just the current native revision and access state without reading the page or its index.","schema":{"type":"string","enum":["1"]}}],
        "responses": {
          "200":{"description":"Wiki state, whether the caller may create or edit it, and the visible pinned Markdown and page paths when active. Defaults to Home.md. An incomplete index is marked index_limited. Requested history reports entries, examined and complete for up to 16 verified revisions. With revision_only=1 the response contains just state, revision, access flags and clone URL."},
          "404":{"description":"Repository or wiki page not visible."},
          "413":{"description":"The selected page exceeds the web preview limit."},
          "415":{"description":"The selected page is not UTF-8 Markdown."},
          "422":{"description":"Invalid Markdown page path."},
          "503":{"description":"The native wiki or its exact revision is unavailable."}
        }
      },
      "post": {
        "tags": ["repositories"],
        "summary": "Provision a native companion and its initial Home.md",
        "description": "A repository administrator can publish the first Markdown page when instance repository creation policy permits it. The wiki appears only after verifying the exact native identity and revision. Retry an interrupted request with the original Markdown once creation is permitted.",
        "operationId": "createWikiHome",
        "parameters": [
          {"name":"repo_id","in":"path","required":true,"schema":{"type":"string","format":"uuid"}},
          {"$ref":"#/components/parameters/CSRFToken"}
        ],
        "requestBody": {"required":true,"content":{"application/json":{"schema":{"type":"object","required":["markdown"],"properties":{"markdown":{"type":"string","minLength":1,"maxLength":262144}}}}}},
        "responses": {
          "201":{"description":"Verified Home.md path, revision and configured native clone URL."},
          "400":{"description":"Malformed request."},
          "401":{"description":"Authentication required."},
          "403":{"description":"Repository administration, instance permission to create repositories, and CSRF proof required."},
          "404":{"description":"Native wiki provisioning or repository is unavailable."},
          "409":{"description":"Repository state, existing wiki, or a conflicting reservation."},
          "422":{"description":"Empty or oversized Markdown."}
        }
      },
      "put": {
        "tags": ["repositories"],
        "summary": "Edit or explicitly create a pinned Markdown page",
        "operationId": "updateWikiHome",
        "parameters": [
          {"name":"repo_id","in":"path","required":true,"schema":{"type":"string","format":"uuid"}},
          {"name":"page","in":"query","required":false,"description":"A literal Markdown path within the wiki, default Home.md.","schema":{"type":"string","maxLength":240}},
          {"$ref":"#/components/parameters/CSRFToken"}
        ],
        "requestBody": {"required":true,"content":{"application/json":{"schema":{"type":"object","required":["markdown","expected_revision"],"properties":{"markdown":{"type":"string","minLength":1,"maxLength":262144},"expected_revision":{"type":"string","pattern":"^[0-9a-fA-F]{64}$"},"create_only":{"type":"boolean","default":false,"description":"Create a new non-Home page only if its literal path is unused at the expected revision."}}}}}},
        "responses": {
          "200":{"description":"Verified Lore revision. An unchanged edit returns the current revision."},
          "201":{"description":"New page published; returns the verified Lore revision."},
          "401":{"description":"Authentication required."},
          "403":{"description":"Repository write access and CSRF proof required."},
          "404":{"description":"Wiki or Markdown page not found."},
          "409":{"description":"The wiki is archived, the revision changed, the path is occupied, or the tree is too large to verify absence."},
          "422":{"description":"Invalid Markdown, page path or revision."},
          "502":{"description":"The exact native result could not be verified."}
        }
      },
      "patch": {
        "tags": ["repositories"],
        "summary": "Enable or disable an existing wiki without changing its native data",
        "operationId": "setWikiEnabled",
        "parameters": [
          {"name":"repo_id","in":"path","required":true,"schema":{"type":"string","format":"uuid"}},
          {"$ref":"#/components/parameters/CSRFToken"}
        ],
        "requestBody": {"required":true,"content":{"application/json":{"schema":{"type":"object","required":["enabled"],"properties":{"enabled":{"type":"boolean"}}}}}},
        "responses": {
          "204":{"description":"Wiki access state updated."},
          "400":{"description":"Missing or malformed enabled flag."},
          "401":{"description":"Authentication required."},
          "403":{"description":"Repository administration and CSRF proof required."},
          "404":{"description":"No provisioned wiki was found."}
        }
      }
    },
    "/api/v1/admin/background-jobs": {
      "get": {
        "tags": ["admin"],
        "summary": "Inspect a background job queue",
        "description": "Administrator-only, uncached page of up to 25 jobs from the live queue. No payloads, credentials, logs, or worker leases are included. CI runs, revision checks, merges, and webhook deliveries are ordered newest first. Mirrors and pipeline schedules are ordered by their saved due time. Pipeline schedules show the last scheduling result, not runner health. When instance policy pauses mirror scheduling, their existing state and last result are preserved. The issue_email queue returns only an email_summary aggregate, without individual jobs.",
        "operationId": "getAdminBackgroundJobs",
        "parameters": [{"name": "queue", "in": "query", "required": true, "schema": {"type": "string", "enum": ["ci", "pipeline_schedules", "revision_checks", "merges", "mirrors", "webhooks", "issue_email"]}}, {"name": "q", "in": "query", "schema": {"type": "string", "maxLength": 255}, "description": "Substring in repository slug or an exact job, repository, or runner ID."}, {"name": "state", "in": "query", "schema": {"type": "string", "maxLength": 48}, "description": "Exact displayed status code. Expired pipeline, revision-check and webhook attempts are listed as queued; active mirrors are listed as running."}, {"name": "after", "in": "query", "schema": {"type": "string", "maxLength": 256}, "description": "Opaque next_after cursor from the previous page. Keep queue and filters unchanged."}],
        "responses": {
          "200": {"description": "Queue snapshot.", "content": {"application/json": {"schema": {"type": "object", "required": ["jobs", "sampled_at", "has_more"], "properties": {"email_summary": {"type": "object", "required": ["counts", "oldest_pending_unix"], "properties": {"counts": {"type": "object", "additionalProperties": {"type": "integer", "minimum": 0}}, "oldest_pending_unix": {"type": "integer", "minimum": 0}, "paused_reason": {"type": "string"}}}, "jobs": {"type": "array", "maxItems": 25, "items": {"type": "object", "required": ["id", "repository_id", "repository", "runner_id", "state", "time_unix"], "properties": {"id": {"type": "string"}, "repository_id": {"type": "string"}, "repository": {"type": "string"}, "runner_id": {"type": "string"}, "state": {"type": "string"}, "time_unix": {"type": "integer", "format": "int64", "description": "UTC Unix seconds at request or creation, or the saved due-time cursor for mirrors and pipeline schedules. A paused schedule has no next occurrence while paused."}, "schedule_paused": {"type": "boolean", "description": "Pipeline schedules only. Whether scheduling is paused for this repository, independently of instance policy."}, "next_attempt_unix": {"type": "integer", "format": "int64", "description": "Queued webhook deliveries only. UTC Unix seconds of a future retry or the collected time if already eligible; consult the pause flags before interpreting."}}}}, "sampled_at": {"type": "string", "format": "date-time"}, "has_more": {"type": "boolean"}, "instance_read_only": {"type": "boolean", "description": "Present and true when the running instance is read-only and does not process these queues. Saved restart-pending changes are not reflected."}, "scheduling_paused": {"type": "boolean", "description": "Present and true when instance policy pauses new mirror runs or new runner assignments in the CI and revision-check queues; it also pauses the pipeline scheduler. For webhooks it pauses outbound delivery."}, "next_after": {"type": ["string", "null"]}}}}}},
          "400": {"description": "Missing or unsupported queue, invalid filters or cursor."},
          "401": {"description": "Authentication required."},
          "403": {"description": "Administrator access required."}
        }
      }
    },
    "/api/v1/repos/{repo_id}/registry-manifest": {
      "get": {
        "tags": ["repositories"],
        "operationId": "inspectRepositoryRegistryManifest",
        "summary": "Inspect one known container image reference",
        "description": "Repository administrators can read manifest headers for one image in this repository's immutable registry namespace. SourceLab contacts the configured HTTPS registry without following redirects. No credentials, manifest content or layer data are returned.",
        "parameters": [
          {"name":"repo_id","in":"path","required":true,"schema":{"type":"string","format":"uuid"}},
          {"name":"image","in":"query","required":true,"description":"Relative image name, such as build/tools.","schema":{"type":"string","maxLength":216}},
          {"name":"reference","in":"query","required":true,"description":"Tag or an exact digest.","schema":{"type":"string","maxLength":140}}
        ],
        "responses": {
          "200":{"description":"Registry-reported manifest metadata, not layer size.","content":{"application/json":{"schema":{"type":"object","required":["digest","media_type","size"],"properties":{"digest":{"type":"string"},"media_type":{"type":"string"},"size":{"type":["integer","null"],"format":"int64","minimum":0}}}}}},
          "401":{"description":"Sign-in required."},
          "403":{"description":"Repository administration and current registry pull access required."},
          "404":{"description":"Registry, repository or image reference unavailable."},
          "422":{"description":"Invalid image name or reference."},
          "502":{"description":"Registry did not return usable manifest metadata."}
        }
      }
    },
    "/api/v1/repos/{repo_id}/registry-credentials": {
      "get": {
        "tags": ["repositories"],
        "summary": "List repository OCI registry credentials",
        "operationId": "listRegistryCredentials",
        "parameters": [
          {"name":"repo_id","in":"path","required":true,"schema":{"type":"string","format":"uuid"}},
          {"name":"offset","in":"query","schema":{"type":"integer","minimum":0,"maximum":10000}}
        ],
        "responses": {
          "200": {"description":"Repository registry origin, immutable image namespace, and at most 50 credential summaries. Does not return secrets or digests."},
          "401": {"description":"Authentication required."},
          "403": {"description":"Repository administration required."},
          "404": {"description":"Registry disabled or repository unavailable."}
        }
      },
      "post": {
        "tags": ["repositories"],
        "summary": "Create a repository OCI registry credential",
        "operationId": "createRegistryCredential",
        "parameters": [
          {"name":"repo_id","in":"path","required":true,"schema":{"type":"string","format":"uuid"}},
          {"$ref":"#/components/parameters/CSRFToken"}
        ],
        "requestBody": {"required":true,"content":{"application/json":{"schema":{
          "type":"object","required":["name","expires_in_days"],"properties":{
            "name":{"type":"string","minLength":1,"maxLength":100},
            "expires_in_days":{"type":"integer","minimum":1,"maximum":30},
            "may_push":{"type":"boolean","default":false}
          }
        }}}},
        "responses": {
          "201": {"description":"A new registry credential. Its id is the username and its secret is shown once."},
          "400": {"description":"Malformed request."},
          "401": {"description":"Authentication required."},
          "403": {"description":"Repository administration and CSRF proof required."},
          "404": {"description":"Registry disabled or repository unavailable."},
          "409": {"description":"Repository state disallows the requested access."},
          "422": {"description":"Invalid name or expiry."}
        }
      }
    },
    "/api/v1/repos/{repo_id}/registry-credentials/{credential_id}": {
      "delete": {
        "tags": ["repositories"],
        "summary": "Revoke a repository OCI registry credential",
        "operationId": "revokeRegistryCredential",
        "parameters": [
          {"name":"repo_id","in":"path","required":true,"schema":{"type":"string","format":"uuid"}},
          {"name":"credential_id","in":"path","required":true,"schema":{"type":"string","format":"uuid"}},
          {"$ref":"#/components/parameters/CSRFToken"}
        ],
        "responses": {
          "204": {"description":"Revoked. Existing registry access tokens expire within two minutes."},
          "401": {"description":"Authentication required."},
          "403": {"description":"Repository administration and CSRF proof required."},
          "404": {"description":"Registry disabled or active credential unavailable."}
        }
      }
    },
    "/api/v1/registry/token": {
      "get": {
        "tags": ["repositories"],
        "summary": "Exchange an OCI registry credential for scoped Bearer access",
        "description": "Distribution token realm. Uses Basic authentication with the generated registry credential ID and secret rather than browser or Lore credentials. Anonymous pull respects public repository visibility and instance policy. No refresh token is issued.",
        "operationId": "exchangeRegistryCredential",
        "parameters": [
          {"name":"service","in":"query","required":true,"schema":{"type":"string"},"description":"Exact configured registry HTTPS origin."},
          {"name":"scope","in":"query","style":"form","explode":true,"schema":{"type":"array","maxItems":12,"items":{"type":"string"}}}
        ],
        "responses": {
          "200": {"description":"Short-lived registry token with the granted subset of actions."},
          "400": {"description":"Invalid service or scope request."},
          "401": {"description":"Invalid or required registry credential."},
          "404": {"description":"Registry authentication disabled."},
          "503": {"description":"Temporary authorization failure."}
        }
      }
    },
    "/api/v1/admin/smtp/test": {
      "post": {
        "tags": ["admin"],
        "summary": "Send one explicitly confirmed SMTP test to the current administrator",
        "description": "The recipient must exactly match the authenticated administrator's account email. The operator-managed relay and sender are used; this command does not enable notifications or verify an account.",
        "operationId": "sendAdminSmtpTest",
        "parameters": [{"$ref": "#/components/parameters/CSRFToken"}],
        "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["confirm_email"], "additionalProperties": false, "properties": {"confirm_email": {"type": "string", "format": "email"}}}}}},
        "responses": {
          "204": {"description": "The SMTP relay accepted the message; inbox delivery is not guaranteed."},
          "400": {"description": "Malformed confirmation request."},
          "401": {"description": "Sign-in required."},
          "403": {"description": "Instance administrator and valid CSRF proof required."},
          "409": {"description": "Delivery is not configured or the confirmation no longer matches the account."},
          "422": {"description": "A single valid email must be confirmed."},
          "429": {"description": "The instance attempts at most one test per minute."},
          "502": {"description": "The SMTP relay could not be reached or did not accept the message. Private transport details are not returned."},
          "503": {"description": "The configuration or cooldown store is unavailable."}
        }
      }
    },
    "/api/v1/admin/stats": {
      "get": {
        "tags": ["admin"],
        "summary": "Instance statistics",
        "operationId": "getAdminStats",
        "responses": {
          "200": { "description": "Instance account, content, package storage, system, and resource statistics. Administrator-only; responses are not cached.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/AdminStats" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Administrator access required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/admin/stats/resources": {
      "get": {
        "tags": ["admin"],
        "summary": "Read live instance resource usage",
        "description": "Returns the latest in-memory sample without collecting repository statistics or contacting Lore. Only instance administrators can read it.",
        "operationId": "getAdminResourceStats",
        "responses": {
          "200": { "description": "Latest resource sample or null when no sampler is configured. Not cached by the client.", "content": { "application/json": { "schema": { "type": "object", "required": ["resource_usage", "observed_at"], "properties": { "resource_usage": { "$ref": "#/components/schemas/AdminResourceUsage" }, "observed_at": { "type": "string", "format": "date-time", "description": "Server clock when the resource sample was read." } } } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Administrator access required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/admin/usage-trends": {
      "get": {
        "tags": ["admin"],
        "summary": "Read daily instance usage samples",
        "description": "Uncached administrator-only observations of recorded users, repositories, and scoped access groups. Counts are not reconstructed for days with no sample.",
        "operationId": "getAdminUsageTrends",
        "responses": {
          "200": {
            "description": "Up to 365 UTC daily samples, oldest first. An empty array means no samples have been collected.",
            "content": {"application/json": {"schema": {
              "type": "object", "required": ["samples", "retention_days"],
              "properties": {
                "retention_days": {"type": "integer", "minimum": 1, "maximum": 365},
                "samples": {"type": "array", "maxItems": 365, "items": {
                  "type": "object", "required": ["sampled_at", "users", "repositories", "access_groups"],
                  "properties": {
                    "sampled_at": {"type": "string", "format": "date-time"},
                    "users": {"type": "integer", "format": "int64", "minimum": 0},
                    "repositories": {"type": "integer", "format": "int64", "minimum": 0},
                    "access_groups": {"type": "integer", "format": "int64", "minimum": 0}
                  }
                }}
              }
            }}}
          },
          "401": {"description": "Authentication required."},
          "403": {"description": "Administrator access required."}
        }
      }
    },
    "/api/v1/user/work/items": {
      "get": {"tags": ["work"],"summary": "List visible work items and attention counters","operationId": "listWorkItems","responses": {"200": {"description": "List visible work items and attention counters","content": {"application/json": {"schema": {"type": "object","required": ["items","next_offset","counts"],"properties": {"items": {"type": "array","items": {"type": "object","required": ["id","kind","title","repository","occurred_at","href","state"],"properties": {"id": {"type": "string"},"number": {"type": "integer","minimum": 1},"kind": {"type": "string"},"title": {"type": "string"},"repository": {"type": "string"},"occurred_at": {"type": "string"},"href": {"type": "string"},"state": {"type": "string"}}}},"next_offset": {"type": "integer","minimum": 0,"nullable": true},"counts": {"type": "object","additionalProperties": {"type": "integer","minimum": 0}}}}}}},"400": {"description": "Invalid request.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"401": {"description": "Authentication required.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"403": {"description": "Forbidden.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"404": {"description": "Resource not found.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"422": {"description": "Invalid options.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}},"parameters": [{"name": "filter","in": "query","schema": {"type": "string","enum": ["attention","assigned_issues","all_issues","all_pulls","created_pulls","assigned_pulls","review_requested"]}},{"name": "offset","in": "query","schema": {"type": "integer","minimum": 0}}]}
    },
    "/api/v1/user/profile/contributions": {"get":{"tags":["work"],"operationId":"getOwnProfileContributions","summary":"Get your contributions, including currently accessible private repositories","parameters":[{"name":"month","in":"query","description":"Select a UTC calendar month within the window; defaults to the current month.","schema":{"type":"string","pattern":"^[0-9]{4}-[0-9]{2}$"}}],"responses":{"200":{"description":"Recorded activity in the last 365 UTC days plus the latest events from the selected month. Direct native Lore activity without authenticated web attribution is excluded.","content":{"application/json":{"schema":{"type":"object","required":["from","through","month","days","items","has_more"],"properties":{"from":{"type":"string","format":"date"},"through":{"type":"string","format":"date"},"month":{"type":"string","pattern":"^[0-9]{4}-[0-9]{2}$"},"days":{"type":"array","maxItems":365,"items":{"type":"object","required":["date","count"],"properties":{"date":{"type":"string","format":"date"},"count":{"type":"integer","minimum":0}}}},"items":{"type":"array","maxItems":50,"items":{"type":"object","required":["id","kind","title","repository","actor","occurred_at","href"],"properties":{"id":{"type":"string"},"kind":{"type":"string","enum":["lore_revision","issue_opened","pull_request_opened","pull_request_reviewed"]},"title":{"type":"string"},"repository":{"type":"string"},"actor":{"type":"string"},"occurred_at":{"type":"string","format":"date-time"},"href":{"type":"string"}}}},"has_more":{"type":"boolean","description":"More monthly events exist than returned, but calendar counts include them."}}}}}},"400":{"description":"Invalid month."},"401":{"description":"Authentication required."},"404":{"description":"Profile unavailable."}}}},
    "/api/v1/users/{username}/contributions": {"get":{"tags":["work"],"operationId":"getPublicProfileContributions","summary":"Get opted-in public profile contributions from public repositories only","parameters":[{"name":"username","in":"path","required":true,"schema":{"type":"string"}},{"name":"month","in":"query","description":"Select a UTC calendar month within the window; defaults to the current month.","schema":{"type":"string","pattern":"^[0-9]{4}-[0-9]{2}$"}}],"responses":{"200":{"description":"Recorded activity in the last 365 UTC days plus the latest events from the selected month. Direct native Lore activity without authenticated web attribution is excluded.","content":{"application/json":{"schema":{"type":"object","required":["from","through","month","days","items","has_more"],"properties":{"from":{"type":"string","format":"date"},"through":{"type":"string","format":"date"},"month":{"type":"string","pattern":"^[0-9]{4}-[0-9]{2}$"},"days":{"type":"array","maxItems":365,"items":{"type":"object","required":["date","count"],"properties":{"date":{"type":"string","format":"date"},"count":{"type":"integer","minimum":0}}}},"items":{"type":"array","maxItems":50,"items":{"type":"object","required":["id","kind","title","repository","actor","occurred_at","href"],"properties":{"id":{"type":"string"},"kind":{"type":"string","enum":["lore_revision","issue_opened","pull_request_opened","pull_request_reviewed"]},"title":{"type":"string"},"repository":{"type":"string"},"actor":{"type":"string"},"occurred_at":{"type":"string","format":"date-time"},"href":{"type":"string"}}}},"has_more":{"type":"boolean","description":"More monthly events exist than returned, but calendar counts include them."}}}}}},"400":{"description":"Invalid month."},"401":{"description":"Authentication required."},"404":{"description":"Profile unavailable."}}}},
    "/api/v1/user/work/activity": {
      "get": {"tags": ["work"],"summary": "List permission-filtered development activity","operationId": "listWorkActivity","responses": {"200": {"description": "List permission-filtered development activity","content": {"application/json": {"schema": {"type": "object","required": ["items","next_offset"],"properties": {"items": {"type": "array","items": {"type": "object","required": ["id","kind","title","repository","occurred_at","href","actor"],"properties": {"id": {"type": "string"},"kind": {"type": "string"},"title": {"type": "string"},"repository": {"type": "string"},"occurred_at": {"type": "string"},"href": {"type": "string"},"actor": {"type": "string"}}}},"next_offset": {"type": "integer","minimum": 0,"nullable": true}}}}}},"400": {"description": "Invalid request.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"401": {"description": "Authentication required.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"403": {"description": "Forbidden.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"404": {"description": "Resource not found.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"422": {"description": "Invalid options.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}},"parameters": [{"name": "scope","in": "query","schema": {"type": "string","enum": ["all","mine","repositories","starred"]}},{"name": "kind","in": "query","schema": {"type": "string","enum": ["all","revisions","pulls","issues","comments","reviews","repositories"]}},{"name": "offset","in": "query","schema": {"type": "integer","minimum": 0}}]}
    },
    "/api/v1/user/work/directory": {
      "get": {"tags": ["work"],"summary": "List teams, team repositories or accessible milestones","operationId": "listWorkDirectory","responses": {"200": {"description": "List teams, team repositories or accessible milestones","content": {"application/json": {"schema": {"type": "object","required": ["items","next_offset"],"properties": {"items": {"type": "array","items": {"type": "object","required": ["id","title","description","context","state","href"],"properties": {"id": {"type": "string"},"title": {"type": "string"},"description": {"type": "string"},"context": {"type": "string"},"state": {"type": "string"},"href": {"type": "string"},"repository_id": {"type": "string"},"due_date": {"type": "string"},"issues_total": {"type": "integer","minimum": 0},"issues_closed": {"type": "integer","minimum": 0},"can_manage": {"type": "boolean"},"archived": {"type": "boolean","description": "Repository archival status, only in the team view."}}}},"archive_filter": {"type": "string","enum": ["all","active","archived"],"description": "Filter applied before pagination, only in the Team repositories view."},"next_offset": {"type": "integer","minimum": 0,"nullable": true},"counts": {"type": "object","required": ["open","closed","all"],"properties": {"open": {"type": "integer","minimum": 0},"closed": {"type": "integer","minimum": 0},"all": {"type": "integer","minimum": 0}}}}}}}},"400": {"description": "Invalid request.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"401": {"description": "Authentication required.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"403": {"description": "Forbidden.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"404": {"description": "Resource not found.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"422": {"description": "Invalid options.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}},"parameters": [{"name": "view","in": "query","schema": {"type": "string","enum": ["teams","team","milestones","milestone_repositories"]}},{"name": "id","in": "query","schema": {"type": "string"}},{"name": "state","in": "query","schema": {"type": "string","enum": ["open","closed","all"]}},{"name": "q","in": "query","schema": {"type": "string"}},{"name": "archive","in": "query","description": "Team repositories only. Defaults to all; filtering does not change membership requirements or visibility.","schema": {"type": "string","enum": ["all","active","archived"],"default": "all"}},{"name": "offset","in": "query","schema": {"type": "integer","minimum": 0}}]}
    },
    "/api/v1/user/work/access": {
      "get": {"tags": ["work"],"summary": "List recently viewed items, repositories or stars","operationId": "listWorkAccess","responses": {"200": {"description": "List recently viewed items, repositories or stars","content": {"application/json": {"schema": {"type": "object","required": ["items","next_offset"],"properties": {"items": {"type": "array","items": {"type": "object","required": ["id","kind","title","repository","occurred_at","href","repository_id","starred"],"properties": {"id": {"type": "string"},"kind": {"type": "string"},"title": {"type": "string"},"repository": {"type": "string"},"occurred_at": {"type": "string"},"href": {"type": "string"},"repository_id": {"type": "string"},"starred": {"type": "boolean"}}}},"next_offset": {"type": "integer","minimum": 0,"nullable": true}}}}}},"400": {"description": "Invalid request.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"401": {"description": "Authentication required.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"403": {"description": "Forbidden.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"404": {"description": "Resource not found.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"422": {"description": "Invalid options.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}},"parameters": [{"name": "filter","in": "query","schema": {"type": "string","enum": ["recent","repositories","starred"]}},{"name": "offset","in": "query","schema": {"type": "integer","minimum": 0}}]}
    },
    "/api/v1/user/work/recent": {
      "post": {"tags": ["work"],"summary": "Record an authorized resource visit","operationId": "recordWorkVisit","responses": {"204": {"description": "No content."},"400": {"description": "Invalid request.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"401": {"description": "Authentication required.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"403": {"description": "Forbidden.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"404": {"description": "Resource not found.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"422": {"description": "Invalid options.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}},"parameters": [{"$ref": "#/components/parameters/CSRFToken"}],"requestBody": {"required": true,"content": {"application/json": {"schema": {"type": "object","required": ["kind","id"],"properties": {"kind": {"type": "string","enum": ["repository","issue","pull"]},"id": {"type": "string"}}}}}}}
    },
    "/api/v1/user/work/stars/{repositoryID}": {
      "put": {"tags": ["work"],"summary": "Star a repository","operationId": "starWorkRepository","responses": {"204": {"description": "No content."},"400": {"description": "Invalid request.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"401": {"description": "Authentication required.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"403": {"description": "Forbidden.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"404": {"description": "Resource not found.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"422": {"description": "Invalid options.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}},"parameters": [{"name": "repositoryID","in": "path","required": true,"schema": {"type": "string"}},{"$ref": "#/components/parameters/CSRFToken"}]},
      "delete": {"tags": ["work"],"summary": "Remove a repository star","operationId": "unstarWorkRepository","responses": {"204": {"description": "No content."},"400": {"description": "Invalid request.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"401": {"description": "Authentication required.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"403": {"description": "Forbidden.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"404": {"description": "Resource not found.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"422": {"description": "Invalid options.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}},"parameters": [{"name": "repositoryID","in": "path","required": true,"schema": {"type": "string"}},{"$ref": "#/components/parameters/CSRFToken"}]}
    },
    "/api/v1/user/work/todos": {
      "get": {"tags": ["work"],"summary": "List pending personal to-dos","operationId": "listWorkTodos","responses": {"200": {"description": "List pending personal to-dos","content": {"application/json": {"schema": {"type": "object","required": ["items","next_offset","total"],"properties": {"items": {"type": "array","items": {"type": "object","required": ["id","kind","title","repository","occurred_at","href","repository_id","starred"],"properties": {"id": {"type": "string"},"kind": {"type": "string"},"title": {"type": "string"},"repository": {"type": "string"},"occurred_at": {"type": "string"},"href": {"type": "string"},"repository_id": {"type": "string"},"starred": {"type": "boolean"}}}},"next_offset": {"type": "integer","minimum": 0,"nullable": true},"total": {"type": "integer","minimum": 0}}}}}},"400": {"description": "Invalid request.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"401": {"description": "Authentication required.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"403": {"description": "Forbidden.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"404": {"description": "Resource not found.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"422": {"description": "Invalid options.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}},"parameters": [{"name": "offset","in": "query","schema": {"type": "integer","minimum": 0}}]},
      "post": {"tags": ["work"],"summary": "Save a personal to-do","operationId": "saveWorkTodo","responses": {"204": {"description": "No content."},"400": {"description": "Invalid request.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"401": {"description": "Authentication required.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"403": {"description": "Forbidden.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"404": {"description": "Resource not found.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"422": {"description": "Invalid options.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}},"parameters": [{"$ref": "#/components/parameters/CSRFToken"}],"requestBody": {"required": true,"content": {"application/json": {"schema": {"type": "object","required": ["kind","id"],"properties": {"kind": {"type": "string","enum": ["repository","issue","pull"]},"id": {"type": "string"}}}}}}}
    },
    "/api/v1/user/work/todos/{kind}/{id}": {
      "delete": {"tags": ["work"],"summary": "Complete a personal to-do","operationId": "completeWorkTodo","responses": {"204": {"description": "No content."},"400": {"description": "Invalid request.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"401": {"description": "Authentication required.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"403": {"description": "Forbidden.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"404": {"description": "Resource not found.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"422": {"description": "Invalid options.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}},"parameters": [{"name": "kind","in": "path","required": true,"schema": {"type": "string"}},{"name": "id","in": "path","required": true,"schema": {"type": "string"}},{"$ref": "#/components/parameters/CSRFToken"}]}
    },
    "/api/v1/user/work/pulls/{id}": {
      "get": {"tags": ["work"],"summary": "Get an accessible Lore pull request","operationId": "getWorkPull","responses": {"200": {"description": "Get an accessible Lore pull request","content": {"application/json": {"schema": {"type": "object","required": ["id","kind","title","repository","occurred_at","href","state","description","source_branch","target_branch","base_revision","head_revision","repository_id","repository_href","can_manage_people","can_change_state","assignees","reviewers"],"properties": {"id": {"type": "string"},"number": {"type": "integer","minimum": 1},"kind": {"type": "string"},"title": {"type": "string"},"repository": {"type": "string"},"occurred_at": {"type": "string"},"href": {"type": "string"},"state": {"type": "string"},"description": {"type": "string"},"source_branch": {"type": "string"},"target_branch": {"type": "string"},"base_revision": {"type": "string"},"head_revision": {"type": "string"},"repository_id": {"type": "string"},"repository_href": {"type": "string"},"can_manage_people": {"type": "boolean"},"can_change_state": {"type": "boolean"},"can_change_draft": {"type": "boolean"},"can_delete_source_branch": {"type": "boolean"},"can_delete": {"type": "boolean"},"delete_blocked_reason": {"type": "string"},"source_branch_id": {"type": "string"},"draft": {"type": "boolean"},"assignees": {"type": "array","items": {"type": "object","required": ["id","username"],"properties": {"id": {"type": "string"},"username": {"type": "string"}}}},"reviewers": {"type": "array","items": {"type": "object","required": ["id","username"],"properties": {"id": {"type": "string"},"username": {"type": "string"}}}}}}}}},"400": {"description": "Invalid request.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"401": {"description": "Authentication required.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"403": {"description": "Forbidden.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"404": {"description": "Resource not found.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"422": {"description": "Invalid options.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}},"parameters": [{"name": "id","in": "path","required": true,"schema": {"type": "string"}}]},
      "delete": {
        "tags": ["work"],
        "summary": "Delete a pull request without changing Lore branches or revisions",
        "operationId": "deleteWorkPull",
        "parameters": [{"name": "id","in": "path","required": true,"schema": {"type": "string"}},{"$ref": "#/components/parameters/CSRFToken"}],
        "responses": {
          "204": {"description": "Pull request removed from view; audit and revision history retained."},
          "401": {"description": "Authentication required."},
          "403": {"description": "Deletion permission required or instance is read-only."},
          "404": {"description": "Pull request is missing or not visible."},
          "409": {"description": "Repository archived, mirror-dependent review, unsettled merge or another state change."}
        }
      }
    },
    "/api/v1/user/work/pulls/{id}/comparison-versions": {
      "get": {
        "tags": ["work"], "operationId": "listPullComparisonVersions",
        "summary": "List immutable base and source revision pairs recorded for this pull request",
        "parameters": [
          { "name": "id", "in": "path", "required": true, "schema": { "type": "string" } },
          { "name": "before", "in": "query", "schema": { "type": "integer", "minimum": 1 }, "description": "Only return versions strictly older than this number." }
        ],
        "responses": {
          "200": { "description": "Newest versions first; up to 30 per page.", "content": { "application/json": { "schema": {
            "type": "object", "required": ["versions"],
            "properties": {
              "versions": { "type": "array", "items": { "type": "object", "required": ["number","base_revision","head_revision","reason","recorded_at"], "properties": {
                "number": { "type": "integer", "minimum": 1 },
                "base_revision": { "type": "string" },
                "head_revision": { "type": "string" },
                "reason": { "type": "string", "enum": ["opened","baseline","source_updated","mirror_updated"] },
                "recorded_at": { "type": "string", "format": "date-time" }
              } } },
              "next_before": { "type": "integer", "minimum": 1 }
            }
          } } } },
          "400": { "description": "Invalid version cursor." },
          "401": { "description": "Authentication required." },
          "404": { "description": "Pull request not found or not visible." }
        }
      }
    },
    "/api/v1/user/work/pulls/{id}/draft": {
      "patch": {
        "tags": ["work"], "summary": "Mark a pull request ready for review or return it to draft",
        "operationId": "setPullRequestDraft",
        "parameters": [
          { "name": "id", "in": "path", "required": true, "schema": { "type": "string" } },
          { "$ref": "#/components/parameters/CSRFToken" }
        ],
        "requestBody": { "required": true, "content": { "application/json": { "schema": { "type": "object", "required": ["draft"], "properties": { "draft": { "type": "boolean" } } } } } },
        "responses": {
          "204": { "description": "Readiness saved without changing any Lore branch." },
          "403": { "description": "Author participation or repository write access required." },
          "404": { "description": "Pull request not found or visible." },
          "409": { "description": "Not an open ordinary pull request, or a merge is already pending." }
        }
      }
    },
    "/api/v1/user/work/pulls/{id}/state": {
      "patch": {"tags": ["work"],"summary": "Close or reopen a pull request without modifying Lore branches","operationId": "changeWorkPullState","responses": {"204": {"description": "No content."},"400": {"description": "Invalid request.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"401": {"description": "Authentication required.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"403": {"description": "Forbidden.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"404": {"description": "Resource not found.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"422": {"description": "Invalid options.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}},"parameters": [{"name": "id","in": "path","required": true,"schema": {"type": "string"}},{"$ref": "#/components/parameters/CSRFToken"}],"requestBody": {"required": true,"content": {"application/json": {"schema": {"type": "object","required": ["state"],"properties": {"state": {"type": "string","enum": ["open","closed"]}}}}}}}
    },
    "/api/v1/user/work/pulls/{id}/people": {
      "get": {"tags": ["work"],"summary": "Find eligible repository participants for assignment and review","operationId": "findWorkPullPeople","responses": {"200": {"description": "Find eligible repository participants for assignment and review","content": {"application/json": {"schema": {"type": "object","required": ["users"],"properties": {"users": {"type": "array","items": {"type": "object","required": ["id","username"],"properties": {"id": {"type": "string"},"username": {"type": "string"}}}}}}}}},"400": {"description": "Invalid request.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"401": {"description": "Authentication required.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"403": {"description": "Forbidden.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"404": {"description": "Resource not found.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"422": {"description": "Invalid options.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}},"parameters": [{"name": "id","in": "path","required": true,"schema": {"type": "string"}},{"name": "q","in": "query","schema": {"type": "string"}}]}
    },
    "/api/v1/user/work/pulls/{id}/people/code-owner-requests": {
      "post": {"tags": ["work"], "summary": "Request reviews from selected eligible Code Owners for an exact comparison", "operationId": "requestWorkPullCodeOwnerReviews",
        "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "string"}}, {"$ref": "#/components/parameters/CSRFToken"}],
        "requestBody": {"required": true, "content": {"application/json": {"schema": {
          "type": "object", "additionalProperties": false, "required": ["base_revision", "head_revision", "reviewer_ids"],
          "properties": {"base_revision": {"type": "string", "pattern": "^[0-9a-fA-F]{64}$"}, "head_revision": {"type": "string", "pattern": "^[0-9a-fA-F]{64}$"}, "reviewer_ids": {"type": "array", "minItems": 1, "maxItems": 30, "uniqueItems": true, "items": {"type": "string", "format": "uuid"}}}
        }}}},
        "responses": {"200": {"description": "The number of newly added reviewer requests; existing requests are unchanged.", "content": {"application/json": {"schema": {"type": "object", "required": ["added"], "properties": {"added": {"type": "integer", "minimum": 0, "maximum": 30}}}}}},
          "400": {"description": "Invalid revision pins or reviewer selection."}, "401": {"description": "Sign-in required."}, "403": {"description": "Repository write access, an active repository and account, and writable mode are required."}, "404": {"description": "Pull request not accessible."}, "409": {"description": "Comparison or eligibility changed; no requests were added."}, "503": {"description": "The pinned Code Owners could not be verified; no requests were added."}}
      }
    },
    "/api/v1/user/work/pulls/{id}/people/{kind}/{userID}": {
      "put": {"tags": ["work"],"summary": "Add a pull request assignee or reviewer","operationId": "addWorkPullPerson","responses": {"204": {"description": "No content."},"400": {"description": "Invalid request.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"401": {"description": "Authentication required.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"403": {"description": "Forbidden.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"404": {"description": "Resource not found.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"422": {"description": "Invalid options.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"409": {"description": "The comparison changed or the pull request is no longer open."}},"parameters": [{"name": "id","in": "path","required": true,"schema": {"type": "string"}},{"name": "kind","in": "path","required": true,"schema": {"type": "string"}},{"name": "userID","in": "path","required": true,"schema": {"type": "string"}},{"$ref": "#/components/parameters/CSRFToken"},{"name": "base_revision","in": "query","description": "Optional exact comparison pin. Both revision parameters must be supplied together.","schema": {"type": "string","pattern": "^[0-9a-fA-F]{64}$"}},{"name": "head_revision","in": "query","description": "Optional exact comparison pin. Both revision parameters must be supplied together.","schema": {"type": "string","pattern": "^[0-9a-fA-F]{64}$"}}]},
      "delete": {"tags": ["work"],"summary": "Remove a pull request assignee or reviewer","operationId": "removeWorkPullPerson","responses": {"204": {"description": "No content."},"400": {"description": "Invalid request.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"401": {"description": "Authentication required.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"403": {"description": "Forbidden.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"404": {"description": "Resource not found.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"422": {"description": "Invalid options.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}},"parameters": [{"name": "id","in": "path","required": true,"schema": {"type": "string"}},{"name": "kind","in": "path","required": true,"schema": {"type": "string"}},{"name": "userID","in": "path","required": true,"schema": {"type": "string"}},{"$ref": "#/components/parameters/CSRFToken"}]}
    },
    "/api/v1/user/work/pulls/{id}/discussion": {
      "get": {"tags": ["work"],"summary": "List a pull request discussion and effective review decisions","operationId": "listWorkPullDiscussion","responses": {"200": {"description": "List a pull request discussion and effective review decisions","content": {"application/json": {"schema": {"type": "object","required": ["items","next_offset","can_comment","can_review","summary"],"properties": {"items": {"type": "array","items": {"type": "object","required": ["id","author_id","author","body","kind","verdict","occurred_at"],"properties": {"id": {"type": "string"},"author_id": {"type": "string"},"author": {"type": "string"},"body": {"type": "string"},"kind": {"type": "string","enum": ["comment","review"]},"head_revision": {"type": "string","description": "Current pinned head, required when reviewing a mirror resolution."},"verdict": {"type": "string","enum": ["comment","approve","request_changes"]},"occurred_at": {"type": "string"}}}},"next_offset": {"type": "integer","minimum": 0,"nullable": true},"can_comment": {"type": "boolean"},"can_review": {"type": "boolean"},"summary": {"type": "object","required": ["approved","changes_requested"],"properties": {"approved": {"type": "integer","minimum": 0},"changes_requested": {"type": "integer","minimum": 0}}}}}}}},"400": {"description": "Invalid request.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"401": {"description": "Authentication required.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"403": {"description": "Forbidden.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"404": {"description": "Resource not found.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"422": {"description": "Invalid options.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}},"parameters": [{"name": "id","in": "path","required": true,"schema": {"type": "string"}},{"name": "offset","in": "query","schema": {"type": "integer","minimum": 0}}]},
      "post": {"tags": ["work"],"summary": "Post a pull request comment or review","operationId": "postWorkPullDiscussion","responses": {"201": {"description": "Post a pull request comment or review","content": {"application/json": {"schema": {"type": "object","required": ["id","author_id","author","body","kind","verdict","occurred_at"],"properties": {"id": {"type": "string"},"author_id": {"type": "string"},"author": {"type": "string"},"body": {"type": "string"},"kind": {"type": "string","enum": ["comment","review"]},"verdict": {"type": "string","enum": ["comment","approve","request_changes"]},"occurred_at": {"type": "string"}}}}}},"400": {"description": "Invalid request.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"401": {"description": "Authentication required.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"403": {"description": "Forbidden.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"404": {"description": "Resource not found.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"422": {"description": "Invalid options.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}},"parameters": [{"name": "id","in": "path","required": true,"schema": {"type": "string"}},{"$ref": "#/components/parameters/CSRFToken"}],"requestBody": {"required": true,"content": {"application/json": {"schema": {"type": "object","required": ["kind","verdict","body"],"properties": {"kind": {"type": "string","enum": ["comment","review"]},"verdict": {"type": "string","enum": ["comment","approve","request_changes"]},"body": {"type": "string"}}}}}}}
    },
    "/api/v1/user/work/pulls/{id}/reviewed-files": {
      "parameters": [{ "name": "id", "in": "path", "required": true, "schema": { "type": "string" } }],
      "get": {
        "tags": ["work"], "summary": "Read private file review progress for the current pins", "operationId": "listPullReviewedFiles",
        "parameters": [
          { "name": "base_revision", "in": "query", "required": true, "schema": { "type": "string" } },
          { "name": "head_revision", "in": "query", "required": true, "schema": { "type": "string" } }
        ],
        "responses": { "200": { "description": "The signed-in caller’s reviewed paths and can_mark permission.", "content": { "application/json": { "schema": { "type": "object", "required": ["reviewed","can_mark"], "properties": { "reviewed": { "type": "array", "items": { "type": "string" } }, "can_mark": { "type": "boolean" } } } } } }, "404": { "description": "Pull request not visible." }, "409": { "description": "The requested revisions are no longer current." } }
      },
      "put": {
        "tags": ["work"], "summary": "Mark or unmark a changed file for the signed-in reviewer", "operationId": "setPullFileReviewed",
        "parameters": [{ "$ref": "#/components/parameters/CSRFToken" }],
        "requestBody": { "required": true, "content": { "application/json": { "schema": { "type": "object", "required": ["base_revision","head_revision","path","reviewed"], "properties": {
          "base_revision": { "type": "string" }, "head_revision": { "type": "string" }, "path": { "type": "string" }, "reviewed": { "type": "boolean" }
        } } } } },
        "responses": { "200": { "description": "Returned path and reviewed state." }, "403": { "description": "Participation in an active review required." }, "409": { "description": "The revisions changed or could not be verified." }, "422": { "description": "The file is not in this comparison." } }
      }
    },
    "/api/v1/user/work/pulls/{id}/review-drafts": {
      "parameters": [{ "name": "id", "in": "path", "required": true, "schema": { "type": "string" } }],
      "get": { "tags": ["work"], "summary": "List the caller’s private pending inline comments", "operationId": "listReviewDrafts", "responses": { "200": { "description": "Only the caller’s drafts and can_save, can_comment, and can_review capabilities." }, "404": { "description": "Pull request not visible." } } },
      "post": { "tags": ["work"], "summary": "Save a private pending inline comment", "operationId": "createReviewDraft", "parameters": [{ "$ref": "#/components/parameters/CSRFToken" }], "requestBody": { "required": true, "content": { "application/json": { "schema": { "type": "object", "required": ["anchor", "base_revision", "head_revision", "body"], "properties": { "anchor": { "type": "object", "required": ["path", "side", "start_line", "end_line"], "properties": { "path": { "type": "string" }, "side": { "type": "string", "enum": ["base", "head"] }, "start_line": { "type": "integer", "minimum": 1 }, "end_line": { "type": "integer", "minimum": 1 } } }, "base_revision": { "type": "string" }, "head_revision": { "type": "string" }, "body": { "type": "string" } } } } } }, "responses": { "201": { "description": "Private draft saved." }, "403": { "description": "Participation required." }, "409": { "description": "Pull request revisions changed." }, "422": { "description": "Draft body, anchor or draft capacity invalid." } } }
    },
    "/api/v1/user/work/pulls/{id}/review-drafts/{draft}": {
      "parameters": [{ "name": "id", "in": "path", "required": true, "schema": { "type": "string" } }, { "name": "draft", "in": "path", "required": true, "schema": { "type": "string", "format": "uuid" } }],
      "patch": { "tags": ["work"], "summary": "Edit your private pending inline comment", "operationId": "editReviewDraft", "parameters": [{ "$ref": "#/components/parameters/CSRFToken" }], "requestBody": { "required": true, "content": { "application/json": { "schema": { "type": "object", "required": ["version", "body"], "properties": { "version": { "type": "string", "format": "uuid" }, "body": { "type": "string" } } } } } }, "responses": { "200": { "description": "Private draft updated with a new version." }, "404": { "description": "Draft not visible." }, "409": { "description": "Pull request revisions or draft changed." } } },
      "delete": { "tags": ["work"], "summary": "Discard your private pending inline comment", "operationId": "deleteReviewDraft", "parameters": [{ "$ref": "#/components/parameters/CSRFToken" }], "responses": { "204": { "description": "Private draft discarded." }, "404": { "description": "Draft not visible." } } }
    },
    "/api/v1/user/work/pulls/{id}/review-drafts/publish": {
      "post": {"tags": ["work"], "summary": "Submit pending inline comments and an optional pinned review atomically", "operationId": "publishReviewDrafts", "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "string"}}, {"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "properties": {"drafts": {"type": "array", "maxItems": 50, "items": {"type": "object", "required": ["id", "version"], "properties": {"id": {"type": "string", "format": "uuid"}, "version": {"type": "string", "format": "uuid"}}}}, "review": {"type": "object", "required": ["verdict", "base_revision", "head_revision"], "properties": {"body": {"type": "string", "description": "Markdown, up to 16 KiB. Required for a general comment."}, "verdict": {"type": "string", "enum": ["comment", "approve", "request_changes"]}, "base_revision": {"type": "string", "pattern": "^[0-9a-fA-F]{64}$"}, "head_revision": {"type": "string", "pattern": "^[0-9a-fA-F]{64}$"}}}}, "anyOf": [{"required": ["drafts"], "properties": {"drafts": {"minItems": 1}}}, {"required": ["review"]}]}}}}, "responses": {"201": {"description": "All selected drafts published as threads in items, with optional review discussion event under review."}, "403": {"description": "Participation or requested review permission required."}, "409": {"description": "Pull request or pending comments changed; nothing published."}, "422": {"description": "Invalid or empty submission."}}}
    },
    "/api/v1/user/work/pulls/{id}/review-threads": {
      "parameters": [{ "name": "id", "in": "path", "required": true, "schema": { "type": "string" } }],
      "get": {
        "tags": ["work"], "summary": "List inline review threads", "operationId": "listPullReviewThreads",
        "parameters": [{ "name": "offset", "in": "query", "schema": { "type": "integer", "minimum": 0 } }],
        "responses": { "200": { "description": "Page containing items, next_offset and can_comment. Each thread retains its original base/head revisions, file, side and inclusive range." }, "404": { "description": "Pull request not visible." } }
      },
      "post": {
        "tags": ["work"], "summary": "Create an inline review thread", "operationId": "createPullReviewThread",
        "parameters": [{ "$ref": "#/components/parameters/CSRFToken" }],
        "requestBody": { "required": true, "content": { "application/json": { "schema": { "type": "object", "required": ["base_revision","head_revision","body","anchor"], "properties": {
          "base_revision": { "type": "string" }, "head_revision": { "type": "string" }, "body": {"type":"string"},
          "anchor": { "type": "object", "required": ["path","side","start_line","end_line"], "properties": {
            "path": { "type": "string" }, "side": { "type": "string", "enum": ["base","head"] },
            "start_line": { "type": "integer", "minimum": 1 }, "end_line": { "type": "integer", "minimum": 1 }
          } }
        } } } } },
        "responses": { "201": { "description": "Thread created." }, "403": { "description": "Participation required." }, "409": { "description": "Pinned revisions changed or could not be verified." }, "422": { "description": "Invalid comment or unavailable line range." } }
      }
    },
    "/api/v1/user/work/pulls/{id}/review-threads/{thread}": {
      "parameters": [
        { "name": "id", "in": "path", "required": true, "schema": { "type": "string" } },
        { "name": "thread", "in": "path", "required": true, "schema": { "type": "string" } }
      ],
      "patch": {
        "tags": ["work"], "summary": "Resolve or reopen an inline review thread", "operationId": "resolvePullReviewThread",
        "parameters": [{ "$ref": "#/components/parameters/CSRFToken" }],
        "requestBody": { "required": true, "content": { "application/json": { "schema": { "type": "object", "required": ["resolved"], "properties": { "resolved": { "type": "boolean" } } } } } },
        "responses": { "200": { "description": "Current resolved_at and resolved_by (null when unresolved)." }, "403": { "description": "Thread author, pull request author, or write access required." }, "404": { "description": "Thread not visible." } }
      }
    },
    "/api/v1/user/work/pulls/{id}/review-threads/{thread}/replies": {
      "parameters": [
        { "name": "id", "in": "path", "required": true, "schema": { "type": "string" } },
        { "name": "thread", "in": "path", "required": true, "schema": { "type": "string" } }
      ],
      "get": {
        "tags": ["work"], "summary": "List inline thread replies", "operationId": "listPullReviewReplies",
        "parameters": [{ "name": "offset", "in": "query", "schema": { "type": "integer", "minimum": 0 } }],
        "responses": { "200": { "description": "Page containing items and next_offset." }, "404": { "description": "Thread not visible." } }
      },
      "post": {
        "tags": ["work"], "summary": "Reply to an inline review thread", "operationId": "createPullReviewReply",
        "parameters": [{ "$ref": "#/components/parameters/CSRFToken" }],
        "requestBody": { "required": true, "content": { "application/json": { "schema": { "type": "object", "required": ["body"], "properties": { "body": { "type": "string" } } } } } },
        "responses": { "201": { "description": "Reply created." }, "403": { "description": "Participation required." }, "404": { "description": "Thread not visible." } }
      }
    },
    "/api/v1/repos/{repo_id}/pull-settings": {
      "get": {
        "tags": ["repositories"],
        "summary": "Get repository pull request settings",
        "operationId": "getRepositoryPullSettings",
        "parameters": [{ "$ref": "#/components/parameters/RepoID" }],
        "responses": {
          "200": { "description": "Repository web merge policy and message template.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/RepositoryPullSettings" } } } },
          "401": { "description": "Authentication required." },
          "403": { "description": "Repository administration permission required." },
          "404": { "description": "Repository not found." },
          "422": { "description": "Invalid repository ID." }
        }
      },
      "patch": {
        "tags": ["repositories"],
        "summary": "Configure repository web merge approvals and message template",
        "operationId": "updateRepositoryPullSettings",
        "parameters": [{ "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/CSRFToken" }],
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/RepositoryPullSettingsUpdate" } } }
        },
        "responses": {
          "200": { "description": "Saved repository settings.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/RepositoryPullSettings" } } } },
          "400": { "description": "Malformed or incomplete settings." },
          "401": { "description": "Authentication required." },
          "403": { "description": "Repository administration permission required." },
          "404": { "description": "Repository not found." },
          "422": { "description": "Invalid repository ID, minimum approval count, or message template." }
        }
      }
    },
    "/api/v1/repos/{repo_id}/ci-pipeline-plan": {"parameters": [{"$ref": "#/components/parameters/RepoID"}],"get": {"tags": ["repositories"],"operationId": "previewCIPipelinePlan","summary": "Preview the pinned CI pipeline","description": "Returns safe job, dependency and stage metadata without commands, credentials or queue side effects.","parameters": [{"name": "branch","in": "query","required": true,"schema": {"type": "string","pattern": "^[0-9a-f]{32}$"}},{"name": "revision","in": "query","required": true,"schema": {"type": "string","pattern": "^[0-9a-f]{64}$"}}],"responses": {"200": {"description": "Validated plan.","content": {"application/json": {"schema": {"type": "object","required": ["branch_id","revision","version","jobs"],"properties": {"branch_id": {"type": "string","pattern": "^[0-9a-f]{32}$"},"revision": {"type": "string","pattern": "^[0-9a-f]{64}$"},"version": {"type": "integer","enum": [1,2]},"approval_plan_sha256": {"type": "string","pattern": "^[0-9a-f]{64}$"},"jobs": {"type": "array","maxItems": 16,"items": {"type": "object"}}}}}}},"422": {"description": "Invalid branch, revision or pipeline definition."},"401": {"description": "Sign-in required."},"403": {"description": "Repository administration permission and, when applicable, CSRF proof required."},"404": {"description": "Repository, plan or job not found."}}}},
    "/api/v1/repos/{repo_id}/ci-pipelines": {"parameters": [{"$ref": "#/components/parameters/RepoID"}],"post": {"tags": ["repositories"],"operationId": "queueCIManualPipeline","summary": "Queue a pinned manual pipeline","description": "For a deployment approval graph supply its previewed approval_plan_sha256 with parallel true. This requires the current protected native revision, a compatible repository Docker runner and no managed CI/CD variables.","parameters": [{"$ref": "#/components/parameters/CSRFToken"}],"requestBody": {"required": true,"content": {"application/json": {"schema": {"type": "object","required": ["branch_id","revision"],"properties": {"branch_id": {"type": "string","pattern": "^[0-9a-f]{32}$"},"revision": {"type": "string","pattern": "^[0-9a-f]{64}$"},"approval_plan_sha256": {"type": "string","pattern": "^[0-9a-f]{64}$"},"parallel": {"type": "boolean"},"executor": {"type": "string","enum": ["docker","kubernetes"]},"tags": {"type": "array","items": {"type": "string"}}}}}}},"responses": {"201": {"description": "Durable run queued. Approval-aware jobs wait for a distinct administrator."},"409": {"description": "The selected deployment plan, current protection or repository policy does not allow this run."},"422": {"description": "Invalid pipeline arguments or unsupported execution mode."},"401": {"description": "Sign-in required."},"403": {"description": "Repository administration permission and, when applicable, CSRF proof required."},"404": {"description": "Repository, plan or job not found."}}},"get": {"tags": ["repositories"],"operationId": "listCIManualPipelines","summary": "List recent repository CI runs","description": "Returns at most 30 recent pipeline roots. Repository administration is required.","responses": {"200": {"description": "Recent run summaries."},"401": {"description": "Sign-in required."},"403": {"description": "Repository administrator required."}}}},
    "/api/v1/repos/{repo_id}/ci-pipelines/{run_id}/jobs": {"parameters": [{"$ref": "#/components/parameters/RepoID"},{"name": "run_id","in": "path","required": true,"schema": {"type": "string","format": "uuid"}}],"get": {"tags": ["repositories"],"operationId": "listCIManualPipelineJobs","summary": "Inspect exact pipeline jobs","description": "Repository administrators can see current job state, preview pins and an active approval receipt. Worker credentials, commands and actor identities are not returned.","responses": {"200": {"description": "Named jobs and optional approval context for an approval-aware run."},"401": {"description": "Sign-in required."},"403": {"description": "Repository administration permission and, when applicable, CSRF proof required."},"404": {"description": "Repository, plan or job not found."}}}},
    "/api/v1/repos/{repo_id}/ci-pipelines/{run_id}/jobs/{job_name}/approval": {"parameters": [{"$ref": "#/components/parameters/RepoID"},{"name": "run_id","in": "path","required": true,"schema": {"type": "string","format": "uuid"}},{"name": "job_name","in": "path","required": true,"schema": {"type": "string","pattern": "^[A-Za-z][A-Za-z0-9_-]{0,31}$"}}],"put": {"tags": ["repositories"],"operationId": "approveCIManualPipelineJob","summary": "Approve a deployment job for five minutes","description": "A different current repository administrator must approve. The branch, revision and digest must match the displayed protected plan exactly.","parameters": [{"$ref": "#/components/parameters/CSRFToken"}],"requestBody": {"required": true,"content": {"application/json": {"schema": {"type": "object","required": ["branch_id","revision","plan_sha256"],"properties": {"branch_id": {"type": "string","pattern": "^[0-9a-f]{32}$"},"revision": {"type": "string","pattern": "^[0-9a-f]{64}$"},"plan_sha256": {"type": "string","pattern": "^[0-9a-f]{64}$"}}}}}},"responses": {"201": {"description": "One attempt approved.","content": {"application/json": {"schema": {"type": "object","required": ["approval_id","expires_at"],"properties": {"approval_id": {"type": "string","format": "uuid"},"expires_at": {"type": "integer","format": "int64","description": "UTC Unix seconds."}}}}}},"409": {"description": "Self-approval, stale plan, already-approved job or unavailable approval."},"401": {"description": "Sign-in required."},"403": {"description": "Repository administration permission and, when applicable, CSRF proof required."},"404": {"description": "Repository, plan or job not found."}}}},
    "/api/v1/repos/{repo_id}/ci-pipelines/{run_id}/jobs/{job_name}/approval/{approval_id}": {"parameters": [{"$ref": "#/components/parameters/RepoID"},{"name": "run_id","in": "path","required": true,"schema": {"type": "string","format": "uuid"}},{"name": "job_name","in": "path","required": true,"schema": {"type": "string","pattern": "^[A-Za-z][A-Za-z0-9_-]{0,31}$"}},{"name": "approval_id","in": "path","required": true,"schema": {"type": "string","format": "uuid"}}],"delete": {"tags": ["repositories"],"operationId": "revokeCIManualPipelineJobApproval","summary": "Revoke the displayed deployment approval","description": "Only the exact decision is revoked. An admitted external action cannot be recalled.","parameters": [{"$ref": "#/components/parameters/CSRFToken"}],"responses": {"204": {"description": "The decision and its active lease, if any, were revoked."},"409": {"description": "The decision is stale or the job is terminal."},"401": {"description": "Sign-in required."},"403": {"description": "Repository administration permission and, when applicable, CSRF proof required."},"404": {"description": "Repository, plan or job not found."}}}},
    "/api/v1/repos/{repo_id}/ci-variables": {
      "parameters": [{"name": "repo_id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}],
      "get": {
        "tags": ["repositories"],
        "summary": "List repository CI/CD variables",
        "operationId": "listCIVariables",
        "description": "Repository administrators only. Hidden values are omitted. Results are not cacheable.",
        "responses": {
          "200": { "description": "Repository CI/CD variables.", "content": {"application/json":{"schema":{"type":"object","required":["items"],"properties":{"items":{"type":"array","maxItems":64,"items":{"$ref":"#/components/schemas/CIVariable"}}}}}} },
          "401": {"description":"Authentication required."},
          "403": {"description":"Repository administration permission required."},
          "404": {"description":"Repository unavailable."}
        }
      }
    },
    "/api/v1/repos/{repo_id}/ci-variables/{key}": {
      "parameters": [{"name": "repo_id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}, {"name": "key", "in": "path", "required": true, "schema": {"type": "string", "pattern": "^[A-Z_][A-Z0-9_]{0,127}$"}}],
      "put": {
        "tags": ["repositories"],
        "summary": "Create or update a repository CI/CD variable",
        "operationId": "putCIVariable",
        "description": "Requires repository administration and CSRF proof. The value may be left out of an update to preserve it. Hidden cannot be changed back to visible or masked.",
        "requestBody": {"required":true,"content":{"application/json":{"schema":{"type":"object","required":["kind","visibility","protected","expand"],"properties":{"kind":{"type":"string","enum":["variable","file"]},"visibility":{"type":"string","enum":["visible","masked","masked_and_hidden"]},"protected":{"type":"boolean"},"expand":{"type":"boolean"},"description":{"type":"string","maxLength":512},"value":{"type":"string","description":"At most 8 KiB UTF-8; required when creating a variable."}}}}}},
        "responses": {
          "200": { "description": "Saved variable (hidden values are omitted).", "content": {"application/json":{"schema":{"$ref":"#/components/schemas/CIVariable"}}} },
          "401": {"description":"Authentication required."},
          "403": {"description":"Repository administration permission and CSRF proof required."},
          "409": {"description":"Repository, runner or hidden-variable policy does not allow this update."},
          "422": {"description":"Invalid key, value or expansion policy."}
        }
      },
      "delete": {
        "tags": ["repositories"],
        "summary": "Delete a repository CI/CD variable",
        "operationId": "deleteCIVariable",
        "responses": {
          "204": {"description":"Variable deleted."},
          "401": {"description":"Authentication required."},
          "403": {"description":"Repository administration permission and CSRF proof required."},
          "404": {"description":"Variable unavailable."},
          "422": {"description":"A variable expansion still references this variable."}
        }
      }
    },
    "/api/v1/ci/revision-status": {
      "post": { "tags": ["work"], "summary": "Report an external check for a verified Lore revision", "operationId": "postRevisionStatus",
        "security": [{"revisionStatusBearer": []}],
        "requestBody": {"required":true,"content":{"application/json":{"schema":{"type":"object","required":["branch_id","revision","state"],"properties":{"branch_id":{"type":"string","pattern":"^[a-fA-F0-9]{32}$"},"revision":{"type":"string","pattern":"^[a-fA-F0-9]{64}$"},"state":{"type":"string","enum":["pending","running","success","failure","cancelled"]},"description":{"type":"string","maxLength":512},"target_url":{"type":"string","maxLength":1024,"description":"Optional HTTPS link with no credentials, query, or fragment. Not fetched by SourceLab."}}}}}},
        "responses":{"204":{"description":"Status accepted for the credential's repository and context."},"401":{"description":"Reporting credential not valid."},"422":{"description":"Invalid fields or unverifiable revision."},"429":{"description":"Retry according to Retry-After."},"503":{"description":"Native verification is not available."}} }
    },
    "/api/v1/repos/{repo_id}/revision-statuses": {
      "get": { "tags":["work"], "summary":"Read external statuses for one exact repository revision", "operationId":"listRevisionStatuses",
        "parameters":[{"$ref":"#/components/parameters/RepoID"},{"name":"revision","in":"query","required":true,"schema":{"type":"string","pattern":"^[a-fA-F0-9]{64}$"}}],
        "responses":{"200":{"description":"Revision and its visible external check statuses."},"404":{"description":"Repository not visible."}} }
    },
    "/api/v1/repos/{repo_id}/revision-status-credentials": {
      "get":{"tags":["work"],"summary":"List active status-report credentials without secrets","operationId":"listRevisionStatusCredentials","parameters":[{"$ref":"#/components/parameters/RepoID"}],"responses":{"200":{"description":"Active credential metadata (repository administrators only)."},"403":{"description":"Repository administration permission required."}}},
      "post":{"tags":["work"],"summary":"Issue a dedicated revision status credential","operationId":"createRevisionStatusCredential","parameters":[{"$ref":"#/components/parameters/RepoID"},{"$ref":"#/components/parameters/CSRFToken"}],
        "requestBody":{"required":true,"content":{"application/json":{"schema":{"type":"object","required":["context","expires_in_days"],"properties":{"context":{"type":"string","maxLength":80},"expires_in_days":{"type":"integer","minimum":1,"maximum":365}}}}}},
        "responses":{"201":{"description":"Credential metadata and its one-time token."},"403":{"description":"Repository administration permission required."}}}
    },
    "/api/v1/repos/{repo_id}/revision-status-credentials/{credential_id}": {
      "delete":{"tags":["work"],"summary":"Revoke a dedicated status-report credential","operationId":"revokeRevisionStatusCredential","parameters":[{"$ref":"#/components/parameters/RepoID"},{"$ref":"#/components/parameters/CSRFToken"},{"name":"credential_id","in":"path","required":true,"schema":{"type":"string","format":"uuid"}}],
        "responses":{"204":{"description":"Revoked. Previously accepted statuses remain visible."},"403":{"description":"Repository administration permission required."},"404":{"description":"Credential not found."}}}
    },
    "/api/v1/repos/{repo_id}/pull-branches": {
      "get": {"tags": ["work"],"summary": "List eligible branches from the official Lore client","operationId": "listPullBranches","responses": {"200": {"description": "List eligible branches from the official Lore client","content": {"application/json": {"schema": {"type": "array","items": {"type": "object","required": ["id","name","category","latest","archived"],"properties": {"id": {"type": "string"},"name": {"type": "string"},"category": {"type": "string"},"latest": {"type": "string"},"archived": {"type": "boolean"}}}}}}},"400": {"description": "Invalid request.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"401": {"description": "Authentication required.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"403": {"description": "Forbidden.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"404": {"description": "Resource not found.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"422": {"description": "Invalid options.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}},"parameters": [{"$ref": "#/components/parameters/RepoID"}]}
    },
    "/api/v1/public/repositories/{repo_id}/pulls/{id}": {
      "parameters": [{"$ref":"#/components/parameters/RepoID"},{"name":"id","in":"path","required":true,"schema":{"type":"string"}}],
      "get": {"tags":["work"],"summary":"Read a pull request in a public repository","operationId":"getPublicRepositoryPull","security":[{}],
        "responses":{"200":{"description":"Repository-visible title, description, number, state, branch names and pinned revisions."},"401":{"description":"Instance requires sign-in."},"404":{"description":"Repository or pull request unavailable."}}}
    },
    "/api/v1/public/repositories/{repo_id}/pulls/{id}/discussion": {
      "parameters": [{"$ref":"#/components/parameters/RepoID"},{"name":"id","in":"path","required":true,"schema":{"type":"string"}}],
      "get": {"tags":["work"],"summary":"Read a public pull request’s published discussion","operationId":"getPublicRepositoryPullDiscussion","security":[{}],
        "parameters":[{"name":"offset","in":"query","schema":{"type":"integer","minimum":0,"maximum":10000}}],
        "responses":{"200":{"description":"Published discussion and review decisions, next offset and read-only capabilities. Private review drafts are excluded."},"400":{"description":"Invalid offset."},"401":{"description":"Instance requires sign-in."},"404":{"description":"Repository or pull request unavailable."}}}
    },
    "/api/v1/public/repositories/{repo_id}/pulls/{id}/compare": {
      "parameters": [{"$ref":"#/components/parameters/RepoID"},{"name":"id","in":"path","required":true,"schema":{"type":"string"}}],
      "get": {"tags":["work"],"summary":"Compare the exact revisions pinned by a public pull request","operationId":"getPublicPullCompare","security":[{}],
        "responses":{"200":{"description":"The pinned revisions and their per-file changes, subject to instance diff limits."},"401":{"description":"Instance requires sign-in."},"404":{"description":"Repository or pull request unavailable."},"409":{"description":"The pinned comparison is unavailable."},"413":{"description":"The comparison exceeds the configured size limits."}}}
    },
    "/api/v1/public/repositories/{repo_id}/pulls/{id}/review-threads": {"parameters":[{"$ref":"#/components/parameters/RepoID"},{"name":"id","in":"path","required":true,"schema":{"type":"string"}}],"get":{"tags":["work"],"summary":"List published inline threads for a public pull request","operationId":"listPublicPullReviewThreads","security":[{}],"parameters":[{"name":"offset","in":"query","schema":{"type":"integer","minimum":0,"maximum":10000}}],"responses":{"200":{"description":"Published records and pagination; no private drafts, account IDs or write access."},"400":{"description":"Invalid offset."},"401":{"description":"Instance requires sign-in."},"404":{"description":"Repository or discussion unavailable."}}}},
    "/api/v1/public/repositories/{repo_id}/pulls/{id}/review-threads/{thread}/replies": {"parameters":[{"$ref":"#/components/parameters/RepoID"},{"name":"id","in":"path","required":true,"schema":{"type":"string"}},{"name":"thread","in":"path","required":true,"schema":{"type":"string"}}],"get":{"tags":["work"],"summary":"List published replies on a public pull request thread","operationId":"listPublicPullReviewReplies","security":[{}],"parameters":[{"name":"offset","in":"query","schema":{"type":"integer","minimum":0,"maximum":10000}}],"responses":{"200":{"description":"Published records and pagination; no private drafts, account IDs or write access."},"400":{"description":"Invalid offset."},"401":{"description":"Instance requires sign-in."},"404":{"description":"Repository or discussion unavailable."}}}},
    "/api/v1/repos/{repo_id}/pulls": {
      "get": {"tags": ["work"],"summary": "List pull requests in this repository","operationId": "listRepositoryPulls","x-personal-api-scope": "pull_requests:read","security":[{},{"sessionCookie":[]},{"personalAPIBearer":[]}],"description": "Public, active repositories permit anonymous reads when instance policy allows. Lists a numbered page by default, using the instance repository work page size (20 unless configured). Pass page and optional per_page for numbered pages. An explicit offset instead uses the legacy fixed 25-item listing and returns items and next_offset only.","parameters": [{"$ref": "#/components/parameters/RepoID"},{"name": "q","in": "query","description": "Literal case-insensitive substring of title, description, source or target branch (up to 256 UTF-8 bytes). Applied before pagination.","schema": {"type": "string","maxLength": 256}},{"$ref":"#/components/parameters/Page"},{"$ref":"#/components/parameters/PerPage"},{"name": "offset","in": "query","description":"Legacy 25-item pagination; do not send with page.","schema": {"type": "integer","minimum": 0,"maximum":10000}},{"name": "state","in": "query","description": "Filter by state; open includes drafts, closed includes merged pull requests, and merged shows only merged pull requests. Omit to list all states.","schema": {"type": "string","enum": ["open","merged","closed"]}}],"responses": {"200": {"description": "List pull requests in this repository","content": {"application/json": {"schema": {"type": "object","required": ["items","next_offset"],"properties": {"items": {"type": "array","items": {"type": "object","required": ["id","title","state","source_branch","target_branch","updated_at","href"],"properties": {"id": {"type": "string"},"number": {"type": "integer","minimum": 1},"title": {"type": "string"},"state": {"type": "string"},"draft": {"type": "boolean"},"source_branch": {"type": "string"},"target_branch": {"type": "string"},"updated_at": {"type": "string"},"href": {"type": "string"}}}},"next_offset": {"type": "integer","minimum": 0,"nullable": true},"total":{"type":"integer","minimum":0},"page":{"type":"integer","minimum":1},"per_page":{"type":"integer","minimum":1,"maximum":100},"total_pages":{"type":"integer","minimum":0}}}}}},"400": {"description": "Invalid pagination, search or state filter."},"401": {"description": "Sign-in required."},"403": {"description": "Insufficient permissions."},"404": {"description": "Repository or pull request not found."}}},
      "post": {"tags": ["work"],"summary": "Open a pull request from two existing Lore branches","operationId": "createRepositoryPull","responses": {"200": {"description": "A prior creation with this request_id committed; returns the original pull ID."},"201": {"description": "Open a pull request from two existing Lore branches","content": {"application/json": {"schema": {"type": "object","required": ["id"],"properties": {"id": {"type": "string"}}}}}},"400": {"description": "Invalid request.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"401": {"description": "Authentication required.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"403": {"description": "Forbidden.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"404": {"description": "Resource not found.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},"422": {"description": "Invalid options.","content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}},"parameters": [{"$ref": "#/components/parameters/RepoID"},{"$ref": "#/components/parameters/CSRFToken"}],"requestBody": {"required": true,"content": {"application/json": {"schema": {"type": "object","required": ["title","description","source","target"],"properties": {"title": {"type": "string"},"description": {"type": "string"},"source": {"type": "string"},"target": {"type": "string"},"draft": {"type": "boolean","default": false},"request_id": {"type": "string","format": "uuid","description": "Optional ID reused on retries for this caller and repository. The first committed submission owns the ID."}}}}}}}
    },
    "/api/v1/user/pulls": {
      "get": {
        "tags": ["issues"],
        "summary": "List pull requests authored by the caller",
        "operationId": "listUserPullRequests",
        "responses": {
          "200": { "description": "Pull requests.", "content": { "application/json": { "schema": { "type": "array", "items": { "$ref": "#/components/schemas/PullRequest" } } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/admin/preview-catalog/packages/import-url": {
      "post": {
        "tags": ["admin"],
        "summary": "Import a signed, data-only preview package from direct public HTTPS",
        "description": "Fetches one bounded JSON envelope without redirects, credentials or proxies. The selected publisher must be trusted before and after the request. Import does not install or enable the package.",
        "operationId": "importRemotePreviewPackage",
        "parameters": [{"$ref": "#/components/parameters/CSRFToken"}],
        "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["url", "publisher_fingerprint"], "properties": {"url": {"type": "string", "format": "uri", "maxLength": 2048}, "publisher_fingerprint": {"type": "string", "pattern": "^[0-9a-f]{64}$"}}}}}},
        "responses": {"204": {"description": "Verified package added to the catalog."}, "400": {"description": "Malformed request."}, "401": {"description": "Sign-in required."}, "403": {"description": "Administrator access and a trusted publisher are required."}, "409": {"description": "Package already recorded with different bytes, or catalog capacity reached."}, "422": {"description": "Invalid destination, manifest, publisher or signature."}, "502": {"description": "Direct HTTPS retrieval failed."}, "503": {"description": "Import temporarily unavailable."}}
      }
    },
    "/api/v1/repos/{repo_id}/webhooks/{hook}": {
      "patch": {"tags": ["repositories"], "summary": "Replace a repository webhook's subscriptions for future events",
        "operationId": "updateWebhookSubscriptions",
        "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"$ref": "#/components/parameters/CSRFToken"}, {"name": "hook", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}],
        "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["events"], "properties": {"events": {"type": "array", "minItems": 1, "uniqueItems": true, "items": {"type": "string", "enum": ["release.published", "pull_request.opened", "pull_request.source_updated", "branch.tip_changed"]}}}}}}},
        "responses": {"200": {"description": "Updated webhook metadata without its secret."}, "400": {"description": "Malformed request."}, "401": {"description": "Sign-in required."}, "403": {"description": "Repository administration required."}, "404": {"description": "Webhook not found for this repository."}, "422": {"description": "Invalid subscription."}}},
      "delete": {"tags": ["repositories"], "summary": "Remove a repository webhook endpoint", "operationId": "deleteRepositoryWebhook",
        "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"$ref": "#/components/parameters/CSRFToken"}, {"name": "hook", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}],
        "responses": {"204": {"description": "Endpoint removed."}, "400": {"description": "Malformed request."}, "401": {"description": "Sign-in required."}, "403": {"description": "Repository administration required."}, "404": {"description": "Webhook not found for this repository."}}}
    },
    "/api/v1/repos/{repo_id}/mirrors": {
      "get": {"tags": ["repositories"],"summary": "List mirror schedules and destinations for a repository","operationId": "listRepositoryMirrors","parameters": [{"$ref": "#/components/parameters/RepoID"}],"responses": {"200": {"description": "List mirror schedules and destinations for a repository","content": {"application/json": {"schema": {"type": "object","properties": {"available": {"type": "boolean"},"instance_paused": {"type": "boolean"},"team_paused": {"type": "boolean"},"repository_paused": {"type": "boolean"},"can_change_policy": {"type": "boolean"},"can_manage_peers": {"type": "boolean"},"can_add_lore_peer": {"type": "boolean"},"commit_replay_allowed": {"type": "boolean"},"mirrors": {"type": "array","items": {"type": "object","properties": {"id": {"type": "string","format": "uuid"},"local_branch": {"type": "string"},"peer_ref": {"type": "string"},"peer_branch": {"type": "string"},"status": {"type": "string"},"last_run": {"type": "integer"},"next_due": {"type": "integer"},"review_id": {"type": "string"},"running": {"type": "boolean"},"direction": {"type": "string","enum": ["pull","push","two_way"]},"overwrite": {"type": "boolean","default": false},"replay": {"type": "boolean","default": false,"description": "Experimental one-way linear Git replay; requires instance Labs."},"interval_minutes": {"type": "integer","minimum": 1,"maximum": 43200},"enabled": {"type": "boolean"}}}},"peers": {"type": "array","items": {"type": "object","properties": {"id": {"type": "string"},"label": {"type": "string"},"kind": {"type": "string","enum": ["git","lore"]},"branch": {"type": "string"},"managed": {"type": "boolean"},"unavailable": {"type": "boolean"}}}}}}}}},"400": {"description": "Malformed request."},"401": {"description": "Authentication required."},"403": {"description": "Insufficient permissions."},"404": {"description": "Not found."},"409": {"description": "Repository, mirror or native branch changed."},"422": {"description": "Invalid inputs."}}},
      "post": {"tags": ["repositories"],"summary": "Create a repository mirror schedule","operationId": "createRepositoryMirror","parameters": [{"$ref": "#/components/parameters/RepoID"},{"$ref": "#/components/parameters/CSRFToken"}],"responses": {"201": {"description": "Create a repository mirror schedule","content": {"application/json": {"schema": {"type": "object","properties": {"id": {"type": "string","format": "uuid"},"local_branch": {"type": "string"},"peer_ref": {"type": "string"},"peer_branch": {"type": "string"},"status": {"type": "string"},"last_run": {"type": "integer"},"next_due": {"type": "integer"},"review_id": {"type": "string"},"running": {"type": "boolean"},"direction": {"type": "string","enum": ["pull","push","two_way"]},"overwrite": {"type": "boolean","default": false},"replay": {"type": "boolean","default": false,"description": "Experimental one-way linear Git replay; requires instance Labs."},"interval_minutes": {"type": "integer","minimum": 1,"maximum": 43200},"enabled": {"type": "boolean"}}}}}},"400": {"description": "Malformed request."},"401": {"description": "Authentication required."},"403": {"description": "Insufficient permissions."},"404": {"description": "Not found."},"409": {"description": "Repository, mirror or native branch changed."},"422": {"description": "Invalid inputs."}},"requestBody": {"required": true,"content": {"application/json": {"schema": {"type": "object","properties": {"local_branch": {"type": "string","pattern": "^[a-f0-9]{32}$"},"peer_ref": {"type": "string"},"direction": {"type": "string","enum": ["pull","push","two_way"]},"overwrite": {"type": "boolean","default": false},"replay": {"type": "boolean","default": false,"description": "Experimental one-way linear Git replay; requires instance Labs."},"interval_minutes": {"type": "integer","minimum": 1,"maximum": 43200},"enabled": {"type": "boolean"}},"required": ["local_branch","peer_ref"]}}}}}
    },
    "/api/v1/repos/{repo_id}/mirrors/policy": {
      "put": {"tags": ["repositories"], "summary": "Pause managed mirroring for this repository or restore inherited policy", "operationId": "updateRepositoryMirrorPolicy",
        "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"$ref": "#/components/parameters/CSRFToken"}],
        "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["policy"], "additionalProperties": false, "properties": {"policy": {"type": "string", "enum": ["inherit", "paused"]}}}}}},
        "responses": {"204": {"description": "Local policy saved; instance or Team pauses still apply."}, "400": {"description": "Malformed request."}, "401": {"description": "Sign-in required."}, "403": {"description": "Repository administration required and read-only mode blocks changes."}, "404": {"description": "Repository not found."}, "409": {"description": "Repository is archived."}, "422": {"description": "Invalid policy."}}}
    },
    "/api/v1/repos/{repo_id}/mirrors/peers": {
      "post": {"tags": ["repositories"],"summary": "Add a mirror destination (repository administration required)","operationId": "createManagedMirrorPeer","parameters": [{"$ref": "#/components/parameters/RepoID"},{"$ref": "#/components/parameters/CSRFToken"}],"requestBody": {"required": true,"content": {"application/json": {"schema": {"type":"object","required":["label","kind","url","branch"],"properties":{"label":{"type":"string"},"kind":{"type":"string","enum":["git","lore"]},"url":{"type":"string"},"branch":{"type":"string"},"native_id":{"type":"string"},"username":{"type":"string"},"secret":{"type":"string","writeOnly":true},"lfs_allowed_origins":{"type":"array","items":{"type":"string"}}}}}}},"responses":{"201":{"description":"Destination metadata, without credentials."},"403":{"description":"Administrator permission required."},"409":{"description":"Repository is archived."},"422":{"description":"Invalid destination."}}}
    },
    "/api/v1/repos/{repo_id}/mirrors/peers/{peer_id}": {
      "delete": {"tags":["repositories"],"summary":"Remove an unused managed destination","operationId":"deleteManagedMirrorPeer","parameters":[{"$ref":"#/components/parameters/RepoID"},{"$ref":"#/components/parameters/CSRFToken"},{"name":"peer_id","in":"path","required":true,"schema":{"type":"string"}}],"responses":{"204":{"description":"Removed."},"403":{"description":"Administrator permission required."},"404":{"description":"Destination not found."},"409":{"description":"A mirror schedule still uses this destination."}}}
    },
    "/api/v1/repos/{repo_id}/mirrors/{mirror_id}": {
      "patch": {"tags": ["repositories"],"summary": "Update mirror direction, overwrite, interval or enabled state","operationId": "updateRepositoryMirror","parameters": [{"$ref": "#/components/parameters/RepoID"},{"name": "mirror_id","in": "path","required": true,"schema": {"type": "string","format": "uuid"}},{"$ref": "#/components/parameters/CSRFToken"}],"responses": {"200": {"description": "Update mirror direction, overwrite, interval or enabled state","content": {"application/json": {"schema": {"type": "object","properties": {"id": {"type": "string","format": "uuid"},"local_branch": {"type": "string"},"peer_ref": {"type": "string"},"peer_branch": {"type": "string"},"status": {"type": "string"},"last_run": {"type": "integer"},"next_due": {"type": "integer"},"review_id": {"type": "string"},"running": {"type": "boolean"},"direction": {"type": "string","enum": ["pull","push","two_way"]},"overwrite": {"type": "boolean","default": false},"replay": {"type": "boolean","default": false,"description": "Experimental one-way linear Git replay; requires instance Labs."},"interval_minutes": {"type": "integer","minimum": 1,"maximum": 43200},"enabled": {"type": "boolean"}}}}}},"400": {"description": "Malformed request."},"401": {"description": "Authentication required."},"403": {"description": "Insufficient permissions."},"404": {"description": "Not found."},"409": {"description": "Repository, mirror or native branch changed."},"422": {"description": "Invalid inputs."}},"requestBody": {"required": true,"content": {"application/json": {"schema": {"type": "object","properties": {"direction": {"type": "string","enum": ["pull","push","two_way"]},"overwrite": {"type": "boolean","default": false},"replay": {"type": "boolean","default": false,"description": "Experimental one-way linear Git replay; requires instance Labs."},"interval_minutes": {"type": "integer","minimum": 1,"maximum": 43200},"enabled": {"type": "boolean"}}}}}}},
      "delete": {"tags": ["repositories"],"summary": "Remove the schedule without changing branches","operationId": "removeRepositoryMirror","parameters": [{"$ref": "#/components/parameters/RepoID"},{"name": "mirror_id","in": "path","required": true,"schema": {"type": "string","format": "uuid"}},{"$ref": "#/components/parameters/CSRFToken"}],"responses": {"204": {"description": "Remove the schedule without changing branches"},"400": {"description": "Malformed request."},"401": {"description": "Authentication required."},"403": {"description": "Insufficient permissions."},"404": {"description": "Not found."},"409": {"description": "Repository, mirror or native branch changed."},"422": {"description": "Invalid inputs."}}}
    },
    "/api/v1/repos/{repo_id}/mirrors/{mirror_id}/run": {
      "post": {"tags": ["repositories"],"summary": "Bring forward the next enabled mirror run","operationId": "runRepositoryMirror","parameters": [{"$ref": "#/components/parameters/RepoID"},{"name": "mirror_id","in": "path","required": true,"schema": {"type": "string","format": "uuid"}},{"$ref": "#/components/parameters/CSRFToken"}],"responses": {"202": {"description": "Bring forward the next enabled mirror run","content": {"application/json": {"schema": {"type": "object","properties": {"queued": {"type": "boolean"}}}}}},"400": {"description": "Malformed request."},"401": {"description": "Authentication required."},"403": {"description": "Insufficient permissions."},"404": {"description": "Not found."},"409": {"description": "Repository, mirror or native branch changed."},"422": {"description": "Invalid inputs."}}}
    },
    "/api/v1/repos/{repo_id}/pulls/{id}/resolve-conflicts": {
      "get": {"tags": ["work"], "operationId": "getMirrorConflictEditor", "summary": "Read both exact versions of each editable file in a temporary mirror review", "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"name": "id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}], "responses": {"200": {"description": "All conflicting text files; private and not cacheable.", "content": {"application/json": {"schema": {"type": "object", "required": ["base_revision", "head_revision", "files"], "properties": {"base_revision": {"type": "string", "pattern": "^[0-9a-f]{64}$"}, "head_revision": {"type": "string", "pattern": "^[0-9a-f]{64}$"}, "files": {"type": "array", "maxItems": 8, "items": {"type": "object", "required": ["path", "source", "target"], "properties": {"path": {"type": "string"}, "source": {"type": "string", "description": "UTF-8 text, maximum 256 KiB."}, "target": {"type": "string", "description": "UTF-8 text, maximum 256 KiB."}}}}}}}}}, "401": {"description": "Sign-in required."}, "403": {"description": "Current write permission and enabled mirror policy required."}, "404": {"description": "Pull request not found or hidden."}, "409": {"description": "Not an editable mirror review, branch protected, stale pins, policy constraint, or unverifiable candidate."}, "422": {"description": "Unsupported conflict or incomplete submission."}, "503": {"description": "Native operation unavailable or admission busy."}}},
      "post": {"tags": ["work"], "operationId": "resolveMirrorConflicts", "summary": "Commit edited files to the original temporary source branch and refresh the open review without merging", "parameters": [{"$ref": "#/components/parameters/RepoID"}, {"name": "id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}, {"$ref": "#/components/parameters/CSRFToken"}], "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "required": ["base_revision", "head_revision", "resolutions"], "properties": {"base_revision": {"type": "string", "pattern": "^[0-9a-f]{64}$"}, "head_revision": {"type": "string", "pattern": "^[0-9a-f]{64}$"}, "resolutions": {"type": "array", "minItems": 1, "maxItems": 8, "items": {"type": "object", "required": ["path", "content"], "properties": {"path": {"type": "string"}, "content": {"type": "string", "description": "UTF-8 text, maximum 256 KiB."}}}}}}}}}, "responses": {"200": {"description": "Current merge-readiness projection and the new source pin.", "content": {"application/json": {"schema": {"type": "object", "required": ["state", "head_revision"], "properties": {"state": {"type": "string"}, "head_revision": {"type": "string", "pattern": "^[0-9a-f]{64}$"}}}}}}, "401": {"description": "Sign-in required."}, "403": {"description": "Current write permission and enabled mirror policy required."}, "404": {"description": "Pull request not found or hidden."}, "409": {"description": "Not an editable mirror review, branch protected, stale pins, policy constraint, or unverifiable candidate."}, "422": {"description": "Unsupported conflict or incomplete submission."}, "503": {"description": "Native operation unavailable or admission busy."}, "507": {"description": "Insufficient free space on the private merge workspace volume."}}}
    },
    "/api/v1/repos/{repo_id}/pulls/{id}/refresh-mirror": {
      "post": {"tags": ["work"],"summary": "Refresh the pinned revision of a mirror resolution pull request","operationId": "refreshMirrorResolution","parameters": [{"$ref": "#/components/parameters/RepoID"},{"name": "id","in": "path","required": true,"schema": {"type": "string","format": "uuid"}},{"$ref": "#/components/parameters/CSRFToken"}],"responses": {"200": {"description": "Refresh the pinned revision of a mirror resolution pull request","content": {"application/json": {"schema": {"type": "object","properties": {"state": {"type": "string","enum": ["ready","blocked","pending","merged"]},"reason": {"type": "string"},"revision": {"type": "string"},"head_revision": {"type": "string"},"can_refresh_mirror": {"type": "boolean"}}}}}},"400": {"description": "Malformed request."},"401": {"description": "Authentication required."},"403": {"description": "Insufficient permissions."},"404": {"description": "Not found."},"409": {"description": "Repository, mirror or native branch changed."},"422": {"description": "Invalid inputs."}}}
    },
    "/api/v1/repos/{repo_id}/pulls/{id}/source-status": {
      "get": {
        "tags": ["work"],
        "summary": "Observe the native source tip of an ordinary pull request",
        "description": "Compares the exact remote source branch tip with the stored source pin without changing pins, reviews, or branches. A moved tip is not proof of continuous history.",
        "operationId": "getPullSourceStatus",
        "parameters": [{ "$ref": "#/components/parameters/RepoID" }, { "name": "id", "in": "path", "required": true, "schema": { "type": "string", "format": "uuid" } }],
        "responses": {
          "200": { "description": "Point-in-time comparison with the pinned source revision.", "content": { "application/json": { "schema": { "type": "object", "required": ["state"], "properties": { "state": { "type": "string", "enum": ["current", "moved", "unavailable", "not_applicable"] }, "head_revision": { "type": "string", "description": "The stored pull request source pin, not the current native tip." } } } } } },
          "401": { "description": "Sign-in required." },
          "404": { "description": "Pull request or repository unavailable to this caller." },
          "503": { "description": "Unable to read the pull request for comparison." }
        }
      }
    },
    "/api/v1/repos/{repo_id}/pulls/{id}/refresh-source": {
      "post": {
        "tags": ["work"],
        "summary": "Refresh an ordinary pull request’s pinned source revision",
        "description": "Verifies the pinned target and source branch continuity. Does not push, merge, or rebase.",
        "operationId": "refreshPullSource",
        "parameters": [{ "$ref": "#/components/parameters/RepoID" }, { "name": "id", "in": "path", "required": true, "schema": { "type": "string", "format": "uuid" } }, { "$ref": "#/components/parameters/CSRFToken" }],
        "requestBody": { "required": true, "content": { "application/json": { "schema": { "type": "object", "required": ["head_revision"], "properties": { "head_revision": { "type": "string", "pattern": "^[0-9a-fA-F]{64}$", "description": "The currently displayed source pin." } } } } } },
        "responses": {
          "200": { "description": "New pinned source revision.", "content": { "application/json": { "schema": { "type": "object", "required": ["head_revision"], "properties": { "head_revision": { "type": "string", "pattern": "^[0-9a-fA-F]{64}$" } } } } } },
          "400": { "description": "Malformed request or source pin." },
          "401": { "description": "Authentication required." },
          "403": { "description": "Active repository write permissions required." },
          "404": { "description": "Pull request not found or not visible." },
          "409": { "description": "Pull request is not refreshable, pins changed, or native history could not be verified." }
        }
      }
    },
    "/api/v1/repos/{repo_id}/pulls/{id}/merge-job": {
      "parameters": [{"name":"repo_id","in":"path","required":true,"schema":{"type":"string","format":"uuid"}},{"name":"id","in":"path","required":true,"schema":{"type":"string","format":"uuid"}}],
      "get": {"summary":"Read durable background merge status", "responses":{"200":{"description":"Saved job status and feature availability; read-only"},"403":{"description":"Repository write access required"}}},
      "post": {"summary":"Queue an ordinary native merge for exactly the confirmed revisions",
        "requestBody":{"required":true,"content":{"application/json":{"schema":{"type":"object","required":["head_revision","base_revision"],"properties":{"head_revision":{"type":"string","minLength":64,"maxLength":64},"base_revision":{"type":"string","minLength":64,"maxLength":64},"wait_for_required_checks":{"type":"boolean","description":"Explicitly wait up to 24 hours for pending required checks on these exact revisions."},"delete_source_branch":{"type":"boolean","description":"Also archive the source branch after a verified successful merge if the requester still has repository administration permission."}}}}}},
        "responses":{"202":{"description":"Durably queued or returns current pending job for the same requester and pins"},"409":{"description":"Unavailable, changed revisions, or merge not eligible"}}},
      "delete": {"summary":"Cancel the requester's job before native publication admission",
        "parameters":[{"name":"job_id","in":"query","required":true,"schema":{"type":"string","format":"uuid"}}],
        "responses":{"200":{"description":"Cancelled"},"409":{"description":"Stale job, not cancellable, or already publishing"}}}
    },
    "/api/v1/repos/{repo_id}/pulls/{id}/conflicts": {
      "get": {
        "tags": ["work"],
        "summary": "Check pinned pull request file conflicts with a read-only native Lore three-way comparison",
        "operationId": "getPullConflictStatus",
        "parameters": [
          { "$ref": "#/components/parameters/RepoID" },
          { "name": "id", "in": "path", "required": true, "schema": { "type": "string", "format": "uuid" } }
        ],
        "responses": {
          "200": { "description": "Clean, conflicting, stale, or unavailable for the stated source and target revision. Eligible temporary mirror reviews return can_resolve=true (complete file eligibility is checked on preview). File conflicts are independent of approval/status checks. Eligible unrenamed Unreal conflicts also return ancestor_revision and graph_paths for optional three-way graph review." },
          "401": { "description": "Sign-in required." },
          "404": { "description": "Repository or pull request not found." }
        }
      }
    },
    "/api/v1/repos/{repo_id}/pulls/{id}/merge": {
      "get": {"tags": ["work"],"summary": "Check native merge readiness and recorded result","operationId": "getPullMerge","parameters": [{"$ref": "#/components/parameters/RepoID"},{"name": "id","in": "path","required": true,"schema": {"type": "string"}},{"name":"X-SourceLab-Merge-Checklist","in":"header","description":"Set to 1 to include independent results and retain readable facts if a native probe fails.","schema":{"type":"string","enum":["1"]}}],"responses": {"200": {"description": "Check native merge readiness and recorded result","content": {"application/json": {"schema": {"type": "object","required": ["state"],"properties": {"state": {"type": "string","enum": ["ready","blocked","merged","pending"]},"reason": {"type": "string"},"revision": {"type": "string"},"can_refresh_mirror": {"type": "boolean"},"can_refresh_source": {"type": "boolean"},"can_wait_for_required_checks":{"type":"boolean"},"retain_source_branch":{"type":"boolean","description":"When true, an effective policy prevents optional source branch archival as part of merging."},"checks":{"type":"array","items":{"$ref":"#/components/schemas/PullMergeChecklistItem"}}}}}}},"401": {"description": "Sign-in required."},"403": {"description": "Insufficient permissions."},"404": {"description": "Repository or pull request not found."}}},
      "post": {"tags": ["work"],"summary": "Merge the reviewed Lore revisions or reconcile the same candidate","operationId": "mergePull","parameters": [{"$ref": "#/components/parameters/RepoID"},{"name": "id","in": "path","required": true,"schema": {"type": "string"}},{"$ref": "#/components/parameters/CSRFToken"}],"requestBody":{"required":false,"description":"Direct merge requests accept a full reviewed source pin. Instance, team or repository policy can require the pin. The background endpoint always requires both source and target pins.","content":{"application/json":{"schema":{"type":"object","additionalProperties":false,"properties":{"head_revision":{"type":"string","pattern":"^[0-9a-fA-F]{64}$","description":"Exact reviewed Lore source revision."},"delete_source_branch":{"type":"boolean","description":"Also archive the source branch after a verified successful merge if the actor still has repository administration permission and no scope requires retention."}}}}}},"responses": {"200": {"description": "Merge the reviewed Lore revisions or reconcile the same candidate","content": {"application/json": {"schema": {"type": "object","required": ["state"],"properties": {"state": {"type": "string","enum": ["ready","blocked","merged","pending"]},"reason": {"type": "string"},"revision": {"type": "string"},"can_refresh_mirror": {"type": "boolean"},"can_refresh_source": {"type": "boolean"},"source_branch_deleted": {"type": "boolean"},"source_branch_delete_error": {"type": "string"}}}}}},"400":{"description":"Invalid JSON, invalid head_revision or invalid delete_source_branch."},"428":{"description":"An instance, team or repository policy requires an explicit head_revision."},"401": {"description": "Sign-in required."},"403": {"description": "Insufficient permissions."},"404": {"description": "Repository or pull request not found."},"409": {"description": "Merge blocked, source pin changed or awaiting confirmation.","content": {"application/json": {"schema": {"type": "object","required": ["state"],"properties": {"state": {"type": "string","enum": ["ready","blocked","merged","pending"]},"reason": {"type": "string"},"revision": {"type": "string"},"can_refresh_mirror": {"type": "boolean"},"can_refresh_source": {"type": "boolean"}}}}}}}}
    },
    "/api/v1/repos/{repo_id}/labels": {
      "get": {
        "tags": ["issues"],
        "summary": "List repository labels",
        "operationId": "listLabels",
        "security": [],
        "parameters": [ { "$ref": "#/components/parameters/RepoID" } ],
        "responses": {
          "200": { "description": "Labels.", "content": { "application/json": { "schema": { "type": "array", "items": { "$ref": "#/components/schemas/Label" } } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Repository not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid repository ID.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      },
      "post": {
        "tags": ["issues"],
        "summary": "Create a repository label",
        "operationId": "createLabel",
        "parameters": [ { "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/CSRFToken" } ],
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/LabelCreate" } } }
        },
        "responses": {
          "201": { "description": "Label created.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Label" } } } },
          "400": { "description": "Malformed body or missing field.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "409": { "description": "A label with that name already exists.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid repository ID, name, color, or description.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/repos/{repo_id}/labels/{label_id}": {
      "patch": {
        "tags": ["issues"],
        "summary": "Update a repository label",
        "operationId": "updateLabel",
        "parameters": [
          { "$ref": "#/components/parameters/RepoID" },
          { "name": "label_id", "in": "path", "required": true, "schema": { "type": "string", "format": "uuid" } },
          { "$ref": "#/components/parameters/CSRFToken" }
        ],
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/LabelUpdate" } } }
        },
        "responses": {
          "200": { "description": "Updated label.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Label" } } } },
          "400": { "description": "Malformed body or missing field.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Label not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "409": { "description": "A label with that name already exists.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid label ID, name, color, or description.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      },
      "delete": {
        "tags": ["issues"],
        "summary": "Delete a repository label",
        "operationId": "deleteLabel",
        "parameters": [
          { "$ref": "#/components/parameters/RepoID" },
          { "name": "label_id", "in": "path", "required": true, "schema": { "type": "string", "format": "uuid" } },
          { "$ref": "#/components/parameters/CSRFToken" }
        ],
        "responses": {
          "204": { "description": "Label deleted." },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Label not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid label ID.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/repos/{repo_id}/milestones": {
      "get": {
        "tags": ["issues"],
        "summary": "List repository milestones",
        "operationId": "listMilestones",
        "security": [],
        "parameters": [ { "$ref": "#/components/parameters/RepoID" } ],
        "responses": {
          "200": { "description": "Milestones.", "content": { "application/json": { "schema": { "type": "array", "items": { "$ref": "#/components/schemas/Milestone" } } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Repository not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid repository ID.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      },
      "post": {
        "tags": ["issues"],
        "summary": "Create a repository milestone",
        "operationId": "createMilestone",
        "parameters": [ { "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/CSRFToken" } ],
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/MilestoneCreate" } } }
        },
        "responses": {
          "201": { "description": "Milestone created.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Milestone" } } } },
          "400": { "description": "Malformed body or missing field.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid repository ID, title, due date, state, or description.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/repos/{repo_id}/milestones/{milestone_id}": {
      "patch": {
        "tags": ["issues"],
        "summary": "Update a repository milestone",
        "operationId": "updateMilestone",
        "parameters": [
          { "$ref": "#/components/parameters/RepoID" },
          { "name": "milestone_id", "in": "path", "required": true, "schema": { "type": "string", "format": "uuid" } },
          { "$ref": "#/components/parameters/CSRFToken" }
        ],
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/MilestoneUpdate" } } }
        },
        "responses": {
          "200": { "description": "Updated milestone.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Milestone" } } } },
          "400": { "description": "Malformed body or missing field.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Milestone not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid milestone ID, title, due date, state, or description.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      },
      "delete": {
        "tags": ["issues"],
        "summary": "Delete a repository milestone",
        "operationId": "deleteMilestone",
        "parameters": [
          { "$ref": "#/components/parameters/RepoID" },
          { "name": "milestone_id", "in": "path", "required": true, "schema": { "type": "string", "format": "uuid" } },
          { "$ref": "#/components/parameters/CSRFToken" }
        ],
        "responses": {
          "204": { "description": "Milestone deleted." },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Milestone not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid milestone ID.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/repos/{repo_id}/issues/{issue_id}/sub-issues": {
      "get": {
        "tags": ["issues"],
        "summary": "Read an issue's parent and immediate sub-issues",
        "description": "Returns linked issues only from the same visible repository. Repository write permission is required for can_edit, which is false when archived or read-only.",
        "operationId": "getIssueHierarchy",
        "security": [],
        "parameters": [{ "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/IssueID" }],
        "responses": {
          "200": { "description": "Issue relationships.", "content": { "application/json": { "schema": { "type": "object", "required": ["parent", "children", "can_edit", "limit"], "properties": { "parent": { "type": ["object", "null"], "description": "ID, optional display number, title and state of the parent." }, "children": { "type": "array", "maxItems": 100, "items": { "type": "object", "required": ["id", "title", "state"], "properties": { "id": { "type": "string", "format": "uuid" }, "number": { "type": "integer" }, "title": { "type": "string" }, "state": { "type": "string", "enum": ["open", "closed"] } } } }, "can_edit": { "type": "boolean" }, "limit": { "type": "integer" } } } } } },
          "404": { "description": "Repository or issue unavailable." },
          "409": { "description": "Issues are disabled." },
          "422": { "description": "Invalid repository or issue identifier." }
        }
      }
    },
    "/api/v1/repos/{repo_id}/issues/{issue_id}/sub-issues/{child_id}": {
      "parameters": [{ "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/IssueID" }, { "name": "child_id", "in": "path", "required": true, "schema": { "type": "string", "format": "uuid" } }],
      "put": {
        "tags": ["issues"],
        "summary": "Attach an existing issue as a sub-issue",
        "operationId": "attachSubIssue",
        "parameters": [{ "$ref": "#/components/parameters/CSRFToken" }],
        "responses": {
          "204": { "description": "Sub-issue linked; repeated requests for the same association are safe." },
          "401": { "description": "Authentication required." },
          "403": { "description": "Read-only, archived or insufficient repository permission." },
          "404": { "description": "Repository or issue unavailable." },
          "409": { "description": "Existing parent, cycle, sub-issue limit or issues disabled." },
          "422": { "description": "Invalid repository or issue identifier." }
        }
      },
      "delete": {
        "tags": ["issues"],
        "summary": "Detach a sub-issue without changing either issue",
        "operationId": "detachSubIssue",
        "parameters": [{ "$ref": "#/components/parameters/CSRFToken" }],
        "responses": {
          "204": { "description": "Relationship removed or already absent." },
          "401": { "description": "Authentication required." },
          "403": { "description": "Read-only, archived or insufficient repository permission." },
          "404": { "description": "Repository or issue unavailable." },
          "409": { "description": "Issues are disabled." },
          "422": { "description": "Invalid repository or issue identifier." }
        }
      }
    },
    "/api/v1/repos/{repo_id}/issues/{issue_id}/labels": {
      "get": {
        "tags": ["issues"],
        "summary": "List labels assigned to an issue",
        "operationId": "listIssueLabels",
        "security": [],
        "parameters": [ { "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/IssueID" } ],
        "responses": {
          "200": { "description": "Assigned labels.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/IssueLabels" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Issue not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid issue or repository ID.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      },
      "put": {
        "tags": ["issues"],
        "summary": "Replace the labels assigned to an issue",
        "operationId": "replaceIssueLabels",
        "parameters": [ { "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/IssueID" }, { "$ref": "#/components/parameters/CSRFToken" } ],
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/IssueLabelsUpdate" } } }
        },
        "responses": {
          "200": { "description": "Assigned labels.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/IssueLabels" } } } },
          "400": { "description": "Malformed body or missing field.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Issue or one of the labels was not found in this repository.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid issue, repository, or label ID.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/repos/{repo_id}/issues/{issue_id}/assignees": {
      "get": {
        "tags": ["issues"],
        "summary": "List users assigned to an issue",
        "operationId": "listIssueAssignees",
        "security": [],
        "parameters": [ { "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/IssueID" } ],
        "responses": {
          "200": { "description": "Assigned users.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/IssueAssignees" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Issue not found or repository private.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid issue or repository ID.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      },
      "put": {
        "tags": ["issues"],
        "summary": "Replace the users assigned to an issue",
        "operationId": "replaceIssueAssignees",
        "parameters": [ { "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/IssueID" }, { "$ref": "#/components/parameters/CSRFToken" } ],
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/IssueAssigneesUpdate" } } }
        },
        "responses": {
          "200": { "description": "Assigned users.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/IssueAssignees" } } } },
          "400": { "description": "Malformed body or missing field.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Issue or one of the assignees was not found.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid issue, repository, or assignee ID.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    },
    "/api/v1/repos/{repo_id}/issues/{issue_id}/milestone": {
      "patch": {
        "tags": ["issues"],
        "summary": "Assign or clear an issue milestone",
        "operationId": "setIssueMilestone",
        "parameters": [ { "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/IssueID" }, { "$ref": "#/components/parameters/CSRFToken" } ],
        "requestBody": {
          "required": true,
          "content": { "application/json": { "schema": { "$ref": "#/components/schemas/IssueMilestoneUpdate" } } }
        },
        "responses": {
          "200": { "description": "Current milestone assignment; null when cleared.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/IssueMilestone" } } } },
          "400": { "description": "Malformed body or missing field.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "401": { "description": "Authentication required.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "403": { "description": "Insufficient permissions.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "404": { "description": "Issue or milestone was not found in this repository.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } },
          "422": { "description": "Invalid issue, repository, or milestone ID.", "content": { "application/json": { "schema": { "$ref": "#/components/schemas/Error" } } } }
        }
      }
    }
  }
}`
