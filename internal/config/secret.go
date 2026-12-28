package config

import (
	"fmt"
	"io"
)

const redacted = "[REDACTED]"

// Secret is a string that hides its value when printed, logged or marshaled.
// Call Reveal to get the real value.
type Secret string

// Reveal returns the real value.
func (s Secret) Reveal() string { return string(s) }

// String implements fmt.Stringer. An empty secret stays empty, so logs still show
// whether it was set.
func (s Secret) String() string {
	if s == "" {
		return ""
	}
	return redacted
}

// Format implements fmt.Formatter. Stringer alone is not enough: verbs such as %d
// and %#v would bypass it and print the value.
func (s Secret) Format(f fmt.State, _ rune) {
	_, _ = io.WriteString(f, s.String())
}

// MarshalText implements encoding.TextMarshaler, which covers JSON and slog.
func (s Secret) MarshalText() ([]byte, error) {
	return []byte(s.String()), nil
}
