package com.lostb053.argus.net

import android.content.Context
import android.content.Intent
import androidx.core.content.FileProvider
import com.lostb053.argus.net.agent.Agent
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.ResponseBody
import org.json.JSONArray
import org.json.JSONException
import org.json.JSONObject
import java.io.File
import java.io.IOException
import java.security.MessageDigest
import java.time.Instant
import java.time.format.DateTimeParseException
import java.util.concurrent.TimeUnit

/** What a release says about itself. [text] is Markdown, as it was written on GitHub. */
data class Notes(val version: String, val at: Instant, val text: String)

private fun time(text: String): Instant = try {
    Instant.parse(text)
} catch (e: DateTimeParseException) {
    throw IOException("GitHub named a time that was not understood", e)
}

/** Looks for a newer Argus on GitHub, downloads it and hands it to Android to install. */
object Updates {
    private const val LATEST = "https://api.github.com/repos/lostb053/Argus100/releases/latest"
    private const val RELEASES = "https://api.github.com/repos/lostb053/Argus100/releases?per_page=50"
    private const val DOWNLOADS = "https://github.com/lostb053/Argus100/releases/download"
    private const val TAG = "tag_name"
    private const val PUZZLING = "GitHub's answer was not understood"
    private const val APK = "Argus.apk"
    private val number = Regex("""v?(\d{1,6})\.(\d{1,6})\.(\d{1,6})""")
    private val http = OkHttpClient.Builder().connectTimeout(10, TimeUnit.SECONDS).readTimeout(30, TimeUnit.SECONDS).build()

    fun installedVersion(ctx: Context): String = ctx.packageManager.getPackageInfo(ctx.packageName, 0).versionName.orEmpty()

    /** Whether [latest] comes after [current]. Text that is no version number is never newer. */
    fun isNewer(current: String, latest: String): Boolean {
        val new = parts(latest) ?: return false
        val old = parts(current) ?: return true
        return new.zip(old).firstOrNull { (a, b) -> a != b }?.let { (a, b) -> a > b } ?: false
    }

    private fun parts(version: String): List<Int>? = number.matchEntire(version)?.groupValues?.drop(1)?.map { it.toInt() }

    /** The version in GitHub's answer about the latest release. */
    fun parseLatest(json: String): String {
        val tag = try {
            JSONObject(json).optString(TAG)
        } catch (e: JSONException) {
            throw IOException(PUZZLING, e)
        }
        if (parts(tag) == null) throw IOException("The latest release has no version number")
        return tag.removePrefix("v")
    }

    /** The releases in GitHub's answer about all of them, the newest first. */
    fun parseChangelog(json: String): List<Notes> = try {
        val all = JSONArray(json)
        (0 until all.length()).map { all.getJSONObject(it) }
            .filter { !it.optBoolean("prerelease") && parts(it.optString(TAG)) != null }
            .map { Notes(it.getString(TAG).removePrefix("v"), time(it.getString("published_at")), if (it.isNull("body")) "" else it.getString("body")) }
    } catch (e: JSONException) {
        throw IOException(PUZZLING, e)
    }

    /** The checksum of [file] in the output of sha256sum. */
    fun checksum(sums: String, file: String): String = sums.lineSequence().map { it.trim().split(Regex("\\s+")) }
        .firstOrNull { it.size == 2 && it[1].removePrefix("*") == file }?.first()
        ?: throw IOException("The release has no checksum for $file")

    suspend fun latest(): String = withContext(Dispatchers.IO) { parseLatest(get(LATEST) { it.string() }) }

    /** What changed in the latest releases. */
    suspend fun changelog(): List<Notes> = withContext(Dispatchers.IO) { parseChangelog(get(RELEASES) { it.string() }) }

    /** Downloads [version] and checks it. Android itself checks that it is signed like the installed app. */
    suspend fun download(ctx: Context, version: String): File = withContext(Dispatchers.IO) {
        val want = checksum(get("$DOWNLOADS/v$version/SHA256SUMS.txt") { it.string() }, APK)
        val file = File(ctx.cacheDir, "updates").apply { mkdirs() }.resolve(APK)
        val hash = MessageDigest.getInstance("SHA-256")
        get("$DOWNLOADS/v$version/$APK") { body ->
            file.outputStream().use { out ->
                body.byteStream().use { input ->
                    val buffer = ByteArray(64 * 1024)
                    while (true) {
                        val n = input.read(buffer)
                        if (n < 0) break
                        hash.update(buffer, 0, n)
                        out.write(buffer, 0, n)
                    }
                }
            }
        }
        if (hash.digest().joinToString("") { "%02x".format(it) } != want.lowercase()) {
            file.delete()
            throw IOException("The download is damaged: its checksum is wrong")
        }
        file
    }

    /** Opens Android's installer, which asks before it replaces the app. */
    fun install(ctx: Context, apk: File) {
        val uri = FileProvider.getUriForFile(ctx, ctx.packageName + ".updates", apk)
        ctx.startActivity(
            Intent(Intent.ACTION_VIEW).setDataAndType(uri, "application/vnd.android.package-archive")
                .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_ACTIVITY_NEW_TASK),
        )
    }

    private fun <T> get(url: String, read: (ResponseBody) -> T): T =
        http.newCall(Request.Builder().url(url).header("User-Agent", "Argus").build()).execute().use { r ->
            if (r.code == 404) throw IOException("There is no release yet, or it lacks a file")
            if (!r.isSuccessful) throw IOException("GitHub answered ${r.code}")
            read(r.body)
        }
}
