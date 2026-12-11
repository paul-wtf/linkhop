package adapters

import (
	"context"
	"sync"
	"time"
)

type TokenSource struct {
	Fetch func(ctx context.Context) (token string, ttl time.Duration, err error)

	mu    sync.Mutex
	token string
	exp   time.Time
}

func (s *TokenSource) Token(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.token != "" && time.Until(s.exp) > 30*time.Second {
		return s.token, nil
	}
	token, ttl, err := s.Fetch(ctx)
	if err != nil {
		return "", err
	}
	s.token, s.exp = token, time.Now().Add(ttl)
	return token, nil
}

func (s *TokenSource) Invalidate() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.token = ""
}
