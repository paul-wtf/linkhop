package apikeys

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"sync"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/paul-wtf/linkhop/backend-go/internal/db"
)

const (
	KeyPrefixLen = 12
	keySuffixLen = 32
	maxKeyLen    = 128
	alphabet     = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"

	// Each verification holds hashMemory KiB, so this caps memory at 4 x 64 MiB.
	maxConcurrentHashes = 4
)

var (
	hashSlots = make(chan struct{}, maxConcurrentHashes)

	// Hashed with hashKey's parameters, so a prefix miss takes as long as a hit.
	dummyHash = sync.OnceValues(func() (string, error) { return hashKey("dummy") })
)

type Store interface {
	CreateAPIKey(ctx context.Context, arg db.CreateAPIKeyParams) (db.APIKey, error)
	GetActiveAPIKeyByPrefix(ctx context.Context, keyPrefix string) (db.APIKey, error)
	RevokeAPIKey(ctx context.Context, id string) (int64, error)
	ListAPIKeys(ctx context.Context) ([]db.APIKey, error)
}

var _ Store = (*db.Queries)(nil)

type Service struct {
	store  Store
	verify func(encoded, plain string) (bool, error)
}

func New(s Store) *Service {
	return &Service{store: s, verify: verifyKey}
}

func (s *Service) Create(ctx context.Context, note *string, override *int32) (string, db.APIKey, error) {
	plain, err := generateKey()
	if err != nil {
		return "", db.APIKey{}, err
	}
	id, err := newUUID()
	if err != nil {
		return "", db.APIKey{}, err
	}
	hash, err := hashKey(plain)
	if err != nil {
		return "", db.APIKey{}, err
	}
	key, err := s.store.CreateAPIKey(ctx, db.CreateAPIKeyParams{
		ID:                id,
		KeyPrefix:         plain[:KeyPrefixLen],
		KeyHash:           hash,
		Note:              note,
		RateLimitOverride: override,
	})
	if err != nil {
		return "", db.APIKey{}, err
	}
	return plain, key, nil
}

func (s *Service) Verify(ctx context.Context, presented string) (*db.APIKey, error) {
	if n := utf8.RuneCountInString(presented); n < KeyPrefixLen || n > maxKeyLen {
		return nil, nil
	}
	prefix := string([]rune(presented)[:KeyPrefixLen])
	row, err := s.store.GetActiveAPIKeyByPrefix(ctx, prefix)
	if errors.Is(err, pgx.ErrNoRows) {
		dummy, err := dummyHash()
		if err != nil {
			return nil, err
		}
		_, err = s.verifyBounded(ctx, dummy, presented)
		return nil, err
	}
	if err != nil {
		return nil, err
	}
	ok, err := s.verifyBounded(ctx, row.KeyHash, presented)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, nil
	}
	return &row, nil
}

func (s *Service) verifyBounded(ctx context.Context, encoded, plain string) (bool, error) {
	select {
	case hashSlots <- struct{}{}:
		defer func() { <-hashSlots }()
	case <-ctx.Done():
		return false, ctx.Err()
	}
	return s.verify(encoded, plain)
}

func (s *Service) Revoke(ctx context.Context, id string) (int64, error) {
	return s.store.RevokeAPIKey(ctx, id)
}

func (s *Service) List(ctx context.Context) ([]db.APIKey, error) {
	return s.store.ListAPIKeys(ctx)
}

func generateKey() (string, error) {
	body := make([]byte, 0, keySuffixLen)
	buf := make([]byte, keySuffixLen)
	// Bytes from 248 (4*62) up are skipped so the modulo does not favour early characters.
	for len(body) < keySuffixLen {
		if _, err := rand.Read(buf); err != nil {
			return "", err
		}
		for _, b := range buf {
			if b < 248 && len(body) < keySuffixLen {
				body = append(body, alphabet[int(b)%len(alphabet)])
			}
		}
	}
	return "lhk_" + string(body), nil
}

func newUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:]), nil
}
