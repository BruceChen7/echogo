package omni

// Error carries a user-facing message for local recognition failures, with an optional cause.
type Error struct {
	Msg string
	Err error
}

func (e *Error) Error() string {
	if e.Err != nil && e.Msg == "" {
		return e.Err.Error()
	}
	return e.Msg
}
func (e *Error) Unwrap() error { return e.Err }
