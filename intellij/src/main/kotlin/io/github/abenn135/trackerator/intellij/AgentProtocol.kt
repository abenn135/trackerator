package io.github.abenn135.trackerator.intellij

import java.nio.file.Path

/**
 * Handles requests from agents and scripts. Each request is one line:
 *
 * - `ping` replies `ok`.
 * - `open PATH` opens the directory PATH as a project. PATH must be absolute and inside a workspace's repos/ directory.
 *   The reply is sent as soon as the open has started; the project may still be loading.
 *
 * Every reply is one line that begins with `ok` or `error`.
 */
class AgentProtocol(private val workspaces: Workspaces, private val open: (Path) -> Unit) {

    fun handle(request: String): String {
        val line = request.trim()
        val verb = line.substringBefore(' ')
        val argument = line.substringAfter(' ', "")
        return when (verb) {
            "ping" -> "ok"
            "open" -> openRepo(argument)
            else -> "error unknown request \"$verb\"; expected \"open PATH\" or \"ping\""
        }
    }

    private fun openRepo(argument: String): String {
        if (argument.isEmpty()) return "error open needs an absolute path"
        val dir = try {
            // Path.of throws InvalidPathException, a subclass of IllegalArgumentException, for malformed paths.
            workspaces.requireRepoDirectory(Path.of(argument))
        } catch (e: IllegalArgumentException) {
            return "error ${e.message}"
        }
        open(dir)
        return "ok opening $dir"
    }
}
