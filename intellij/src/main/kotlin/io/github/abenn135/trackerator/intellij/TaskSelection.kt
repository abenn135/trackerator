package io.github.abenn135.trackerator.intellij

import com.intellij.ide.util.PropertiesComponent
import com.intellij.openapi.components.Service
import com.intellij.openapi.project.Project
import java.nio.file.Path

/**
 * The Trackerator task that a project window shows in its toolbar. A task chosen with [select] is remembered for the
 * project. Until one is chosen, or if the chosen workspace disappears, the selection is the workspace that contains
 * the project, if any.
 */
@Service(Service.Level.PROJECT)
class TaskSelection(private val project: Project) {

    /** The most recently read selection. A null holder means the selection hasn't been read from disk yet. */
    private class Snapshot(val workspace: Workspace?)

    @Volatile
    private var snapshot: Snapshot? = null

    /** Returns the selected workspace. It is read from disk only on the first call; use [refresh] to reread it. */
    fun current(): Workspace? = (snapshot ?: Snapshot(read()).also { snapshot = it }).workspace

    /** Rereads the selected workspace from disk and returns it. */
    fun refresh(): Workspace? = read().also { snapshot = Snapshot(it) }

    /** Selects [workspace] and remembers it for this project. */
    fun select(workspace: Workspace) {
        PropertiesComponent.getInstance(project).setValue(SELECTED_TASK_KEY, workspace.id.toString())
        snapshot = Snapshot(workspace)
    }

    private fun read(): Workspace? {
        val workspaces = Workspaces.default()
        val chosen = PropertiesComponent.getInstance(project).getValue(SELECTED_TASK_KEY)?.toLongOrNull()
        return chosen?.let(workspaces::get) ?: project.basePath?.let { workspaces.containing(Path.of(it)) }
    }

    private companion object {
        const val SELECTED_TASK_KEY = "trackerator.selectedTask"
    }
}
