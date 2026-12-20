package apidocs

const issueDependencyPaths = `
    "/api/v1/repos/{repo_id}/issues/{issue_id}/dependencies": {
      "parameters": [{"$ref":"#/components/parameters/RepoID"},{"$ref":"#/components/parameters/IssueID"}],
      "get": {
        "tags": ["issues"],
        "operationId": "getIssueDependencies",
        "summary": "List blocking dependencies in both directions",
        "description": "Returns blocked_by and blocks arrays of issue summaries (id, number, title and state), can_edit for the viewer, and the per-direction limit. Access follows the repository's issue visibility.",
        "responses": {"200":{"description":"Same-repository blocking dependencies."},"404":{"description":"Issue unavailable in the selected repository."},"409":{"description":"Issues are disabled."},"422":{"description":"Invalid repository or issue ID."}}
      }
    },
    "/api/v1/repos/{repo_id}/issues/{issue_id}/dependencies/{direction}/{related_id}": {
      "parameters": [
        {"$ref":"#/components/parameters/RepoID"},{"$ref":"#/components/parameters/IssueID"},
        {"name":"direction","in":"path","required":true,"schema":{"type":"string","enum":["blocks","blocked_by"]}},
        {"name":"related_id","in":"path","required":true,"schema":{"type":"string","format":"uuid"}}
      ],
      "post": {
        "tags": ["issues"],
        "operationId": "addIssueDependency",
        "summary": "Add a same-repository blocking dependency without changing either issue's status",
        "parameters": [{"$ref":"#/components/parameters/CSRFToken"}],
        "responses": {"204":{"description":"Dependency added."},"401":{"description":"Authentication required."},"403":{"description":"Repository write or instance policy denies the change."},"404":{"description":"One issue is unavailable in the selected repository."},"409":{"description":"Duplicate, self-link, cycle, size limit, or issues disabled."},"422":{"description":"Invalid ID or direction."}}
      },
      "delete": {
        "tags": ["issues"],
        "operationId": "removeIssueDependency",
        "summary": "Remove the same edge from either issue without changing their status",
        "parameters": [{"$ref":"#/components/parameters/CSRFToken"}],
        "responses": {"204":{"description":"The dependency is absent."},"401":{"description":"Authentication required."},"403":{"description":"Repository write or instance policy denies the change."},"404":{"description":"One issue is unavailable in the selected repository."},"409":{"description":"Issues are disabled."},"422":{"description":"Invalid ID or direction."}}
      }
    },`
