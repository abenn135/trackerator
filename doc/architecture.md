# How Trackerator works

Trackerator is one Go program with two interfaces: the CLI and a local web UI.
Both use the same SQLite database at `~/.trackerator/trackerator.db`. Commands
are dispatched by [`run` in `main.go`](../main.go); `trackerator serve` starts
the HTTP server in [`web.go`](../web.go). [`openStore` in `store.go`](../store.go)
creates the private data directory and opens the database. `make serve` builds
and runs only Trackerator; see the [Makefile](../Makefile).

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
| `task_terminals` | `task_id INTEGER PRIMARY KEY` references `tasks(id) ON DELETE CASCADE`; `agent TEXT NOT NULL` restricted to `codex` or `claude`; nullable `claude_session_id TEXT`; `started INTEGER NOT NULL DEFAULT 0` restricted to `0` or `1` | Saved agent choice and resume information for one tmux session per task. |
| `task_urls` | `task_id INTEGER NOT NULL` references `tasks(id) ON DELETE CASCADE`; `url TEXT NOT NULL`; primary key `(task_id, url)` | HTTP(S) links associated with a task. |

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

CREATE TABLE task_terminals (
    task_id INTEGER PRIMARY KEY REFERENCES tasks(id) ON DELETE CASCADE,
    agent TEXT NOT NULL CHECK (agent IN ('codex', 'claude')),
    claude_session_id TEXT,
    started INTEGER NOT NULL DEFAULT 0 CHECK (started IN (0, 1))
);

CREATE TABLE task_urls (
    task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    url TEXT NOT NULL,
    PRIMARY KEY (task_id, url)
);

```

`tasks` tables created by older versions may differ in their original title
constraint; `migrateTaskColumns` adds missing status and date columns without
rebuilding that table. Treat [`store.go`](../store.go) as the source of truth
for future schema changes. Existing databases may still contain the legacy
`task_agent_deck` table; Trackerator does not use or drop it, so old records
remain intact. New databases do not create that table.

Dates are stored as `YYYY-MM-DD` strings and compared using the machine's local
date. `created_at` is SQLite's UTC timestamp; browser JavaScript converts it to
the viewer's local timezone. See [`schedule.go`](../schedule.go) and
[`web/ui.js`](../web/ui.js).

The [`task` struct and flag methods](../store.go) load flags independently of
status. `flag add ID next` and `flag remove ID next` set or clear the flag;
`flag list ID` and `show ID` display it. The CLI parser and help live in
[`main.go`](../main.go). The store accepts named flags without a schema change,
though new user-facing types still need CLI and web validation and presentation.
Setting a task's status to `done` clears its `next` flag in the same transaction.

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
beside due starts and completions in the **Focus now** panel. Completing a task
clears its `next` flag. A search or
hidden completed parent can remain as context for a visible child. Clicking a
task number opens `/tasks/ID`: the selected task and its descendants are shown,
along with its parent chain but not its peers. Each task renders as a compact
disclosure row with status and workspace actions alongside it. Expanding the
row reveals task details, forms, and nested subtasks. Expanded task IDs are
encoded in the `open` query parameter and restored by [`web/ui.js`](../web/ui.js).

## Web requests

[`web.go`](../web.go) registers the routes and renders the templates in
[`web/index.html`](../web/index.html) and [`web/task.html`](../web/task.html).

| Route | Action |
| --- | --- |
| `GET /`, `GET /tasks/{id}` | List/search view or stable task detail view. |
| `POST /tasks` | Create a task or subtask. |
| `POST /tasks/status`, `POST /tasks/schedule`, `POST /tasks/flag`, `POST /tasks/url` | Change status, dates, flags, or links. |
| `POST /tasks/workspace` | Create or refresh a task workspace, then redirect to the task detail page. |
| `GET /preferences` | Preferences view, which holds the agent choice for new terminals. |
| `POST /preferences` | Save the browser's preferred agent in a cookie, then redirect to the preferences view. |
| `POST /tasks/terminal/open` | Create or reattach the task's tmux session, start ttyd if needed, and redirect the new browser tab to the terminal. |
| `GET /tasks/{id}/terminal/` and child paths | Proxy the terminal page and WebSocket to ttyd over a Unix socket. |
| `GET /assets/ui.js` | Browser-side task updates, timestamp formatting, form reveals, and expanded-task URL state. |

The HTTP server binds to `127.0.0.1` only. State-changing forms require a
per-server CSRF token, requests are checked against the expected local Host,
and response headers include a restrictive content security policy. Terminal
responses use ttyd's own page assets and block framing from other sites. After a
successful POST, handlers redirect back to the list or detail view, preserving
search, completed-task visibility, and expanded-subtask state where applicable.
For task status, flag, schedule, and URL forms, [`web/ui.js`](../web/ui.js)
submits the form in the background and replaces the rendered task view. It
preserves expanded controls and anchors the scroll position to the changed task
or a nearby surviving task. Form submission still works without JavaScript.

## Task workspaces

[`workspace.go`](../workspace.go) creates `~/tasks/ID/` on demand through
`trackerator workspace ID` or the web button. It writes a fixed `AGENTS.md`
working protocol only if the file is absent, then creates `agents/`,
`messages/`, and `repos/`. The generated `TASK.md` contains the selected task,
its parent chain, all descendants, status, flags, dates, and associated URLs.
It is atomically replaced on refresh; no other workspace file is overwritten.
Task titles and URLs are quoted as data in the snapshot, not interpolated into
`AGENTS.md`. Trackerator's database remains authoritative for task state.

Agent checkpoints belong in `agents/<name>/STATE.md`; handoffs can be separate
files in `messages/`. Repositories or worktrees can be placed in `repos/`
manually. Trackerator does not yet clone repos or implement a message queue.
Starting inside a nested repo may not load the
workspace-root `AGENTS.md` automatically, so an agent should explicitly read
the task workspace context when starting there. Existing Agent Deck workspaces
under `~/.trackerator/workspaces/` are neither migrated nor deleted.

## Workspace terminals

[`terminal.go`](../terminal.go) maps each task ID to `trackerator-ID`, a named
tmux session on Trackerator's own tmux server (`tmux -L trackerator`).
Trackerator runs its tmux commands from `/`, so a server they start always has
a working directory that exists. This matters because tmux 3.8 starts a new
pane in the server's working directory, ignoring `-c`, if that directory has
been deleted. A server shared with the user's own shells could have been
started in a task workspace that was later removed.
The **Agent for new terminals** setting on the preferences view
in [`web/index.html`](../web/index.html) saves `codex` or `claude` in an HTTP-only,
same-site browser cookie; Codex is the default. **Open workspace terminal** in
[`web/task.html`](../web/task.html) submits a CSRF-protected form in a new tab.
The first open copies the browser preference to `task_terminals` and creates
the session in `~/tasks/ID/`. Later opens use the task's saved agent, even if
the browser preference changes. tmux starts with an agent pane above an idle
shell pane. If the session still exists, the button only reattaches. If it has
disappeared, Trackerator recreates the panes
and uses `codex resume --last` or `claude --resume SESSION_ID`. The Codex
command searches sessions from the task workspace directory, so each workspace
should have one Codex conversation. Claude gets a UUID at first launch and a
`CLAUDE.md` file that directs it to the workspace's existing instructions.
Claude saves nothing if it exits before the first message, so Trackerator
resumes a Claude session only if its transcript,
`projects/*/SESSION_ID.jsonl` under `$CLAUDE_CONFIG_DIR` or `~/.claude`,
exists. Otherwise it starts the session again with `--session-id`. Codex is
resumed whenever the task's terminal has been opened before.

ttyd serves the terminal on a Unix socket under `~/.trackerator/terminals/`;
Trackerator proxies its page and WebSocket on the main local HTTP server. The
socket directory is private, the WebSocket checks its Origin, and the terminal
page cannot be framed. Trackerator stops ttyd processes it started when the
web server exits normally. A browser disconnect does not stop tmux. tmux and
the lower shell's processes do not survive a computer reboot; only the saved
agent session and workspace files do. Terminal output is not used as a durable
handoff record.

## Tests

Run `make test` (or `go test ./...`). [`main_test.go`](../main_test.go) covers
CLI commands, due dates, flags, and schema migration;
[`web_test.go`](../web_test.go) covers nesting, stable links, forms, and
highlights; [`workspace_test.go`](../workspace_test.go) covers workspace
creation, refresh, and preservation of agent-written files.

## IDE plugin

The JetBrains plugin in [`intellij/`](../intellij/README.md) is a separate
Gradle project. It reads workspaces from the file system rather than from
SQLite: it lists `~/tasks/ID/` directories, parses the first task line of each
`TASK.md` snapshot, and lists the directories in `repos/`. A change to the
`TASK.md` task line format or to the workspace layout in
[`workspace.go`](../workspace.go) therefore needs a matching change in the
plugin's `Workspaces.kt`. The plugin's Unix socket, `~/.trackerator/ide/NAME.sock`,
lives beside the database directory but is not used by the Go program. The
`AGENTS.md` template in `workspace.go` tells agents to open repos with the
plugin's `trackerator-ide` script, which must be on the agent's `PATH`.

`make install` installs all three pieces. It copies `bin/trackerator` and
`intellij/bin/trackerator-ide` into `~/bin`, and runs
[`intellij/install-plugin.sh`](../intellij/install-plugin.sh), which builds
the plugin and unpacks it into each IDE's plugins directory. The script finds
that directory from the `dataDirectoryName` in the IDE's `product-info.json`.
