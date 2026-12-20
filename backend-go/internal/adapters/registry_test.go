package adapters_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

type stubAdapter struct{ id string }

func (s stubAdapter) ServiceID() string                   { return s.id }
func (s stubAdapter) Capabilities() adapters.Capabilities { return adapters.Capabilities{} }
func (s stubAdapter) Resolve(context.Context, adapters.ParsedURL) (*models.ResolvedContent, error) {
	return nil, nil
}
func (s stubAdapter) Search(context.Context, models.ResolvedContent, models.ContentType) ([]models.SearchHit, error) {
	return nil, nil
}

func TestRegistryKeepsRegistrationOrder(t *testing.T) {
	r := adapters.NewRegistry(stubAdapter{"spotify"}, stubAdapter{"deezer"}, stubAdapter{"tidal"})
	if got := r.IDs(); !slices.Equal(got, []string{"spotify", "deezer", "tidal"}) {
		t.Fatalf("IDs() = %v", got)
	}
	if r.Len() != 3 {
		t.Fatalf("Len() = %d", r.Len())
	}
	if got := r.Fingerprint(); got != "deezer+spotify+tidal" {
		t.Fatalf("Fingerprint() = %q", got)
	}
}

func TestRegistryGet(t *testing.T) {
	r := adapters.NewRegistry(stubAdapter{"spotify"}, stubAdapter{"deezer"})
	a, ok := r.Get("deezer")
	if !ok || a.ServiceID() != "deezer" {
		t.Fatalf("Get(deezer) = %v, %v", a, ok)
	}
	if _, ok := r.Get("tidal"); ok {
		t.Fatal("Get(tidal) reported present")
	}
}

func TestRegistryIDsReturnsCopy(t *testing.T) {
	r := adapters.NewRegistry(stubAdapter{"spotify"}, stubAdapter{"deezer"})
	ids := r.IDs()
	ids[0] = "mutated"
	if got := r.IDs(); got[0] != "spotify" {
		t.Fatalf("IDs() exposes internal slice: %v", got)
	}
}

func TestNewRegistryPanicsOnDuplicateID(t *testing.T) {
	defer func() {
		v := recover()
		if v == nil {
			t.Fatal("no panic")
		}
		if msg, ok := v.(string); !ok || !strings.Contains(msg, `"deezer"`) {
			t.Fatalf("panic value = %v, want a message naming deezer", v)
		}
	}()
	adapters.NewRegistry(stubAdapter{"deezer"}, stubAdapter{"tidal"}, stubAdapter{"deezer"})
}

func TestRegistryEmpty(t *testing.T) {
	r := adapters.NewRegistry()
	if r.Len() != 0 || len(r.IDs()) != 0 || r.Fingerprint() != "" {
		t.Fatalf("empty registry: %d %v %q", r.Len(), r.IDs(), r.Fingerprint())
	}
}
