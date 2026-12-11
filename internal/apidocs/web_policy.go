package apidocs

const webPolicySpecPaths = `
    "/api/v1/auth/terms": {
      "get": {
        "tags":["auth"],"operationId":"readWebPolicy","summary":"Read instance terms and privacy policy",
        "parameters":[{"name":"status","in":"query","description":"Set to 1 to omit the document body.","schema":{"type":"string","enum":["1"]}}],
        "responses":{
          "200":{"description":"Current policy and this browser session's acceptance state.","content":{"application/json":{"schema":{"type":"object","required":["required","revision","markdown","signed_in","accepted"],"properties":{
            "required":{"type":"boolean"},"revision":{"type":"string","description":"SHA-256 document digest, or empty if unpublished."},"markdown":{"type":"string"},"signed_in":{"type":"boolean"},"accepted":{"type":"boolean"}
          }}}}},
          "503":{"description":"Unable to read acceptance state."}
        }
      },
      "post": {
        "tags":["auth"],"operationId":"acceptWebPolicy","summary":"Explicitly accept the current policy revision",
        "requestBody":{"required":true,"content":{"application/json":{"schema":{"type":"object","required":["accepted","revision"],"properties":{"accepted":{"type":"boolean","enum":[true]},"revision":{"type":"string","pattern":"^[a-f0-9]{64}$"}}}}}},
        "responses":{
          "204":{"description":"Accepted. Retrying this revision preserves the first acceptance time."},
          "400":{"description":"Malformed or non-explicit acceptance."},"401":{"description":"Authentication required."},
          "403":{"description":"Valid same-origin CSRF proof required."},"409":{"description":"The policy changed or no longer requires acceptance."},
          "503":{"description":"Unable to save acceptance."}
        }
      }
    },
`
