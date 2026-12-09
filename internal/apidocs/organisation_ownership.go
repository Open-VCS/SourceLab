package apidocs

const organisationOwnershipSpecPaths = `
    "/api/v1/organisations/{org_id}/ownership-transfer": {
      "post": {
        "tags": ["organisations"],
        "operationId": "transferOrganisationOwnership",
        "summary": "Transfer organisation ownership to an active member",
        "description": "The authenticated organisation owner confirms the selected member's exact username. In one transaction that member becomes an owner and the previous owner becomes a guest. Existing repository ownership and separately granted access are not transferred.",
        "parameters": [{"$ref":"#/components/parameters/OrgID"},{"$ref":"#/components/parameters/CSRFToken"}],
        "requestBody": {"required":true,"content":{"application/json":{"schema":{"type":"object","required":["membership_id","confirm_username"],"properties":{"membership_id":{"type":"string","format":"uuid"},"confirm_username":{"type":"string","minLength":1,"maxLength":255}}}}}},
        "responses": {
          "200": {"description":"Roles applied in one transaction.","content":{"application/json":{"schema":{"type":"object","required":["previous_owner","new_owner"],"properties":{"previous_owner":{"$ref":"#/components/schemas/Membership"},"new_owner":{"$ref":"#/components/schemas/Membership"}}}}}},
          "400": {"description":"Malformed request."},
          "401": {"description":"Authentication required."},
          "403": {"description":"Only a current owner can transfer ownership."},
          "404": {"description":"Membership not found in this organisation."},
          "409": {"description":"The recipient account is inactive or the confirmation no longer matches."},
          "422": {"description":"Invalid transfer or recipient already owns this organisation."}
        }
      }
    },`
