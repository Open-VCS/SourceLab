# Repository reports

Signed-in users can report repositories they can currently browse. The report
form collects one category and 10 to 2,000 characters of context. Each account
can have one open report per repository and submit up to five successful
reports in any 24-hour period, including reports since closed.

Instance administrators reach **Repository reports** from the account menu.
The queue lists open reports oldest first and keeps separate resolved and
dismissed views. Closing a report records the reviewing administrator and the
time. It does not change the repository, notify anyone, or send report contents
to an outside service. The repository owner does not receive the report. The
queue displays what was reported and the explanation, but not the submitting
account. Do not paste secrets into a report.

Reports persist in VersionLab's database and participate in normal database
backups. The report records the repository path as it was when the report was
submitted so administrators can still read it after a rename or deletion.
