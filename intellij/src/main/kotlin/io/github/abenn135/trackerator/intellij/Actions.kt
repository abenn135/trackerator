package io.github.abenn135.trackerator.intellij

import com.intellij.icons.AllIcons
import com.intellij.ide.actions.RevealFileAction
import com.intellij.notification.NotificationGroupManager
import com.intellij.notification.NotificationType
import com.intellij.openapi.actionSystem.ActionGroup
import com.intellij.openapi.actionSystem.ActionUpdateThread
import com.intellij.openapi.actionSystem.AnActionEvent
import com.intellij.openapi.actionSystem.DefaultActionGroup
import com.intellij.openapi.components.service
import com.intellij.openapi.fileEditor.OpenFileDescriptor
import com.intellij.openapi.project.DumbAware
import com.intellij.openapi.project.DumbAwareAction
import com.intellij.openapi.project.DumbAwareToggleAction
import com.intellij.openapi.project.Project
import com.intellij.openapi.ui.popup.JBPopup
import com.intellij.openapi.ui.popup.JBPopupFactory
import com.intellij.openapi.vfs.LocalFileSystem
import com.intellij.openapi.wm.impl.ExpandableComboAction
import java.io.IOException
import java.nio.file.Path

/**
 * The main toolbar widget. It shows the window's selected task. Its popup lists the task's repos, which open in their
 * own windows, and lets the user switch to another task.
 */
class TaskWidgetAction : ExpandableComboAction(), DumbAware {

    override fun getActionUpdateThread() = ActionUpdateThread.BGT

    override fun update(e: AnActionEvent) {
        val project = e.project
        if (project == null) {
            e.presentation.isEnabledAndVisible = false
            return
        }
        val workspace = project.service<TaskSelection>().current()
        e.presentation.isEnabledAndVisible = true
        if (workspace == null) {
            e.presentation.text = "Trackerator"
            e.presentation.description = "Choose a Trackerator task"
        } else {
            e.presentation.text = shorten("#${workspace.id} ${workspace.title.orEmpty()}".trim(), 36)
            e.presentation.description = taskLabel(workspace, Int.MAX_VALUE)
        }
    }

    override fun createPopup(event: AnActionEvent): JBPopup? {
        val project = event.project ?: return null
        return JBPopupFactory.getInstance().createActionGroupPopup(
            null,
            taskPopupActions(project),
            event.dataContext,
            JBPopupFactory.ActionSelectionAid.SPEEDSEARCH,
            false,
        )
    }
}

/**
 * Shows every repo in every workspace in one searchable list, grouped by task. Unlike [TaskWidgetAction], it works
 * without an open project, for example from the welcome screen.
 */
class OpenWorkspaceRepoAction : DumbAwareAction() {

    override fun getActionUpdateThread() = ActionUpdateThread.BGT

    override fun actionPerformed(e: AnActionEvent) {
        val workspaces = Workspaces.default()
        val group = DefaultActionGroup()
        for (workspace in workspaces.list()) {
            val repos = workspaces.repos(workspace)
            if (repos.isEmpty()) continue
            group.addSeparator(taskLabel(workspace, 60))
            repos.forEach { group.add(OpenRepoAction(it, e.project)) }
        }
        if (group.childrenCount == 0) {
            NotificationGroupManager.getInstance()
                .getNotificationGroup(RepoOpener.NOTIFICATION_GROUP)
                .createNotification("No repos found in ${workspaces.root}/*/repos", NotificationType.INFORMATION)
                .notify(e.project)
            return
        }
        JBPopupFactory.getInstance()
            .createActionGroupPopup(
                "Open Trackerator Repo",
                group,
                e.dataContext,
                JBPopupFactory.ActionSelectionAid.SPEEDSEARCH,
                false,
            )
            .showInBestPositionFor(e.dataContext)
    }
}

/** Builds the actions in [TaskWidgetAction]'s popup, rereading the selected workspace and its repos from disk. */
private fun taskPopupActions(project: Project): ActionGroup {
    val selection = project.service<TaskSelection>()
    val workspaces = Workspaces.default()
    val selected = selection.refresh()
    val group = DefaultActionGroup()
    if (selected != null) {
        group.addSeparator(taskLabel(selected, 60))
        val repos = workspaces.repos(selected)
        if (repos.isEmpty()) group.add(PlaceholderAction("No repos in ${selected.reposDir}"))
        repos.forEach { group.add(OpenRepoAction(it, project)) }
        group.addSeparator()
        group.add(OpenTaskFileAction(selected))
        group.add(RevealWorkspaceAction(selected))
    }
    val switch = DefaultActionGroup.createPopupGroup { "Switch Task" }
    val all = workspaces.list()
    if (all.isEmpty()) switch.add(PlaceholderAction("No workspaces in ${workspaces.root}"))
    all.forEach { switch.add(SelectTaskAction(selection, it, it.id == selected?.id)) }
    group.add(switch)
    return group
}

/** Opens [repo] in its own window. The repo that [project] already shows is marked with a check. */
private class OpenRepoAction(private val repo: Repo, project: Project?) :
    DumbAwareAction(
        repo.name + (repo.head?.let { "  ($it)" } ?: ""),
        repo.dir.toString(),
        if (project?.basePath?.let { samePath(Path.of(it), repo.dir) } == true) AllIcons.Actions.Checked else null,
    ) {

    override fun getActionUpdateThread() = ActionUpdateThread.BGT

    override fun actionPerformed(e: AnActionEvent) {
        service<RepoOpener>().open(repo.dir)
    }
}

/** Makes [workspace] the selected task of the window that [selection] belongs to. */
private class SelectTaskAction(
    private val selection: TaskSelection,
    private val workspace: Workspace,
    private val selected: Boolean,
) : DumbAwareToggleAction(taskLabel(workspace, 70)) {

    override fun getActionUpdateThread() = ActionUpdateThread.BGT

    override fun isSelected(e: AnActionEvent) = selected

    override fun setSelected(e: AnActionEvent, state: Boolean) {
        selection.select(workspace)
    }
}

/** Opens [workspace]'s TASK.md snapshot in the editor. */
private class OpenTaskFileAction(private val workspace: Workspace) :
    DumbAwareAction("Open TASK.md", workspace.taskFile.toString(), AllIcons.FileTypes.Text) {

    override fun getActionUpdateThread() = ActionUpdateThread.BGT

    override fun update(e: AnActionEvent) {
        e.presentation.isEnabled = e.project != null
    }

    override fun actionPerformed(e: AnActionEvent) {
        val project = e.project ?: return
        val file = LocalFileSystem.getInstance().refreshAndFindFileByNioFile(workspace.taskFile) ?: return
        OpenFileDescriptor(project, file).navigate(true)
    }
}

/** Shows [workspace]'s directory in the system file manager. */
private class RevealWorkspaceAction(private val workspace: Workspace) :
    DumbAwareAction("Show Workspace in ${RevealFileAction.getFileManagerName()}", workspace.dir.toString(), null) {

    override fun getActionUpdateThread() = ActionUpdateThread.BGT

    override fun actionPerformed(e: AnActionEvent) {
        RevealFileAction.openDirectory(workspace.dir)
    }
}

/** A disabled popup item that explains why a list is empty. */
private class PlaceholderAction(text: String) : DumbAwareAction(text) {

    override fun getActionUpdateThread() = ActionUpdateThread.BGT

    override fun update(e: AnActionEvent) {
        e.presentation.isEnabled = false
    }

    override fun actionPerformed(e: AnActionEvent) {}
}

/** Returns a label such as `#69 [started] Build the plugin`, shortened to at most [maxLength] characters. */
private fun taskLabel(workspace: Workspace, maxLength: Int): String {
    val status = workspace.status?.let { " [$it]" } ?: ""
    return shorten("#${workspace.id}$status ${workspace.title.orEmpty()}".trim(), maxLength)
}

private fun shorten(text: String, maxLength: Int): String =
    if (text.length <= maxLength) text else text.take(maxLength - 1).trimEnd() + "…"

private fun samePath(a: Path, b: Path): Boolean = try {
    a.toRealPath() == b.toRealPath()
} catch (e: IOException) {
    a.normalize() == b.normalize()
}
