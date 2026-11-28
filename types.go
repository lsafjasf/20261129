package cenc

import (
	"encoding/hex"
	"errors"
	"fmt"
)

// KeyID is the 128-bit CENC key identifier stored in tenc or seig.
type KeyID [16]byte

func (k KeyID) String() string { return hex.EncodeToString(k[:]) }

// EncryptionParams are the parameters that apply to one sample. They normally
// come from tenc and are overridden by the sample's seig group entry.
type EncryptionParams struct {
	Scheme         string
	IsProtected    bool
	IVSize         uint8
	ConstantIV     []byte
	KID            KeyID
	CryptByteBlock uint8
	SkipByteBlock  uint8
}

// Subsample is one clear/ciphertext pair in a CENC sample.
type Subsample struct {
	ClearBytes     uint16
	ProtectedBytes uint32
}

// IntervalKind identifies what part of a sample an interval describes.
type IntervalKind string

const (
	IntervalClear     IntervalKind = "clear"
	IntervalProtected IntervalKind = "protected"
)

// Interval is a byte range in a sample. SampleOffset is relative to the first
// byte of the sample and FileOffset is absolute in the input file.
type Interval struct {
	Kind         IntervalKind
	SampleOffset int64
	FileOffset   int64
	Length       int64
}

// Sample contains one sample's location, CENC metadata and derived ranges.
type Sample struct {
	TrackID        uint32
	Number         int
	DataOffset     int64
	Size           uint32
	IV             []byte
	Subsamples     []Subsample
	Params         EncryptionParams
	KeyIndex       int
	Intervals      []Interval
	ClearBytes     uint64
	ProtectedBytes uint64
	TrailingClear  uint64
}

// Track contains track-level encryption defaults and seig descriptions.
type Track struct {
	ID                uint32
	Scheme            string
	DefaultEncryption EncryptionParams
	HasEncryption     bool
	SampleGroups      map[string]*SampleGroup
}

// SampleGroup is a parsed sgpd entry list plus its sbgp mapping.
type SampleGroup struct {
	GroupingType string
	Entries      []EncryptionParams
	Mapping      []GroupMapping
}

// GroupMapping maps a run of samples to a one-based sgpd entry index. Zero
// means the samples use the track default.
type GroupMapping struct {
	SampleCount uint32
	Index       uint32
}

// Fragment is one moof and the sample runs described by its traf.
type Fragment struct {
	MoofOffset int64
	TrackID    uint32
	Samples    []*Sample
}

// File is the decoded CENC metadata.
type File struct {
	Data      []byte
	Tracks    map[uint32]*Track
	Fragments []*Fragment
	Samples   []*Sample
	KeyIDs    []KeyID
	Warnings  []string
	trex      map[uint32]trexDefaults
}

// Key is one local decryption key and the KID it belongs to.
type Key struct {
	KID KeyID
	Key []byte
}

// KeyRing maps CENC KIDs to local AES-128 keys.
type KeyRing struct {
	byKID map[KeyID][]byte
}

func NewKeyRing(keys ...Key) (*KeyRing, error) {
	kr := &KeyRing{byKID: make(map[KeyID][]byte)}
	for _, key := range keys {
		if err := kr.Add(key.KID, key.Key); err != nil {
			return nil, err
		}
	}
	return kr, nil
}

func (kr *KeyRing) Add(kid KeyID, key []byte) error {
	if len(key) != 16 {
		return fmt.Errorf("AES-128 key must be 16 bytes, got %d", len(key))
	}
	if kr == nil {
		return errors.New("nil key ring")
	}
	if kr.byKID == nil {
		kr.byKID = make(map[KeyID][]byte)
	}
	copied := append([]byte(nil), key...)
	kr.byKID[kid] = copied
	return nil
}

func (kr *KeyRing) Lookup(kid KeyID) ([]byte, bool) {
	if kr == nil {
		return nil, false
	}
	key, ok := kr.byKID[kid]
	return key, ok
}
