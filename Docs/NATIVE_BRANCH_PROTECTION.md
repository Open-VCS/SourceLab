# Native Lore branch protection

On a repository’s **Branches** page, open the actions for a branch and select
**Protect branch** or **Remove native protection**. VersionLab reads the
protected state from Lore, and only offers a change when the repository is
active, Lore confirms that state, and the current user is a repository
administrator. Removing protection requires confirmation.

Protection restricts direct pushes to users whose native Lore permissions
include `push-protected`. VersionLab assigns that permission, and permission to
change protection, to repository administrators and owners. An ordinary
contributor with write access cannot push to a protected branch or remove
protection. This is not a PR-only rule for administrators, a branch pattern,
or a configurable exception list.

VersionLab checks the immutable branch ID, the displayed revision, and the
expected current protection before asking stock Lore to make the change. It
then reads the protection back from Lore. No VersionLab-only protection flag is
stored and no branch revision is changed. Lore does not provide an atomic
compare-and-set for external protection changes; if a command fails or its
outcome can’t be verified, refresh the branch list before trying again.
