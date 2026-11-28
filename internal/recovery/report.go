package recovery

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
)

// WritePathCSV emits the full per-sequence recovery path.
func WritePathCSV(w io.Writer, records []Record) error {
	cw := csv.NewWriter(w)
	header := []string{
		"session", "ssrc", "sequence", "arrival_usec", "disposition",
		"outcome", "retrans_bit", "gap_detected_usec", "nack_usec",
		"recovered_usec", "recover_latency_usec",
	}
	if err := cw.Write(header); err != nil {
		return err
	}
	for _, r := range records {
		row := []string{
			r.Session,
			fmt.Sprintf("0x%08x", r.SSRC),
			strconv.FormatUint(uint64(r.Sequence), 10),
			strconv.FormatInt(r.ArrivalUsec, 10),
			string(r.Disposition),
			string(r.Outcome),
			strconv.FormatBool(r.RetransBit),
			optTime(r.GapDetectedAt),
			optTime(r.NackArrival),
			optTime(r.RecoveredAt),
			optDuration(r.RecoveredUsec),
		}
		if err := cw.Write(row); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// WriteStatsCSV emits corrected counters next to the legacy conflated one.
func WriteStatsCSV(w io.Writer, stats []Stats) error {
	cw := csv.NewWriter(w)
	header := []string{
		"session", "ssrc", "original_in_order", "duplicate",
		"late_duplicate", "retrans_recovered", "late_original",
		"unavailable", "nack", "legacy_recovered_total",
	}
	if err := cw.Write(header); err != nil {
		return err
	}
	for _, s := range stats {
		row := []string{
			s.Session,
			fmt.Sprintf("0x%08x", s.SSRC),
			strconv.Itoa(s.OriginalInOrder),
			strconv.Itoa(s.Duplicates),
			strconv.Itoa(s.LateDuplicates),
			strconv.Itoa(s.RetransRecovered),
			strconv.Itoa(s.LateOriginal),
			strconv.Itoa(s.Unavailable),
			strconv.Itoa(s.NACKs),
			strconv.Itoa(s.LegacyRecovered),
		}
		if err := cw.Write(row); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

func optTime(v int64) string {
	if v == 0 {
		return ""
	}
	return strconv.FormatInt(v, 10)
}

func optDuration(v int64) string {
	if v == 0 {
		return ""
	}
	return strconv.FormatInt(v, 10)
}
