# Rename a SourceLab username

An instance administrator can use **Server settings → Users → Account security → Change username**. A sole administrator can choose **Change username** on their own row. The acting administrator must enter their local password and, when enabled, a fresh authenticator or unused recovery code. Other own-account security actions remain under personal Settings.

The new address segment uses 2–39 letters, digits or single separating hyphens and is saved lowercase. SourceLab rejects reserved site names and collisions with organisation names, existing login identifiers, and retired usernames. Historically ambiguous or unsafe former usernames are rejected rather than remapped.

Login by username uses the new name. Email, account UUID, permissions, linked external identities, and existing browser sessions and Lore tokens are unchanged. Old repository and opt-in public profile URLs open the current address, with the same access checks as before. Making a repository or profile private also protects the old link. The old name is not an alternate login and cannot be reassigned to another account.

Lore repositories retain their original native names and clone addresses. Existing checkouts do not need to re-clone or edit their remotes when the SourceLab username changes.
