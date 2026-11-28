package teletext

// Options controls transport stream demultiplexing.
type Options struct {
	// PID selects one teletext PID. Zero means auto-detect private_stream_1
	// PES packets carrying an EBU data identifier.
	PID int

	// PacketSize is the transport packet size. The default is 188. A value
	// of 192 strips the four-byte M2TS prefix, and 204 strips trailing RS
	// parity bytes.
	PacketSize int
}

// Report is the deterministic result of decoding a transport stream.
type Report struct {
	BytesRead    int64       `json:"bytes_read"`
	TSPackets    int         `json:"ts_packets"`
	SkippedBytes int64       `json:"skipped_bytes"`
	PES          []PESPacket `json:"pes"`
	Lines        []DataLine  `json:"lines"`
	Pages        []Page      `json:"pages"`
	Errors       []PESError  `json:"errors"`
	FirstError   *PESError   `json:"first_error,omitempty"`
}

// PESPacket describes one reassembled teletext PES packet.
type PESPacket struct {
	Index          int     `json:"index"`
	Number         int     `json:"number"`
	PID            uint16  `json:"pid"`
	TSIndex        int     `json:"ts_index"`
	Offset         int64   `json:"offset"`
	Length         int     `json:"length"`
	HeaderLength   int     `json:"header_length"`
	DataIdentifier byte    `json:"data_identifier"`
	DataUnits      int     `json:"data_units"`
	PTS            *uint64 `json:"pts,omitempty"`
	ErrorCount     int     `json:"error_count"`
	FirstError     string  `json:"first_error,omitempty"`
}

// DataLine is one reconstructed EBU Teletext data packet. DataHex contains
// the 40-byte data block in lsb-first transmission order, before Hamming or
// parity field decoding.
type DataLine struct {
	PESIndex      int          `json:"pes_index"`
	PESNumber     int          `json:"pes_number"`
	PID           uint16       `json:"pid"`
	TSIndex       int          `json:"ts_index"`
	Offset        int64        `json:"offset"`
	UnitID        byte         `json:"unit_id"`
	Subtitle      bool         `json:"subtitle"`
	FieldParity   bool         `json:"field_parity"`
	LineOffset    int          `json:"line_offset"`
	FramingCode   byte         `json:"framing_code"`
	Magazine      int          `json:"magazine"`
	Packet        int          `json:"packet"`
	Designation   int          `json:"designation,omitempty"`
	Address       [2]byte      `json:"address"`
	DataHex       string       `json:"data_hex"`
	Text          string       `json:"text"`
	PageNumber    int          `json:"page_number,omitempty"`
	PageCode      int          `json:"page_code,omitempty"`
	Subcode       uint16       `json:"subcode,omitempty"`
	IsHeader      bool         `json:"is_header"`
	CorrectedBits int          `json:"corrected_bits,omitempty"`
	Hidden        bool         `json:"hidden,omitempty"`
	DoubleHeight  bool         `json:"double_height,omitempty"`
	Boxed         bool         `json:"boxed,omitempty"`
	Controls      PageControls `json:"controls,omitempty"`
}

// PageControls is the decoded C4-C14 page header state.
type PageControls struct {
	Erase          bool `json:"erase,omitempty"`
	Newsflash      bool `json:"newsflash,omitempty"`
	Subtitle       bool `json:"subtitle,omitempty"`
	SuppressHeader bool `json:"suppress_header,omitempty"`
	Update         bool `json:"update,omitempty"`
	Interrupted    bool `json:"interrupted,omitempty"`
	InhibitDisplay bool `json:"inhibit_display,omitempty"`
	Serial         bool `json:"serial,omitempty"`
	NationalOption int  `json:"national_option,omitempty"`
}

// PageRow is a single display row held by a teletext page.
type PageRow struct {
	Number       int    `json:"number"`
	Text         string `json:"text"`
	RawHex       string `json:"raw_hex"`
	Hidden       bool   `json:"hidden,omitempty"`
	DoubleHeight bool   `json:"double_height,omitempty"`
	Boxed        bool   `json:"boxed,omitempty"`
	PESIndex     int    `json:"pes_index"`
	PESNumber    int    `json:"pes_number"`
}

// Page is the accumulated state of one teletext page version. A version is
// identified by magazine, page number, and subcode, so dual pages and
// subpages do not overwrite each other.
type Page struct {
	PID            uint16    `json:"pid"`
	Magazine       int       `json:"magazine"`
	Number         int       `json:"number"`
	PageCode       int       `json:"page_code"`
	Subcode        uint16    `json:"subcode"`
	Subtitle       bool      `json:"subtitle"`
	Newsflash      bool      `json:"newsflash"`
	SuppressHeader bool      `json:"suppress_header"`
	Update         bool      `json:"update"`
	Interrupted    bool      `json:"interrupted"`
	InhibitDisplay bool      `json:"inhibit_display"`
	Hidden         bool      `json:"hidden"`
	Serial         bool      `json:"serial"`
	NationalOption int       `json:"national_option"`
	Concealed      bool      `json:"concealed"`
	Rows           []PageRow `json:"rows"`
	Transmissions  int       `json:"transmissions"`
	LastPESIndex   int       `json:"last_pes_index"`
	LastPESNumber  int       `json:"last_pes_number"`
	LastTSIndex    int       `json:"last_ts_index"`
}

// PESError identifies a transport or PES-level error. PESNumber is one-based;
// a zero means the error occurred before a PES packet could be identified.
type PESError struct {
	Kind       string `json:"kind"`
	Reason     string `json:"reason"`
	PESIndex   int    `json:"pes_index"`
	PESNumber  int    `json:"pes_number"`
	PID        uint16 `json:"pid"`
	TSIndex    int    `json:"ts_index"`
	Offset     int64  `json:"offset"`
	DataUnit   int    `json:"data_unit,omitempty"`
	LineOffset int    `json:"line_offset,omitempty"`
}

// FirstErroneousPES returns the PES packet named by FirstError.
func (r *Report) FirstErroneousPES() (*PESPacket, bool) {
	if r == nil || r.FirstError == nil || r.FirstError.PESIndex < 0 {
		return nil, false
	}
	for i := range r.PES {
		if r.PES[i].Index == r.FirstError.PESIndex {
			return &r.PES[i], true
		}
	}
	return nil, false
}
