# Instance service accounts

In **Administration → CI/CD → Service accounts**, instance administrators
can find, create, and disable the existing repository-scoped CI service
identities. Each identity may report revision status to one managed Lore
repository. It is not a human account and cannot sign in, clone, push, or
obtain repository permissions. This does not create a global bot or a
Team-wide identity.

1. Choose **Add service account**, find an active repository, and give the
   account a name of up to 48 lowercase letters, digits, hyphens or underscores.
2. A repository administrator issues a status-report credential for the
   account from the repository’s **Settings → Revision status**. This is separate from account
   creation and retains the existing context, expiry and issuing-user checks.
   Record the returned token in your CI secret store; it is not shown in the
   instance inventory.
3. Use **Disable and revoke** to permanently disable the identity and revoke
   its credentials in a single audited action. Past reports retain their
   attribution. Disabling repeatedly does not create multiple audit events.

Instance administration of these accounts does not give an operator ordinary
repository permissions, even for a private repository. Existing repository
administrators retain their current ability to manage their own CI identities.

The administration API uses `/api/v1/admin/service-accounts`. Creation and
disable require the same signed-in admin session, same-origin and CSRF
checks as other instance administration mutations.
