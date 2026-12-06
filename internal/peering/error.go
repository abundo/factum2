package peering

import "fmt"

// StatusError is an application failure with an HTTP status.
type StatusError struct {
	Status  int
	Message string
}

func (e *StatusError) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

func statusErr(status int, msg string) error {
	return &StatusError{Status: status, Message: msg}
}

func statusErrf(status int, format string, args ...any) error {
	return &StatusError{Status: status, Message: fmt.Sprintf(format, args...)}
}
