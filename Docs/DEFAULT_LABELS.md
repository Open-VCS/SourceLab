# Instance default issue labels

Open **Administration → Repositories → Default labels** to define the starting
labels for future repositories. Supply a name (1–64 UTF-8 bytes), a six-digit
hex color, and an optional description (up to 255 UTF-8 bytes). Names are
unique case-insensitively; the catalogue allows up to 100 labels. Only
active instance administrators can read or change the catalogue.

VersionLab copies the catalogue into a new managed repository when it publishes
that repository. The copy has independent label IDs and can be edited in that
repository's settings or assigned to its issues. Published repositories,
existing labels and assignments, and previously existing repositories being
recovered are not affected by catalogue changes. If copying fails, VersionLab
does not publish the repository row; retrying uses the original provisioning
receipt. Configuring defaults does not assign them to any issues automatically.

These defaults apply to new managed VersionLab repositories, not repositories
created independently on an external remote. Issue labels do not add labels
to pull requests. Templates are authored records stored in the instance
database and included in database backups, not deployment settings.

## API

All endpoints require an administrator session; mutations also require
normal VersionLab CSRF protection:

- `GET /api/v1/admin/default-labels`: list catalogue entries.
- `POST /api/v1/admin/default-labels`: create an entry.
- `PUT /api/v1/admin/default-labels/{label_id}`: replace editable fields.
- `DELETE /api/v1/admin/default-labels/{label_id}`: remove an entry.

POST and PUT accept `{"name":"bug","color":"#ae302b","description":"Something is broken"}`
and return the normalized entry with its ID. Duplicate names return 409.
