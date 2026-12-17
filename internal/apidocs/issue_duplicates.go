package apidocs

const issueDuplicatePaths = `
    "/api/v1/repos/{repo_id}/issues/{issue_id}/duplicates": {
      "parameters": [{"$ref":"#/components/parameters/RepoID"},{"$ref":"#/components/parameters/IssueID"}],
      "get": {
        "tags": ["issues"],
        "operationId": "getIssueDuplicates",
        "summary": "Get the canonical issue and paginate its duplicate links",
        "description": "Returns canonical (an issue summary or null), duplicates (a numbered page of issue summaries), and can_edit. Repository visibility is enforced.",
        "parameters": [{"$ref":"#/components/parameters/Page"},{"$ref":"#/components/parameters/PerPage"}],
        "responses": {"200":{"description":"Same-repository duplicate links."},"400":{"description":"Invalid pagination."},"404":{"description":"Issue unavailable in this repository."},"409":{"description":"Issues are disabled."},"422":{"description":"Invalid repository or issue ID."}}
      }
    },
    "/api/v1/repos/{repo_id}/issues/{issue_id}/duplicates/{canonical_id}": {
      "parameters": [
        {"$ref":"#/components/parameters/RepoID"},{"$ref":"#/components/parameters/IssueID"},
        {"name":"canonical_id","in":"path","required":true,"schema":{"type":"string","format":"uuid"}}
      ],
      "put": {
        "tags": ["issues"],
        "operationId": "markIssueDuplicate",
        "summary": "Mark an issue as a duplicate of one canonical issue in the same repository",
        "description": "An identical link is a no-op. Does not change either issue's state, discussion or other relationships.",
        "parameters": [{"$ref":"#/components/parameters/CSRFToken"}],
        "responses": {"204":{"description":"Exact duplicate link is present."},"401":{"description":"Authentication required."},"403":{"description":"Repository write or instance policy denies the change."},"404":{"description":"One issue is unavailable in this repository."},"409":{"description":"Issues are disabled, or the link would replace or invalidate another link."},"422":{"description":"Invalid ID."}}
      },
      "delete": {
        "tags": ["issues"],
        "operationId": "removeIssueDuplicate",
        "summary": "Remove the exact duplicate link without changing either issue's state",
        "parameters": [{"$ref":"#/components/parameters/CSRFToken"}],
        "responses": {"204":{"description":"Exact duplicate link is absent."},"401":{"description":"Authentication required."},"403":{"description":"Repository write or instance policy denies the change."},"404":{"description":"One issue is unavailable in this repository."},"409":{"description":"Issues are disabled."},"422":{"description":"Invalid ID."}}
      }
    },`
