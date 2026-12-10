package api

import (
	"time"

	"example.com/shop/auth"
)

// Server answers login requests.
type Server struct {
	Store auth.Store
}

// HandleLogin checks a raw token and returns the stored user ID.
func (s *Server) HandleLogin(raw string) (string, error) {
	tok, err := auth.Parse(raw)
	if err != nil {
		return "", err
	}
	if !tok.Valid(time.Now().Unix()) {
		return "", auth.ErrMalformed
	}
	stored, err := s.Store.Get(tok.UserID)
	if err != nil {
		return "", err
	}
	return stored.UserID, nil
}
