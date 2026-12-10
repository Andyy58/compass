package db

import "example.com/shop/auth"

// DBStore keeps tokens in a database table.
type DBStore struct {
	rows map[string]*auth.Token // stand-in for a real database
}

func New() *DBStore { return &DBStore{rows: map[string]*auth.Token{}} }

func (d *DBStore) Get(id string) (*auth.Token, error) {
	t, ok := d.rows[id]
	if !ok {
		return nil, auth.ErrNotFound
	}
	return t, nil
}
