package apikeys

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/paul-wtf/linkhop/backend-go/internal/db"
)

type fakeStore struct {
	rows     []db.APIKey
	prefixes []string
}

func (f *fakeStore) CreateAPIKey(_ context.Context, arg db.CreateAPIKeyParams) (db.APIKey, error) {
	row := db.APIKey{
		ID:                arg.ID,
		KeyPrefix:         arg.KeyPrefix,
		KeyHash:           arg.KeyHash,
		Note:              arg.Note,
		CreatedAt:         time.Now(),
		RateLimitOverride: arg.RateLimitOverride,
	}
	f.rows = append(f.rows, row)
	return row, nil
}

func (f *fakeStore) GetActiveAPIKeyByPrefix(_ context.Context, prefix string) (db.APIKey, error) {
	f.prefixes = append(f.prefixes, prefix)
	for _, r := range f.rows {
		if r.KeyPrefix == prefix && r.RevokedAt == nil {
			return r, nil
		}
	}
	return db.APIKey{}, pgx.ErrNoRows
}

func (f *fakeStore) RevokeAPIKey(_ context.Context, id string) (int64, error) {
	for i := range f.rows {
		if f.rows[i].ID == id {
			f.rows[i].RevokedAt = new(time.Now())
			return 1, nil
		}
	}
	return 0, nil
}

func (f *fakeStore) ListAPIKeys(context.Context) ([]db.APIKey, error) {
	return append([]db.APIKey(nil), f.rows...), nil
}

func newTestService() (*Service, *fakeStore) {
	st := &fakeStore{}
	return New(st), st
}

func TestCreateReturnsKeyWithPrefix(t *testing.T) {
	svc, st := newTestService()
	plain, key, err := svc.Create(t.Context(), new("paul"), new(int32(7)))
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^lhk_[A-Za-z0-9]{32}$`).MatchString(plain) {
		t.Fatalf("plain key %q does not match lhk_ + 32 alphanumerics", plain)
	}
	if len(key.KeyPrefix) != KeyPrefixLen || !strings.HasPrefix(plain, key.KeyPrefix) {
		t.Fatalf("prefix %q is not the first %d characters of %q", key.KeyPrefix, KeyPrefixLen, plain)
	}
	if !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(key.ID) {
		t.Fatalf("ID %q is not a UUIDv4", key.ID)
	}
	if key.Note == nil || *key.Note != "paul" || key.RateLimitOverride == nil || *key.RateLimitOverride != 7 {
		t.Fatalf("note and override not stored: %+v", key)
	}
	if strings.Contains(key.KeyHash, plain) || !strings.HasPrefix(key.KeyHash, "$argon2id$v=19$m=65536,t=3,p=4$") {
		t.Fatalf("stored hash %q is not an argon2id hash of the key", key.KeyHash)
	}
	if len(st.rows) != 1 {
		t.Fatalf("store holds %d rows, want 1", len(st.rows))
	}
}

func TestCreateGeneratesDistinctKeys(t *testing.T) {
	svc, _ := newTestService()
	seen := map[string]bool{}
	ids := map[string]bool{}
	for range 5 {
		plain, key, err := svc.Create(t.Context(), nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if seen[plain] || ids[key.ID] {
			t.Fatalf("duplicate key or ID after %d creations", len(seen))
		}
		seen[plain], ids[key.ID] = true, true
	}
}

func TestVerifyCorrectKey(t *testing.T) {
	svc, _ := newTestService()
	plain, created, err := svc.Create(t.Context(), new("x"), nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.Verify(t.Context(), plain)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || got.ID != created.ID {
		t.Fatalf("Verify(plain) = %+v, want key %s", got, created.ID)
	}
}

func TestVerifyWrongKey(t *testing.T) {
	svc, _ := newTestService()
	plain, _, err := svc.Create(t.Context(), new("x"), nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, presented := range map[string]string{
		"unknown prefix": "lhk_wrong0000notvalid",
		"wrong suffix":   plain[:KeyPrefixLen] + strings.Repeat("0", len(plain)-KeyPrefixLen),
		"extra suffix":   plain + "0",
	} {
		got, err := svc.Verify(t.Context(), presented)
		if err != nil || got != nil {
			t.Fatalf("%s: Verify = %+v, %v; want nil, nil", name, got, err)
		}
	}
}

func TestRevokedKeyDoesNotVerify(t *testing.T) {
	svc, _ := newTestService()
	plain, key, err := svc.Create(t.Context(), new("x"), nil)
	if err != nil {
		t.Fatal(err)
	}
	n, err := svc.Revoke(t.Context(), key.ID)
	if err != nil || n != 1 {
		t.Fatalf("Revoke = %d, %v; want 1, nil", n, err)
	}
	got, err := svc.Verify(t.Context(), plain)
	if err != nil || got != nil {
		t.Fatalf("Verify(revoked) = %+v, %v; want nil, nil", got, err)
	}
}

func TestRevokeUnknownIDReturnsZero(t *testing.T) {
	svc, _ := newTestService()
	n, err := svc.Revoke(t.Context(), "00000000-0000-4000-8000-000000000000")
	if err != nil || n != 0 {
		t.Fatalf("Revoke(unknown) = %d, %v; want 0, nil", n, err)
	}
}

func TestListAndRevoke(t *testing.T) {
	svc, _ := newTestService()
	_, a, err := svc.Create(t.Context(), new("a"), nil)
	if err != nil {
		t.Fatal(err)
	}
	_, b, err := svc.Create(t.Context(), new("b"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Revoke(t.Context(), a.ID); err != nil {
		t.Fatal(err)
	}
	keys, err := svc.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 2 {
		t.Fatalf("List returned %d keys, want 2 (revoked ones included)", len(keys))
	}
	var active []db.APIKey
	for _, k := range keys {
		if k.RevokedAt == nil {
			active = append(active, k)
		}
	}
	if len(active) != 1 || active[0].ID != b.ID {
		t.Fatalf("active keys = %+v, want only %s", active, b.ID)
	}
}

func TestVerifyRejectsOutOfRangeLengthsWithoutTouchingTheStore(t *testing.T) {
	svc, st := newTestService()
	if _, _, err := svc.Create(t.Context(), new("x"), nil); err != nil {
		t.Fatal(err)
	}
	for name, presented := range map[string]string{
		"empty":                 "",
		"11 characters":         "lhk_1234567",
		"11 multibyte":          strings.Repeat("é", 11),
		"129 characters":        "lhk_" + strings.Repeat("A", 125),
		"10000 characters":      "lhk_" + strings.Repeat("A", 9996),
		"oversized multibyte":   strings.Repeat("é", 129),
		"oversized, real start": "lhk_" + strings.Repeat("A", 200),
	} {
		got, err := svc.Verify(t.Context(), presented)
		if err != nil || got != nil {
			t.Fatalf("%s: Verify = %+v, %v; want nil, nil", name, got, err)
		}
	}
	if len(st.prefixes) != 0 {
		t.Fatalf("store was queried with %q for out-of-range input", st.prefixes)
	}
}

func TestVerifyAcceptsLengthBounds(t *testing.T) {
	svc, st := newTestService()
	for _, n := range []int{12, 128} {
		presented := "lhk_" + strings.Repeat("A", n-4)
		if got, err := svc.Verify(t.Context(), presented); err != nil || got != nil {
			t.Fatalf("%d characters: Verify = %+v, %v; want nil, nil", n, got, err)
		}
	}
	if len(st.prefixes) != 2 {
		t.Fatalf("store queried %d times, want 2 (both lengths are in range)", len(st.prefixes))
	}
}

func TestVerifyCutsThePrefixAtACharacterBoundary(t *testing.T) {
	svc, st := newTestService()
	if _, err := svc.Verify(t.Context(), "lhk_"+strings.Repeat("é", 20)); err != nil {
		t.Fatal(err)
	}
	if len(st.prefixes) != 1 || !utf8.ValidString(st.prefixes[0]) || utf8.RuneCountInString(st.prefixes[0]) != KeyPrefixLen {
		t.Fatalf("store queried with %q, want one valid prefix of %d characters", st.prefixes, KeyPrefixLen)
	}
}

func TestVerifyRunsArgon2OnUnknownPrefix(t *testing.T) {
	svc, _ := newTestService()
	var hashes []string
	svc.verify = func(encoded, plain string) (bool, error) {
		hashes = append(hashes, encoded)
		return verifyKey(encoded, plain)
	}

	got, err := svc.Verify(t.Context(), "lhk_no_such_prefix_exists_for_sure")
	if err != nil || got != nil {
		t.Fatalf("Verify = %+v, %v; want nil, nil", got, err)
	}
	if len(hashes) != 1 {
		t.Fatalf("argon2 ran %d times for a prefix miss, want 1", len(hashes))
	}
	if !strings.HasPrefix(hashes[0], "$argon2id$v=19$m=65536,t=3,p=4$") {
		t.Fatalf("dummy hash %q does not use the real hashes' cost parameters", hashes[0])
	}
}
