package io.github.abenn135.trackerator.intellij

import com.intellij.ide.impl.OpenProjectTask
import com.intellij.ide.impl.ProjectUtil
import com.intellij.notification.NotificationGroupManager
import com.intellij.notification.NotificationType
import com.intellij.openapi.application.EDT
import com.intellij.openapi.components.Service
import com.intellij.openapi.diagnostic.logger
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.nio.file.Path

/** Opens directories as projects. Failures are reported as notifications. */
@Service(Service.Level.APP)
class RepoOpener(private val scope: CoroutineScope) {

    /** Focuses the window for [dir] if it is already open as a project. Otherwise, opens it in a new window. */
    fun open(dir: Path) {
        scope.launch {
            try {
                val existing = withContext(Dispatchers.EDT) { ProjectUtil.findAndFocusExistingProjectForPath(dir) }
                if (existing == null) {
                    ProjectUtil.openOrImportAsync(dir, OpenProjectTask { forceOpenInNewFrame = true })
                }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                LOG.warn("Couldn't open $dir", e)
                NotificationGroupManager.getInstance()
                    .getNotificationGroup(NOTIFICATION_GROUP)
                    .createNotification("Couldn't open $dir", e.message ?: e.toString(), NotificationType.ERROR)
                    .notify(null)
            }
        }
    }

    companion object {
        const val NOTIFICATION_GROUP = "Trackerator"
        private val LOG = logger<RepoOpener>()
    }
}
