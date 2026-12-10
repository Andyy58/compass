package auth

// Store looks up tokens by user ID.
type Store interface {
	Get(id string) (*Token, error)
}

// MemStore is an in-memory Store, used in tests and demos.
type MemStore struct {
	tokens map[string]*Token
}

func (m *MemStore) Get(id string) (*Token, error) {
	t, ok := m.tokens[id]
	if !ok {
		return nil, ErrNotFound
	}
	return t, nil
}
