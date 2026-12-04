package io.github.galetaire.ona

/** Public keys as the page shows them: npub1… (bech32, BIP-173). */
object Npub {
    private const val CHARSET = "qpzry9x8gf2tvdw0s3jn54khce6mua7l"
    private val G = intArrayOf(0x3b6a57b2, 0x26508e6d, 0x1ea119fa, 0x3d4233dd, 0x2a1462b3)

    private fun polymod(values: List<Int>): Int {
        var chk = 1
        for (v in values) {
            val b = chk ushr 25
            chk = ((chk and 0x1ffffff) shl 5) xor v
            for (i in 0 until 5) if ((b shr i) and 1 == 1) chk = chk xor G[i]
        }
        return chk
    }

    fun encode(hex: String): String {
        if (!Regex("^[0-9a-f]{64}$").matches(hex)) return hex
        val data = mutableListOf<Int>()
        var acc = 0
        var bits = 0
        for (i in hex.indices step 2) {
            acc = ((acc shl 8) or hex.substring(i, i + 2).toInt(16)) and 0xffff
            bits += 8
            while (bits >= 5) {
                bits -= 5
                data += (acc shr bits) and 31
            }
        }
        if (bits > 0) data += (acc shl (5 - bits)) and 31
        val hrp = "npub"
        val expand = hrp.map { it.code shr 5 } + 0 + hrp.map { it.code and 31 }
        val mod = polymod(expand + data + List(6) { 0 }) xor 1
        val check = List(6) { (mod shr (5 * (5 - it))) and 31 }
        return hrp + "1" + (data + check).joinToString("") { CHARSET[it].toString() }
    }

    /** npub1abcdef…wxyz */
    fun short(hex: String): String {
        val n = encode(hex)
        return if (n.length > 14) n.take(10) + "…" + n.takeLast(4) else n
    }
}
