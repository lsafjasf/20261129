package teletext

import (
	"encoding/hex"
	"fmt"
	"strings"
)

const (
	dataUnitNonSubtitle = 0x02
	dataUnitSubtitle    = 0x03
	dataUnitStuffing    = 0xff
	teletextUnitLength  = 0x2c

	framingCodePES = 0xe4
	framingCodeVBI = 0x27
)

type lineIssue struct {
	reason string
}

type textAttrs struct {
	Hidden       bool
	DoubleHeight bool
	Boxed        bool
}

func parseDataLine(pes PESPacket, unitID byte, field []byte) (DataLine, []lineIssue) {
	line := DataLine{
		PESIndex:  pes.Index,
		PESNumber: pes.Number,
		PID:       pes.PID,
		TSIndex:   pes.TSIndex,
		Offset:    pes.Offset,
		UnitID:    unitID,
		Subtitle:  unitID == dataUnitSubtitle,
	}
	if len(field) != teletextUnitLength {
		return line, []lineIssue{{reason: fmt.Sprintf(
			"teletext data unit has %d bytes, want %d", len(field), teletextUnitLength)}}
	}

	line.FieldParity = field[0]&0x20 != 0
	line.LineOffset = int(field[0] & 0x1f)
	line.FramingCode = field[1]

	block, framingOK := decodeTeletextBlock(field[1], field[2:])
	var issues []lineIssue
	if !framingOK {
		issues = append(issues, lineIssue{reason: fmt.Sprintf(
			"unexpected teletext framing code 0x%02x", line.FramingCode)})
	}

	addressA, corrected, okA := Hamming84Decode(block[0])
	if corrected {
		line.CorrectedBits++
	}
	addressB, corrected, okB := Hamming84Decode(block[1])
	if corrected {
		line.CorrectedBits++
	}
	line.Address = [2]byte{block[0], block[1]}
	if !okA || !okB {
		issues = append(issues, lineIssue{reason: "invalid teletext packet address Hamming code"})
	}

	line.Magazine = int(addressA & 0x07)
	if line.Magazine == 0 {
		line.Magazine = 8
	}
	line.Packet = int(addressB) | int(addressA&0x08)<<1
	line.DataHex = hex.EncodeToString(block[2:])
	line.IsHeader = line.Packet == 0

	if line.Packet >= 26 {
		designation, corrected, ok := Hamming84Decode(block[2])
		if corrected {
			line.CorrectedBits++
		}
		if !ok {
			issues = append(issues, lineIssue{reason: "invalid teletext designation code"})
		}
		line.Designation = int(designation)
		return line, issues
	}

	if line.IsHeader {
		headerIssues := decodePageHeader(&line, block[2:])
		issues = append(issues, headerIssues...)
		return line, issues
	}

	text, attrs, badParity := decodeTeletextText(block[2:])
	line.Text = text
	line.Hidden = attrs.Hidden
	line.DoubleHeight = attrs.DoubleHeight
	line.Boxed = attrs.Boxed
	if badParity > 0 {
		issues = append(issues, lineIssue{reason: fmt.Sprintf(
			"teletext row %d has %d parity error(s)", line.Packet, badParity)})
	}
	return line, issues
}

func decodeTeletextBlock(framing byte, raw []byte) ([42]byte, bool) {
	var reversed, direct [42]byte
	for i := range direct {
		direct[i] = raw[i]
		reversed[i] = ReverseBits8(raw[i])
	}

	switch framing {
	case framingCodePES:
		return reversed, true
	case framingCodeVBI:
		return direct, true
	}

	// Non-standard framing: choose the orientation with a valid address.
	_, _, revOK := Hamming84Decode(reversed[0])
	_, _, revOK2 := Hamming84Decode(reversed[1])
	_, _, dirOK := Hamming84Decode(direct[0])
	_, _, dirOK2 := Hamming84Decode(direct[1])
	if revOK && revOK2 {
		return reversed, false
	}
	if dirOK && dirOK2 {
		return direct, false
	}
	return reversed, false
}

func decodePageHeader(line *DataLine, data []byte) []lineIssue {
	var issues []lineIssue
	nibbles := make([]byte, 8)
	for i := range nibbles {
		value, corrected, ok := Hamming84Decode(data[i])
		if corrected {
			line.CorrectedBits++
		}
		if !ok {
			issues = append(issues, lineIssue{reason: fmt.Sprintf(
				"invalid Hamming code in page header byte %d", i+6)})
		}
		nibbles[i] = value
	}

	units := nibbles[0] & 0x0f
	tens := nibbles[1] & 0x0f
	line.PageCode = line.Magazine<<8 | int(tens)<<4 | int(units)
	line.PageNumber = line.Magazine*100 + int(tens)*10 + int(units)

	s1 := nibbles[2] & 0x0f
	s2 := nibbles[3] & 0x07
	s3 := nibbles[4] & 0x0f
	s4 := nibbles[5] & 0x03
	line.Subcode = uint16(s1) | uint16(s2)<<4 | uint16(s3)<<8 | uint16(s4)<<12

	line.Controls = PageControls{
		Erase:          nibbles[3]&0x08 != 0,
		Newsflash:      nibbles[5]&0x04 != 0,
		Subtitle:       nibbles[5]&0x08 != 0,
		SuppressHeader: nibbles[6]&0x01 != 0,
		Update:         nibbles[6]&0x02 != 0,
		Interrupted:    nibbles[6]&0x04 != 0,
		InhibitDisplay: nibbles[6]&0x08 != 0,
		Serial:         nibbles[7]&0x01 != 0,
		NationalOption: int(nibbles[7]>>1) & 0x07,
	}

	text, attrs, badParity := decodeTeletextText(data[8:40])
	line.Text = text
	line.Hidden = attrs.Hidden
	line.DoubleHeight = attrs.DoubleHeight
	line.Boxed = attrs.Boxed
	if badParity > 0 {
		issues = append(issues, lineIssue{reason: fmt.Sprintf(
			"page header has %d parity error(s)", badParity)})
	}
	return issues
}

func decodeTeletextText(data []byte) (string, textAttrs, int) {
	var text strings.Builder
	var attrs textAttrs
	badParity := 0
	concealed := false

	for _, raw := range data {
		value, ok := OddParityDecode(raw)
		if !ok {
			badParity++
			value = raw & 0x7f
		}
		switch {
		case value < 0x20:
			switch {
			case value <= 0x07 || value >= 0x10 && value <= 0x17:
				concealed = false
			case value == 0x0a:
				attrs.Boxed = false
			case value == 0x0b:
				attrs.Boxed = true
			case value == 0x0d || value == 0x0f:
				attrs.DoubleHeight = true
			case value == 0x0c:
				attrs.DoubleHeight = false
			case value == 0x18:
				concealed = true
			}
			continue
		}
		if concealed {
			attrs.Hidden = true
		}
		text.WriteRune(teletextRune(value))
	}
	return strings.TrimRight(text.String(), " "), attrs, badParity
}

func teletextRune(value byte) rune {
	switch value {
	case 0x23:
		return '£'
	case 0x5e:
		return '↑'
	case 0x7b:
		return '¼'
	case 0x7c:
		return '‖'
	case 0x7d:
		return '½'
	case 0x7e:
		return '÷'
	case 0x7f:
		return '■'
	default:
		return rune(value)
	}
}
