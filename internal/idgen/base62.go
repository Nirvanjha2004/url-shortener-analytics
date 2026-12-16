package idgen

import (
	"errors"
	"fmt"
	"strings"
)

const base62Alphabet = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"

var ErrInvalidBase62 = errors.New("invalid base62 character")

// EncodeBase62 converts a non-negative integer into a Base62 string using [0-9a-zA-Z].
func EncodeBase62(n uint64) string {
	if n == 0 {
		return "0"
	}

	var buf [11]byte // max uint64 in base62 is 11 chars
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = base62Alphabet[n%62]
		n /= 62
	}
	return string(buf[i:])
}

// DecodeBase62 converts a Base62 string back into its uint64 value.
func DecodeBase62(s string) (uint64, error) {
	if s == "" {
		return 0, fmt.Errorf("%w: empty string", ErrInvalidBase62)
	}

	var result uint64
	for i := 0; i < len(s); i++ {
		idx := strings.IndexByte(base62Alphabet, s[i])
		if idx < 0 {
			return 0, fmt.Errorf("%w: %q", ErrInvalidBase62, s[i])
		}
		result = result*62 + uint64(idx)
	}
	return result, nil
}
