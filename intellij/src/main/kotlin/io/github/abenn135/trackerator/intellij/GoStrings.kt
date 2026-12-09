package io.github.abenn135.trackerator.intellij

/**
 * Decodes the double-quoted Go string literal that starts at [start] in [text], such as one written by Go's
 * `strconv.Quote`. Text after the closing quote is ignored. Returns null if no well-formed literal starts at [start].
 *
 * A `\x` escape stands for a byte, not a character. Go writes one only for bytes that are not valid UTF-8, so this
 * function decodes `\x00` through `\x7f` as ASCII and anything higher as U+FFFD.
 */
internal fun unquoteGoString(text: String, start: Int = 0): String? {
    if (start >= text.length || text[start] != '"') return null
    val out = StringBuilder()
    var i = start + 1
    while (i < text.length) {
        val c = text[i]
        if (c == '"') return out.toString()
        if (c != '\\') {
            out.append(c)
            i++
            continue
        }
        if (i + 1 >= text.length) return null
        val escape = text[i + 1]
        i += 2
        when (escape) {
            'a' -> out.append('\u0007')
            'b' -> out.append('\b')
            'f' -> out.append('\u000c')
            'n' -> out.append('\n')
            'r' -> out.append('\r')
            't' -> out.append('\t')
            'v' -> out.append('\u000b')
            '\\', '"', '\'' -> out.append(escape)
            'x', 'u', 'U' -> {
                val digits = when (escape) {
                    'x' -> 2
                    'u' -> 4
                    else -> 8
                }
                if (i + digits > text.length) return null
                val value = text.substring(i, i + digits).toIntOrNull(16) ?: return null
                i += digits
                when {
                    escape == 'x' && value > 0x7f -> out.append('�')
                    !Character.isValidCodePoint(value) -> return null
                    else -> out.appendCodePoint(value)
                }
            }
            else -> return null
        }
    }
    return null
}
