package org.bustrack.ap

import android.content.Context
import android.os.Handler
import android.os.Looper
import org.json.JSONObject
import java.io.File
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL
import java.security.MessageDigest
import java.util.concurrent.Executors
import java.util.zip.GZIPInputStream

class Prefs(ctx: Context) {
    private val p = ctx.getSharedPreferences("bustrack", Context.MODE_PRIVATE)
    var consented: Boolean
        get() = p.getBoolean("consented", false)
        set(v) = p.edit().putBoolean("consented", v).apply()
    var adult: Boolean
        get() = p.getBoolean("adult", false)
        set(v) = p.edit().putBoolean("adult", v).apply()
    var token: String?
        get() = p.getString("token", null)
        set(v) = p.edit().putString("token", v).apply()
    var batteryGuideShown: Boolean
        get() = p.getBoolean("battery_guide", false)
        set(v) = p.edit().putBoolean("battery_guide", v).apply()
    var bundleVersion: String?
        get() = p.getString("bundle_version", null)
        set(v) = p.edit().putString("bundle_version", v).apply()
}

/** Runs work off the main thread and delivers the result on it. */
object Bg {
    private val exec = Executors.newFixedThreadPool(2)
    private val main = Handler(Looper.getMainLooper())
    fun <T> run(work: () -> T, done: (Result<T>) -> Unit) = exec.execute {
        val r = runCatching(work)
        main.post { done(r) }
    }
}

object Api {
    class HttpError(val code: Int, val reason: String?) : IOException("HTTP $code ${reason.orEmpty()}")

    private fun open(path: String) = (URL(BuildConfig.API_BASE + path).openConnection() as HttpURLConnection).apply {
        connectTimeout = 10_000
        readTimeout = 20_000
    }

    fun get(path: String): ByteArray {
        val c = open(path)
        try {
            if (c.responseCode != 200) throw HttpError(c.responseCode, null)
            return c.inputStream.use { it.readBytes() }
        } finally {
            c.disconnect()
        }
    }

    fun post(path: String, body: JSONObject, token: String? = null): JSONObject {
        val c = open(path)
        try {
            c.requestMethod = "POST"
            c.doOutput = true
            c.setRequestProperty("Content-Type", "application/json")
            token?.let { c.setRequestProperty("Authorization", "Bearer $it") }
            c.outputStream.use { it.write(body.toString().toByteArray()) }
            val code = c.responseCode
            val text = (if (code < 400) c.inputStream else c.errorStream)?.use { it.readBytes().toString(Charsets.UTF_8) }.orEmpty()
            val json = runCatching { JSONObject(text) }.getOrNull()
            if (code >= 400) throw HttpError(code, json?.optString("error"))
            return json ?: JSONObject()
        } finally {
            c.disconnect()
        }
    }
}

/** Anonymous device token on first use; retries once if the server no longer accepts the old one. */
fun Api.withToken(prefs: Prefs, call: (String) -> JSONObject): JSONObject {
    repeat(2) {
        val token = prefs.token ?: post("v1/device", JSONObject().put("adult", true)).getString("token").also { prefs.token = it }
        try {
            return call(token)
        } catch (e: Api.HttpError) {
            if (e.code != 401) throw e
            prefs.token = null
        }
    }
    throw Api.HttpError(401, "bad_token")
}

/** The timetable bundle: downloaded once, refreshed only when latest.json names a new version. */
object Data {
    @Volatile private var tt: Timetable? = null

    fun cached(): Timetable? = tt

    @Synchronized
    fun timetable(ctx: Context): Timetable = tt ?: load(ctx.applicationContext).also { tt = it }

    private fun load(ctx: Context): Timetable {
        val prefs = Prefs(ctx)
        val file = File(ctx.filesDir, "bundle.json.gz")
        try {
            val m = JSONObject(String(Api.get("v1/bundles/latest.json"), Charsets.UTF_8))
            val version = m.getString("version")
            if (version != prefs.bundleVersion || !file.exists()) {
                val bytes = Api.get("v1/bundles/" + m.getString("url"))
                val sum = MessageDigest.getInstance("SHA-256").digest(bytes).joinToString("") { "%02x".format(it) }
                if (sum != m.getString("sha256")) throw IOException("bundle checksum mismatch")
                val tmp = File(file.path + ".tmp")
                tmp.writeBytes(bytes)
                if (!tmp.renameTo(file)) throw IOException("cannot save bundle")
                prefs.bundleVersion = version
            }
        } catch (e: Exception) {
            if (!file.exists()) throw e // offline or server down: keep using the saved bundle
        }
        return GZIPInputStream(file.inputStream()).bufferedReader().use { Timetable.parse(it.readText()) }
    }
}
