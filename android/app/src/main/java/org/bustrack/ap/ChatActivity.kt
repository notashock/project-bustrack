package org.bustrack.ap

import android.app.AlertDialog
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.widget.EditText
import android.widget.HorizontalScrollView
import android.widget.LinearLayout
import android.widget.TextView
import android.widget.Toast
import org.json.JSONObject

class ChatMsg(val id: Long, val handle: String, val kind: String, val body: String, val at: Long)

/** Route chat: polls one CDN-cached file every 10 s, only while this screen is open. */
class ChatActivity : Screen() {
    private val route by lazy { intent.getStringExtra("route").orEmpty() }
    private val handler = Handler(Looper.getMainLooper())
    private lateinit var empty: TextView
    private val msgs by lazy {
        TextAdapter<ChatMsg>(this) { m ->
            val time = hhmm(((m.at + 19800) % DAY).toInt())
            "${m.handle} · $time\n" + if (m.kind == "chip") chipLabel(m.body) else m.body
        }
    }
    private val poll = object : Runnable {
        override fun run() {
            refresh()
            handler.postDelayed(this, 10_000)
        }
    }

    private val chipKeys = listOf("left", "crowded", "not_came", "where", "seats")

    private fun chipLabel(key: String) = getString(
        when (key) {
            "left" -> R.string.chip_left
            "crowded" -> R.string.chip_crowded
            "not_came" -> R.string.chip_not_came
            "where" -> R.string.chip_where
            else -> R.string.chip_seats
        },
    )

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        empty = label(getString(R.string.chat_empty), 15f, muted = true)
        val bottom = mutableListOf<android.view.View>()
        if (prefs.adult) {
            val chips = LinearLayout(this)
            chipKeys.forEach { k -> chips.addView(button(chipLabel(k)) { send(JSONObject().put("chip", k)) }) }
            bottom += HorizontalScrollView(this).apply { addView(chips) }
            val input = EditText(this).apply {
                hint = getString(R.string.chat_hint)
                textSize = 17f
            }
            bottom += LinearLayout(this).apply {
                addView(input, LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f))
                addView(button(getString(R.string.send)) {
                    val text = input.text.toString().trim()
                    if (text.isNotEmpty()) send(JSONObject().put("text", text)) { input.setText("") }
                })
            }
        } else bottom += label(getString(R.string.read_only), 15f, muted = true)

        show(
            getString(R.string.chat_title, intent.getStringExtra("title").orEmpty()), listOf(empty),
            list(msgs, onLong = { m -> if (prefs.adult) confirmReport(m) }).apply { transcriptMode = android.widget.ListView.TRANSCRIPT_MODE_NORMAL },
            bottom,
        )
    }

    override fun onResume() {
        super.onResume()
        poll.run()
    }

    override fun onPause() {
        handler.removeCallbacks(poll)
        super.onPause()
    }

    private fun refresh() {
        Bg.run({ String(Api.get("v1/chat/$route.json"), Charsets.UTF_8) }) { r ->
            val text = r.getOrNull() ?: return@run
            val cutoff = System.currentTimeMillis() / 1000 - 48 * 3600 // the file of a quiet route can outlive its messages
            val arr = runCatching { JSONObject(text).getJSONArray("messages") }.getOrNull() ?: return@run
            msgs.items = (0 until arr.length()).map { arr.getJSONObject(it) }
                .map { ChatMsg(it.getLong("id"), it.getString("handle"), it.getString("kind"), it.getString("body"), it.getLong("at")) }
                .filter { it.at > cutoff }
            empty.text = if (msgs.items.isEmpty()) getString(R.string.chat_empty) else ""
        }
    }

    /** Gets an anonymous device token on first use; retries once if the server no longer accepts the old one. */
    private fun withToken(call: (String) -> JSONObject): JSONObject {
        repeat(2) {
            val token = prefs.token ?: Api.post("v1/device", JSONObject().put("adult", true)).getString("token").also { prefs.token = it }
            try {
                return call(token)
            } catch (e: Api.HttpError) {
                if (e.code != 401) throw e
                prefs.token = null
            }
        }
        throw Api.HttpError(401, "bad_token")
    }

    private fun send(body: JSONObject, onSent: () -> Unit = {}) {
        Bg.run({ withToken { Api.post("v1/chat/$route", body, it) } }) { r ->
            r.exceptionOrNull()?.let { return@run toast(errorText(it)) }
            onSent()
            handler.postDelayed({ refresh() }, 1500) // the cached file updates within ~5 s
        }
    }

    private fun confirmReport(m: ChatMsg) {
        AlertDialog.Builder(this)
            .setMessage(getString(R.string.report_q) + "\n\n" + m.body)
            .setPositiveButton(R.string.report) { _, _ ->
                Bg.run({ withToken { Api.post("v1/chat/$route/report", JSONObject().put("id", m.id), it) } }) { r ->
                    toast(r.exceptionOrNull()?.let(::errorText) ?: getString(R.string.reported))
                }
            }
            .setNegativeButton(R.string.cancel, null)
            .show()
    }

    private fun errorText(e: Throwable) = getString(
        when ((e as? Api.HttpError)?.reason) {
            "slow_down" -> R.string.err_slow_down
            "chips_only_for_new_devices" -> R.string.err_chips_only
            "no_links" -> R.string.err_no_links
            "no_phone_numbers" -> R.string.err_no_phone
            "no_handles" -> R.string.err_no_handles
            "language" -> R.string.err_language
            "too_long" -> R.string.err_too_long
            else -> R.string.err_network
        },
    )

    private fun toast(s: String) = Toast.makeText(this, s, Toast.LENGTH_LONG).show()
}
