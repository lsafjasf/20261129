package dvdifo

import (
	"fmt"
	"strconv"
)

// Duration is a DVD playback time in 90 kHz ticks, the unit used by DVD PTS.
// It describes elapsed presentation time, not a VOB byte or sector position.
type Duration int64

// Ticks returns the raw 90 kHz representation.
func (d Duration) Ticks() int64 { return int64(d) }

// Seconds returns the duration as floating point seconds. It is intended for
// display only; seeking should use VOBSector.
func (d Duration) Seconds() float64 { return float64(d) / 90000 }

// String formats a duration as HH:MM:SS.mmm.
func (d Duration) String() string {
	if d < 0 {
		return "-" + (-d).String()
	}
	ticks := int64(d)
	ms := (ticks % 90000) / 90
	totalSeconds := ticks / 90000
	return fmt.Sprintf("%02d:%02d:%02d.%03d",
		totalSeconds/3600, (totalSeconds%3600)/60, totalSeconds%60, ms)
}

func decodeBCD(b byte, field string) (int, error) {
	hi, lo := b>>4, b&0x0F
	if hi > 9 || lo > 9 {
		return 0, fmt.Errorf("dvdifo: invalid BCD %s byte 0x%02x", field, b)
	}
	return int(hi)*10 + int(lo), nil
}

func parseDVDTime(b []byte) (Duration, error) {
	if len(b) < 4 {
		return 0, fmt.Errorf("dvdifo: truncated DVD time")
	}
	hour, err := decodeBCD(b[0], "hour")
	if err != nil {
		return 0, err
	}
	minute, err := decodeBCD(b[1], "minute")
	if err != nil {
		return 0, err
	}
	second, err := decodeBCD(b[2], "second")
	if err != nil {
		return 0, err
	}
	if minute > 59 || second > 59 {
		return 0, fmt.Errorf("dvdifo: invalid DVD time %02x:%02x:%02x", b[0], b[1], b[2])
	}

	frameTens := int((b[3] & 0x30) >> 4)
	frameOnes := int(b[3] & 0x0F)
	if frameTens > 9 {
		return 0, fmt.Errorf("dvdifo: invalid DVD frame byte 0x%02x", b[3])
	}
	frames := frameTens*10 + frameOnes
	frameTicks := int64(3600) // 25 fps
	if b[3]&0x80 != 0 {
		frameTicks = 3000 // approximately 30 fps, as libdvdnav converts it
	}

	ticks := int64(hour)*3600*90000 +
		int64(minute)*60*90000 +
		int64(second)*90000 +
		int64(frames)*frameTicks
	return Duration(ticks), nil
}

// MarshalJSON emits duration as both ticks and a human-readable timestamp.
func (d Duration) MarshalJSON() ([]byte, error) {
	return []byte(fmt.Sprintf(`{"ticks":%d,"time":%s}`, int64(d), strconv.Quote(d.String()))), nil
}
