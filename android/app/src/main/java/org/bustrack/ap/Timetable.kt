package org.bustrack.ap

import org.json.JSONObject
import kotlin.math.asin
import kotlin.math.cos
import kotlin.math.sin
import kotlin.math.sqrt

const val DAY = 86400

class Stop(val id: String, val name: String, val lat: Double, val lon: Double)

/** times[i] is seconds after service-day midnight (may exceed 86400), or -1 if unknown. */
class Trip(val id: String, val stops: IntArray, val times: IntArray)

class Route(val id: String, val name: String, val from: String, val to: String, val trips: List<Trip>)

class Departure(val route: Int, val trip: Int, val pos: Int, val time: Int, val wait: Int)

/** Pure timetable logic, same rules as web/timetable.js. */
class Timetable(val stops: List<Stop>, val routes: List<Route>) {
    // stop index -> every visit as [route, trip, position]
    private val visits: Array<MutableList<IntArray>> = Array(stops.size) { mutableListOf() }

    init {
        routes.forEachIndexed { ri, r ->
            r.trips.forEachIndexed { ti, t -> t.stops.forEachIndexed { pos, s -> visits[s].add(intArrayOf(ri, ti, pos)) } }
        }
    }

    /**
     * Departures from [stop] within [window] seconds of [now] (seconds after midnight, India time).
     * The feed's calendar has expired, so every trip runs daily; yesterday's late trips and
     * tomorrow's early ones are checked too because trip times can pass 24:00.
     */
    fun departures(stop: Int, now: Int, window: Int = 3 * 3600): List<Departure> {
        val out = ArrayList<Departure>()
        for ((ri, ti, pos) in visits[stop]) {
            val trip = routes[ri].trips[ti]
            val t = trip.times[pos]
            if (t < 0 || pos == trip.stops.size - 1) continue // unknown time, or last stop (arrival only)
            for (k in -1..1) {
                val wait = t + k * DAY - now
                if (wait in 0..window) out.add(Departure(ri, ti, pos, t % DAY, wait))
            }
        }
        return out.sortedBy { it.wait }
    }

    fun nearest(lat: Double, lon: Double, n: Int = 8): List<Pair<Int, Double>> =
        stops.indices.map { it to distanceM(lat, lon, stops[it].lat, stops[it].lon) }.sortedBy { it.second }.take(n)

    /** Names starting with the query first, then shorter names. */
    fun search(query: String, n: Int = 30): List<Int> {
        val q = query.trim().lowercase()
        if (q.isEmpty()) return emptyList()
        return stops.indices.mapNotNull { i ->
            val at = stops[i].name.lowercase().indexOf(q)
            if (at < 0) null else Triple(at > 0, stops[i].name.length, i)
        }.sortedWith(compareBy({ it.first }, { it.second })).take(n).map { it.third }
    }

    companion object {
        fun parse(json: String): Timetable {
            val o = JSONObject(json)
            val sa = o.getJSONArray("stops")
            val stops = List(sa.length()) {
                val s = sa.getJSONArray(it)
                Stop(s.getString(0), s.getString(1), s.getDouble(2), s.getDouble(3))
            }
            val ra = o.getJSONArray("routes")
            val routes = List(ra.length()) { i ->
                val r = ra.getJSONObject(i)
                val ta = r.getJSONArray("trips")
                Route(r.getString("id"), r.getString("name"), r.optString("from"), r.optString("to"), List(ta.length()) { j ->
                    val t = ta.getJSONObject(j)
                    val s = t.getJSONArray("s")
                    val tm = t.getJSONArray("t")
                    Trip(t.getString("id"), IntArray(s.length()) { s.getInt(it) }, IntArray(tm.length()) { if (tm.isNull(it)) -1 else tm.getInt(it) })
                })
            }
            return Timetable(stops, routes)
        }
    }
}

/** Seconds since midnight in India time, whatever the phone's timezone. */
fun nowIST(ms: Long = System.currentTimeMillis()): Int = ((ms / 1000 + 19800) % DAY).toInt()

fun hhmm(sec: Int) = "%02d:%02d".format((sec / 3600) % 24, (sec / 60) % 60)

fun distanceM(lat1: Double, lon1: Double, lat2: Double, lon2: Double): Double {
    val r = Math.PI / 180
    val a = sin((lat2 - lat1) * r / 2).let { it * it } +
        cos(lat1 * r) * cos(lat2 * r) * sin((lon2 - lon1) * r / 2).let { it * it }
    return 12_742_000 * asin(sqrt(a))
}
