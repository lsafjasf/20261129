package psipmap

func ac3Languages(payload []byte) []languageRef {
	r := newBitReader(payload)
	if _, err := r.read(3); err != nil { // sample_rate_code
		return nil
	}
	if _, err := r.read(5); err != nil { // bsid
		return nil
	}
	if _, err := r.read(6); err != nil { // bit_rate_code
		return nil
	}
	if _, err := r.read(2); err != nil { // surround_mode
		return nil
	}
	if _, err := r.read(3); err != nil { // bsmod
		return nil
	}
	numChannels, err := r.read(4)
	if err != nil {
		return nil
	}
	if _, err := r.read(1); err != nil { // full_svc
		return nil
	}
	if r.bitsLeft() == 0 {
		return nil
	}
	if err := r.skip(8); err != nil { // deprecated langcod
		return nil
	}
	if numChannels == 0 {
		if r.bitsLeft() < 8 {
			return nil
		}
		if err := r.skip(8); err != nil { // deprecated langcod2
			return nil
		}
	}
	if r.bitsLeft() == 0 {
		return nil
	}
	if err := r.skip(8); err != nil { // mainid/asvc byte
		return nil
	}
	if r.bitsLeft() == 0 {
		return nil
	}
	textLength, err := r.read(7)
	if err != nil {
		return nil
	}
	if _, err := r.read(1); err != nil { // latin1 flag
		return nil
	}
	if _, err := r.readBytes(int(textLength)); err != nil {
		return nil
	}
	if r.bitsLeft() == 0 {
		return nil
	}
	hasPrimary, err := r.read(1)
	if err != nil {
		return nil
	}
	hasSecondary, err := r.read(1)
	if err != nil {
		return nil
	}
	if err := r.skip(6); err != nil {
		return nil
	}
	var refs []languageRef
	if hasPrimary != 0 {
		if code, ok := readLanguageCode(r); ok {
			refs = append(refs, languageRef{Code: code, Role: "ac3-primary"})
		}
	}
	if hasSecondary != 0 {
		if code, ok := readLanguageCode(r); ok {
			refs = append(refs, languageRef{Code: code, Role: "ac3-secondary"})
		}
	}
	return refs
}

func eac3Languages(payload []byte) []languageRef {
	r := newBitReader(payload)
	if err := r.skip(1); err != nil {
		return nil
	}
	bsidFlag, err := r.read(1)
	if err != nil {
		return nil
	}
	mainidFlag, err := r.read(1)
	if err != nil {
		return nil
	}
	asvcFlag, err := r.read(1)
	if err != nil {
		return nil
	}
	if _, err := r.read(1); err != nil { // mixinfoexists
		return nil
	}
	sub1Flag, err := r.read(1)
	if err != nil {
		return nil
	}
	sub2Flag, err := r.read(1)
	if err != nil {
		return nil
	}
	sub3Flag, err := r.read(1)
	if err != nil {
		return nil
	}
	if err := r.skip(1); err != nil {
		return nil
	}
	if _, err := r.read(1); err != nil { // full_service
		return nil
	}
	if _, err := r.read(3); err != nil { // service type
		return nil
	}
	if _, err := r.read(3); err != nil { // channels
		return nil
	}
	if r.bitsLeft() == 0 {
		return nil
	}
	hasPrimary, err := r.read(1)
	if err != nil {
		return nil
	}
	hasSecondary, err := r.read(1)
	if err != nil {
		return nil
	}
	if err := r.skip(1); err != nil {
		return nil
	}
	if err := r.skip(5); err != nil { // bsid value, never a language
		return nil
	}
	if mainidFlag != 0 {
		if err := r.skip(8); err != nil {
			return nil
		}
	}
	if asvcFlag != 0 {
		if err := r.skip(8); err != nil {
			return nil
		}
	}
	for _, present := range []uint64{sub1Flag, sub2Flag, sub3Flag} {
		if present != 0 {
			if err := r.skip(8); err != nil {
				return nil
			}
		}
	}
	_ = bsidFlag // The five bsid bits were already skipped.

	var refs []languageRef
	add := func(present uint64, role string) {
		if present == 0 {
			return
		}
		if code, ok := readLanguageCode(r); ok {
			refs = append(refs, languageRef{Code: code, Role: role})
		}
	}
	add(hasPrimary, "eac3-primary")
	add(hasSecondary, "eac3-secondary")
	add(sub1Flag, "eac3-substream1")
	add(sub2Flag, "eac3-substream2")
	add(sub3Flag, "eac3-substream3")
	return refs
}

func readLanguageCode(r *bitReader) (string, bool) {
	raw, err := r.readBytes(3)
	if err != nil {
		return "", false
	}
	code := normalizeLanguage(string(raw))
	return code, code != ""
}
