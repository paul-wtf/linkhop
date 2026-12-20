package models_test

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

func TestTargetMapMarshalKeepsInsertionOrder(t *testing.T) {
	var m models.TargetMap
	m.Set("tidal", models.TargetResult{Status: models.StatusOK})
	m.Set("deezer", models.TargetResult{Status: models.StatusNotFound})
	m.Set("apple_music", models.TargetResult{Status: models.StatusError})
	b, err := models.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^\{"tidal":.*"deezer":.*"apple_music":`).Match(b) {
		t.Fatalf("order lost: %s", b)
	}
}

func TestTargetMapEncodingStdlibV1KeepsOrder(t *testing.T) {
	var m models.TargetMap
	m.Set("tidal", models.TargetResult{Status: models.StatusOK})
	m.Set("deezer", models.TargetResult{Status: models.StatusNotFound})
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^\{"tidal":.*"deezer":`).Match(b) {
		t.Fatalf("order lost: %s", b)
	}
	var back models.TargetMap
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if got := back.Keys(); !slices.Equal(got, []string{"tidal", "deezer"}) {
		t.Fatalf("Keys() = %v", got)
	}
}

func TestTargetMapMarshalEmptyIsObject(t *testing.T) {
	var m models.TargetMap
	b, err := models.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `{}` {
		t.Fatalf("got %s, want {}", b)
	}
	b, err = models.Marshal(models.ConvertResponse{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"targets":{}`) {
		t.Fatalf("targets not an empty object: %s", b)
	}
}

func TestTargetMapRoundTripKeepsDocumentOrder(t *testing.T) {
	in := `{"b":{"status":"ok","url":"https://b"},"a":{"status":"not_found"},"c":{"status":"error","message":"x"}}`
	var m models.TargetMap
	if err := models.Unmarshal([]byte(in), &m); err != nil {
		t.Fatal(err)
	}
	if got := m.Keys(); !slices.Equal(got, []string{"b", "a", "c"}) {
		t.Fatalf("Keys() = %v", got)
	}
	if m.Len() != 3 {
		t.Fatalf("Len() = %d", m.Len())
	}
	r, ok := m.Get("b")
	if !ok || r.Status != models.StatusOK || r.URL == nil || *r.URL != "https://b" {
		t.Fatalf("Get(b) = %+v, %v", r, ok)
	}
	out, err := models.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var again models.TargetMap
	if err := models.Unmarshal(out, &again); err != nil {
		t.Fatal(err)
	}
	if got := again.Keys(); !slices.Equal(got, []string{"b", "a", "c"}) {
		t.Fatalf("re-decoded Keys() = %v from %s", got, out)
	}
}

func TestTargetMapUnmarshalReplacesPreviousContent(t *testing.T) {
	var m models.TargetMap
	m.Set("old", models.TargetResult{Status: models.StatusOK})
	if err := models.Unmarshal([]byte(`{"new":{"status":"ok"}}`), &m); err != nil {
		t.Fatal(err)
	}
	if got := m.Keys(); !slices.Equal(got, []string{"new"}) {
		t.Fatalf("Keys() = %v", got)
	}
}

func TestTargetMapUnmarshalNullKeepsContent(t *testing.T) {
	var m models.TargetMap
	m.Set("old", models.TargetResult{Status: models.StatusOK})
	if err := models.Unmarshal([]byte(`null`), &m); err != nil {
		t.Fatal(err)
	}
	if got := m.Keys(); !slices.Equal(got, []string{"old"}) {
		t.Fatalf("Keys() = %v", got)
	}
}

func TestTargetMapUnmarshalRejectsNonObject(t *testing.T) {
	var m models.TargetMap
	if err := models.Unmarshal([]byte(`[1]`), &m); err == nil {
		t.Fatal("want error for array")
	}
	if err := models.Unmarshal([]byte(`{"a":{"status":1}}`), &m); err == nil {
		t.Fatal("want error for bad value")
	}
}

func TestTargetMapSetExistingKeepsPosition(t *testing.T) {
	var m models.TargetMap
	m.Set("a", models.TargetResult{Status: models.StatusError})
	m.Set("b", models.TargetResult{Status: models.StatusError})
	m.Set("a", models.TargetResult{Status: models.StatusOK})
	if got := m.Keys(); !slices.Equal(got, []string{"a", "b"}) {
		t.Fatalf("Keys() = %v", got)
	}
	if r, _ := m.Get("a"); r.Status != models.StatusOK {
		t.Fatalf("Get(a) = %+v", r)
	}
	if _, ok := m.Get("missing"); ok {
		t.Fatal("Get(missing) reported present")
	}
}

func TestTargetMapAllIteratesInOrder(t *testing.T) {
	var m models.TargetMap
	m.Set("z", models.TargetResult{Status: models.StatusOK})
	m.Set("y", models.TargetResult{Status: models.StatusNotFound})
	var keys []string
	for k, r := range m.All() {
		keys = append(keys, k+":"+string(r.Status))
	}
	if !slices.Equal(keys, []string{"z:ok", "y:not_found"}) {
		t.Fatalf("All() = %v", keys)
	}
}

func TestTargetMapFilter(t *testing.T) {
	var m models.TargetMap
	m.Set("a", models.TargetResult{Status: models.StatusOK})
	m.Set("b", models.TargetResult{Status: models.StatusOK})
	m.Set("c", models.TargetResult{Status: models.StatusOK})
	f := m.Filter(func(k string) bool { return k != "b" })
	if got := f.Keys(); !slices.Equal(got, []string{"a", "c"}) {
		t.Fatalf("Keys() = %v", got)
	}
	if m.Len() != 3 {
		t.Fatalf("Filter mutated the receiver: Len() = %d", m.Len())
	}
	f.Set("d", models.TargetResult{Status: models.StatusOK})
	if _, ok := m.Get("d"); ok {
		t.Fatal("Filter result shares storage with the receiver")
	}
}

func TestSearchAndServicesResponseFieldNames(t *testing.T) {
	b, err := models.Marshal(models.SearchResponse{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"results":`) {
		t.Fatalf("SearchResponse: %s", b)
	}
	b, err = models.Marshal(models.ServicesResponse{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"services":`) {
		t.Fatalf("ServicesResponse: %s", b)
	}
}

func TestBatchConvertRequestShareDefaultsFalse(t *testing.T) {
	var req models.BatchConvertRequest
	if err := models.Unmarshal([]byte(`{"urls":["https://x"]}`), &req); err != nil {
		t.Fatal(err)
	}
	if req.Share {
		t.Fatal("Share should default to false")
	}
	if err := models.Unmarshal([]byte(`{"share":true}`), &req); err != nil {
		t.Fatal(err)
	}
	if !req.Share {
		t.Fatal("Share should decode true")
	}
}
