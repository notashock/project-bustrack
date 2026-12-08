package org.bustrack.ap

import android.annotation.SuppressLint
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.location.Location
import android.location.LocationListener
import android.location.LocationManager
import android.os.BatteryManager
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import org.json.JSONArray
import org.json.JSONObject

/** Pure rules, unit-tested on the JVM. */
object RideRules {
    const val MAX_ACCURACY_M = 50f
    const val MAX_RIDE_MS = 3 * 3600_000L
    const val END_NEAR_LAST_STOP_M = 300.0
    const val STILL_MS = 8 * 60_000L // stopped this long = rider got off, or bus parked
    const val STILL_RADIUS_M = 60.0

    fun keep(accuracy: Float, mock: Boolean) = !mock && accuracy in 0.1f..MAX_ACCURACY_M

    /** Why the ride should end, or null to continue. */
    fun stopReason(elapsedMs: Long, toLastStopM: Double, stillMs: Long): String? = when {
        elapsedMs > MAX_RIDE_MS -> "max_time"
        toLastStopM < END_NEAR_LAST_STOP_M -> "reached_end"
        stillMs > STILL_MS -> "stationary"
        else -> null
    }
}

/**
 * Tap-to-help: shares this bus's position while the rider is on it. Started only from a tap in the app
 * (foreground), so it needs no background-location permission. Shows an ongoing notification with Stop.
 */
class RideService : Service() {
    private val handler = Handler(Looper.getMainLooper())
    private val buffer = JSONArray()
    private var rideId = -1L
    private var routeId = ""
    private var lastLat = 0.0
    private var lastLon = 0.0
    private var startedAt = 0L
    private var stillSince = 0L
    private var stillAt: Location? = null
    private var stopping = false

    private val listener = object : LocationListener {
        override fun onLocationChanged(loc: Location) = onFix(loc)
        @Deprecated("Deprecated in Java")
        override fun onStatusChanged(p: String?, s: Int, e: Bundle?) {}
        override fun onProviderEnabled(p: String) {}
        override fun onProviderDisabled(p: String) {}
    }
    private val uploader = object : Runnable {
        override fun run() {
            upload(end = false)
            handler.postDelayed(this, 60_000)
        }
    }

    override fun onBind(intent: Intent?): IBinder? = null

    @SuppressLint("MissingPermission") // RouteActivity starts this only after location permission is granted
    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == ACTION_STOP) {
            finish("user")
            return START_NOT_STICKY
        }
        if (rideId != -1L || startedAt != 0L) return START_NOT_STICKY // already riding
        routeId = intent?.getStringExtra("route").orEmpty()
        lastLat = intent?.getDoubleExtra("last_lat", 0.0) ?: 0.0
        lastLon = intent?.getDoubleExtra("last_lon", 0.0) ?: 0.0
        startedAt = System.currentTimeMillis()
        stillSince = startedAt
        startInForeground(intent?.getStringExtra("title").orEmpty())

        val prefs = Prefs(this)
        Bg.run({
            Api.withToken(prefs) { Api.post("v1/rides", JSONObject().put("route_id", routeId).put("battery", battery()), it) }.getLong("id")
        }) { r ->
            val id = r.getOrNull()
            if (stopping) return@run // rider pressed Stop before the server answered
            if (id == null) return@run finish("start_failed")
            rideId = id
            getSystemService(LocationManager::class.java)
                .requestLocationUpdates(LocationManager.GPS_PROVIDER, 15_000L, 20f, listener, Looper.getMainLooper())
            handler.postDelayed(uploader, 60_000)
        }
        return START_NOT_STICKY // if the OS kills us, the server closes the ride; never resume silently
    }

    private fun onFix(loc: Location) {
        val mock = if (Build.VERSION.SDK_INT >= 31) loc.isMock else @Suppress("DEPRECATION") loc.isFromMockProvider
        if (!RideRules.keep(loc.accuracy, mock)) return
        val now = System.currentTimeMillis()
        val anchor = stillAt
        if (anchor == null || anchor.distanceTo(loc) > RideRules.STILL_RADIUS_M) {
            stillAt = loc
            stillSince = now
        }
        buffer.put(JSONArray().put(loc.time / 1000).put(loc.latitude).put(loc.longitude).put(loc.accuracy.toDouble())
            .put(if (loc.hasSpeed()) loc.speed.toDouble() else -1.0))
        val toEnd = if (lastLat == 0.0) Double.MAX_VALUE else distanceM(loc.latitude, loc.longitude, lastLat, lastLon)
        RideRules.stopReason(now - startedAt, toEnd, now - stillSince)?.let(::finish)
    }

    /** Sends buffered fixes. shortcut: points are kept in memory only; a killed service loses its unsent minute. */
    private fun upload(end: Boolean, battery: Int? = null) {
        if (rideId == -1L) return
        val body = JSONObject().put("points", JSONArray(buffer.toString())).put("end", end)
        battery?.let { body.put("battery", it) }
        while (buffer.length() > 0) buffer.remove(0)
        val prefs = Prefs(this)
        val id = rideId
        Bg.run({ Api.withToken(prefs) { Api.post("v1/rides/$id/points", body, it) } }) { r ->
            // Keep points for the next try if the network failed mid-trip (bounded: ~2 h of fixes).
            if (r.isFailure && !end) {
                val pts = body.getJSONArray("points")
                for (i in 0 until minOf(pts.length(), 480 - buffer.length())) buffer.put(pts.get(i))
            }
        }
    }

    private fun finish(reason: String) {
        if (stopping) return
        stopping = true
        getSystemService(LocationManager::class.java).removeUpdates(listener)
        handler.removeCallbacks(uploader)
        upload(end = true, battery = battery())
        android.util.Log.i("RideService", "ride $rideId ended: $reason")
        stopForeground(STOP_FOREGROUND_REMOVE)
        stopSelf()
    }

    private fun battery() = getSystemService(BatteryManager::class.java).getIntProperty(BatteryManager.BATTERY_PROPERTY_CAPACITY)

    private fun startInForeground(title: String) {
        val nm = getSystemService(NotificationManager::class.java)
        if (Build.VERSION.SDK_INT >= 26) {
            nm.createNotificationChannel(NotificationChannel(CHANNEL, getString(R.string.ride_channel), NotificationManager.IMPORTANCE_LOW))
        }
        val stop = PendingIntent.getService(this, 0, Intent(this, RideService::class.java).setAction(ACTION_STOP), PendingIntent.FLAG_IMMUTABLE)
        @Suppress("DEPRECATION")
        val b = if (Build.VERSION.SDK_INT >= 26) Notification.Builder(this, CHANNEL) else Notification.Builder(this)
        val n = b.setSmallIcon(android.R.drawable.ic_menu_mylocation)
            .setContentTitle(getString(R.string.ride_notif_title))
            .setContentText(title)
            .setOngoing(true)
            .addAction(Notification.Action.Builder(null as android.graphics.drawable.Icon?, getString(R.string.ride_stop), stop).build())
            .build()
        if (Build.VERSION.SDK_INT >= 29) startForeground(NOTIF_ID, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_LOCATION)
        else startForeground(NOTIF_ID, n)
    }

    override fun onDestroy() {
        if (!stopping) finish("destroyed")
        super.onDestroy()
    }

    companion object {
        const val ACTION_STOP = "org.bustrack.ap.STOP_RIDE"
        private const val CHANNEL = "ride"
        private const val NOTIF_ID = 1

        fun start(ctx: Context, route: Route, title: String, last: Stop) {
            val i = Intent(ctx, RideService::class.java).putExtra("route", route.id).putExtra("title", title)
                .putExtra("last_lat", last.lat).putExtra("last_lon", last.lon)
            if (Build.VERSION.SDK_INT >= 26) ctx.startForegroundService(i) else ctx.startService(i)
        }
    }
}
