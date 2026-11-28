package main

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"

	"cenc"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "inspect":
		err = inspect(os.Args[2:])
	case "decrypt":
		err = decrypt(os.Args[2:])
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "cenc:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage:
  cenc inspect [-json] <input.mp4>
  cenc decrypt -in <input.mp4> -out <output.mp4> -key <kid_hex:key_hex> [-key ...]`)
}

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error {
	*s = append(*s, v)
	return nil
}

func inspect(args []string) error {
	fs := flag.NewFlagSet("inspect", flag.ContinueOnError)
	jsonOutput := fs.Bool("json", false, "write JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("inspect requires one input file")
	}
	data, err := os.ReadFile(fs.Arg(0))
	if err != nil {
		return err
	}
	file, err := cenc.Parse(data)
	if err != nil {
		return err
	}
	if *jsonOutput {
		return writeJSON(file)
	}
	writeText(file)
	return nil
}

func decrypt(args []string) error {
	fs := flag.NewFlagSet("decrypt", flag.ContinueOnError)
	input := fs.String("in", "", "input CENC file")
	output := fs.String("out", "", "output decrypted file")
	var keys stringList
	fs.Var(&keys, "key", "kid_hex:key_hex (repeatable)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *input == "" || *output == "" || len(keys) == 0 {
		return errors.New("decrypt requires -in, -out and at least one -key")
	}
	keyRing, err := parseKeys(keys)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(*input)
	if err != nil {
		return err
	}
	cleartext, err := cenc.Decrypt(data, keyRing)
	if err != nil {
		return err
	}
	return os.WriteFile(*output, cleartext, 0o644)
}

func parseKeys(values []string) (*cenc.KeyRing, error) {
	keyRing, err := cenc.NewKeyRing()
	if err != nil {
		return nil, err
	}
	for _, value := range values {
		kidText, keyText, ok := strings.Cut(value, ":")
		if !ok {
			return nil, fmt.Errorf("invalid -key %q: expected kid_hex:key_hex", value)
		}
		kidBytes, err := decodeHex(kidText, 16)
		if err != nil {
			return nil, fmt.Errorf("invalid KID %q: %w", kidText, err)
		}
		keyBytes, err := decodeHex(keyText, 16)
		if err != nil {
			return nil, fmt.Errorf("invalid key: %w", err)
		}
		var kid cenc.KeyID
		copy(kid[:], kidBytes)
		if err := keyRing.Add(kid, keyBytes); err != nil {
			return nil, err
		}
	}
	return keyRing, nil
}

func decodeHex(value string, want int) ([]byte, error) {
	value = strings.TrimSpace(value)
	if len(value) != want*2 {
		return nil, fmt.Errorf("want %d hex characters, got %d", want*2, len(value))
	}
	return hex.DecodeString(value)
}

type jsonReport struct {
	Tracks   []jsonTrack  `json:"tracks"`
	KeyIDs   []string     `json:"key_ids"`
	Samples  []jsonSample `json:"samples"`
	Warnings []string     `json:"warnings,omitempty"`
}

type jsonTrack struct {
	ID             uint32 `json:"id"`
	Scheme         string `json:"scheme"`
	Protected      bool   `json:"protected"`
	KID            string `json:"kid,omitempty"`
	IVSize         uint8  `json:"iv_size"`
	CryptByteBlock uint8  `json:"crypt_byte_block"`
	SkipByteBlock  uint8  `json:"skip_byte_block"`
}

type jsonSample struct {
	TrackID        uint32         `json:"track_id"`
	Number         int            `json:"number"`
	DataOffset     int64          `json:"data_offset"`
	Size           uint32         `json:"size"`
	KeyIndex       int            `json:"key_index"`
	KID            string         `json:"kid,omitempty"`
	Scheme         string         `json:"scheme"`
	IV             string         `json:"iv"`
	ClearBytes     uint64         `json:"clear_bytes"`
	ProtectedBytes uint64         `json:"protected_bytes"`
	TrailingClear  uint64         `json:"trailing_clear_bytes,omitempty"`
	Intervals      []jsonInterval `json:"intervals"`
}

type jsonInterval struct {
	Kind         cenc.IntervalKind `json:"kind"`
	SampleOffset int64             `json:"sample_offset"`
	FileOffset   int64             `json:"file_offset"`
	Length       int64             `json:"length"`
}

func writeJSON(file *cenc.File) error {
	report := jsonReport{Warnings: file.Warnings}
	for _, kid := range file.KeyIDs {
		report.KeyIDs = append(report.KeyIDs, kid.String())
	}
	trackIDs := make([]uint32, 0, len(file.Tracks))
	for id := range file.Tracks {
		trackIDs = append(trackIDs, id)
	}
	sort.Slice(trackIDs, func(i, j int) bool { return trackIDs[i] < trackIDs[j] })
	for _, id := range trackIDs {
		track := file.Tracks[id]
		params := track.DefaultEncryption
		report.Tracks = append(report.Tracks, jsonTrack{
			ID: id, Scheme: track.Scheme, Protected: params.IsProtected,
			KID: params.KID.String(), IVSize: params.IVSize,
			CryptByteBlock: params.CryptByteBlock, SkipByteBlock: params.SkipByteBlock,
		})
	}
	for _, sample := range file.Samples {
		entry := jsonSample{
			TrackID: sample.TrackID, Number: sample.Number,
			DataOffset: sample.DataOffset, Size: sample.Size,
			KeyIndex: sample.KeyIndex, KID: sample.Params.KID.String(),
			Scheme: sample.Params.Scheme, IV: hex.EncodeToString(sample.IV),
			ClearBytes: sample.ClearBytes, ProtectedBytes: sample.ProtectedBytes,
			TrailingClear: sample.TrailingClear,
		}
		for _, interval := range sample.Intervals {
			entry.Intervals = append(entry.Intervals, jsonInterval{
				Kind: interval.Kind, SampleOffset: interval.SampleOffset,
				FileOffset: interval.FileOffset, Length: interval.Length,
			})
		}
		report.Samples = append(report.Samples, entry)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(report)
}

func writeText(file *cenc.File) {
	for _, kid := range file.KeyIDs {
		fmt.Printf("key index=%d kid=%s\n", indexOfKey(file.KeyIDs, kid), kid)
	}
	trackIDs := make([]uint32, 0, len(file.Tracks))
	for id := range file.Tracks {
		trackIDs = append(trackIDs, id)
	}
	sort.Slice(trackIDs, func(i, j int) bool { return trackIDs[i] < trackIDs[j] })
	for _, id := range trackIDs {
		track := file.Tracks[id]
		params := track.DefaultEncryption
		fmt.Printf("track=%d scheme=%s protected=%t kid=%s iv_size=%d pattern=%d:%d\n",
			id, track.Scheme, params.IsProtected, params.KID, params.IVSize,
			params.CryptByteBlock, params.SkipByteBlock)
	}
	for _, sample := range file.Samples {
		fmt.Printf("sample track=%d number=%d offset=%d size=%d key_index=%d kid=%s scheme=%s clear=%d protected=%d trailing_clear=%d\n",
			sample.TrackID, sample.Number, sample.DataOffset, sample.Size,
			sample.KeyIndex, sample.Params.KID, sample.Params.Scheme,
			sample.ClearBytes, sample.ProtectedBytes, sample.TrailingClear)
		for _, interval := range sample.Intervals {
			fmt.Printf("  interval kind=%s sample=[%d,%d) file=[%d,%d) length=%d\n",
				interval.Kind, interval.SampleOffset, interval.SampleOffset+interval.Length,
				interval.FileOffset, interval.FileOffset+interval.Length, interval.Length)
		}
	}
	for _, warning := range file.Warnings {
		fmt.Fprintf(os.Stderr, "warning: %s\n", warning)
	}
}

func indexOfKey(keys []cenc.KeyID, kid cenc.KeyID) int {
	for i, existing := range keys {
		if existing == kid {
			return i + 1
		}
	}
	return 0
}
