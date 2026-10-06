# How Trackerator works

Trackerator is one Go program with two interfaces: the CLI and a local web UI.
Both use the same SQLite database at `~/.trackerator/trackerator.db`. Commands
are dispatched by [`run` in `main.go`](../main.go); `trackerator serve` starts
the HTTP server in [`web.go`](../web.go). [`openStore` in `store.go`](../store.go)
creates the private data directory and opens the database. `make serve` builds
Trackerator, starts Agent Deck's local web UI if necessary, then runs the
Trackerator server; see the [Makefile](../Makefile).

## Data model

The schema is created by [`openStore`](../store.go) with `CREATE TABLE IF NOT
EXISTS`; [`migrateTaskColumns`](../store.go) adds newer columns to older `tasks`
tables. SQLite foreign keys are enabled for Trackerator's connection, a
5-second busy timeout is set, and the pool is limited to one connection. The
database file is created with mode `0600` inside a `0700` directory.

| Table | Columns and constraints | Purpose |
| --- | --- | --- |
| `tasks` | `id INTEGER PRIMARY KEY AUTOINCREMENT`; `parent_id INTEGER` references `tasks(id)`; nonblank `title TEXT NOT NULL`; `status TEXT NOT NULL DEFAULT 'todo'` restricted to `todo`, `started`, `blocked`, `done`; nullable `start_date TEXT`, `completion_date TEXT`; `created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP` | Tasks and arbitrarily nested subtasks. `tasks_parent_id` indexes children by parent. |
| `task_flags` | `task_id INTEGER NOT NULL` references `tasks(id) ON DELETE CASCADE`; `flag TEXT NOT NULL`; primary key `(task_id, flag)` | Zero or more named flags per task. `next` is the first supported flag; the table does not hard-code flag types. |
| `task_urls` | `task_id INTEGER NOT NULL` references `tasks(id) ON DELETE CASCADE`; `url TEXT NOT NULL`; primary key `(task_id, url)` | HTTP(S) links associated with a task. |
| `task_agent_deck` | `task_id INTEGER PRIMARY KEY` references `tasks(id) ON DELETE CASCADE`; `session_title TEXT NOT NULL`; `workspace_path TEXT NOT NULL`; `tool TEXT NOT NULL`; `repo_url TEXT NOT NULL DEFAULT ''` | One remembered Agent Deck session per task. |

The current schema's DDL is:

```sql
CREATE TABLE tasks (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    parent_id INTEGER REFERENCES tasks(id),
    title TEXT NOT NULL CHECK (length(trim(title)) > 0),
    status TEXT NOT NULL DEFAULT 'todo'
        CHECK (status IN ('todo', 'started', 'blocked', 'done')),
    start_date TEXT,
    completion_date TEXT,
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX tasks_parent_id ON tasks(parent_id);

CREATE TABLE task_flags (
    task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    flag TEXT NOT NULL,
    PRIMARY KEY (task_id, flag)
);

CREATE TABLE task_urls (
    task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    url TEXT NOT NULL,
    PRIMARY KEY (task_id, url)
);

CREATE TABLE task_agent_deck (
    task_id INTEGER PRIMARY KEY REFERENCES tasks(id) ON DELETE CASCADE,
    session_title TEXT NOT NULL,
    workspace_path TEXT NOT NULL,
    tool TEXT NOT NULL,
    repo_url TEXT NOT NULL DEFAULT ''
);
```

`tasks` tables created by older versions may differ in their original title
constraint; `migrateTaskColumns` adds missing status and date columns without
rebuilding that table. Treat [`store.go`](../store.go) as the source of truth
for future schema changes.

Dates are stored as `YYYY-MM-DD` strings and compared using the machine's local
date. `created_at` is SQLite's UTC timestamp; browser JavaScript converts it to
the viewer's local timezone. See [`schedule.go`](../schedule.go) and
[`web/ui.js`](../web/ui.js).

The [`task` struct and flag methods](../store.go) load flags independently of
status. `flag add ID next` and `flag remove ID next` set or clear the flag;
`flag list ID` and `show ID` display it. The CLI parser and help live in
[`main.go`](../main.go). The store accepts named flags without a schema change,
though new user-facing types still need CLI and web validation and presentation.

## What appears in lists

The CLI `list` omits `done` tasks unless `-a` is supplied. It calls out
unfinished `next`-flagged tasks, starts due for `todo` tasks, and completion
dates due for any unfinished task before printing the task list. `show` includes
the selected task and its immediate children; `search` matches title text.
See [`printTasksAt` in `main.go`](../main.go) and the date rules in
[`schedule.go`](../schedule.go).

The web home page builds a nested task tree in [`buildWebTree`](../web.go).
Results are ordered by status (`started`, `todo`, `blocked`, `done`) while
preserving parent/child nesting. It surfaces unfinished `next`-flagged tasks
beside due starts and completions in the **Focus now** panel. A completed task
keeps its flag, but is not promoted to that panel until reopened. A search or
hidden completed parent can remain as context for a visible child. Clicking a
task number opens `/tasks/ID`: the selected task and its descendants are shown,
along with its parent chain but not its peers. Expanded subtask sections are
encoded in the `open` query parameter and restored by [`web/ui.js`](../web/ui.js).

## Web requests

[`web.go`](../web.go) registers the routes and renders the templates in
[`web/index.html`](../web/index.html) and [`web/task.html`](../web/task.html).

| Route | Action |
| --- | --- |
| `GET /`, `GET /tasks/{id}` | List/search view or stable task detail view. |
| `POST /tasks` | Create a task or subtask. |
| `POST /tasks/status`, `POST /tasks/schedule`, `POST /tasks/flag`, `POST /tasks/url` | Change status, dates, flags, or links. |
| `POST /tasks/agent-deck` | Create a task workspace and Agent Deck session, then redirect to Agent Deck's web UI. |
| `GET /assets/ui.js` | Browser-side timestamp formatting, form reveals, and subtask URL state. |

The HTTP server binds to `127.0.0.1` only. State-changing forms require a
per-server CSRF token, requests are checked against the expected local Host,
and response headers include a restrictive content security policy. After a
successful POST, handlers redirect back to the list or detail view, preserving
search, completed-task visibility, and expanded-subtask state where applicable.

## Agent Deck handoff

The integration in [`agentdeck.go`](../agentdeck.go) creates
`~/.trackerator/workspaces/task-ID/`. An optional HTTPS or SSH Git URL is cloned
into `repo/`; without one, the session starts in the task workspace, where
repositories can be cloned manually. Trackerator launches a named Shell,
Codex, or Claude Code session and records its association in `task_agent_deck`.
Further clicks open Agent Deck's session list rather than launching duplicates.
There is no verified per-session browser deep link. Trackerator does not delete
workspaces when a task is completed.

## Tests

Run `make test` (or `go test ./...`). [`main_test.go`](../main_test.go) covers
CLI commands, due dates, flags, and schema migration;
[`web_test.go`](../web_test.go) covers nesting, stable links, forms, and
highlights; [`agentdeck_test.go`](../agentdeck_test.go) tests the Agent Deck
handoff with a command runner stub.
