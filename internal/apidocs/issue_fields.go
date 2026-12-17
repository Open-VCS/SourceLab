package apidocs

const issueFieldPaths = `
    "/api/v1/repos/{repo_id}/issue-fields": {
      "parameters": [{"$ref":"#/components/parameters/RepoID"}],
      "get": {"tags":["issues"],"operationId":"listIssueFieldDefinitions","summary":"List definitions and archived choices for repository administrators","responses":{"200":{"description":"Definitions with stable IDs and revisions, can_edit, restriction, limit and choice_limit."},"401":{"description":"Sign-in required."},"403":{"description":"Repository administration required."},"404":{"description":"Repository unavailable."},"409":{"description":"Issues are disabled."}}},
      "post": {"tags":["issues"],"operationId":"createIssueFieldDefinition","summary":"Define optional metadata for existing issues","parameters":[{"$ref":"#/components/parameters/CSRFToken"}],
        "requestBody":{"required":true,"content":{"application/json":{"schema":{"type":"object","required":["name","kind"],"properties":{"name":{"type":"string","maxLength":80},"kind":{"type":"string","enum":["text","integer","boolean","date","select"]},"choices":{"type":"array","maxItems":30,"items":{"type":"object","required":["label"],"properties":{"label":{"type":"string","maxLength":60}}}}}}}}},
        "responses":{"201":{"description":"New definition and stable choice IDs."},"403":{"description":"Repository administration and writable mode required."},"409":{"description":"Name, repository limit or issue policy conflict."},"422":{"description":"Invalid field definition."}}}
    },
    "/api/v1/repos/{repo_id}/issue-fields/{field_id}": {
      "parameters": [{"$ref":"#/components/parameters/RepoID"},{"name":"field_id","in":"path","required":true,"schema":{"type":"string","format":"uuid"}}],
      "put": {"tags":["issues"],"operationId":"updateIssueFieldDefinition","summary":"Rename, archive or restore a field without changing its type","parameters":[{"$ref":"#/components/parameters/CSRFToken"}],
        "requestBody":{"required":true,"content":{"application/json":{"schema":{"type":"object","required":["name","archived","revision"],"properties":{"name":{"type":"string","maxLength":80},"archived":{"type":"boolean"},"revision":{"type":"integer","minimum":1},"choices":{"description":"All existing choices must be retained; archive a choice instead of omitting it. Omit the ID only for a new choice.","type":"array","maxItems":30,"items":{"type":"object","required":["label"],"properties":{"id":{"type":"string","format":"uuid"},"label":{"type":"string","maxLength":60},"archived":{"type":"boolean"}}}}}}}}},
        "responses":{"200":{"description":"Saved definition and revision."},"403":{"description":"Repository administration and writable mode required."},"404":{"description":"Field unavailable in this repository."},"409":{"description":"Stale revision or issue policy conflict."},"422":{"description":"Invalid update or choice."}}}
    },
    "/api/v1/repos/{repo_id}/issues/{issue_id}/fields": {
      "parameters":[{"$ref":"#/components/parameters/RepoID"},{"$ref":"#/components/parameters/IssueID"}],
      "get":{"tags":["issues"],"operationId":"listIssueFieldValues","summary":"Read typed fields on an exact repository issue","responses":{"200":{"description":"Fields with definition, revision and value, including saved archived values. Null is unset."},"404":{"description":"Issue not accessible in the selected repository."},"409":{"description":"Issues are disabled."}}}
    },
    "/api/v1/repos/{repo_id}/issues/{issue_id}/fields/{field_id}": {
      "parameters":[{"$ref":"#/components/parameters/RepoID"},{"$ref":"#/components/parameters/IssueID"},{"name":"field_id","in":"path","required":true,"schema":{"type":"string","format":"uuid"}}],
      "put":{"tags":["issues"],"operationId":"setIssueFieldValue","summary":"Set or clear an optional custom issue field","parameters":[{"$ref":"#/components/parameters/CSRFToken"}],
        "requestBody":{"required":true,"content":{"application/json":{"schema":{"type":"object","required":["definition_revision","revision","value"],"properties":{"definition_revision":{"type":"integer","minimum":1},"revision":{"type":"integer","minimum":0,"description":"0 if never set."},"value":{"description":"A scalar of the field's type; null clears. Use a choice UUID for select and YYYY-MM-DD for a date.","oneOf":[{"type":"string","maxLength":240},{"type":"boolean"},{"type":"integer","minimum":-1000000000,"maximum":1000000000},{"type":"string","nullable":true,"enum":[null]}]}}}}}},
        "responses":{"200":{"description":"Saved value, definition and revision."},"403":{"description":"Repository write and writable mode required."},"404":{"description":"Issue or field unavailable in this repository."},"409":{"description":"Definition or value changed, field archived, or issues disabled."},"422":{"description":"Invalid value or revision."}}}
    },`
