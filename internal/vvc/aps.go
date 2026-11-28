package vvc

import (
	"fmt"
	"strings"
)

func parseAPSIDs(rbsp []byte) (APSType, uint8, error) {
	br := newBitReader(rbsp)
	code, err := readU8(br, 3)
	if err != nil {
		return "", 0, fmt.Errorf("aps_params_type: %w", err)
	}
	id, err := readU8(br, 5)
	if err != nil {
		return "", 0, fmt.Errorf("aps_adaptation_parameter_set_id: %w", err)
	}
	typ, ok := apsTypeFromCode(code)
	if !ok {
		typ = APSType(strings.ToUpper(fmt.Sprintf("RESERVED_%d", code)))
	}
	return typ, id, nil
}
