# Instance administration: abuse reports

Signed-in users can report a repository they can view from its overview or
choose **Report profile** on another user's public profile. Profiles that are
unpublished, suspended, or missing cannot be reported. Repository and profile
reports share the five-report-per-24-hour limit and allow only one open report
per person and target. No report is sent to the reported account.

Instance administrators can use **Abuse reports** to filter the existing review
queue by target type and status. Resolving or dismissing a report records the
decision. The Resolved and Dismissed tabs show the reviewer’s current username
when the recorded account still exists, or **Reviewer unavailable** when no
account can be identified. Reporter identities remain private. Closing a report
does not suspend an account, remove content, or send notifications.
The overview omits reporter identity; profile reports keep only the username
at submission, not a copy of the bio, README, or repository list. Do not paste
credentials into the report form.

API clients using the existing repository report listing continue to get
repository reports by default. Use `?target=all` or `?target=profile` to include
the report types described above.
