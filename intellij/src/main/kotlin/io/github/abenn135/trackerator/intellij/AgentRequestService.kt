package io.github.abenn135.trackerator.intellij

import com.intellij.ide.AppLifecycleListener
import com.intellij.openapi.Disposable
import com.intellij.openapi.application.ApplicationManager
import com.intellij.openapi.application.ApplicationNamesInfo
import com.intellij.openapi.components.Service
import com.intellij.openapi.components.service
import com.intellij.openapi.diagnostic.logger
import com.intellij.openapi.project.Project
import com.intellij.openapi.startup.ProjectActivity
import java.io.IOException
import java.nio.file.Path

/**
 * Listens for [AgentProtocol] requests on `~/.trackerator/ide/NAME.sock`, where NAME is the IDE's launcher script
 * name, such as `goland` or `idea`. The server runs from the first [ensureStarted] call until the IDE exits or the
 * plugin is unloaded.
 */
@Service(Service.Level.APP)
class AgentRequestService : Disposable {

    private var server: LineServer? = null
    private var startAttempted = false

    /** Starts the server unless it has already been started, has failed to start, or the IDE is headless. */
    @Synchronized
    fun ensureStarted() {
        if (startAttempted) return
        startAttempted = true
        val application = ApplicationManager.getApplication()
        if (application.isUnitTestMode || application.isHeadlessEnvironment) return

        val socket = socketPath()
        val protocol = AgentProtocol(Workspaces.default()) { service<RepoOpener>().open(it) }
        val candidate = LineServer(socket, protocol::handle)
        try {
            candidate.start()
            server = candidate
            LOG.info("Listening for Trackerator requests on $socket")
        } catch (e: IOException) {
            LOG.warn("Couldn't listen for Trackerator requests on $socket", e)
        }
    }

    @Synchronized
    override fun dispose() {
        startAttempted = true
        server?.close()
        server = null
    }

    companion object {
        private val LOG = logger<AgentRequestService>()

        fun socketPath(): Path = Path.of(
            System.getProperty("user.home"),
            ".trackerator",
            "ide",
            ApplicationNamesInfo.getInstance().scriptName + ".sock",
        )
    }
}

/** Starts [AgentRequestService] when the IDE starts. */
class AgentRequestAppListener : AppLifecycleListener {
    override fun appStarted() {
        service<AgentRequestService>().ensureStarted()
    }
}

/**
 * Starts [AgentRequestService] when a project opens. This covers a plugin that was installed or updated without
 * restarting the IDE, in which case [AgentRequestAppListener] never runs.
 */
class AgentRequestProjectActivity : ProjectActivity {
    override suspend fun execute(project: Project) {
        service<AgentRequestService>().ensureStarted()
    }
}
