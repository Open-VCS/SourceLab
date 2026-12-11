package apidocs

const instanceServiceAccountSpecPaths = `
    "/api/v1/admin/service-accounts": {
      "get": {
        "tags": ["admin"], "operationId": "listInstanceServiceAccounts",
        "summary": "List repository-scoped CI service accounts across the instance",
        "parameters": [
          {"name":"q", "in":"query", "schema":{"type":"string","maxLength":128}},
          {"name":"after", "in":"query", "schema":{"type":"string","format":"uuid"}}
        ],
        "responses": {
          "200":{"description":"One page of operational metadata; never includes credentials.","content":{"application/json":{"schema":{"type":"object","required":["items","next_after"],"properties":{
            "items":{"type":"array","items":{"type":"object","required":["id","repository_id","repository_slug","repository_owner","repository_archived","name","created_at","disabled_at"],"properties":{
              "id":{"type":"string","format":"uuid"},
              "repository_id":{"type":"string","format":"uuid"},
              "repository_slug":{"type":"string"},
              "repository_owner":{"type":"string"},
              "repository_archived":{"type":"boolean"},
              "name":{"type":"string"},
              "created_at":{"type":"integer","format":"int64","description":"Epoch seconds."},
              "disabled_at":{"type":"integer","format":"int64","description":"Epoch seconds, or zero for an enabled account."}
            }}},
            "next_after":{"type":"string","format":"uuid","nullable":true}
          }}}}},
          "400":{"description":"Invalid filter or cursor."},"401":{"description":"Session required."},"403":{"description":"Instance administration required."}
        }
      }
    },
    "/api/v1/admin/service-accounts/{repo_id}": {
      "post": {
        "tags":["admin"],"operationId":"createInstanceServiceAccount",
        "summary":"Create a CI status service account scoped to one repository",
        "parameters":[{"name":"repo_id","in":"path","required":true,"schema":{"type":"string","format":"uuid"}}],
        "requestBody":{"required":true,"content":{"application/json":{"schema":{"type":"object","required":["name"],"properties":{"name":{"type":"string","pattern":"^[a-z0-9][a-z0-9_-]{0,47}$"}}}}}},
        "responses":{
          "201":{"description":"Created without issuing a credential.","content":{"application/json":{"schema":{"type":"object","required":["id","name","created_at","disabled_at"],"properties":{
            "id":{"type":"string","format":"uuid"},"name":{"type":"string"},"created_at":{"type":"integer","format":"int64"},"disabled_at":{"type":"integer","format":"int64"}
          }}}}},
          "401":{"description":"Session required."},"403":{"description":"Instance administration and valid mutation proof required."},"404":{"description":"Repository not found."},
          "409":{"description":"Repository is ineligible, service account capacity was reached, or that name is reserved."},"422":{"description":"Invalid repository ID or name."}
        }
      }
    },
    "/api/v1/admin/service-accounts/{repo_id}/{identity_id}/disable": {
      "post": {
        "tags":["admin"],"operationId":"disableInstanceServiceAccount",
        "summary":"Permanently disable a service account and revoke its status credentials",
        "parameters":[
          {"name":"repo_id","in":"path","required":true,"schema":{"type":"string","format":"uuid"}},
          {"name":"identity_id","in":"path","required":true,"schema":{"type":"string","format":"uuid"}}
        ],
        "responses":{
          "204":{"description":"Disabled; repeated requests are safe."},"401":{"description":"Session required."},
          "403":{"description":"Instance administration and valid mutation proof required."},
          "404":{"description":"No matching repository or identity."}
        }
      }
    },
`
