package io.github.galetaire.ona

import android.Manifest
import android.annotation.SuppressLint
import android.app.Activity
import android.app.AlertDialog
import android.app.KeyguardManager
import android.hardware.biometrics.BiometricManager
import android.hardware.biometrics.BiometricPrompt
import android.content.ClipData
import android.content.ClipDescription
import android.content.ClipboardManager
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.Color
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.CancellationSignal
import android.os.Handler
import android.os.Looper
import android.os.PersistableBundle
import android.view.Gravity
import android.view.View
import android.view.Window
import android.view.WindowInsets
import android.view.WindowInsetsController
import android.view.WindowManager
import android.webkit.JavascriptInterface
import android.webkit.JsPromptResult
import android.webkit.JsResult
import android.webkit.ValueCallback
import android.webkit.WebChromeClient
import android.webkit.WebResourceRequest
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.EditText
import android.widget.FrameLayout
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.TextView
import org.json.JSONObject
import kotlin.concurrent.thread

/**
 * Ona's one screen: the inbox page, served by the engine on the loopback,
 * the same page as on the Umbrel.
 */
class MainActivity : Activity() {
    private lateinit var web: WebView
    private lateinit var cover: LinearLayout
    private lateinit var coverText: TextView
    private var engine: Engine.Running? = null
    private var pendingLink: String? = null
    private var filePicked: ValueCallback<Array<Uri>>? = null
    private val main = Handler(Looper.getMainLooper())
    /** A file from a message, opened and waiting for where to save it */
    private var toSave: Engine.Fetched? = null
    /** A secret key copied from the page, until it's cleared from the clipboard */
    private var copiedSecret: String? = null

    @SuppressLint("SetJavaScriptEnabled")
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        // The day/night theme (the page follows it) without its title bar
        requestWindowFeature(Window.FEATURE_NO_TITLE)
        val navy = getColor(R.color.icon_background)
        val root = FrameLayout(this).apply { setBackgroundColor(navy) }
        web = WebView(this).apply {
            setBackgroundColor(navy)
            settings.javaScriptEnabled = true
            settings.domStorageEnabled = true // the page keeps its theme choice
            settings.allowFileAccess = false
            settings.allowContentAccess = false
            settings.setSupportMultipleWindows(false)
            webViewClient = Client()
            webChromeClient = Chrome()
            addJavascriptInterface(Secret(), "OnaSecret")
            addJavascriptInterface(Files(), "OnaFiles")
        }
        cover = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            gravity = Gravity.CENTER
            setBackgroundColor(navy)
            addView(ImageView(this@MainActivity).apply { setImageResource(R.drawable.ic_logo) },
                LinearLayout.LayoutParams(dp(160), dp(160)))
            coverText = TextView(this@MainActivity).apply {
                setTextColor(Color.parseColor("#E8EEF8"))
                textSize = 16f
                gravity = Gravity.CENTER
                setPadding(dp(32), dp(8), dp(32), 0)
                text = "Starting Ona…"
            }
            addView(coverText)
        }
        root.addView(web, FrameLayout.LayoutParams(-1, -1))
        root.addView(cover, FrameLayout.LayoutParams(-1, -1))
        // Edge to edge: the page sits between the system bars and above the keyboard
        root.setOnApplyWindowInsetsListener { v, insets ->
            if (Build.VERSION.SDK_INT >= 30) {
                val i = insets.getInsets(WindowInsets.Type.systemBars() or WindowInsets.Type.ime())
                v.setPadding(i.left, i.top, i.right, i.bottom)
            } else {
                @Suppress("DEPRECATION")
                v.setPadding(insets.systemWindowInsetLeft, insets.systemWindowInsetTop, insets.systemWindowInsetRight, insets.systemWindowInsetBottom)
            }
            insets
        }
        setContentView(root)
        if (Build.VERSION.SDK_INT >= 30) {
            // Light icons on the navy bars
            window.insetsController?.setSystemBarsAppearance(0,
                WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS or WindowInsetsController.APPEARANCE_LIGHT_NAVIGATION_BARS)
        }

        handle(intent)
        if (Build.VERSION.SDK_INT >= 33 && checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
            requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), 1)
        }
        CheckJob.schedule(this)
        startEngine()
    }

    private fun startEngine() {
        thread(name = "ona-start") {
            try {
                val r = Engine.acquire(this)
                runOnUiThread {
                    if (isDestroyed) {
                        Engine.release()
                        return@runOnUiThread
                    }
                    engine = r
                    web.loadUrl("${r.base}/?t=${r.token}")
                    connectPending()
                }
            } catch (e: Exception) {
                runOnUiThread { coverText.text = "Ona's engine didn't start: ${e.message}" }
            }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        handle(intent)
        connectPending()
    }

    /** A bunker link from Clau, scanned with the camera or tapped */
    private fun handle(intent: Intent?) {
        val data = intent?.data ?: return
        if (data.scheme == "bunker") pendingLink = data.toString()
    }

    private fun connectPending() {
        val r = engine ?: return
        val link = pendingLink ?: return
        pendingLink = null
        thread(name = "ona-connect") {
            val (code, body) = try {
                Engine.call(r, "POST", "/api/inbox/connect", JSONObject().put("link", link).toString())
            } catch (e: Exception) {
                0 to (e.message ?: "")
            }
            runOnUiThread {
                web.reload()
                if (code != 200) {
                    val why = try { JSONObject(body).optString("error") } catch (_: Exception) { body }
                    android.widget.Toast.makeText(this, "Clau: $why", android.widget.Toast.LENGTH_LONG).show()
                }
            }
        }
    }

    @Deprecated("The page decides what back means")
    override fun onBackPressed() {
        val url = web.url ?: ""
        if (url.contains("/setup") && web.canGoBack()) {
            web.goBack()
            return
        }
        // In the inbox: close the message being written, then the conversation
        web.evaluateJavascript(BACK_JS) { handled ->
            if (handled != "\"y\"") moveTaskToBack(true)
        }
    }

    /**
     * What the page asks while it shows your secret key. Only pages from the
     * engine run in this WebView: anything else opens outside (Client).
     */
    private inner class Secret {
        /**
         * Shows your secret key in Settings, after the phone's unlock: the
         * page gets it through onaKeyShown, and never asks the engine itself.
         */
        @JavascriptInterface
        fun reveal() = main.post { revealKey() }

        /** Out of screenshots, screen recordings and the recent apps while it's shown */
        @JavascriptInterface
        fun protect(on: Boolean) = main.post {
            if (on) window.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
            else window.clearFlags(WindowManager.LayoutParams.FLAG_SECURE)
        }

        /** Copied as sensitive, so the clipboard doesn't preview it; cleared a minute later */
        @JavascriptInterface
        fun copy(text: String) = main.post {
            val clipboard = getSystemService(ClipboardManager::class.java) ?: return@post
            val clip = ClipData.newPlainText("Secret key", text)
            clip.description.extras = PersistableBundle().apply {
                putBoolean(if (Build.VERSION.SDK_INT >= 33) ClipDescription.EXTRA_IS_SENSITIVE else "android.content.extra.IS_SENSITIVE", true)
            }
            clipboard.setPrimaryClip(clip)
            copiedSecret = text
            main.postDelayed({ clearSecret() }, 60_000)
        }
    }

    /**
     * Files sent to you: the page hands over a message's file, and it's saved
     * where you choose, with Android's Save dialog (as the Windows app does).
     * A web view ignores the page's own download links.
     */
    private inner class Files {
        @JavascriptInterface
        fun save(id: String, name: String) {
            if (!Regex("^[0-9a-f]{64}$").matches(id)) return
            val r = engine ?: return
            thread(name = "ona-save") {
                val file = try {
                    Engine.fetchFile(r, id)
                } catch (e: Exception) {
                    Engine.Fetched(0, ByteArray(0), null, e.message ?: "Ona's engine didn't answer")
                }
                main.post {
                    if (file.error != null) return@post say("Couldn't open ${name}: ${file.error}")
                    toSave = file
                    val type = file.type?.lowercase()?.takeIf { Regex("^[a-z0-9.+-]+/[a-z0-9.+-]+$").matches(it) } ?: "application/octet-stream"
                    val ask = Intent(Intent.ACTION_CREATE_DOCUMENT).apply {
                        addCategory(Intent.CATEGORY_OPENABLE)
                        this.type = type
                        putExtra(Intent.EXTRA_TITLE, fileName(name))
                    }
                    try {
                        @Suppress("DEPRECATION")
                        startActivityForResult(ask, SAVE_FILE)
                    } catch (_: Exception) {
                        toSave = null
                        say("This phone has no app to save files with.")
                    }
                }
            }
        }
    }

    /** Writes the file waiting to be saved where the Save dialog chose. */
    private fun saved(uri: Uri?) {
        val file = toSave ?: return
        toSave = null
        if (uri == null) return
        thread(name = "ona-write") {
            val error = try {
                contentResolver.openOutputStream(uri, "w")?.use { it.write(file.bytes) } ?: throw Exception("Android didn't open it")
                null
            } catch (e: Exception) {
                e.message ?: "unknown error"
            }
            main.post { say(if (error == null) "Saved" else "Couldn't save it: $error") }
        }
    }

    private fun say(text: String) = android.widget.Toast.makeText(this, text, android.widget.Toast.LENGTH_LONG).show()

    /**
     * Asks for the phone's unlock (fingerprint, face, or its PIN, pattern or
     * password), then for the key, with the token only this code holds. A
     * phone with no screen lock can't show it.
     */
    private fun revealKey() {
        val keyguard = getSystemService(KeyguardManager::class.java)
        if (keyguard == null || !keyguard.isDeviceSecure) {
            keyShown(null, "Set a screen lock first (a PIN, pattern or password, in Android's settings): Ona shows your secret key only after you unlock.")
            return
        }
        val prompt = BiometricPrompt.Builder(this)
            .setTitle("Show your secret key")
            .setSubtitle("Anyone who sees it can read your mail and write as you.")
        if (Build.VERSION.SDK_INT >= 30) {
            prompt.setAllowedAuthenticators(BiometricManager.Authenticators.BIOMETRIC_STRONG or BiometricManager.Authenticators.DEVICE_CREDENTIAL)
        } else {
            @Suppress("DEPRECATION")
            prompt.setDeviceCredentialAllowed(true)
        }
        prompt.build().authenticate(CancellationSignal(), mainExecutor, object : BiometricPrompt.AuthenticationCallback() {
            override fun onAuthenticationSucceeded(result: BiometricPrompt.AuthenticationResult) {
                val r = engine ?: return keyShown(null, "Ona's engine isn't running.")
                thread(name = "show-key") {
                    val (nsec, error) = try {
                        val (code, body) = Engine.call(r, "POST", "/api/phone/key/show", native = true)
                        val json = JSONObject(body)
                        if (code == 200) json.optString("nsec") to null else null to json.optString("error", "Ona couldn't show the key.")
                    } catch (e: Exception) {
                        null to "Ona couldn't show the key: ${e.message}"
                    }
                    main.post { keyShown(nsec, error) }
                }
            }

            override fun onAuthenticationError(code: Int, message: CharSequence) {
                // Cancelled: nothing to say
                val cancelled = code == BiometricPrompt.BIOMETRIC_ERROR_USER_CANCELED || code == BiometricPrompt.BIOMETRIC_ERROR_CANCELED
                keyShown(null, if (cancelled) "" else message.toString())
            }
        })
    }

    /** Hands the page the key (kept out of screenshots first), or why not. */
    private fun keyShown(nsec: String?, error: String?) {
        if (!nsec.isNullOrEmpty()) window.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
        web.evaluateJavascript("window.onaKeyShown && onaKeyShown(${JSONObject.quote(nsec ?: "")}, ${JSONObject.quote(error ?: "")})", null)
    }

    /**
     * Clears a secret key copied from Ona, if it's still on the clipboard.
     * Android lets only the app in front read the clipboard, so this runs a
     * minute after copying and whenever Ona comes back.
     */
    private fun clearSecret() {
        val secret = copiedSecret ?: return
        if (!hasWindowFocus()) return
        val clipboard = getSystemService(ClipboardManager::class.java) ?: return
        val clip = clipboard.primaryClip
        if (clip != null && clip.itemCount > 0 && clip.getItemAt(0).text?.toString() == secret) clipboard.clearPrimaryClip()
        copiedSecret = null
    }

    override fun onWindowFocusChanged(hasFocus: Boolean) {
        super.onWindowFocusChanged(hasFocus)
        if (hasFocus) main.postDelayed({ clearSecret() }, 60_000)
    }

    override fun onResume() {
        super.onResume()
        SignerApp.activity = this
    }

    override fun onPause() {
        if (SignerApp.activity === this) SignerApp.activity = null
        super.onPause()
    }

    @Deprecated("Files picked for an attachment or saved, and the signer app's answers")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        if (requestCode == SignerApp.REQUEST) {
            SignerApp.onResult(resultCode, data)
            return
        }
        if (requestCode == SAVE_FILE) {
            saved(if (resultCode == RESULT_OK) data?.data else null)
            return
        }
        if (requestCode == PICK_FILES) {
            val uris = when {
                resultCode != RESULT_OK || data == null -> null
                data.clipData != null -> Array(data.clipData!!.itemCount) { data.clipData!!.getItemAt(it).uri }
                data.data != null -> arrayOf(data.data!!)
                else -> null
            }
            filePicked?.onReceiveValue(uris)
            filePicked = null
            return
        }
        @Suppress("DEPRECATION")
        super.onActivityResult(requestCode, resultCode, data)
    }

    override fun onDestroy() {
        web.destroy()
        if (engine != null) {
            engine = null
            Engine.release()
        }
        super.onDestroy()
    }

    private inner class Client : WebViewClient() {
        override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest): Boolean {
            val url = request.url
            if (url.host == "127.0.0.1") return false
            // Anything else (Clau's approval page, links in mail) opens outside
            try {
                startActivity(Intent(Intent.ACTION_VIEW, url))
            } catch (_: Exception) {
            }
            return true
        }

        override fun onPageFinished(view: WebView, url: String) {
            if (url.startsWith("http://127.0.0.1")) cover.visibility = View.GONE
        }
    }

    private inner class Chrome : WebChromeClient() {
        // The page's alert, confirm and prompt, without Android's "The page at
        // http://127.0.0.1 says:" title
        override fun onJsAlert(view: WebView, url: String, message: String, result: JsResult): Boolean {
            AlertDialog.Builder(this@MainActivity)
                .setMessage(message)
                .setPositiveButton(android.R.string.ok) { _, _ -> result.confirm() }
                .setOnCancelListener { result.cancel() }
                .show()
            return true
        }

        override fun onJsConfirm(view: WebView, url: String, message: String, result: JsResult): Boolean {
            AlertDialog.Builder(this@MainActivity)
                .setMessage(message)
                .setPositiveButton(android.R.string.ok) { _, _ -> result.confirm() }
                .setNegativeButton(android.R.string.cancel) { _, _ -> result.cancel() }
                .setOnCancelListener { result.cancel() }
                .show()
            return true
        }

        override fun onJsPrompt(view: WebView, url: String, message: String, defaultValue: String?, result: JsPromptResult): Boolean {
            val input = EditText(this@MainActivity).apply {
                setText(defaultValue ?: "")
                setSingleLine()
                selectAll()
            }
            val box = FrameLayout(this@MainActivity).apply {
                setPadding(dp(20), dp(8), dp(20), 0)
                addView(input)
            }
            AlertDialog.Builder(this@MainActivity)
                .setMessage(message)
                .setView(box)
                .setPositiveButton(android.R.string.ok) { _, _ -> result.confirm(input.text.toString()) }
                .setNegativeButton(android.R.string.cancel) { _, _ -> result.cancel() }
                .setOnCancelListener { result.cancel() }
                .show()
            return true
        }

        override fun onShowFileChooser(view: WebView, callback: ValueCallback<Array<Uri>>, params: FileChooserParams): Boolean {
            filePicked?.onReceiveValue(null)
            filePicked = callback
            val pick = Intent(Intent.ACTION_GET_CONTENT).apply {
                addCategory(Intent.CATEGORY_OPENABLE)
                type = "*/*"
                putExtra(Intent.EXTRA_ALLOW_MULTIPLE, params.mode == FileChooserParams.MODE_OPEN_MULTIPLE)
            }
            return try {
                @Suppress("DEPRECATION")
                startActivityForResult(Intent.createChooser(pick, "Attach files"), PICK_FILES)
                true
            } catch (_: Exception) {
                filePicked = null
                false
            }
        }
    }

    private fun dp(v: Int) = (v * resources.displayMetrics.density).toInt()

    companion object {
        private const val PICK_FILES = 2
        private const val SAVE_FILE = 4 // 3 is the signer app's (SignerApp.REQUEST)

        /** A sender's name for a file, as a name in a folder: no folders, no control characters */
        fun fileName(name: String): String {
            val base = name.replace('\\', '/').substringAfterLast('/')
                .map { if (it < ' ' || it in "<>:\"|?*") '_' else it }.joinToString("").trim().trimEnd('.', ' ')
            return base.take(200).ifEmpty { "File" }
        }
        private const val BACK_JS = """(function(){
            if (typeof closeDrawer === 'function' && closeDrawer()) return 'y';
            var c = document.getElementById('compose');
            if (c && !c.hidden) { document.getElementById('compose-close').click(); return 'y'; }
            if (typeof V !== 'undefined' && V.thread) { closeThread(); return 'y'; }
            return 'n';
        })()"""
    }
}
