package db

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	shortIDLength   = 6
	shortIDAttempts = 10
	shortIDAlphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

	uniqueViolation = "23505"
)

var ErrShortIDExhausted = errors.New("no free short id found")

type ConversionSource struct {
	Service string
	Type    string
	ID      string
	URL     string
}

// GetOrCreateShortID must not run inside a transaction: a short-id collision aborts it.
func (q *Queries) GetOrCreateShortID(ctx context.Context, src ConversionSource) (string, error) {
	return q.getOrCreateShortID(ctx, src, generateShortID)
}

func (q *Queries) getOrCreateShortID(ctx context.Context, src ConversionSource, newID func() string) (string, error) {
	existing, err := q.GetShortIDBySource(ctx, GetShortIDBySourceParams{
		SourceService: src.Service,
		SourceType:    src.Type,
		SourceID:      src.ID,
	})
	if err == nil {
		return existing, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}

	for range shortIDAttempts {
		sid, err := q.UpsertConversion(ctx, UpsertConversionParams{
			ShortID:       newID(),
			SourceURL:     src.URL,
			SourceService: src.Service,
			SourceType:    src.Type,
			SourceID:      src.ID,
		})
		if err == nil {
			return sid, nil
		}
		if !isShortIDCollision(err) {
			return "", err
		}
	}
	return "", fmt.Errorf("%w for %s/%s/%s after %d attempts",
		ErrShortIDExhausted, src.Service, src.Type, src.ID, shortIDAttempts)
}

func isShortIDCollision(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == uniqueViolation && pgErr.ConstraintName == "conversions_pkey"
}

func generateShortID() string {
	const unbiasedLimit = 256 - 256%len(shortIDAlphabet)
	id := make([]byte, 0, shortIDLength)
	var b [1]byte
	for len(id) < shortIDLength {
		rand.Read(b[:])
		if int(b[0]) < unbiasedLimit {
			id = append(id, shortIDAlphabet[int(b[0])%len(shortIDAlphabet)])
		}
	}
	return string(id)
}
