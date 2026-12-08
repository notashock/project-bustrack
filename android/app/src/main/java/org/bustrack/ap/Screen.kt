package org.bustrack.ap

import android.app.Activity
import android.graphics.Typeface
import android.os.Build
import android.os.Bundle
import android.view.View
import android.view.ViewGroup
import android.view.WindowInsets
import android.widget.BaseAdapter
import android.widget.Button
import android.widget.LinearLayout
import android.widget.ListView
import android.widget.TextView

/** Base screen: plain platform views (no AndroidX) so the APK stays tiny. */
abstract class Screen : Activity() {
    protected val prefs by lazy { Prefs(this) }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        // Android 15+ forces edge-to-edge; opt in everywhere from 11 so padding is handled one way.
        @Suppress("DEPRECATION") // still needed on 11-14; a no-op on 15+, which is edge-to-edge anyway
        if (Build.VERSION.SDK_INT >= 30) window.setDecorFitsSystemWindows(false)
    }

    fun dp(v: Int) = (v * resources.displayMetrics.density).toInt()

    fun label(s: CharSequence, sp: Float = 18f, bold: Boolean = false, muted: Boolean = false) = TextView(this).apply {
        text = s
        textSize = sp
        if (bold) setTypeface(null, Typeface.BOLD)
        if (muted) setTextColor(0xFF6B5F5C.toInt())
        setPadding(dp(16), dp(8), dp(16), dp(8))
    }

    fun button(s: CharSequence, onClick: () -> Unit) = Button(this).apply {
        text = s
        textSize = 17f
        isAllCaps = false
        setOnClickListener { onClick() }
    }

    fun column(vararg views: View) = LinearLayout(this).apply {
        orientation = LinearLayout.VERTICAL
        views.forEach { addView(it) }
    }

    /** Title, optional fixed views, a scrolling body that fills the screen, optional bottom views, footer. */
    fun show(title: String, top: List<View>, body: View, bottom: List<View> = emptyList()) {
        val root = column(label(title, 22f, bold = true))
        top.forEach { root.addView(it) }
        root.addView(body, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f))
        bottom.forEach { root.addView(it) }
        root.addView(label(getString(R.string.unofficial), 12f, muted = true))
        if (Build.VERSION.SDK_INT >= 30) root.setOnApplyWindowInsetsListener { v, insets ->
            val b = insets.getInsets(WindowInsets.Type.systemBars() or WindowInsets.Type.ime())
            v.setPadding(b.left, b.top, b.right, b.bottom)
            insets
        }
        setContentView(root)
    }

    fun <T> list(adapter: TextAdapter<T>, onClick: ((T) -> Unit)? = null, onLong: ((T) -> Unit)? = null) = ListView(this).apply {
        this.adapter = adapter
        onClick?.let { f -> setOnItemClickListener { _, _, i, _ -> f(adapter.items[i]) } }
        onLong?.let { f -> setOnItemLongClickListener { _, _, i, _ -> f(adapter.items[i]); true } }
    }
}

class TextAdapter<T>(private val screen: Screen, private val render: (T) -> CharSequence) : BaseAdapter() {
    var items: List<T> = emptyList()
        set(v) {
            field = v
            notifyDataSetChanged()
        }

    override fun getCount() = items.size
    override fun getItem(i: Int) = items[i]
    override fun getItemId(i: Int) = i.toLong()
    override fun getView(i: Int, convert: View?, parent: ViewGroup?): View =
        ((convert as? TextView) ?: screen.label("").apply { minHeight = screen.dp(52) }).apply { text = render(items[i]) }
}
