# Instance usage trends

Open **Stats and usage → Usage trends** as an instance administrator. The
page charts persisted daily observations of SourceLab user accounts,
repository records and access groups. The historical series counts scoped access groups, not owning teams. Users include suspended accounts; repositories
include private, archived and other recorded states. An exact counts table
is available below the charts. Counts can decrease when records are removed.

SourceLab collects the first successful observation at startup or after each
UTC date boundary. Failed collections are retried hourly while the server
runs. Each observation uses a single database aggregate query and contains
only counts, not user or repository details. It does not traverse Lore storage
or contact Git remotes or runners. The page does not infer CI pipeline totals.

The daily key is persisted in the instance database. Restarting or running
two processes on one database cannot create duplicate dates or rewrite the
first recorded observation. Insert and retention pruning are atomic. The
current UTC date and previous 364 dates are retained; later captures remove
older rows. Nothing is reconstructed from existing history or downtime.
Missing dates are gaps, not zero counts. Separate instance databases have
separate histories. The daily calendar follows the server clock, so hosts
sharing a database should use synchronised clocks.

**Refresh trends** reads the stored observations; it does not trigger a
collection. **Last checked** is the server time of the last successful history
read, even if there are no samples. **Latest sample** is when the newest
observation was collected. Refreshing can advance the first without changing
the second. Older servers that do not return `observed_at` show no check
time. The page notes when the latest sample predates the server's UTC date.
This does not diagnose a collector failure. If a refresh fails, the previous
results remain labelled as such. Losing access clears the results.

The statistics are included in ordinary instance database backups. No TOML
setting or restart is required to enable collection after an upgrade.

To repeat the real Go/Chromium browser check with Playwright Chromium present:

```sh
npm --prefix apps/web run build
SOURCELAB_TEST_USAGE_TRENDS_WEB="$PWD/apps/web/build" \
SOURCELAB_TEST_USAGE_TRENDS_BROWSER="$PWD/apps/web/scripts/native-usage-trends-browser.mjs" \
go test ./cmd/sourcelab -run '^TestUsageTrendsBrowser$'
```
