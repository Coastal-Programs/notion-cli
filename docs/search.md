`notion-cli search`
===================

Search by title

* [`notion-cli search`](#notion-cli-search)

## `notion-cli search`

Search by title

```
USAGE
  $ notion-cli search [-q <text>] [-p data_source|page] [-d asc|desc] [-s <n>] [-c <cursor>] [--limit <n>]
    [--database <id>] [--created-after <date>] [--created-before <date>] [--edited-after <date>]
    [--edited-before <date>] [--json | --compact-json | --pretty | --raw | --csv | --markdown | -o <format>]

FLAGS
  -q, --query <text>          Text to match against page and data source titles
  -p, --property <type>       Only `page` or `data_source` results (`database` means data_source)
  -d, --sort-direction <dir>  By last edited time: desc (default) or asc
  -s, --page-size <n>         Results per request (max 100). Default 5, or 100 with --limit or a filter below
  -c, --start-cursor <cursor> Continue from a previous `next_cursor`
      --limit <n>             Maximum total results, fetching as many pages as needed
      --database <id>         Only pages in this database (hyphenated database ID)
      --created-after <date>  YYYY-MM-DD
      --created-before <date> YYYY-MM-DD
      --edited-after <date>   YYYY-MM-DD
      --edited-before <date>  YYYY-MM-DD

ALIASES
  $ notion-cli s
  $ notion-cli find

EXAMPLES
  $ notion-cli search -q 'My Page' --json
  $ notion-cli search -q 'report' --property page --limit 20
  $ notion-cli search --database DATABASE_ID --edited-after 2026-10-01
  $ notion-cli search -q 'My Page' --start-cursor NEXT_CURSOR --json
```

PAGINATION

Without `--limit` or a filter, search returns one page. JSON output includes
`has_more` and `next_cursor`, and `request_status` when Notion reports the
results are incomplete. With `--limit`, the last request asks only for what is
left, so `next_cursor` continues exactly after the last result. `--database`
and the date filters run on your machine; if `--limit` cuts a filtered page,
`has_more` is `true` and `next_cursor` is `null` because no cursor points at
the cut.
