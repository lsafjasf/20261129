// recovery reconstructs RIST receiver recovery paths from a pcap capture
// and reports duplicate, late-original, retransmission and unavailable
// outcomes separately.
package main

import (
	"flag"
	"fmt"
	"os"
	"sort"

	"ristrecovery/internal/pcap"
	"ristrecovery/internal/recovery"
	"ristrecovery/internal/rist"
)

type input struct {
	tsUsec int64
	dgram  rist.Datagram
}

func main() {
	in := flag.String("in", "artifacts/rist-capture.pcap", "input pcap path")
	pathOut := flag.String("path", "artifacts/recovery-path.csv", "per-sequence recovery path CSV")
	statsOut := flag.String("stats", "artifacts/recovery-stats.csv", "per-session statistics CSV")
	playout := flag.Int64("playout-usec", 100000, "playout/loss-detection window in microseconds")
	flag.Parse()

	f, err := os.Open(*in)
	if err != nil {
		fatal(err)
	}
	defer f.Close()

	reader, err := pcap.NewReader(f)
	if err != nil {
		fatal(err)
	}

	var inputs []input
	for {
		frame, err := reader.Next()
		if err != nil {
			break
		}
		dgram, err := rist.ParseFrame(frame.Data)
		if err != nil {
			continue // skip non-RIST traffic in the capture
		}
		inputs = append(inputs, input{tsUsec: frame.TSUsec, dgram: dgram})
	}
	sort.SliceStable(inputs, func(i, j int) bool {
		return inputs[i].tsUsec < inputs[j].tsUsec
	})

	engine := recovery.NewEngine(*playout)
	for _, item := range inputs {
		switch item.dgram.DstPort {
		case rist.RTCPPort:
			nack, err := rist.ParseNACK(item.dgram.Payload)
			if err != nil {
				continue
			}
			engine.HandleNACK(nack.SSRC, item.tsUsec, nack.PIDs)
		case rist.RTPPort:
			pkt, err := rist.ParseRTP(item.dgram.Payload)
			if err != nil {
				continue
			}
			engine.HandleRTP(pkt.SSRC, pkt.Sequence, pkt.Retrans, item.tsUsec)
		}
	}
	engine.Flush()

	if err := writePathCSV(*pathOut, engine.Records()); err != nil {
		fatal(err)
	}
	if err := writeStatsCSV(*statsOut, engine.Stats()); err != nil {
		fatal(err)
	}
	printSummary(engine.Stats())
}

func writePathCSV(path string, records []recovery.Record) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return recovery.WritePathCSV(f, records)
}

func writeStatsCSV(path string, stats []recovery.Stats) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return recovery.WriteStatsCSV(f, stats)
}

func printSummary(stats []recovery.Stats) {
	fmt.Printf("%-7s %6s %6s %6s %8s %6s %11s %12s %6s\n",
		"session", "orig", "dup", "ldup", "retrans", "late", "unavail", "legacy_total", "nack")
	var total recovery.Stats
	for _, s := range stats {
		fmt.Printf("%-7s %6d %6d %6d %8d %6d %11d %12d %6d\n",
			s.Session, s.OriginalInOrder, s.Duplicates, s.LateDuplicates,
			s.RetransRecovered, s.LateOriginal, s.Unavailable,
			s.LegacyRecovered, s.NACKs)
		total.OriginalInOrder += s.OriginalInOrder
		total.Duplicates += s.Duplicates
		total.LateDuplicates += s.LateDuplicates
		total.RetransRecovered += s.RetransRecovered
		total.LateOriginal += s.LateOriginal
		total.Unavailable += s.Unavailable
		total.LegacyRecovered += s.LegacyRecovered
		total.NACKs += s.NACKs
	}
	fmt.Printf("%-7s %6d %6d %6d %8d %6d %11d %12d %6d\n",
		"TOTAL", total.OriginalInOrder, total.Duplicates, total.LateDuplicates,
		total.RetransRecovered, total.LateOriginal, total.Unavailable,
		total.LegacyRecovered, total.NACKs)
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "recovery:", err)
	os.Exit(1)
}
