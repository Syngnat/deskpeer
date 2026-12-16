package top.syngnat.deskpeer.core.session

/**
 * Shared timing and acceleration curve for press-and-hold continuous scroll buttons
 * across Classic/Minimal tool rail and Virtual Mouse scroll rocker.
 */
object ScrollHoldPolicy {
    const val TAP_DELTA: Int = 120
    const val INITIAL_DELAY_MS: Long = 280L
    const val REPEAT_INTERVAL_MS: Long = 75L

    /**
     * Returns the signed wheel delta for 0-based hold repeat tick [tickIndex].
     * Positive [direction] scrolls up (+), negative scrolls down (-).
     * Every tick stays >= 120 (Windows WHEEL_DELTA) with a 3-step smooth ramp.
     */
    fun repeatDelta(direction: Int, tickIndex: Int): Int {
        if (direction == 0) return 0
        val sign = if (direction > 0) 1 else -1
        val clampedTick = tickIndex.coerceAtLeast(0)
        val magnitude = when {
            clampedTick < 6 -> 120
            clampedTick < 16 -> 180
            else -> 240
        }
        return sign * magnitude
    }
}
