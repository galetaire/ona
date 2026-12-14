package io.github.galetaire.ona

import android.content.Context
import android.net.ConnectivityManager
import android.net.LinkProperties
import android.net.Network
import android.util.Log
import java.io.File
import java.io.IOException
import java.net.HttpURLConnection
import java.net.Inet6Address
import java.net.URL
import java.security.SecureRandom
import java.util.concurrent.CompletableFuture
import java.util.concurrent.TimeUnit
import kotlin.concurrent.thread

/**
 * Runs onad, Ona's engine (Go, in go/), as a child process: the inbox, and
 * Handshake proven on the phone. It ships in the APK as libonad.so, so
 * Android installs it with the native libraries, the one place an app may
 * run its own programs from.
 *
 * It serves the inbox page on the loopback, on a port it picks, to whoever
 * has the token made here. The screen and the background check share one
 * engine: it runs while either uses it.
 */
object Engine {
    /**
     * token is the page's too; nativeToken stays in this app's code, and the
     * engine shows your secret key only to a request carrying it (sent after
     * the phone's unlock, MainActivity).
     */
    class Running(val process: Process, val base: String, val token: String, val nativeToken: String)

    private const val TAG = "onad"
    private val lock = Any()
    private var running: Running? = null
    private var users = 0
    private var networkCallback: ConnectivityManager.NetworkCallback? = null

    /** Starts onad if needed and waits for its page; release it when done. */
    fun acquire(context: Context): Running {
        synchronized(lock) {
            users++
            try {
                running?.takeIf { it.process.isAlive }?.let { return it }
                return start(context.applicationContext).also { running = it }
            } catch (e: Exception) {
                users--
                throw e
            }
        }
    }

    fun release() {
        synchronized(lock) {
            users = maxOf(0, users - 1)
            if (users == 0) stop()
        }
    }

    private fun start(context: Context): Running {
        val program = File(context.applicationInfo.nativeLibraryDir, "libonad.so")
        val data = File(context.filesDir, "ona").apply { mkdirs() }
        val tlds = File(context.filesDir, "icann-tlds.txt")
        context.assets.open("icann-tlds.txt").use { input -> tlds.outputStream().use { input.copyTo(it) } }
        val dns = File(context.filesDir, "dns.txt")
        watchNetwork(context, dns)

        val token = randomHex(32)
        val nativeToken = randomHex(32)
        // stdout carries the address, then a signer app's requests; stderr is the log
        val process = ProcessBuilder(
            program.path,
            "-data", data.path,
            "-tlds", tlds.path,
            "-dns-file", dns.path,
        ).apply {
            // Where Android keeps the trusted CAs, for ICANN relays such as nos.lol
            environment()["SSL_CERT_DIR"] = "/apex/com.android.conscrypt/cacerts:/system/etc/security/cacerts"
        }.start()

        val startup = StringBuilder("{\"token\":\"$token\",\"nativeToken\":\"$nativeToken\",\"cacheKey\":\"${Keys.cacheKey(context).toHex()}\"")
        if (BuildConfig.DEBUG) {
            // Debug builds only: a throwaway key in the app's files, for testing without Clau
            File(context.filesDir, "test-key.txt").takeIf { it.exists() }?.readText()?.trim()?.let {
                startup.append(",\"testKey\":\"$it\"")
            }
        }
        startup.append("}\n")
        process.outputStream.write(startup.toString().toByteArray())
        process.outputStream.flush()

        thread(name = "onad-log", isDaemon = true) {
            try {
                process.errorStream.bufferedReader().forEachLine { Log.i(TAG, it) }
            } catch (_: IOException) {
            }
        }
        // Its first line says where it listens; then come a signer app's requests
        val listening = CompletableFuture<String?>()
        thread(name = "onad-out", isDaemon = true) {
            try {
                process.inputStream.bufferedReader().forEachLine { line ->
                    when {
                        line.startsWith("@listening ") -> listening.complete("http://" + line.removePrefix("@listening ").trim())
                        line.startsWith("@nip55 ") -> SignerApp.handle(context, line.removePrefix("@nip55 ")) { answer(process, it) }
                        else -> Log.i(TAG, line)
                    }
                }
            } catch (_: IOException) {
            }
            listening.complete(null)
        }
        val address = try {
            listening.get(20, TimeUnit.SECONDS)
        } catch (_: Exception) {
            null
        }
        if (address == null) {
            process.destroy()
            throw IOException("Ona's engine didn't start")
        }
        return Running(process, address, token, nativeToken)
    }

    /** A line for onad's stdin: a signer app's answer. */
    private fun answer(process: Process, line: String) {
        synchronized(process) {
            try {
                process.outputStream.write((line + "\n").toByteArray())
                process.outputStream.flush()
            } catch (_: IOException) {
                // onad has stopped
            }
        }
    }

    private fun stop() {
        val r = running ?: return
        running = null
        // Closing stdin tells it to exit; destroy in case it doesn't
        synchronized(r.process) {
            try {
                r.process.outputStream.close()
            } catch (_: IOException) {
            }
        }
        if (!r.process.waitFor(3, TimeUnit.SECONDS)) r.process.destroy()
    }

    /** Keeps dns.txt (read by onad at each lookup) on the network in use. */
    private fun watchNetwork(context: Context, file: File) {
        val cm = context.getSystemService(ConnectivityManager::class.java)
        cm.getLinkProperties(cm.activeNetwork)?.let { file.writeText(dnsList(it)) }
        if (networkCallback != null) return
        val callback = object : ConnectivityManager.NetworkCallback() {
            override fun onLinkPropertiesChanged(network: Network, props: LinkProperties) {
                dnsList(props).takeIf { it.isNotEmpty() }?.let { file.writeText(it) }
            }
        }
        cm.registerDefaultNetworkCallback(callback)
        networkCallback = callback
    }

    private fun dnsList(props: LinkProperties): String = props.dnsServers.mapNotNull { addr ->
        val ip = addr.hostAddress?.substringBefore('%') ?: return@mapNotNull null
        if (addr is Inet6Address) "[$ip]:53" else "$ip:53"
    }.joinToString(",")

    /**
     * Calls the engine's API; returns the status code and the body. native
     * adds the app's own token: only after the phone's unlock.
     */
    fun call(r: Running, method: String, path: String, body: String? = null, timeoutMs: Int = 60_000, native: Boolean = false): Pair<Int, String> {
        val conn = URL(r.base + path).openConnection() as HttpURLConnection
        conn.requestMethod = method
        conn.connectTimeout = 5_000
        conn.readTimeout = timeoutMs
        conn.setRequestProperty("X-Ona-Token", r.token)
        conn.setRequestProperty("X-Ona", "1")
        if (native) conn.setRequestProperty("X-Ona-Native", r.nativeToken)
        if (body != null) {
            conn.doOutput = true
            conn.setRequestProperty("Content-Type", "application/json")
            conn.outputStream.use { it.write(body.toByteArray()) }
        }
        return try {
            val code = conn.responseCode
            val stream = if (code < 400) conn.inputStream else conn.errorStream
            code to (stream?.bufferedReader()?.use { it.readText() } ?: "")
        } finally {
            conn.disconnect()
        }
    }

    /**
     * A file from a message, opened by the engine: its bytes and the type
     * the sender gave, or the engine's error.
     */
    class Fetched(val code: Int, val bytes: ByteArray, val type: String?, val error: String?)

    fun fetchFile(r: Running, id: String): Fetched {
        val conn = URL("${r.base}/api/inbox/files/$id").openConnection() as HttpURLConnection
        conn.connectTimeout = 5_000
        conn.readTimeout = 120_000
        conn.setRequestProperty("X-Ona-Token", r.token)
        conn.setRequestProperty("X-Ona", "1")
        return try {
            val code = conn.responseCode
            if (code == 200) {
                Fetched(code, conn.inputStream.use { it.readBytes() }, conn.getHeaderField("X-File-Type"), null)
            } else {
                val body = conn.errorStream?.bufferedReader()?.use { it.readText() } ?: ""
                val why = try { org.json.JSONObject(body).optString("error") } catch (_: Exception) { "" }
                Fetched(code, ByteArray(0), null, why.ifEmpty { "Error $code" })
            }
        } finally {
            conn.disconnect()
        }
    }

    private fun randomHex(bytes: Int): String = ByteArray(bytes).also { SecureRandom().nextBytes(it) }.toHex()
}

fun ByteArray.toHex(): String = joinToString("") { "%02x".format(it) }
