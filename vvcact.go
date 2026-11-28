// Package vvcact analyzes VVC high-level syntax activation without decoding pixels.
package vvcact

import (
	"io"
	"os"

	"vvcact/internal/vvc"
)

type StreamFormat = vvc.StreamFormat

const (
	FormatAuto           = vvc.FormatAuto
	FormatAnnexB         = vvc.FormatAnnexB
	FormatLengthPrefixed = vvc.FormatLengthPrefixed
)

type Options = vvc.Options
type Report = vvc.Report
type AUInfo = vvc.AUInfo
type APSUse = vvc.APSUse
type ParamSet = vvc.ParamSet
type ParamKey = vvc.ParamKey
type ParameterKind = vvc.ParameterKind
type APSType = vvc.APSType
type Interval = vvc.Interval
type InstanceRef = vvc.InstanceRef
type Reference = vvc.Reference
type Violation = vvc.Violation

const (
	KindPPS    = vvc.KindPPS
	KindSPS    = vvc.KindSPS
	KindAPS    = vvc.KindAPS
	APSALF     = vvc.APSALF
	APSLMCS    = vvc.APSLMCS
	APSScaling = vvc.APSScaling
)

// Analyze parses an auto-detected Annex B or length-prefixed VVC stream.
func Analyze(data []byte) (*Report, error) {
	return vvc.Analyze(data)
}

// AnalyzeWithOptions parses a VVC stream with an explicit container format.
func AnalyzeWithOptions(data []byte, opts Options) (*Report, error) {
	return vvc.AnalyzeWithOptions(data, opts)
}

// AnalyzeReader reads and analyzes a VVC stream from r.
func AnalyzeReader(r io.Reader, opts Options) (*Report, error) {
	return vvc.AnalyzeReader(r, opts)
}

// AnalyzeFile reads and analyzes one VVC elementary stream file.
func AnalyzeFile(path string, opts Options) (*Report, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return vvc.AnalyzeWithOptions(data, opts)
}
