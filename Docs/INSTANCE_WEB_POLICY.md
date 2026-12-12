# Terms of Service and Privacy Policy

To publish an instance policy, open **Administration → Settings → Account and
access**, enter your own Terms of Service and Privacy Policy as Markdown, and
save. The text is public at `/terms`, and VersionLab does not supply legal text.
Images and raw HTML are not executed by the policy renderer. The policy is
plain configuration, so do not include secrets or private data.

To require acceptance, enable **Require acceptance of terms and privacy
policy**. Both settings can be saved together and apply without a restart.
Enabling without a document is rejected, including when loading TOML. Existing
installations start with no policy and no enforcement.

When enabled, normal web pages and browser API access require a signed-in
account and explicit acceptance of this exact document. Existing sessions
must accept as well; signing in or registering never accepts automatically.
Administrators are subject to the same rule. Editing the Markdown creates a
different revision. Reverting to exactly the same text recognizes that
previous acceptance rather than creating a second timestamp. VersionLab stores
the user ID, SHA-256 document revision and original acceptance time.

Users can still read the policy, sign in, accept or sign out from its page.
Loss of browser access is recoverable by accepting the policy or temporarily
setting `VERSIONLAB_REQUIRE_WEB_POLICY_ACCEPTANCE=false` in the deployment and
restarting. In `versionlab.toml`, the settings are:

- `authentication.require_web_policy_acceptance`
- `authentication.web_policy_markdown`

This is a **web policy**, not native transport enforcement. Official Lore
clients, previously issued native credentials, and pre-existing scoped
machine-only endpoints remain governed by their own authentication
and authorization rules. The browser device-approval page and its session-cookie API are subject to
the web policy; native exchange endpoints remain reachable.
