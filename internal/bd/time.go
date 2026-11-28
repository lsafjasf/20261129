package bd

import "fmt"

func FormatTicks(ticks uint64) string {
	seconds := ticks / TicksPerSecond
	remainder := ticks % TicksPerSecond
	millis := remainder * 1000 / TicksPerSecond
	return fmt.Sprintf("%02d:%02d:%02d.%03d",
		seconds/3600, seconds/60%60, seconds%60, millis)
}
