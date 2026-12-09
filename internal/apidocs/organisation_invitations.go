package apidocs

const organisationInvitationsSpecPaths = `
    "/api/v1/organisations/{org_id}/invitations": {
      "get": {
        "tags":["organisations"],"operationId":"listSentOrganisationInvitations","summary":"List an owned organisation's pending invitations",
        "parameters":[{"$ref":"#/components/parameters/OrgID"}],
        "responses":{"200":{"description":"Pending invitations, at most 100."},"401":{"description":"Sign-in required."},"403":{"description":"Organisation ownership required."}}
      },
      "post": {
        "tags":["organisations"],"operationId":"sendOrganisationInvitation","summary":"Send an in-app invitation to an existing account",
        "parameters":[{"$ref":"#/components/parameters/OrgID"},{"$ref":"#/components/parameters/CSRFToken"}],
        "requestBody":{"required":true,"content":{"application/json":{"schema":{"type":"object","required":["username","role"],"properties":{"username":{"type":"string"},"role":{"type":"string","enum":["guest","reporter","developer","maintainer"]},"team_id":{"type":"string","format":"uuid"},"team_revision":{"type":"string","format":"uuid"}}}}}},
        "responses":{"204":{"description":"Invitation sent. No permissions are granted until it is accepted."},"400":{"description":"Malformed body."},"403":{"description":"Organisation ownership required."},"404":{"description":"Active recipient account not found."},"409":{"description":"Duplicate, stale scope, or more than 100 pending invitations."},"422":{"description":"Invalid invitation."}}
      }
    },
    "/api/v1/organisations/{org_id}/invitations/{invitation_id}": {
      "delete": {
        "tags":["organisations"],"operationId":"revokeOrganisationInvitation","summary":"Revoke a pending invitation",
        "parameters":[{"$ref":"#/components/parameters/OrgID"},{"$ref":"#/components/parameters/CSRFToken"},{"name":"invitation_id","in":"path","required":true,"schema":{"type":"string","format":"uuid"}}],
        "responses":{"204":{"description":"Invitation revoked."},"403":{"description":"Organisation ownership required."},"404":{"description":"Invitation not found in this organisation."}}
      }
    },
    "/api/v1/user/organisation-invitations": {
      "get": {
        "tags":["organisations"],"operationId":"listReceivedOrganisationInvitations","summary":"List the current account's pending invitations",
        "responses":{"200":{"description":"Up to 100 current invitations, newest first; after resolving an entry a subsequent request returns the next."},"401":{"description":"Sign-in required."}}
      }
    },
    "/api/v1/user/organisation-invitations/{invitation_id}/accept": {
      "post": {
        "tags":["organisations"],"operationId":"acceptOrganisationInvitation","summary":"Accept an invitation as its recipient",
        "parameters":[{"$ref":"#/components/parameters/CSRFToken"},{"name":"invitation_id","in":"path","required":true,"schema":{"type":"string","format":"uuid"}}],
        "responses":{"204":{"description":"Membership and any team grant applied atomically."},"401":{"description":"Sign-in required."},"404":{"description":"Invitation not found for this recipient."},"409":{"description":"The invitation expired or no longer matches its valid authority or scope."}}
      }
    },
    "/api/v1/user/organisation-invitations/{invitation_id}": {
      "delete": {
        "tags":["organisations"],"operationId":"declineOrganisationInvitation","summary":"Decline an invitation as its recipient",
        "parameters":[{"$ref":"#/components/parameters/CSRFToken"},{"name":"invitation_id","in":"path","required":true,"schema":{"type":"string","format":"uuid"}}],
        "responses":{"204":{"description":"Invitation declined; no access was granted."},"401":{"description":"Sign-in required."},"404":{"description":"Invitation not found for this recipient."}}
      }
    },`
