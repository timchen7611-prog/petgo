package biz

import "errors"

// Error is a business failure. HTTP stays 200; Code is the envelope code.
type Error struct {
	Code int
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

func New(code int, msg string) error {
	return &Error{Code: code, Msg: msg}
}

func As(err error) (*Error, bool) {
	var target *Error
	if errors.As(err, &target) {
		return target, true
	}
	return nil, false
}
