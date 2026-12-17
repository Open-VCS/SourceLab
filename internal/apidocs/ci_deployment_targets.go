package apidocs

const deploymentTargetPaths = `
    "/api/v1/repos/{repo_id}/ci-deployment-targets": {
      "parameters": [{"$ref":"#/components/parameters/RepoID"}],
      "get": {"tags":["repositories"],"operationId":"listDeploymentTargets","summary":"List the repository’s named deployment targets and freeze state","responses":{"200":{"description":"Up to 32 targets; repository administration required."},"403":{"description":"Repository administration required."}}},
      "post": {"tags":["repositories"],"operationId":"createDeploymentTarget","summary":"Bind a named target to one existing approval-required job on the current protected Lore branch",
        "security":[{"sessionCookie":[],"csrfToken":[]}],"parameters":[{"$ref":"#/components/parameters/CSRFToken"}],
        "requestBody":{"required":true,"content":{"application/json":{"schema":{"type":"object","additionalProperties":false,"required":["name","branch_id","revision","job_name"],"properties":{
          "name":{"type":"string","maxLength":48},"branch_id":{"type":"string","pattern":"^[a-f0-9]{32}$"},"revision":{"type":"string","pattern":"^[a-f0-9]{64}$"},"job_name":{"type":"string","pattern":"^[a-zA-Z][a-zA-Z0-9_-]{0,31}$"}
        }}}}},
        "responses":{"201":{"description":"Named target with exact branch and job, freeze state, and policy generation."},"403":{"description":"Repository administration, valid browser mutation proof and writable instance required."},"409":{"description":"Repository, branch, target binding or quota conflict."},"422":{"description":"The job is not approval-gated at the exact selected version 2 revision, or the request is invalid."}}}
    },
    "/api/v1/repos/{repo_id}/ci-deployment-targets/{target_id}": {
      "parameters":[{"$ref":"#/components/parameters/RepoID"},{"name":"target_id","in":"path","required":true,"schema":{"type":"string","format":"uuid"}}],
      "patch": {"tags":["repositories"],"operationId":"updateDeploymentTargetFreeze","summary":"Freeze or unfreeze a target without reviving earlier approvals",
        "security":[{"sessionCookie":[],"csrfToken":[]}],"parameters":[{"$ref":"#/components/parameters/CSRFToken"}],
        "requestBody":{"required":true,"content":{"application/json":{"schema":{"type":"object","additionalProperties":false,"required":["generation","frozen"],"properties":{"generation":{"type":"integer","minimum":1},"frozen":{"type":"boolean"}}}}}},
        "responses":{"200":{"description":"Current target freeze state and policy generation."},"403":{"description":"Repository administration, valid browser mutation proof and writable instance required."},"404":{"description":"Target not found in this repository."},"409":{"description":"Stale generation or no longer an eligible repository. Refresh before retrying."}}}
    },
`
