package apidocs

const teamReportingTokenPaths = `
    "/api/v1/teams/{team_id}/access-tokens": {
      "get": {
        "tags": ["teams"], "operationId": "listTeamReportingTokens",
        "summary": "List Team reporting tokens without their values",
        "parameters": [{"$ref":"#/components/parameters/TeamNamespaceID"}],
        "responses": {"200":{"description":"Bounded credential metadata and current repository selections."},"403":{"description":"Current Team owner required."}}
      },
      "post": {
        "tags": ["teams"], "operationId": "issueTeamReportingToken",
        "summary": "Issue or atomically replace an exact-repository Team reporting token",
        "parameters": [{"$ref":"#/components/parameters/TeamNamespaceID"},{"$ref":"#/components/parameters/CSRFToken"}],
        "requestBody": {"required":true,"content":{"application/json":{"schema":{"type":"object","required":["name","repository_ids","scopes","expires_in_days"],"properties":{
          "name":{"type":"string","maxLength":100},
          "repository_ids":{"type":"array","minItems":1,"maxItems":20,"uniqueItems":true,"items":{"type":"string","format":"uuid"}},
          "scopes":{"type":"array","minItems":1,"maxItems":2,"uniqueItems":true,"items":{"enum":["team:repositories:read","team:issues:read"]}},
          "expires_in_days":{"type":"integer","minimum":1,"maximum":90},
          "replace_token_id":{"type":"string","format":"uuid"}
        }}}}},
        "responses":{"201":{"description":"Credential metadata and the one-time secret value."},"403":{"description":"Current Team owner and CSRF required."},"404":{"description":"Ineligible repository or existing token."},"409":{"description":"Token limit reached or the replacement target is no longer active."}}
      }
    },
    "/api/v1/teams/{team_id}/access-tokens/repositories": {
      "get": {
        "tags":["teams"],"operationId":"listTeamReportingTokenCandidates",
        "summary":"Search existing eligible repositories to select for a token",
        "parameters":[{"$ref":"#/components/parameters/TeamNamespaceID"},{"name":"q","in":"query","schema":{"type":"string","maxLength":100}},{"name":"after","in":"query","schema":{"type":"string","format":"uuid"}}],
        "responses":{"200":{"description":"Up to 20 candidates and a cursor."},"403":{"description":"Current Team owner required."}}
      }
    },
    "/api/v1/teams/{team_id}/access-tokens/{token_id}": {
      "delete": {
        "tags":["teams"],"operationId":"revokeTeamReportingToken","summary":"Revoke a Team reporting token",
        "parameters":[{"$ref":"#/components/parameters/TeamNamespaceID"},{"name":"token_id","in":"path","required":true,"schema":{"type":"string","format":"uuid"}},{"$ref":"#/components/parameters/CSRFToken"}],
        "responses":{"204":{"description":"Revoked."},"403":{"description":"Current Team owner and CSRF required."},"404":{"description":"Token not found."}}
      }
    },
    "/api/v1/teams/{team_id}/access-tokens/{token_id}/repositories/{repo_id}": {
      "delete": {
        "tags":["teams"],"operationId":"revokeTeamReportingRepositoryGrant","summary":"Remove one repository selection from a Team reporting token",
        "parameters":[{"$ref":"#/components/parameters/TeamNamespaceID"},{"name":"token_id","in":"path","required":true,"schema":{"type":"string","format":"uuid"}},{"$ref":"#/components/parameters/RepoID"},{"$ref":"#/components/parameters/CSRFToken"}],
        "responses":{"204":{"description":"Repository grant removed."},"403":{"description":"Current Team owner and CSRF required."},"404":{"description":"Token not found."}}
      }
    },
    "/api/v1/teams/{team_id}/automation/repos": {
      "get": {
        "tags":["teams"],"operationId":"readTeamReportingRepositoryRoster","summary":"List the exact repositories selected for a Team reporting token",
        "security":[{"teamReportingBearer":[]}],
        "description":"Authorization: Bearer with team:repositories:read; browser sessions are not accepted here.",
        "parameters":[{"$ref":"#/components/parameters/TeamNamespaceID"}],
        "responses":{"200":{"description":"The bounded roster with current authority."},"401":{"description":"Valid Team reporting token and scope required."}}
      }
    },
    "/api/v1/teams/{team_id}/automation/repos/{repo_id}/issues": {
      "get": {
        "tags":["teams","issues"],"operationId":"listTeamReportingRepositoryIssues","summary":"Read issues for one selected Team repository",
        "security":[{"teamReportingBearer":[]}],
        "description":"Authorization: Bearer with team:issues:read. Uses the ordinary repository issue pagination and feature policy.",
        "parameters":[{"$ref":"#/components/parameters/TeamNamespaceID"},{"$ref":"#/components/parameters/RepoID"}],
        "responses":{"200":{"description":"Repository issue list."},"401":{"description":"Valid Team reporting token, scope and exact grant required."},"404":{"description":"Issues not available."}}
      }
    },
    "/api/v1/teams/{team_id}/automation/repos/{repo_id}/issues/{issue_id}": {
      "get": {
        "tags":["teams","issues"],"operationId":"readTeamReportingRepositoryIssue","summary":"Read one issue from its exact selected Team repository",
        "security":[{"teamReportingBearer":[]}],
        "description":"Authorization: Bearer with team:issues:read.",
        "parameters":[{"$ref":"#/components/parameters/TeamNamespaceID"},{"$ref":"#/components/parameters/RepoID"},{"name":"issue_id","in":"path","required":true,"schema":{"type":"string","format":"uuid"}}],
        "responses":{"200":{"description":"Read-only issue data."},"401":{"description":"Valid Team reporting token, scope and exact grant required."},"404":{"description":"Issue not available in this repository."}}
      }
    },`
