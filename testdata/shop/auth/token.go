// Package auth handles login tokens.
package auth

import (
	"errors"
	"strconv"
	"strings"
)

// Token is a parsed login token.
type Token struct {
	UserID  string
	Expires int64 // unix seconds
}

// ErrMalformed is returned for badly formed token strings.
var ErrMalformed = errors.New("malformed token")

// ErrNotFound is returned when a token is not stored.
var ErrNotFound = errors.New("token not found")

// Parse turns "user:expiry" into a Token.
func Parse(s string) (*Token, error) {
	parts := strings.Split(s, ":")
	if len(parts) != 2 {
		return nil, ErrMalformed
	}
	exp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return nil, ErrMalformed
	}
	return &Token{UserID: parts[0], Expires: exp}, nil
}

// Valid reports whether the token has not expired.
func (t *Token) Valid(now int64) bool {
	return now < t.Expires
}
