package com.lostb053.argus.browser

import android.annotation.SuppressLint
import android.app.DownloadManager
import android.content.Context
import android.content.Intent
import android.content.MutableContextWrapper
import android.graphics.Bitmap
import android.net.Uri
import android.net.http.SslError
import android.os.Build
import android.os.Environment
import android.view.ViewGroup
import android.webkit.CookieManager
import android.webkit.HttpAuthHandler
import android.webkit.SslErrorHandler
import android.webkit.URLUtil
import android.webkit.ValueCallback
import android.webkit.WebChromeClient
import android.webkit.WebResourceRequest
import android.webkit.WebSettings
import android.webkit.WebStorage
import android.webkit.WebView
import android.webkit.WebViewClient
import android.webkit.WebViewDatabase
import android.widget.Toast
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.core.content.edit
import androidx.core.net.toUri
import com.lostb053.argus.net.agent.Pin
import org.json.JSONArray
import org.json.JSONObject
import java.util.UUID

class WebTab(val id: String = UUID.randomUUID().toString(), initialUrl: String = "", initialTitle: String = "") {
    val url = mutableStateOf(initialUrl)
    val title = mutableStateOf(initialTitle)
    val progress = mutableFloatStateOf(1f)
    val canGoBack = mutableStateOf(false)

    /** Render as a desktop page (wide viewport, desktop user agent), e.g. to get full sidebars in web UIs. */
    val desktop = mutableStateOf(false)
    var webView: WebView? = null
    val isEmpty get() = url.value.isBlank()
}

data class AuthRequest(val host: String, val handler: HttpAuthHandler)

/** A page wants to open [link], which belongs to another app. [site] is the page's. */
data class LeaveRequest(val site: String, val link: Uri)
data class SslRequest(val url: String, val error: String, val handler: SslErrorHandler)

/** Browser tabs; WebViews live for the whole process so pages keep their state between screens. */
@Suppress("ktlint:standard:max-line-length")
private const val DESKTOP_JS = """(function(){var m=document.querySelector('meta[name=viewport]');if(!m){m=document.createElement('meta');m.name='viewport';document.head.appendChild(m);}m.setAttribute('content','width=1280');})();"""

object BrowserTabs {
    /** The fingerprints of the agents that were paired, whose own certificates need no question. */
    @Volatile var agents: Set<String> = emptySet()

    /** Switch a tab between mobile and desktop rendering, then reload it. */
    fun setDesktop(tab: WebTab, on: Boolean) {
        tab.desktop.value = on
        tab.webView?.let { wv ->
            val ua = WebSettings.getDefaultUserAgent(wv.context)
            wv.settings.userAgentString = if (on) ua.replace(Regex("""\([^)]*Android[^)]*\)"""), "(X11; Linux x86_64)").replace(" Mobile", "") else ua
            wv.reload()
        }
    }

    val tabs = mutableStateListOf<WebTab>()
    val active = mutableStateOf<String?>(null)
    val auth = mutableStateOf<AuthRequest?>(null)
    val ssl = mutableStateOf<SslRequest?>(null)
    val leave = mutableStateOf<LeaveRequest?>(null)
    var fileChooser: ((ValueCallback<Array<Uri>>, WebChromeClient.FileChooserParams) -> Boolean)? = null
    private var restored = false

    fun current(): WebTab? = tabs.firstOrNull { it.id == active.value } ?: tabs.firstOrNull()

    fun restore(ctx: Context) {
        if (restored) return
        restored = true
        val raw = prefs(ctx).getString("tabs", null) ?: return
        try {
            val o = JSONObject(raw)
            val a = o.getJSONArray("tabs")
            for (i in 0 until a.length()) {
                val t = a.getJSONObject(i)
                tabs += WebTab(t.optString("id").ifBlank { UUID.randomUUID().toString() }, t.optString("url"), t.optString("title"))
            }
            active.value = o.optString("active").takeIf { id -> tabs.any { it.id == id } } ?: tabs.firstOrNull()?.id
        } catch (_: Exception) {}
    }

    fun persist(ctx: Context) {
        val a = JSONArray()
        tabs.forEach { a.put(JSONObject().put("id", it.id).put("url", it.url.value).put("title", it.title.value)) }
        prefs(ctx).edit { putString("tabs", JSONObject().put("tabs", a).put("active", active.value ?: "").toString()) }
    }

    fun newTab(ctx: Context, url: String = ""): WebTab {
        val t = WebTab(initialUrl = url)
        tabs += t
        active.value = t.id
        persist(ctx)
        return t
    }

    /** Opens [url] in the tab that already shows it, or a new one. [all] are the addresses of all services, see [shows]. */
    fun openUrl(ctx: Context, url: String, all: List<String> = emptyList()): WebTab {
        val existing = tabs.firstOrNull { !it.isEmpty && shows(it.url.value, url, all) }
        if (existing != null) {
            active.value = existing.id
            persist(ctx)
            return existing
        }
        val empty = current()?.takeIf { it.isEmpty }
        if (empty != null) {
            load(ctx, empty, url)
            return empty
        }
        return newTab(ctx, url)
    }

    fun load(ctx: Context, tab: WebTab, url: String) {
        tab.url.value = url
        tab.webView?.loadUrl(url)
        active.value = tab.id
        persist(ctx)
    }

    /** Opens the link of [request] in the app it belongs to. */
    fun openOutside(ctx: Context, request: LeaveRequest) {
        // Browsable: only what an app offers to web pages.
        val open = Intent(Intent.ACTION_VIEW, request.link).addCategory(Intent.CATEGORY_BROWSABLE).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        // There may be no such app, or one that doesn't let others open it.
        runCatching { ctx.startActivity(open) }.onFailure { Toast.makeText(ctx, "No app here opens that link", Toast.LENGTH_SHORT).show() }
    }

    fun close(ctx: Context, id: String) {
        val idx = tabs.indexOfFirst { it.id == id }
        if (idx < 0) return
        val t = tabs.removeAt(idx)
        t.webView?.let {
            (it.parent as? ViewGroup)?.removeView(it)
            it.destroy()
        }
        if (active.value == id) active.value = tabs.getOrNull((idx - 1).coerceAtLeast(0))?.id
        persist(ctx)
    }

    /** Get (or create) the WebView for [tab], re-parented to [activity]. */
    @SuppressLint("SetJavaScriptEnabled")
    fun webViewFor(activity: Context, tab: WebTab): WebView {
        tab.webView?.let { wv ->
            (wv.context as MutableContextWrapper).baseContext = activity
            (wv.parent as? ViewGroup)?.removeView(wv)
            return wv
        }
        val app = activity.applicationContext
        val wv = WebView(MutableContextWrapper(activity))
        CookieManager.getInstance().setAcceptCookie(true)
        CookieManager.getInstance().setAcceptThirdPartyCookies(wv, false)
        wv.settings.apply {
            javaScriptEnabled = true
            domStorageEnabled = true
            databaseEnabled = true
            mixedContentMode = WebSettings.MIXED_CONTENT_NEVER_ALLOW
            allowContentAccess = false
            allowFileAccess = false
            builtInZoomControls = true
            displayZoomControls = false
            useWideViewPort = true
            loadWithOverviewMode = true
            setSupportMultipleWindows(false)
        }
        wv.webViewClient = object : WebViewClient() {
            override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest): Boolean {
                val u = request.url
                if (u.scheme == "http" || u.scheme == "https") return false
                // Only after a tap, and only once a person agrees.
                if (request.hasGesture()) leave.value = LeaveRequest(view.url.orEmpty().toUri().host ?: "This page", u)
                return true
            }
            override fun onPageStarted(view: WebView, url: String, favicon: Bitmap?) {
                tab.url.value = url
                tab.progress.floatValue = 0.1f
            }
            override fun onPageFinished(view: WebView, url: String) {
                if (tab.desktop.value) view.evaluateJavascript(DESKTOP_JS, null)
                tab.url.value = url
                tab.title.value = view.title ?: url
                tab.canGoBack.value = view.canGoBack()
                tab.progress.floatValue = 1f
                CookieManager.getInstance().flush()
                persist(app)
            }
            override fun doUpdateVisitedHistory(view: WebView, url: String, isReload: Boolean) {
                tab.canGoBack.value = view.canGoBack()
            }
            override fun onReceivedHttpAuthRequest(view: WebView, handler: HttpAuthHandler, host: String, realm: String?) {
                auth.value = AuthRequest(host, handler)
            }
            override fun onReceivedSslError(view: WebView, handler: SslErrorHandler, error: SslError) {
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q && error.certificate.x509Certificate?.let { Pin.of(it) in agents } == true) {
                    handler.proceed() // the page of an agent that this phone was paired with
                    return
                }
                ssl.value = SslRequest(
                    error.url,
                    when (error.primaryError) {
                        SslError.SSL_UNTRUSTED -> "certificate isn't trusted (self-signed?)"
                        SslError.SSL_EXPIRED -> "certificate expired"
                        SslError.SSL_IDMISMATCH -> "certificate is for a different name"
                        else -> "certificate problem"
                    },
                    handler,
                )
            }
        }
        wv.webChromeClient = object : WebChromeClient() {
            override fun onProgressChanged(view: WebView, newProgress: Int) {
                tab.progress.floatValue = newProgress / 100f
            }
            override fun onReceivedTitle(view: WebView, title: String?) {
                if (!title.isNullOrBlank()) tab.title.value = title
            }
            override fun onShowFileChooser(view: WebView, cb: ValueCallback<Array<Uri>>, params: FileChooserParams): Boolean =
                fileChooser?.invoke(cb, params) ?: false
        }
        wv.setDownloadListener { url, userAgent, contentDisposition, mimeType, _ ->
            try {
                val name = URLUtil.guessFileName(url, contentDisposition, mimeType)
                val req = DownloadManager.Request(url.toUri())
                    .addRequestHeader("Cookie", CookieManager.getInstance().getCookie(url) ?: "")
                    .addRequestHeader("User-Agent", userAgent)
                    .setMimeType(mimeType)
                    .setNotificationVisibility(DownloadManager.Request.VISIBILITY_VISIBLE_NOTIFY_COMPLETED)
                    .setDestinationInExternalPublicDir(Environment.DIRECTORY_DOWNLOADS, name)
                (app.getSystemService(Context.DOWNLOAD_SERVICE) as DownloadManager).enqueue(req)
                Toast.makeText(app, "Downloading $name", Toast.LENGTH_SHORT).show()
            } catch (e: Exception) { // A page can name anything to download, and every refusal is shown. skipcq: KT-W1009
                Toast.makeText(app, "Download failed: ${e.message}", Toast.LENGTH_LONG).show()
            }
        }
        tab.webView = wv
        if (tab.url.value.isNotBlank()) wv.loadUrl(tab.url.value)
        return wv
    }

    /** Closes all tabs and forgets every login, cookie and page. */
    fun erase(ctx: Context) {
        tabs.toList().forEach { close(ctx, it.id) }
        prefs(ctx).edit(commit = true) { clear() }
        CookieManager.getInstance().apply {
            removeAllCookies(null)
            flush()
        }
        WebStorage.getInstance().deleteAllData()
        @Suppress("DEPRECATION") // passwords for pages that the browser itself asks for
        WebViewDatabase.getInstance(ctx).clearHttpAuthUsernamePassword()
        WebView(ctx).apply {
            clearCache(true)
            destroy()
        }
    }

    private fun prefs(ctx: Context) = ctx.getSharedPreferences("browser", Context.MODE_PRIVATE)
}
