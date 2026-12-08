package org.bustrack.ap

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class TimetableTest {
    private val stops = listOf(
        Stop("a", "NELLORE", 14.44, 79.98),
        Stop("b", "NELLOREPALEM", 14.50, 79.90),
        Stop("c", "GANGADHARANELLORE", 13.60, 79.40),
        Stop("d", "TIRUPATHI", 13.63, 79.42),
    )
    private val tt = Timetable(stops, listOf(
        // Evening service a -> d
        Route("r1", "01004", "NELLORE", "TIRUPATHI", listOf(Trip("t1", intArrayOf(0, 2, 3), intArrayOf(20 * 3600, 22 * 3600, 23 * 3600)))),
        // Overnight service: leaves b at 23:50, reaches c at 25:10 (01:10 next day)
        Route("r2", "05555", "NELLOREPALEM", "TIRUPATHI", listOf(Trip("t2", intArrayOf(1, 2, 3), intArrayOf(23 * 3600 + 3000, 25 * 3600 + 600, -1)))),
    ))

    @Test fun departuresWithinWindowSortedByWait() {
        val d = tt.departures(stop = 0, now = 19 * 3600)
        assertEquals(1, d.size)
        assertEquals(3600, d[0].wait)
        assertEquals(0, tt.departures(stop = 0, now = 15 * 3600).size) // 5 h away: outside 3 h window
    }

    @Test fun lastStopIsNotADeparture() {
        assertTrue(tt.departures(stop = 3, now = 22 * 3600).isEmpty())
    }

    @Test fun tripTimesPast24hShowAfterMidnight() {
        // 00:30 today: the overnight trip reaches stop c at 01:10, i.e. 40 min away
        val d = tt.departures(stop = 2, now = 30 * 60)
        assertEquals(listOf(40 * 60), d.map { it.wait })
        assertEquals(600 + 3600, d[0].time)
    }

    @Test fun windowWrapsMidnightForTomorrowsEarlyTrips() {
        val early = Timetable(stops, listOf(Route("r3", "1", "x", "y", listOf(Trip("t3", intArrayOf(0, 3), intArrayOf(1800, 3600))))))
        assertEquals(listOf(3600), early.departures(stop = 0, now = 23 * 3600 + 1800).map { it.wait })
    }

    @Test fun searchPrefersPrefixThenShorter() {
        assertEquals(listOf(0, 1, 2), tt.search(" nellore "))
        assertTrue(tt.search("   ").isEmpty())
    }

    @Test fun nearestAndTimeHelpers() {
        assertEquals(3, tt.nearest(13.631, 79.421, 1)[0].first)
        assertEquals("01:10", hhmm(25 * 3600 + 600))
        assertEquals(0, nowIST(ms = (86400L - 19800) * 1000)) // 18:30 UTC is midnight in India
        assertTrue(distanceM(14.44, 79.98, 13.63, 79.42) in 100_000.0..120_000.0)
    }
}

class RideRulesTest {
    @Test fun keepsOnlyGoodRealFixes() {
        assertTrue(RideRules.keep(12f, mock = false))
        assertTrue(!RideRules.keep(12f, mock = true))
        assertTrue(!RideRules.keep(80f, mock = false))
        assertTrue(!RideRules.keep(0f, mock = false))
    }

    @Test fun stopsAtEndStillnessOrTimeout() {
        assertEquals(null, RideRules.stopReason(60_000, 5_000.0, 60_000))
        assertEquals("reached_end", RideRules.stopReason(60_000, 200.0, 0))
        assertEquals("stationary", RideRules.stopReason(60_000, 5_000.0, 9 * 60_000))
        assertEquals("max_time", RideRules.stopReason(4 * 3600_000L, 200.0, 0))
    }
}
