package apidocs

const labelBotPaths = `
    "/api/v1/repos/{repo_id}/label-bots": {
      "parameters": [ { "$ref": "#/components/parameters/RepoID" } ],
      "get": {
        "tags": ["repositories", "issues"],
        "summary": "List a repository’s issued label bots without their keys",
        "operationId": "listLabelBots",
        "responses": {
          "200": { "description": "Repository administrators only. Up to 64 recent entries and a label bot creation capability; never returns a key or digest." },
          "401": { "description": "Browser sign-in required." },
          "403": { "description": "Current repository administration permission required." }
        }
      },
      "post": {
        "tags": ["repositories", "issues"],
        "summary": "Issue a one-time key for a bot allowed to add one existing label",
        "operationId": "createLabelBot",
        "security": [ { "sessionCookie": [], "csrfToken": [] } ],
        "parameters": [ { "$ref": "#/components/parameters/CSRFToken" } ],
        "requestBody": {"required":true,"content":{"application/json":{"schema":{
          "type":"object","additionalProperties":false,"required":["name","label_id","expires_in_days"],"properties":{
            "name":{"type":"string","pattern":"^[a-z0-9][a-z0-9_-]{0,47}$"},
            "label_id":{"type":"string","format":"uuid"},
            "expires_in_days":{"type":"integer","minimum":1,"maximum":90}
          }
        }}}},
        "responses": {
          "201": { "description": "Bot metadata and a token returned once. Save it in a secret store." },
          "403": { "description": "Current repository administration permission, accepted Origin and session proof required. Not available in read-only mode." },
          "404": { "description": "Repository or selected label not available." },
          "409": { "description": "Repository is not eligible, the active bot limit was reached or an active bot has the same name." },
          "422": { "description": "Invalid name, label identifier or expiration." }
        }
      }
    },
    "/api/v1/repos/{repo_id}/label-bots/{bot_id}": {
      "parameters": [
        { "$ref": "#/components/parameters/RepoID" },
        { "name": "bot_id", "in": "path", "required": true, "schema": { "type": "string", "format": "uuid" } }
      ],
      "delete": {
        "tags": ["repositories", "issues"],
        "summary": "Permanently revoke the key associated with one label bot",
        "operationId": "revokeLabelBot",
        "security": [ { "sessionCookie": [], "csrfToken": [] } ],
        "parameters": [ { "$ref": "#/components/parameters/CSRFToken" } ],
        "responses": {
          "204": { "description": "Revoked; existing label assignments were not changed. Repeated revocations have no additional effects." },
          "403": { "description": "Current repository administration permission, accepted Origin and session proof required." },
          "404": { "description": "Label bot not found in the selected repository." }
        }
      }
    },
    "/api/v1/repos/{repo_id}/automation/issues/{issue_id}/labels/{label_id}": {
      "parameters": [
        { "$ref": "#/components/parameters/RepoID" }, { "$ref": "#/components/parameters/IssueID" },
        { "name": "label_id", "in": "path", "required": true, "schema": { "type": "string", "format": "uuid" } }
      ],
      "put": {
        "tags": ["issues"],
        "summary": "Add a bot’s one explicitly allowed label to an exact issue",
        "operationId": "applyBotIssueLabel",
        "security": [ { "labelBotBearer": [] } ],
        "description": "Machine-only. No body or query accepted. Adds the specified label without removing other labels, changing issue state, or returning any issue content. A repeat creates no additional audit event.",
        "responses": {
          "204": { "description": "Label was already present or was added with bot audit attribution. No response content." },
          "400": { "description": "A body or query parameters were supplied." },
          "401": { "description": "The required key was unavailable or is no longer authorized for the selected repository." },
          "403": { "description": "Read-only instance." },
          "404": { "description": "The label is outside the bot’s scope, or the exact issue and label were not found in the selected repository." },
          "503": { "description": "The operation could not be committed; no unaudited change is applied." }
        }
      }
    },
`
