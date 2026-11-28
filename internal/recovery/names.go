package recovery

import "strconv"

func hexSSRC(ssrc uint32) string {
	return strconv.FormatUint(uint64(ssrc), 16)
}
