# Trackerator plugin for GoLand and IntelliJ IDEA

This plugin connects JetBrains IDEs to Trackerator task workspaces in
`~/tasks/ID/`. It works in any IDE built on IntelliJ Platform 2026.3 (build
263) or later, including GoLand and IntelliJ IDEA.

## What it does

**Task widget.** The main toolbar shows the window's task, such as
`#69 create goland/intellij plugin…`. Click it to see the repos in that task's
`repos/` directory, along with each repo's branch. Choose a repo to open it in
its own window, or to focus its window if it is already open. The popup can
also open the task's `TASK.md`, show the workspace in Finder, and switch the
window to another task.

A window's task is the workspace that contains the project, such as
`~/tasks/69/` for a project in `~/tasks/69/repos/trackerator/`. A task chosen
with **Switch Task** replaces that default and is remembered for the project.

**Open Trackerator Repo….** This action, in the **File** menu and the project
widget's menu, lists the repos of every task in one searchable popup. It also
works from the welcome screen through **Find Action**.

**Agent requests.** An agent working in a task workspace can ask the IDE to
open a repo:

```sh
trackerator-ide open repos/saas-temporal
```

The script sends the request through a Unix socket that the plugin creates at
`~/.trackerator/ide/NAME.sock`. NAME is the IDE's launcher name: `goland` for
GoLand, or `idea` for IntelliJ IDEA. The script uses GoLand unless
`TRACKERATOR_IDE` names another IDE, for example `TRACKERATOR_IDE=idea`.
`trackerator-ide ping` checks that the IDE is listening.

The plugin opens only directories inside some workspace's `repos/`
directory, after resolving symbolic links. Clone or create the repo there
first. The socket directory has mode 0700 and the socket has mode 0600, so
only your user can connect.

Task titles and statuses come from each workspace's `TASK.md` snapshot. Run
`trackerator workspace ID` to refresh a snapshot after the task changes.

## Protocol

A client connects to the socket, writes one request line, and reads one reply
line. Then the plugin closes the connection.

| Request | Reply |
| --- | --- |
| `ping` | `ok` |
| `open ABSOLUTE_PATH` | `ok opening REAL_PATH`, or `error MESSAGE` |

The reply to `open` is sent as soon as the IDE starts opening the project. If
the IDE asks whether to trust the project, the project opens after you
answer. Any failure after that point appears as an IDE notification.

Without the script, a request looks like this:

```sh
printf 'open %s\n' "$PWD/repos/saas-temporal" | nc -U ~/.trackerator/ide/goland.sock
```

## Build and install

The build uses GoLand's bundled JetBrains Runtime as its JDK, and compiles
against the GoLand installed in `/Applications`. Set `platformLocalPath` in
`gradle.properties` to build against a different IDE, or clear it to download
GoLand `platformVersion`.

```sh
cd intellij
export JAVA_HOME=/Applications/GoLand.app/Contents/jbr/Contents/Home
./gradlew test buildPlugin
```

To build and install the plugin, the CLI, and `trackerator-ide` together, run
`make install` from the repository root. To install only the plugin, run
`install-plugin.sh`. It builds the plugin and unpacks it into the plugins
directory of GoLand and IntelliJ IDEA in `/Applications`, or of the IDEs you
name:

```sh
./install-plugin.sh "/Applications/IntelliJ IDEA.app"
```

An IDE that is running keeps the old plugin until you restart it. To load the
plugin without a restart, open **Settings | Plugins**, click the gear icon,
choose **Install Plugin from Disk…**, and select
`build/distributions/trackerator-intellij-0.1.0.zip`.

`./gradlew runIde` starts a separate sandbox IDE with the plugin installed.

`make install` also copies `bin/trackerator-ide` into `~/bin`. It copies the
script rather than linking to it, so you can delete the checkout afterwards.

## Code map

| File | Purpose |
| --- | --- |
| [`Workspaces.kt`](src/main/kotlin/io/github/abenn135/trackerator/intellij/Workspaces.kt) | Lists workspaces and repos, parses `TASK.md`, and decides which paths agents may open. |
| [`GoStrings.kt`](src/main/kotlin/io/github/abenn135/trackerator/intellij/GoStrings.kt) | Decodes the Go-quoted task titles in `TASK.md`. |
| [`AgentProtocol.kt`](src/main/kotlin/io/github/abenn135/trackerator/intellij/AgentProtocol.kt) | Parses and answers socket requests. |
| [`LineServer.kt`](src/main/kotlin/io/github/abenn135/trackerator/intellij/LineServer.kt) | Serves one-line requests on a Unix socket. |
| [`AgentRequestService.kt`](src/main/kotlin/io/github/abenn135/trackerator/intellij/AgentRequestService.kt) | Starts the socket server when the IDE starts or a project opens, and stops it when the IDE exits. |
| [`RepoOpener.kt`](src/main/kotlin/io/github/abenn135/trackerator/intellij/RepoOpener.kt) | Opens a repo in a new window, or focuses its existing window. |
| [`TaskSelection.kt`](src/main/kotlin/io/github/abenn135/trackerator/intellij/TaskSelection.kt) | Tracks each window's task. |
| [`Actions.kt`](src/main/kotlin/io/github/abenn135/trackerator/intellij/Actions.kt) | The toolbar widget, its popup, and Open Trackerator Repo…. |

`Workspaces`, `AgentProtocol`, and `LineServer` don't depend on the IntelliJ
Platform. Their tests in `src/test` run without starting an IDE.
