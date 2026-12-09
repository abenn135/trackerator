package io.github.abenn135.trackerator.intellij

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class GoStringsTest {

    @Test
    fun decodesPlainText() {
        assertEquals("Plan release", unquoteGoString("\"Plan release\""))
    }

    @Test
    fun ignoresTextAfterClosingQuote() {
        assertEquals("title", unquoteGoString("- #1 [todo] \"title\" (flags: next)", 12))
    }

    @Test
    fun decodesEscapes() {
        assertEquals("say \"hi\"\\\n\t", unquoteGoString("\"say \\\"hi\\\"\\\\\\n\\t\""))
    }

    @Test
    fun decodesUnicodeEscapes() {
        assertEquals("\u00a0é\uD83D\uDE00", unquoteGoString("\"\\u00a0é\\U0001F600\""))
    }

    @Test
    fun decodesHexEscapes() {
        assertEquals("A\uFFFD", unquoteGoString("\"\\x41\\xff\""))
    }

    @Test
    fun rejectsMalformedLiterals() {
        assertNull(unquoteGoString("no quote"))
        assertNull(unquoteGoString("\"unterminated"))
        assertNull(unquoteGoString("\"bad escape \\q\""))
        assertNull(unquoteGoString("\"short \\u12\""))
        assertNull(unquoteGoString("\"too big \\U00110000\""))
        assertNull(unquoteGoString("\"trailing backslash \\"))
    }
}
