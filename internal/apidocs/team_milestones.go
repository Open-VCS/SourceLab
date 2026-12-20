package apidocs

const teamMilestonePaths = `
    "/api/v1/teams/{team_id}/milestones": {
      "get": {
        "tags": ["issues"],
        "operationId": "listTeamMilestones",
        "summary": "List Team milestones with viewer-specific progress",
        "parameters": [{"$ref":"#/components/parameters/TeamNamespaceID"},{"name":"page","in":"query","schema":{"type":"integer","minimum":1,"maximum":10000}}],
        "responses": {"200":{"description":"Visible page or saved milestone ID."},"401":{"description":"Authentication required."},"403":{"description":"Operation unavailable to this member."},"404":{"description":"Resource unavailable in this Team or repository."}}
      },
      "post": {
        "tags": ["issues"],
        "operationId": "createTeamMilestone",
        "summary": "Create an open Team milestone",
        "parameters": [{"$ref":"#/components/parameters/TeamNamespaceID"},{"$ref":"#/components/parameters/CSRFToken"}],
        "responses": {"201":{"description":"Visible page or saved milestone ID."},"401":{"description":"Authentication required."},"403":{"description":"Operation unavailable to this member."},"404":{"description":"Resource unavailable in this Team or repository."},"409":{"description":"Milestone closed or changed since last read."}},
        "requestBody": {"required":true,"content":{"application/json":{"schema":{"type":"object","additionalProperties":false,"required":["title"],"properties":{"title":{"type":"string","minLength":1,"maxLength":255}}}}}}
      }
    },
    "/api/v1/teams/{team_id}/milestones/{milestone_id}": {
      "patch": {
        "tags": ["issues"],
        "operationId": "updateTeamMilestone",
        "summary": "Rename, close or reopen a Team milestone",
        "parameters": [{"$ref":"#/components/parameters/TeamNamespaceID"},{"name":"milestone_id","in":"path","required":true,"schema":{"type":"string","format":"uuid"}},{"$ref":"#/components/parameters/CSRFToken"}],
        "responses": {"200":{"description":"Visible page or saved milestone ID."},"401":{"description":"Authentication required."},"403":{"description":"Operation unavailable to this member."},"404":{"description":"Resource unavailable in this Team or repository."},"409":{"description":"Milestone closed or changed since last read."}},
        "requestBody": {"required":true,"content":{"application/json":{"schema":{"type":"object","additionalProperties":false,"required":["title","state","revision"],"properties":{"title":{"type":"string","minLength":1,"maxLength":255},"state":{"type":"string","enum":["open","closed"]},"revision":{"type":"integer","minimum":1}}}}}}
      }
    },
    "/api/v1/teams/{team_id}/milestones/{milestone_id}/issues": {
      "get": {
        "tags": ["issues"],
        "operationId": "getTeamMilestoneIssues",
        "summary": "Read linked issues or search for eligible issues",
        "parameters": [{"$ref":"#/components/parameters/TeamNamespaceID"},{"name":"milestone_id","in":"path","required":true,"schema":{"type":"string","format":"uuid"}},{"name":"page","in":"query","schema":{"type":"integer","minimum":1,"maximum":10000}},{"name":"q","in":"query","description":"Owner-only search of writable, unlinked issues by title. If omitted, list existing readable issues.","schema":{"type":"string","minLength":1,"maxLength":256}}],
        "responses": {"200":{"description":"Visible page or saved milestone ID."},"401":{"description":"Authentication required."},"403":{"description":"Operation unavailable to this member."},"404":{"description":"Resource unavailable in this Team or repository."}}
      }
    },
    "/api/v1/teams/{team_id}/milestones/{milestone_id}/issues/{issue_id}": {
      "put": {
        "tags": ["issues"],
        "operationId": "linkTeamMilestoneIssue",
        "summary": "Link an issue without changing its repository milestone",
        "parameters": [{"$ref":"#/components/parameters/TeamNamespaceID"},{"name":"milestone_id","in":"path","required":true,"schema":{"type":"string","format":"uuid"}},{"name":"issue_id","in":"path","required":true,"schema":{"type":"string","format":"uuid"}},{"$ref":"#/components/parameters/CSRFToken"}],
        "responses": {"200":{"description":"Visible page or saved milestone ID."},"401":{"description":"Authentication required."},"403":{"description":"Operation unavailable to this member."},"404":{"description":"Resource unavailable in this Team or repository."},"409":{"description":"Milestone closed or changed since last read."}}
      },
      "delete": {
        "tags": ["issues"],
        "operationId": "unlinkTeamMilestoneIssue",
        "summary": "Remove only the Team planning link",
        "parameters": [{"$ref":"#/components/parameters/TeamNamespaceID"},{"name":"milestone_id","in":"path","required":true,"schema":{"type":"string","format":"uuid"}},{"name":"issue_id","in":"path","required":true,"schema":{"type":"string","format":"uuid"}},{"$ref":"#/components/parameters/CSRFToken"}],
        "responses": {"200":{"description":"Visible page or saved milestone ID."},"401":{"description":"Authentication required."},"403":{"description":"Operation unavailable to this member."},"404":{"description":"Resource unavailable in this Team or repository."},"409":{"description":"Milestone closed or changed since last read."}}
      }
    },`
