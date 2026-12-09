package io.github.abenn135.trackerator.intellij

import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import java.io.IOException
import java.net.StandardProtocolFamily
import java.net.UnixDomainSocketAddress
import java.nio.ByteBuffer
import java.nio.channels.ServerSocketChannel
import java.nio.channels.SocketChannel
import java.nio.file.Files
import java.nio.file.Path
import java.nio.file.attribute.PosixFilePermissions
import java.util.concurrent.CopyOnWriteArrayList
import kotlin.io.path.createDirectories
import kotlin.io.path.exists
import kotlin.io.path.writeText
import kotlin.text.Charsets.UTF_8

class AgentServerTest {

    private lateinit var temp: Path
    private lateinit var socket: Path
    private lateinit var repo: Path
    private val opened = CopyOnWriteArrayList<Path>()
    private lateinit var protocol: AgentProtocol

    @Before
    fun setUp() {
        // Unix socket paths are limited to about 100 bytes, so keep this one short.
        temp = Files.createTempDirectory("ts")
        socket = temp.resolve("ide/goland.sock")
        repo = temp.resolve("tasks/7/repos/app").createDirectories()
        protocol = AgentProtocol(Workspaces(temp.resolve("tasks"))) { opened.add(it) }
    }

    @After
    fun tearDown() {
        temp.toFile().deleteRecursively()
    }

    @Test
    fun protocolAnswersPing() {
        assertEquals("ok", protocol.handle("ping"))
    }

    @Test
    fun protocolOpensRepos() {
        assertEquals("ok opening ${repo.toRealPath()}", protocol.handle("open $repo\r\n"))
        assertEquals(listOf(repo.toRealPath()), opened)
    }

    @Test
    fun protocolRejectsBadRequests() {
        val outside = temp.resolve("outside").createDirectories()
        for (request in listOf("", "open", "open relative", "open $outside", "open /no\u0000such", "close $repo")) {
            val reply = protocol.handle(request)
            assertTrue("$request: $reply", reply.startsWith("error "))
        }
        assertEquals(emptyList<Path>(), opened)
    }

    @Test
    fun serverAnswersOneRequestPerConnection() {
        LineServer(socket, protocol::handle).use { server ->
            server.start()

            assertEquals("ok", send("ping\n"))
            assertEquals("ok opening ${repo.toRealPath()}", send("open $repo\n"))
            assertEquals("ok", send("ping"))
            assertTrue(send("open ${temp.resolve("tasks/7")}\n").startsWith("error "))
            assertEquals(listOf(repo.toRealPath()), opened)
        }
        assertFalse(socket.exists())
    }

    @Test
    fun serverRestrictsPermissions() {
        LineServer(socket, protocol::handle).use { server ->
            server.start()

            assertEquals("rwx------", PosixFilePermissions.toString(Files.getPosixFilePermissions(socket.parent)))
            assertEquals("rw-------", PosixFilePermissions.toString(Files.getPosixFilePermissions(socket)))
        }
    }

    @Test
    fun serverReportsHandlerFailuresAndOversizedRequests() {
        LineServer(socket) { throw IllegalStateException("boom") }.use { server ->
            server.start()

            assertEquals("error boom", send("ping\n"))
            assertEquals("error boom", send("x".repeat(LineServer.MAX_REQUEST_BYTES) + "\n"))
            assertEquals(
                "error request is empty or longer than ${LineServer.MAX_REQUEST_BYTES} bytes",
                send("x".repeat(LineServer.MAX_REQUEST_BYTES + 1)),
            )
            assertEquals(
                "error request is empty or longer than ${LineServer.MAX_REQUEST_BYTES} bytes",
                send(""),
            )
        }
    }

    @Test
    fun serverReplacesAStaleSocket() {
        socket.parent.createDirectories()
        socket.writeText("stale")

        LineServer(socket, protocol::handle).use { server ->
            server.start()
            assertEquals("ok", send("ping\n"))
        }
    }

    @Test
    fun serverRefusesASocketThatIsInUse() {
        socket.parent.createDirectories()
        ServerSocketChannel.open(StandardProtocolFamily.UNIX).use { other ->
            other.bind(UnixDomainSocketAddress.of(socket))

            val server = LineServer(socket, protocol::handle)
            assertThrows(IOException::class.java) { server.start() }
            server.close()
            assertTrue(socket.exists())
        }
    }

    /** Sends [request] and returns the server's reply line without its newline. */
    private fun send(request: String): String =
        SocketChannel.open(UnixDomainSocketAddress.of(socket)).use { channel ->
            val out = ByteBuffer.wrap(request.toByteArray(UTF_8))
            while (out.hasRemaining()) channel.write(out)
            channel.shutdownOutput()
            val reply = StringBuilder()
            val buffer = ByteBuffer.allocate(4096)
            while (channel.read(buffer) >= 0) {
                buffer.flip()
                reply.append(UTF_8.decode(buffer))
                buffer.clear()
            }
            assertTrue("reply must end with a newline: $reply", reply.endsWith("\n"))
            reply.removeSuffix("\n").toString()
        }
}
