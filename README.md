# trackerator

This is a tool for tracking workstreams. A workstream could come from any source and be any size or priority; this tool is intended to help track artifacts, sub-tasks, blocked and unblocked work, etc., and provide helpful reminders for long-running work that may fall off radar.

For the data model, request flow, and code map, see
[How Trackerator works](doc/architecture.md).

Over time, the tool will incorporate agent tooling, for example to automatically check the status of code reviews, Jira tickets, deployments, etc.

## CLI

Build with `make` to create `bin/trackerator`, or run commands with `go run .`.
Run `make install` to build and install everything in one step: it copies
`trackerator` and the IDE plugin's `trackerator-ide` script into `~/bin` (or
`make install BINDIR=DIR`), and installs the [IDE plugin](#ide-plugin) into
GoLand and IntelliJ IDEA. Rerun it after pulling changes; the installed copies
don't follow the checkout.
Run `make test` to check the CLI. Run `make serve` to serve Trackerator at
`http://127.0.0.1:8080`; it no longer starts Agent Deck.
Use `make serve PORT=8081` if port 8080 is already in use.
For workspace terminals on macOS, install tmux and ttyd with
`brew install tmux ttyd`, and install either the Codex or Claude Code CLI.

To use the local web interface, run `bin/trackerator serve` and open
`http://127.0.0.1:8080` in your browser. Use `serve -port 8081` to choose
another port. The web interface shares the CLI's SQLite database, so tasks
created in either place appear in both. It can create tasks and subtasks,
change their status, search titles, show completed tasks, and attach multiple
URLs to each task or subtask. Use Add URL to attach a link, or Remove beside a
link to detach it.
Web task lists prioritize started tasks, then todo, blocked, and completed
tasks, while keeping subtasks nested beneath their parents.
Status, next-to-do, date, and URL changes update the task list in place. The
page keeps the affected area in view when a task moves or disappears.
Click a task number for a stable `/tasks/ID` link. That page shows the task
and its full subtask tree; a subtask's page shows its parent chain without
unrelated peers, with links to parent pages when other subtasks are hidden.
Tasks appear as compact rows with status and workspace actions on the right.
Expand a task row to see its subtasks, URLs, dates, and workspace details. A
collapsed title uses a middle ellipsis when space is tight; the full title
wraps when expanded. Add subtask, Schedule dates, and Add URL reveal their
forms separately.
Expanded task rows are reflected in the URL, so reloading or bookmarking the
page preserves them.
Creation timestamps are displayed in the browser's local timezone (with UTC
shown as a fallback when JavaScript is unavailable).
Each task can also have optional scheduled start and completion dates. The UI
highlights tasks ready to start and tasks due for completion at the top of the
page when their dates are today or earlier.
Use **Next** on a task or subtask to add it to the same top summary;
the button changes to **Unnext** while flagged. Next-to-do is a
flag, independent of status and dates. Completing a task clears its next-to-do
flag.

Click **Create workspace** on a task, or run `trackerator workspace ID`, to
create `~/tasks/ID/`. The UI then shows the path; open it in your usual
terminal. The workspace command does not launch an agent. Each
workspace contains `AGENTS.md` (working protocol), a generated `TASK.md`
snapshot with parent and subtask context, and `agents/`, `messages/`, and
`repos/` directories for checkpoints, handoffs, and checkouts. Use **Refresh
workspace** or rerun the CLI command after task changes. Refresh replaces
only `TASK.md`; it preserves `AGENTS.md`, agent notes, messages, and repos.
Clone repos manually under `repos/` for now. For concurrent work in one repo,
use separate branches or worktrees. Trackerator still stores task state in
SQLite, not in workspace files. It does not delete workspaces when tasks are
completed. Older Agent Deck database records and workspaces are left in place
but are no longer used by the UI.

**Open workspace terminal** opens a new browser tab connected to a tmux
session for that task. Set **Agent for new terminals** once on the
**Preferences** page, linked from the page header. Trackerator saves the
preference in a browser cookie, defaulting to Codex.
The first time a task terminal opens, Trackerator saves that choice for the
task, creates or refreshes the workspace, and starts the agent in the upper
pane with an idle shell below it. The lower pane can run a test server or other
commands. Closing the browser tab leaves tmux
and its programs running. Opening the terminal again reattaches to the same
session, even if the browser preference has since changed. After a reboot or a
killed tmux session, opening it creates the panes again and resumes the agent
conversation: Codex uses `codex resume --last` in the task's workspace; Claude
uses the task's saved session ID with `claude --resume`. If Claude never saved
a conversation under that ID (for example, because it exited before the first
message), Trackerator starts a new conversation with that ID instead.
Keep one Codex conversation per task workspace so `--last` selects the intended
one. The lower shell and any processes it ran must be restarted after a reboot.
Task terminals run on Trackerator's own tmux server, separate from your default
one. To attach from a shell, run `tmux -L trackerator attach -t trackerator-ID`.
Agent checkpoints in `agents/` and handoffs in `messages/` remain the durable
record of progress. Claude workspaces also get a `CLAUDE.md` that points the
agent to `AGENTS.md` and `TASK.md`; existing instruction files are preserved.
Trackerator does not bypass either agent's normal permission prompts.

```text
trackerator add "Plan release"
trackerator subtask add 1 "Review changes"
trackerator start 1
trackerator block 2
trackerator complete 2
trackerator done 1
trackerator schedule 1 --start 2026-10-01 --complete 2026-10-05
trackerator schedule 1 --start none
trackerator flag add 1 next
trackerator flag list 1
trackerator flag remove 1 next
trackerator url add 1 https://example.com/review/42
trackerator url add 1 https://example.com/notes
trackerator url list 1
trackerator url remove 1 https://example.com/notes
trackerator workspace 1
trackerator list
trackerator list -a
trackerator show 1
trackerator search "review"
trackerator help add
```

Tasks receive numeric IDs automatically and start with status `todo`. Use
`start`, `block`, or `complete` with a task ID to set its status to `started`,
`blocked`, or `done`. `done` is an alias for `complete`. Each task and subtask
has its own status. `list` shows unfinished tasks and their parent IDs;
`list -a` includes completed tasks.
`show` displays one task and its immediate subtasks, including completed ones.
Search matches text in task titles without regard to letter case, including
completed tasks. `schedule` sets or clears either date on a task or subtask;
dates use `YYYY-MM-DD`, and `none` clears a date. `url add`, `url list`, and
`url remove` manage HTTP(S) links for a task; `show` also displays its links.
`list` calls out tasks still in `todo` whose start date is today or earlier,
and tasks not `done` whose completion date is today or earlier. Dates are
compared in the machine's local
timezone. Data is stored in `~/.trackerator/trackerator.db` and created on the
first task command.
`flag add ID next` marks a task or subtask as next to do; `flag remove` clears
it, and `flag list` shows its flags. The database stores flags as named values
per task so other flag types can be added later. Flagged unfinished tasks are
called out near the top of `list` and the web page.
Run `trackerator help` for the command overview, or `trackerator help COMMAND`
for details about a command (for example, `trackerator help subtask`).

## IDE plugin

[`intellij/`](intellij/README.md) contains a plugin for GoLand and IntelliJ
IDEA. It adds a toolbar widget that opens the repos in a task workspace's
`repos/` directory, and a Unix socket through which agents can ask the IDE to
open a repo (`intellij/bin/trackerator-ide open repos/NAME`). New workspaces'
`AGENTS.md` tells agents to run `trackerator-ide` when the user asks them to
open a repo, so the script must be on your `PATH`; `make install` puts it in
`~/bin`. Workspaces created earlier keep their existing `AGENTS.md`.
