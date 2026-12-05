package io.github.galetaire.ona

import android.app.Activity
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.util.Log
import org.json.JSONObject
import java.util.concurrent.CompletableFuture
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit

/**
 * Amber, or any NIP-55 signer app, beside Clau: the key stays in the signer
 * app. onad asks for a signature or a decryption with a line "@nip55 {…}"
 * on its stdout, and the answer goes back as a line on its stdin.
 *
 * First the signer's content provider is asked, which answers in the
 * background for what you told the signer to remember. Otherwise the signer
 * opens for you to approve, if Ona is on the screen: one approval at a time.
 */
object SignerApp {
    const val REQUEST = 3 // MainActivity's request code for the signer

    private const val TAG = "ona-signer"
    // Less than onad's 3 minutes, so it hears why
    private const val APPROVAL_SECONDS = 150L

    /** Ona's screen while it's in front (set by MainActivity) */
    @Volatile var activity: Activity? = null

    private val pool = Executors.newFixedThreadPool(4)
    private val approvals = Any()
    @Volatile private var waiting: CompletableFuture<Pair<Int, Intent?>>? = null

    fun installed(context: Context): Boolean =
        context.packageManager.queryIntentActivities(Intent(Intent.ACTION_VIEW, Uri.parse("nostrsigner:")), 0).isNotEmpty()

    /** Answers one of onad's requests, off the caller's thread. */
    fun handle(context: Context, line: String, answer: (String) -> Unit) {
        pool.execute {
            val req = try { JSONObject(line) } catch (_: Exception) { return@execute }
            val reply = try {
                serve(context, req)
            } catch (e: Exception) {
                Log.w(TAG, "${req.optString("type")}: ${e.message}")
                JSONObject().put("error", e.message ?: "the signer app failed")
            }
            reply.put("id", req.optString("id"))
            answer(reply.toString())
        }
    }

    /** The result of the signer's screen, from MainActivity */
    fun onResult(resultCode: Int, data: Intent?) {
        waiting?.complete(resultCode to data)
    }

    private fun serve(context: Context, req: JSONObject): JSONObject {
        val type = req.getString("type")
        if (!installed(context)) throw Exception("No signer app such as Amber is installed on this phone.")
        if (type != "get_public_key") ask(context, req)?.let { return it }
        synchronized(approvals) {
            // You may have told the signer to remember it while approving the last one
            if (type != "get_public_key") ask(context, req)?.let { return it }
            return approve(req)
        }
    }

    /** The signer's content provider: null if it needs you to approve. */
    private fun ask(context: Context, req: JSONObject): JSONObject? {
        val pkg = req.optString("package").ifEmpty { return null }
        val type = req.getString("type").uppercase()
        val args = arrayOf(req.optString("payload"), req.optString("pubkey"), req.optString("currentUser"))
        val cursor = try {
            // Amber reads the arguments as the projection; others as selectionArgs
            context.contentResolver.query(Uri.parse("content://$pkg.$type"), args, "1", args, null)
        } catch (e: Exception) {
            Log.w(TAG, "$pkg's provider: ${e.message}")
            null
        } ?: return null
        cursor.use {
            if (it.getColumnIndex("rejected") >= 0) return JSONObject().put("rejected", true)
            if (!it.moveToFirst()) return null
            val reply = JSONObject()
            // Older versions of Amber call the result "signature"
            val result = it.getColumnIndex("result").takeIf { i -> i >= 0 } ?: it.getColumnIndex("signature")
            if (result < 0) return null
            reply.put("result", it.getString(result))
            it.getColumnIndex("event").takeIf { i -> i >= 0 }?.let { i -> reply.put("event", it.getString(i)) }
            return reply
        }
    }

    /** Opens the signer for you to approve; waits for its answer. */
    private fun approve(req: JSONObject): JSONObject {
        // Back from approving the last one, Ona is a moment away from the front
        var screen = activity
        val until = System.currentTimeMillis() + 5_000
        while (screen == null && System.currentTimeMillis() < until) {
            Thread.sleep(100)
            screen = activity
        }
        if (screen == null) throw Exception("The signer app needs your approval: open Ona.")

        val intent = Intent(Intent.ACTION_VIEW, Uri.parse("nostrsigner:" + req.optString("payload"))).apply {
            req.optString("package").takeIf { it.isNotEmpty() }?.let { `package` = it }
            putExtra("type", req.getString("type"))
            putExtra("id", req.optString("id"))
            req.optString("currentUser").takeIf { it.isNotEmpty() }?.let { putExtra("current_user", it) }
            req.optString("pubkey").takeIf { it.isNotEmpty() }?.let { putExtra("pubkey", it) }
            req.optString("permissions").takeIf { it.isNotEmpty() }?.let { putExtra("permissions", it) }
        }
        val result = CompletableFuture<Pair<Int, Intent?>>()
        waiting = result
        screen.runOnUiThread {
            try {
                @Suppress("DEPRECATION")
                screen.startActivityForResult(intent, REQUEST)
            } catch (e: Exception) {
                result.completeExceptionally(Exception("The signer app didn't open: ${e.message}"))
            }
        }
        val (code, data) = try {
            result.get(APPROVAL_SECONDS, TimeUnit.SECONDS)
        } catch (e: java.util.concurrent.TimeoutException) {
            throw Exception("No answer from the signer app.")
        } catch (e: java.util.concurrent.ExecutionException) {
            throw e.cause ?: e
        } finally {
            waiting = null
        }
        if (code != Activity.RESULT_OK || data == null) throw Exception("The signer app closed without answering.")
        if (data.getBooleanExtra("rejected", false)) return JSONObject().put("rejected", true)
        return JSONObject()
            .put("result", data.getStringExtra("result") ?: data.getStringExtra("signature") ?: "")
            .put("event", data.getStringExtra("event") ?: "")
            .put("package", data.getStringExtra("package") ?: "")
    }
}
