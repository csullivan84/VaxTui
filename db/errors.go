package db

import "errors"

var (
	// ErrConflict is an operation on something that already exists.
	ErrConflict = errors.New("conflict")
	// ErrInvalid is an operation with invalid input.
	ErrInvalid = errors.New("invalid")
)
