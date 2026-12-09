package io.github.abenn135.trackerator.intellij

import java.io.IOException
import java.nio.file.Files
import java.nio.file.Path
import kotlin.io.path.isDirectory
import kotlin.io.path.isRegularFile
import kotlin.io.path.name
import kotlin.io.path.readText

/**
 * A Trackerator task workspace: the directory `~/tasks/ID` that `trackerator workspace ID` creates.
 *
 * [title] and [status] come from the workspace's TASK.md snapshot, so they are only as current as the last
 * `trackerator workspace ID` run. They are null if the snapshot is missing or can't be parsed.
 */
data class Workspace(val id: Long, val dir: Path, val title: String?, val status: String?) {
    val reposDir: Path get() = dir.resolve("repos")
    val taskFile: Path get() = dir.resolve("TASK.md")
}

/**
 * A checkout or worktree directly inside a workspace's repos/ directory. [head] is the checked-out branch, a short
 * commit hash if HEAD is detached, or null if [dir] is not a Git checkout.
 */
data class Repo(val name: String, val dir: Path, val head: String?)

/** Reads the Trackerator workspaces in [root], which is normally `~/tasks`. */
class Workspaces(val root: Path) {

    /** Returns every workspace, ordered by status (started, todo, blocked, done, then unknown) and newest first. */
    fun list(): List<Workspace> {
        val dirs = try {
            Files.newDirectoryStream(root).use { it.toList() }
        } catch (e: IOException) {
            return emptyList()
        }
        return dirs
            .mapNotNull { dir -> dir.name.toTaskId()?.takeIf { dir.isDirectory() }?.let { load(it, dir) } }
            .sortedWith(compareBy<Workspace> { statusRank(it.status) }.thenByDescending { it.id })
    }

    /** Returns the workspace for task [id], or null if it doesn't exist. */
    fun get(id: Long): Workspace? {
        val dir = root.resolve(id.toString())
        return if (dir.isDirectory()) load(id, dir) else null
    }

    /** Returns the repos in [workspace], sorted by name. Hidden directories are skipped. */
    fun repos(workspace: Workspace): List<Repo> {
        val dirs = try {
            Files.newDirectoryStream(workspace.reposDir).use { it.toList() }
        } catch (e: IOException) {
            return emptyList()
        }
        return dirs
            .filter { !it.name.startsWith(".") && it.isDirectory() }
            .sortedBy { it.name }
            .map { Repo(it.name, it, readGitHead(it)) }
    }

    /** Returns the workspace that contains [path], or null if [path] is outside every workspace. */
    fun containing(path: Path): Workspace? {
        val relative = relativeToRoot(path) ?: return null
        val id = relative.getName(0).toString().toTaskId() ?: return null
        return get(id)
    }

    /**
     * Returns the real path of [path] if it is a directory inside some workspace's repos/ directory. Otherwise, throws
     * [IllegalArgumentException] with a message that explains the problem to whoever sent [path].
     *
     * Symbolic links are resolved first, so a link inside repos/ that points elsewhere is rejected.
     */
    fun requireRepoDirectory(path: Path): Path {
        require(path.isAbsolute) { "path must be absolute: $path" }
        val real = try {
            path.toRealPath()
        } catch (e: IOException) {
            throw IllegalArgumentException("no such directory: $path")
        }
        require(real.isDirectory()) { "not a directory: $path" }
        val relative = relativeToRoot(real)
        val insideRepos = relative != null &&
            relative.nameCount >= 3 &&
            relative.getName(0).toString().toTaskId() != null &&
            relative.getName(1).toString() == "repos"
        require(insideRepos) { "not inside a Trackerator workspace's repos directory ($root/ID/repos): $path" }
        return real
    }

    /** Returns [path] relative to [root], comparing real paths where possible, or null if [path] is not below [root]. */
    private fun relativeToRoot(path: Path): Path? {
        val base = realOrNormal(root)
        val target = realOrNormal(path.toAbsolutePath())
        if (target == base || !target.startsWith(base)) return null
        return base.relativize(target)
    }

    private fun load(id: Long, dir: Path): Workspace {
        val summary = try {
            parseTaskSnapshot(dir.resolve("TASK.md").readText())
        } catch (e: IOException) {
            null
        }
        return Workspace(id, dir, summary?.title, summary?.status)
    }

    companion object {
        /** Returns the workspaces in `~/tasks`, or in the directory named by the `trackerator.tasks.root` property. */
        fun default(): Workspaces {
            val root = System.getProperty("trackerator.tasks.root")?.let { Path.of(it) }
                ?: Path.of(System.getProperty("user.home"), "tasks")
            return Workspaces(root)
        }
    }
}

internal data class TaskSummary(val title: String, val status: String)

private val TASK_LINE = Regex("""^- #\d+ \[([a-z]+)] """)

/**
 * Returns the title and status of the task that a TASK.md snapshot describes. Trackerator writes that task first, as
 * a line of the form `- #ID [status] "title"`, with the title quoted by Go's `strconv.Quote`.
 */
internal fun parseTaskSnapshot(text: String): TaskSummary? {
    for (line in text.lineSequence()) {
        val match = TASK_LINE.find(line) ?: continue
        val title = unquoteGoString(line, match.range.last + 1) ?: continue
        return TaskSummary(title, match.groupValues[1])
    }
    return null
}

/**
 * Returns the branch checked out in the Git repo or worktree at [repo], or the first 8 characters of the commit hash if
 * HEAD is detached. Returns null if [repo] is not a Git checkout.
 */
internal fun readGitHead(repo: Path): String? {
    try {
        val dotGit = repo.resolve(".git")
        val gitDir = when {
            dotGit.isDirectory() -> dotGit
            dotGit.isRegularFile() -> {
                // A worktree's .git file contains "gitdir: PATH", where PATH may be relative to the worktree.
                val contents = dotGit.readText().trim()
                if (!contents.startsWith("gitdir:")) return null
                repo.resolve(contents.removePrefix("gitdir:").trim())
            }
            else -> return null
        }
        val head = gitDir.resolve("HEAD").readText().trim()
        return when {
            head.startsWith("ref: refs/heads/") -> head.removePrefix("ref: refs/heads/")
            head.startsWith("ref: ") -> head.removePrefix("ref: ")
            else -> head.take(8)
        }
    } catch (e: IOException) {
        return null
    }
}

private fun String.toTaskId(): Long? =
    if (isNotEmpty() && all { it in '0'..'9' }) toLongOrNull() else null

private fun statusRank(status: String?): Int = when (status) {
    "started" -> 0
    "todo" -> 1
    "blocked" -> 2
    "done" -> 3
    else -> 4
}

private fun realOrNormal(path: Path): Path = try {
    path.toRealPath()
} catch (e: IOException) {
    path.normalize()
}
