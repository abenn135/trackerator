package io.github.abenn135.trackerator.intellij

import java.io.IOException
import java.net.StandardProtocolFamily
import java.net.UnixDomainSocketAddress
import java.nio.ByteBuffer
import java.nio.channels.ServerSocketChannel
import java.nio.channels.SocketChannel
import java.nio.file.Files
import java.nio.file.LinkOption
import java.nio.file.Path
import java.nio.file.attribute.PosixFilePermissions
import kotlin.text.Charsets.UTF_8

/**
 * Serves one-line requests on the Unix domain socket [socket]. A client sends one request line, terminated by a
 * newline or by the end of its output, and receives one reply line from [handler]. Then the server closes the
 * connection.
 *
 * Only the current user can connect. The socket's directory is created with mode 0700, and the socket with mode 0600.
 */
class LineServer(private val socket: Path, private val handler: (String) -> String) : AutoCloseable {

    private var channel: ServerSocketChannel? = null

    /**
     * Binds the socket and starts accepting connections on a background thread. If a socket file is already present
     * but nothing is listening on it, it is replaced. Throws [IOException] if the socket can't be bound, including
     * when another process is listening on it.
     */
    @Synchronized
    fun start() {
        check(channel == null) { "already started" }
        Files.createDirectories(socket.parent, PosixFilePermissions.asFileAttribute(PosixFilePermissions.fromString("rwx------")))
        if (Files.exists(socket, LinkOption.NOFOLLOW_LINKS)) {
            if (isListening(socket)) throw IOException("another process is listening on $socket")
            Files.delete(socket)
        }
        val server = ServerSocketChannel.open(StandardProtocolFamily.UNIX)
        try {
            server.bind(UnixDomainSocketAddress.of(socket))
            Files.setPosixFilePermissions(socket, PosixFilePermissions.fromString("rw-------"))
        } catch (e: IOException) {
            server.close()
            throw e
        }
        channel = server
        Thread.ofPlatform().daemon().name("Trackerator request server").start { accept(server) }
    }

    /** Stops accepting connections and removes the socket file. Connections already accepted are still answered. */
    @Synchronized
    override fun close() {
        val server = channel ?: return
        channel = null
        server.close()
        Files.deleteIfExists(socket)
    }

    private fun accept(server: ServerSocketChannel) {
        while (server.isOpen) {
            val connection = try {
                server.accept()
            } catch (e: IOException) {
                // close() makes accept() throw. Anything else is retried after a pause, while the server is open.
                if (server.isOpen) Thread.sleep(100)
                continue
            }
            Thread.ofVirtual().name("Trackerator request").start { serve(connection) }
        }
    }

    private fun serve(connection: SocketChannel) {
        connection.use {
            try {
                val request = readRequest(it)
                val reply = when (request) {
                    null -> "error request is empty or longer than $MAX_REQUEST_BYTES bytes"
                    else -> try {
                        handler(request)
                    } catch (e: Exception) {
                        "error ${e.message ?: e.javaClass.simpleName}"
                    }
                }
                val bytes = ByteBuffer.wrap((reply.replace('\n', ' ') + "\n").toByteArray(UTF_8))
                while (bytes.hasRemaining()) it.write(bytes)
            } catch (e: IOException) {
                // The client went away; there is no one to reply to.
            }
        }
    }

    companion object {
        const val MAX_REQUEST_BYTES = 64 * 1024

        /**
         * Reads one request: the bytes up to the first newline, or up to the end of input if there is no newline.
         * Returns null if the request is empty or longer than [MAX_REQUEST_BYTES], not counting the newline.
         */
        private fun readRequest(connection: SocketChannel): String? {
            // One extra byte holds the newline after a request of the maximum length, or shows that it is too long.
            val buffer = ByteBuffer.allocate(MAX_REQUEST_BYTES + 1)
            while (buffer.hasRemaining()) {
                val start = buffer.position()
                if (connection.read(buffer) < 0) break
                for (i in start until buffer.position()) {
                    if (buffer.get(i) == '\n'.code.toByte()) {
                        return String(buffer.array(), 0, i, UTF_8).removeSuffix("\r")
                    }
                }
            }
            if (buffer.position() == 0 || !buffer.hasRemaining()) return null
            return String(buffer.array(), 0, buffer.position(), UTF_8)
        }

        private fun isListening(socket: Path): Boolean = try {
            SocketChannel.open(UnixDomainSocketAddress.of(socket)).close()
            true
        } catch (e: IOException) {
            false
        }
    }
}
