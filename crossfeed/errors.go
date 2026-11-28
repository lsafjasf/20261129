package crossfeed

// cfgError describes an invalid processor configuration or call argument.
type cfgError struct{ msg string }

func (e cfgError) Error() string { return "crossfeed: " + e.msg }

func errInvalid(msg string) error { return cfgError{msg: msg} }
