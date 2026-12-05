package io.github.galetaire.ona

import android.Manifest
import android.annotation.SuppressLint
import android.app.Activity
import android.app.AlertDialog
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.Color
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.view.Gravity
import android.view.View
import android.view.Window
import android.view.WindowInsets
import android.view.WindowInsetsController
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
        }
        cover = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            gravity = Gravity.CENTER
            setBackgroundColor(navy)
            addView(ImageView(this@MainActivity).apply { setImageResource(R.drawable.ic_launcher_foreground) },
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

    override fun onResume() {
        super.onResume()
        SignerApp.activity = this
    }

    override fun onPause() {
        if (SignerApp.activity === this) SignerApp.activity = null
        super.onPause()
    }

    @Deprecated("Files picked for an attachment, and the signer app's answers")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        if (requestCode == SignerApp.REQUEST) {
            SignerApp.onResult(resultCode, data)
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
        private const val BACK_JS = """(function(){
            var c = document.getElementById('compose');
            if (c && !c.hidden) { document.getElementById('compose-close').click(); return 'y'; }
            if (typeof V !== 'undefined' && V.thread) { closeThread(); return 'y'; }
            return 'n';
        })()"""
    }
}
