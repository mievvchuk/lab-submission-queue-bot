// Package apperr описує очікувані помилки, текст яких можна показати студенту.
package apperr

import (
	"errors"
	"fmt"
)

type Kind int

const (
	Invalid Kind = iota
	Unauthorized
	Forbidden
	NotFound
	Conflict // Дані змінилися, поки користувач дивився на старий екран.
	Unavailable
)

type Error struct {
	Kind    Kind
	Code    string // Машинна причина для Mini App, коли самого статусу замало.
	Message string
}

func (e *Error) Error() string { return e.Message }

func New(kind Kind, format string, args ...any) *Error {
	return &Error{Kind: kind, Message: fmt.Sprintf(format, args...)}
}

func WithCode(kind Kind, code, message string) *Error {
	return &Error{Kind: kind, Code: code, Message: message}
}

// Message повертає текст для користувача або false, якщо помилка внутрішня.
func Message(err error) (string, bool) {
	var expected *Error
	if errors.As(err, &expected) {
		return expected.Message, true
	}
	return "", false
}

func Is(err error, kind Kind) bool {
	var expected *Error
	return errors.As(err, &expected) && expected.Kind == kind
}

// CodeOf повертає код очікуваної помилки або порожній рядок.
func CodeOf(err error) string {
	var expected *Error
	if errors.As(err, &expected) {
		return expected.Code
	}
	return ""
}
