`notion-cli db`
===============

Create a database with an initial data source (table)

* [`notion-cli db create PAGE_ID`](#notion-cli-db-create-page_id)
* [`notion-cli db query DATABASE_ID`](#notion-cli-db-query-database_id)
* [`notion-cli db retrieve DATABASE_ID`](#notion-cli-db-retrieve-database_id)
* [`notion-cli db schema DATABASE_ID`](#notion-cli-db-schema-database_id)
* [`notion-cli db update DATABASE_ID`](#notion-cli-db-update-database_id)

## `notion-cli db create PAGE_ID`

Create a database with an initial data source (table)

```
USAGE
  $ notion-cli db create PAGE_ID -t <value> [-r] [--columns <value> | -x] [--sort <value>] [--filter <value>]
    [--csv | --no-truncate] [--no-header] [-j] [--page-size <value>] [--retry] [--timeout <value>] [--no-cache] [-v]
    [--minimal]

ARGUMENTS
  PAGE_ID  Parent page ID or URL where the database will be created

FLAGS
  -j, --json               Output as JSON (recommended for automation)
  -r, --raw                output raw json
  -t, --title=<value>      (required) Title for the database (and initial data source)
  -v, --verbose            [env: NOTION_CLI_VERBOSE] Enable verbose logging to stderr (retry events, cache stats) -
                           never pollutes stdout
  -x, --extended           Show extra columns
      --columns=<value>    Only show provided columns (comma-separated)
      --csv                Output in CSV format
      --filter=<value>     Filter property by substring match
      --minimal            Strip unnecessary metadata (created_by, last_edited_by, object fields, request_id, etc.) -
                           reduces response size by ~40%
      --no-cache           Bypass cache and force fresh API calls
      --no-header          Hide table header from output
      --no-truncate        Do not truncate output to fit screen
      --page-size=<value>  [default: 100] Items per page (1-100, default: 100 for automation)
      --retry              Auto-retry on rate limit (respects Retry-After header)
      --sort=<value>       Property to sort by (prepend with - for descending)
      --timeout=<value>    [default: 30000] Request timeout in milliseconds

DESCRIPTION
  Create a database with an initial data source (table)

ALIASES
  $ notion-cli db c

EXAMPLES
  Create a database with an initial data source

    $ notion-cli db create PAGE_ID -t 'My Database'

  Create a database using page URL

    $ notion-cli db create https://notion.so/PAGE_ID -t 'My Database'

  Create a database with an initial data source and output raw json

    $ notion-cli db create PAGE_ID -t 'My Database' -r

  Create a database with a custom column schema

    $ notion-cli db create PAGE_ID --title 'Tasks' \
        --properties '{"Name":{"title":{}},"Priority":{"number":{}},"Status":{"select":{}}}'

  Create a database from a schema file

    $ notion-cli db create PAGE_ID --title 'Tasks' --properties-file schema.json
```

SCHEMA NOTES

- `--properties` takes a JSON object of Notion property definitions; `--properties-file`
  reads the same JSON from a file. The schema is sent under `initial_data_source.properties`
  per Notion API version 2025-09-03+.
- A default `Name` title column is added automatically unless your schema already
  defines a title-type property.



## `notion-cli db query DATABASE_ID`

Query a database

```
USAGE
  $ notion-cli db query DATABASE_ID [--page-all] [--page-size <n>] [--filter <json> | --file-filter <path>]
    [--sort-property <name>] [--sort-direction asc|desc] [--select <a,b>] [--data-source <id>] [--quiet]
    [--json | --compact-json | --pretty | --raw | --csv | --markdown | -o <format>]

ARGUMENTS
  DATABASE_ID  Database ID or URL

FLAGS
  --page-size <n>            Results per request (max 100). Default 10, or 100 with --page-all
  --page-all                 Fetch every page
  --filter <json>            Filter object in Notion's filter format
  --file-filter <path>       Read the filter from a JSON file
  --sort-property <name>     Property to sort by
  --sort-direction <dir>     asc (default) or desc
  --select <a,b>             Keep only these properties in each result
  --data-source <id>         Query this data source (needed for databases with several)
  --quiet                    Suppress the deprecation notice on stderr

ALIASES
  $ notion-cli db q

EXAMPLES
  $ notion-cli db query DATABASE_ID --json
  $ notion-cli db query DATABASE_ID --page-all --csv
  $ notion-cli db query DATABASE_ID --filter '{"property":"Status","select":{"equals":"Done"}}' --json
  $ notion-cli db query DATABASE_ID --sort-property Name --sort-direction desc
```

PAGINATION

JSON output (`--json`, `--compact-json`, `--pretty`, `--raw`) includes:

| Field | Meaning |
| --- | --- |
| `has_more` | `true` when results remain that were not returned |
| `next_cursor` | Where the next page starts, for `data-source query --start-cursor` |
| `request_status` | Present only when Notion reports the results are incomplete |

One query returns at most 10,000 rows. Past that, `has_more` is `false` but
`request_status.type` is `incomplete`, and a warning is printed to stderr.
Narrow the filter to reach the other rows. Table, CSV and markdown columns do
not include these fields.


## `notion-cli db retrieve DATABASE_ID`

Retrieve a database: its title, parent and data sources. Properties live on the
data sources, so use `db schema` to see them.

```
USAGE
  $ notion-cli db retrieve DATABASE_ID [--json | --compact-json | --pretty | --raw | --csv | --markdown | -o <format>]

ARGUMENTS
  DATABASE_ID  Database ID or URL

ALIASES
  $ notion-cli db r
  $ notion-cli db get

EXAMPLES
  $ notion-cli db retrieve DATABASE_ID --json
  $ notion-cli db retrieve DATABASE_ID --json | jq '.data.data_sources'
```


## `notion-cli db schema DATABASE_ID`

Extract a clean, AI-parseable schema: property names, types, options and
relation targets.

```
USAGE
  $ notion-cli db schema DATABASE_ID|DATA_SOURCE_ID [--properties <a,b>] [--with-examples]
    [--json | --compact-json | --pretty | --raw | --csv | --markdown | -o <format>]

ARGUMENTS
  DATABASE_ID  Database ID or URL; a data source ID works too

FLAGS
  --properties <a,b>   Only include these properties
  --with-examples      Include an example payload for each property

ALIASES
  $ notion-cli db s

EXAMPLES
  $ notion-cli db schema DATABASE_ID --json
  $ notion-cli db schema DATABASE_ID --properties Name,Status --with-examples --json
  $ notion-cli db schema DATABASE_ID --json | jq -r '.data.properties[].name'
```

A database's properties belong to its data sources. For a database ID the CLI
shows the first data source and, if there are more, says so on stderr; pass
another data source's ID to see its schema. `id` and `title` are the
database's (or the data source's, when you passed one).

```json
{
  "id": "<database_id>",
  "title": "Tasks",
  "data_source_id": "<data_source_id>",
  "property_count": 3,
  "properties": [
    { "name": "Name", "type": "title" },
    {
      "name": "Project",
      "type": "relation",
      "relation_type": "dual_property",
      "relation_database_id": "<database_id>",
      "relation_data_source_id": "<data_source_id>"
    },
    {
      "name": "Status",
      "type": "status",
      "options": ["Not started", "In progress", "Done"],
      "groups": ["To-do", "In progress", "Complete"]
    }
  ]
}
```

`data_source_id` appears in JSON output only. `property_count` counts every
property, even when `--properties` hides some.


## `notion-cli db update DATABASE_ID`

Update a data source (table) title and properties

```
USAGE
  $ notion-cli db update DATABASE_ID -t <value> [-r] [--columns <value> | -x] [--sort <value>] [--filter
    <value>] [--csv | --no-truncate] [--no-header] [-j] [--page-size <value>] [--retry] [--timeout <value>] [--no-cache]
    [-v] [--minimal]

ARGUMENTS
  DATABASE_ID  Data source ID or URL (the ID of the table you want to update)

FLAGS
  -j, --json               Output as JSON (recommended for automation)
  -r, --raw                output raw json
  -t, --title=<value>      (required) New database title
  -v, --verbose            [env: NOTION_CLI_VERBOSE] Enable verbose logging to stderr (retry events, cache stats) -
                           never pollutes stdout
  -x, --extended           Show extra columns
      --columns=<value>    Only show provided columns (comma-separated)
      --csv                Output in CSV format
      --filter=<value>     Filter property by substring match
      --minimal            Strip unnecessary metadata (created_by, last_edited_by, object fields, request_id, etc.) -
                           reduces response size by ~40%
      --no-cache           Bypass cache and force fresh API calls
      --no-header          Hide table header from output
      --no-truncate        Do not truncate output to fit screen
      --page-size=<value>  [default: 100] Items per page (1-100, default: 100 for automation)
      --retry              Auto-retry on rate limit (respects Retry-After header)
      --sort=<value>       Property to sort by (prepend with - for descending)
      --timeout=<value>    [default: 30000] Request timeout in milliseconds

DESCRIPTION
  Update a data source (table) title and properties

ALIASES
  $ notion-cli db u

EXAMPLES
  Update a data source with a specific data_source_id and title

    $ notion-cli db update DATA_SOURCE_ID -t 'My Data Source'

  Update a data source via URL

    $ notion-cli db update https://notion.so/DATABASE_ID -t 'My Data Source'

  Update a data source with a specific data_source_id and output raw json

    $ notion-cli db update DATA_SOURCE_ID -t 'My Table' -r

  Add or modify columns on an existing database

    $ notion-cli db update DATABASE_ID --properties '{"Priority":{"number":{}}}'

  Delete a column by setting its value to null

    $ notion-cli db update DATABASE_ID --properties '{"Priority":null}'

  Target a specific data source on a multi-source database

    $ notion-cli db update DATABASE_ID --data-source DATA_SOURCE_ID --properties-file schema.json
```

SCHEMA NOTES

- `--title` renames the database via `PATCH /databases/{id}`.
- `--properties` / `--properties-file` apply column-schema changes via
  `PATCH /data_sources/{id}`. The primary data source is resolved
  automatically; use `--data-source` to target a specific one on multi-source
  databases. Set a property's value to JSON `null` to delete it.
- `--title` and `--properties` can be combined in one invocation.


