package io.github.abenn135.trackerator.intellij

import com.intellij.openapi.actionSystem.ActionManager
import com.intellij.openapi.actionSystem.DefaultActionGroup
import com.intellij.openapi.actionSystem.impl.SimpleDataContext
import com.intellij.openapi.components.service
import com.intellij.openapi.ui.popup.ListPopup
import com.intellij.testFramework.TestActionEvent
import com.intellij.testFramework.fixtures.BasePlatformTestCase
import java.nio.file.Files
import java.nio.file.Path
import kotlin.io.path.createDirectories
import kotlin.io.path.writeText

/** Checks the plugin against a real, headless IDE: its registrations, the widget, and the widget's popup. */
class PluginRegistrationTest : BasePlatformTestCase() {

    private lateinit var tasks: Path

    override fun setUp() {
        super.setUp()
        tasks = Files.createTempDirectory("tasks")
        System.setProperty("trackerator.tasks.root", tasks.toString())
    }

    override fun tearDown() {
        try {
            System.clearProperty("trackerator.tasks.root")
            tasks.toFile().deleteRecursively()
        } finally {
            super.tearDown()
        }
    }

    fun testActionsAreInTheirGroups() {
        assertTrue(childIds("MainToolbarLeft").contains("Trackerator.TaskWidget"))
        assertTrue(childIds("FileOpenGroup").contains("Trackerator.OpenWorkspaceRepo"))
        assertTrue(childIds("ProjectWidget.Actions").contains("Trackerator.OpenWorkspaceRepo"))
    }

    fun testWidgetShowsThePlaceholderWithoutATask() {
        val event = widgetEvent()
        widget().update(event)

        assertTrue(event.presentation.isEnabledAndVisible)
        assertEquals("Trackerator", event.presentation.text)
    }

    fun testWidgetShowsTheSelectedTaskAndItsRepos() {
        val workspace = tasks.resolve("42").createDirectories()
        workspace.resolve("TASK.md").writeText("# Task #42\n\n- #42 [started] \"Ship the plugin\"\n")
        workspace.resolve("repos/app/.git").createDirectories().resolve("HEAD").writeText("ref: refs/heads/feature\n")
        workspace.resolve("repos/docs").createDirectories()
        tasks.resolve("43").createDirectories()
        project.service<TaskSelection>().select(Workspaces.default().get(42)!!)

        val event = widgetEvent()
        widget().update(event)
        assertEquals("#42 Ship the plugin", event.presentation.text)

        val popup = widget().createPopup(event) as ListPopup
        try {
            val items = popup.listStep.values.map { popup.listStep.getTextFor(it) }
            assertEquals(
                listOf("app  (feature)", "docs", "Open TASK.md", "Show Workspace in ${revealTarget()}", "Switch Task"),
                items,
            )
        } finally {
            popup.cancel()
        }
    }

    private fun widget() = ActionManager.getInstance().getAction("Trackerator.TaskWidget") as TaskWidgetAction

    private fun widgetEvent() = TestActionEvent.createTestEvent(widget(), SimpleDataContext.getProjectContext(project))

    private fun childIds(groupId: String): List<String?> {
        val manager = ActionManager.getInstance()
        val group = manager.getAction(groupId) as DefaultActionGroup
        return group.childActionsOrStubs.map { manager.getId(it) }
    }

    private fun revealTarget() = com.intellij.ide.actions.RevealFileAction.getFileManagerName()
}
