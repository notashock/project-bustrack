package org.bustrack.ap

import android.Manifest
import android.annotation.SuppressLint
import android.content.Intent
import android.content.pm.PackageManager
import android.location.Location
import android.location.LocationListener
import android.location.LocationManager
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.text.Editable
import android.text.TextWatcher
import android.widget.EditText
import android.widget.ScrollView
import android.widget.TextView

/** First run: what the app does with data, and the 18+ question (DPDP Act: minors may read but not post). */
class ConsentActivity : Screen() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        if (prefs.consented) return next()
        show(
            getString(R.string.consent_title), emptyList(),
            ScrollView(this).apply {
                addView(column(
                    label(getString(R.string.consent_body), 17f),
                    button(getString(R.string.consent_adult)) { accept(true) },
                    button(getString(R.string.consent_minor)) { accept(false) },
                ))
            },
        )
    }

    private fun accept(adult: Boolean) {
        prefs.adult = adult
        prefs.consented = true
        next()
    }

    private fun next() {
        startActivity(Intent(this, MainActivity::class.java))
        finish()
    }
}

/** Home: nearest stops or name search. */
class MainActivity : Screen() {
    private lateinit var status: TextView
    private val results = TextAdapter<Pair<Int, Double?>>(this) { (i, d) ->
        val name = Data.cached()?.stops?.get(i)?.name.orEmpty()
        when {
            d == null -> name
            d < 1000 -> getString(R.string.distance_m, name, d.toInt())
            else -> getString(R.string.distance_km, name, d / 1000)
        }
    }
    private val handler = Handler(Looper.getMainLooper())
    private var listener: LocationListener? = null

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        status = label(getString(R.string.loading), 16f, muted = true)
        val search = EditText(this).apply {
            hint = getString(R.string.search_hint)
            textSize = 18f
            isSingleLine = true
            addTextChangedListener(object : TextWatcher {
                override fun beforeTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) {}
                override fun onTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) {}
                override fun afterTextChanged(s: Editable?) {
                    Data.cached()?.let { tt -> results.items = tt.search(s.toString()).map { it to null } }
                }
            })
        }
        show(
            getString(R.string.app_name),
            listOf(button(getString(R.string.near_me)) { nearMe() }, search, status),
            list(results, onClick = { (i, _) -> startActivity(Intent(this, StopActivity::class.java).putExtra("stop", i)) }),
        )
        Bg.run({ Data.timetable(this) }) { r ->
            status.text = if (r.isSuccess) "" else getString(R.string.load_failed)
        }
    }

    private fun nearMe() {
        if (Build.VERSION.SDK_INT >= 23 && checkSelfPermission(Manifest.permission.ACCESS_COARSE_LOCATION) != PackageManager.PERMISSION_GRANTED) {
            requestPermissions(arrayOf(Manifest.permission.ACCESS_FINE_LOCATION, Manifest.permission.ACCESS_COARSE_LOCATION), 1)
        } else locate()
    }

    override fun onRequestPermissionsResult(code: Int, perms: Array<out String>, results: IntArray) {
        super.onRequestPermissionsResult(code, perms, results)
        if (results.any { it == PackageManager.PERMISSION_GRANTED }) locate() else status.setText(R.string.location_denied)
    }

    @SuppressLint("MissingPermission") // only called once permission is granted
    private fun locate() {
        val lm = getSystemService(LocationManager::class.java)
        val last = lm.getProviders(true).mapNotNull { runCatching { lm.getLastKnownLocation(it) }.getOrNull() }.maxByOrNull { it.time }
        if (last != null && System.currentTimeMillis() - last.time < 10 * 60_000) return showNearest(last)
        val provider = listOf(LocationManager.NETWORK_PROVIDER, LocationManager.GPS_PROVIDER).firstOrNull { lm.isProviderEnabled(it) }
            ?: return status.setText(R.string.location_off)
        status.setText(R.string.locating)
        stopLocating()
        val l = object : LocationListener {
            override fun onLocationChanged(loc: Location) {
                stopLocating()
                showNearest(loc)
            }
            // Abstract before API 30: must exist or old phones crash.
            @Deprecated("Deprecated in Java")
            override fun onStatusChanged(p: String?, s: Int, e: Bundle?) {}
            override fun onProviderEnabled(p: String) {}
            override fun onProviderDisabled(p: String) {}
        }
        listener = l
        lm.requestLocationUpdates(provider, 0L, 0f, l, Looper.getMainLooper())
        handler.postDelayed({
            if (listener === l) {
                stopLocating()
                if (last != null) showNearest(last) else status.setText(R.string.no_fix)
            }
        }, 20_000)
    }

    private fun stopLocating() {
        listener?.let { getSystemService(LocationManager::class.java).removeUpdates(it) }
        listener = null
    }

    private fun showNearest(loc: Location) {
        val tt = Data.cached() ?: return
        status.text = ""
        results.items = tt.nearest(loc.latitude, loc.longitude).map { (i, d) -> i to d }
    }

    override fun onDestroy() {
        stopLocating()
        handler.removeCallbacksAndMessages(null)
        super.onDestroy()
    }
}

/** Scheduled departures from one stop, refreshed every minute. */
class StopActivity : Screen() {
    private lateinit var tt: Timetable
    private lateinit var empty: TextView
    private val handler = Handler(Looper.getMainLooper())
    private val deps by lazy {
        TextAdapter<Departure>(this) { d ->
            val r = tt.routes[d.route]
            getString(R.string.departure, r.name, r.from, r.to, hhmm(d.time), d.wait / 60)
        }
    }
    private val tick = object : Runnable {
        override fun run() {
            deps.items = tt.departures(intent.getIntExtra("stop", 0), nowIST())
            empty.text = if (deps.items.isEmpty()) getString(R.string.no_departures) else ""
            handler.postDelayed(this, 60_000)
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        tt = Data.cached() ?: return finish() // process was killed; start again from home
        empty = label("", 16f, muted = true)
        show(tt.stops[intent.getIntExtra("stop", 0)].name, listOf(empty), list(deps, onClick = { d ->
            startActivity(Intent(this, RouteActivity::class.java).putExtra("route", d.route).putExtra("trip", d.trip).putExtra("pos", d.pos))
        }))
    }

    override fun onResume() {
        super.onResume()
        if (::tt.isInitialized) tick.run()
    }

    override fun onPause() {
        handler.removeCallbacks(tick)
        super.onPause()
    }
}

/** One service: its stops and scheduled times, and the way into its chat. */
class RouteActivity : Screen() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val tt = Data.cached() ?: return finish()
        val r = tt.routes[intent.getIntExtra("route", 0)]
        val trip = r.trips[intent.getIntExtra("trip", 0)]
        val here = intent.getIntExtra("pos", -1)
        val rows = TextAdapter<Int>(this) { p ->
            val t = trip.times[p]
            (if (p == here) "▶ " else "") + (if (t < 0) "--:--" else hhmm(t % DAY)) + "  " + tt.stops[trip.stops[p]].name
        }
        rows.items = trip.stops.indices.toList()
        val chat = button(getString(R.string.open_chat)) {
            startActivity(Intent(this, ChatActivity::class.java).putExtra("route", r.id).putExtra("title", "${r.name} ${r.from} → ${r.to}"))
        }
        val listView = list(rows)
        show(r.name, listOf(label(getString(R.string.route_subtitle, r.from, r.to), 16f, muted = true), chat), listView)
        if (here > 2) listView.setSelection(here - 2)
    }
}
