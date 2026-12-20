package models_test

import (
	"strings"
	"testing"

	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

func TestZeroValuesMarshalEmptyArrays(t *testing.T) {
	tests := []struct {
		name string
		v    any
		want []string
	}{
		{"SourceContent", models.SourceContent{}, []string{`"artists":[]`}},
		{"SearchResult", models.SearchResult{}, []string{`"artists":[]`}},
		{"SearchResponse", models.SearchResponse{}, []string{`"results":[]`}},
		{"ServiceInfo", models.ServiceInfo{}, []string{`"capabilities":[]`}},
		{"ServicesResponse", models.ServicesResponse{}, []string{`"services":[]`}},
		{"BatchConvertResponse", models.BatchConvertResponse{}, []string{`"items":[]`}},
		{"PlaylistTrackResult", models.PlaylistTrackResult{}, []string{`"artists":[]`}},
		{"PlaylistResponse", models.PlaylistResponse{}, []string{`"tracks":[]`}},
		{"ConvertResponse", models.ConvertResponse{}, []string{`"targets":{}`, `"artists":[]`}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b, err := models.Marshal(tc.v)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range tc.want {
				if !strings.Contains(string(b), want) {
					t.Errorf("missing %s in %s", want, b)
				}
			}
		})
	}
}

func TestZeroTargetResultMarshalsNullLists(t *testing.T) {
	b, err := models.Marshal(models.TargetResult{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"artists":null`, `"alternatives":null`, `"url":null`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("missing %s in %s", want, b)
		}
	}
}

func TestTargetResultEmptyListsStayEmpty(t *testing.T) {
	b, err := models.Marshal(models.TargetResult{Artists: []string{}, Alternatives: []models.TargetResult{}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"artists":[]`, `"alternatives":[]`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("missing %s in %s", want, b)
		}
	}
}

func TestAlternativesKeepNullListsInside(t *testing.T) {
	r := models.TargetResult{
		Status:       models.StatusOK,
		Alternatives: []models.TargetResult{{Status: models.StatusOKLow}},
	}
	b, err := models.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"alternatives":[{"status":"ok_low","url":null,"confidence":null,"match":null,"message":null,"title":null,"artists":null,"alternatives":null}]`) {
		t.Fatalf("nested alternative: %s", b)
	}
}

func TestTargetResultInTargetMapKeepsNullLists(t *testing.T) {
	var m models.TargetMap
	m.Set("tidal", models.TargetResult{Status: models.StatusNotFound})
	b, err := models.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"artists":null,"alternatives":null`) {
		t.Fatalf("got %s", b)
	}
}

func TestUnmarshalRoundTrip(t *testing.T) {
	in := models.ConvertResponse{
		Source: models.SourceContent{Service: "spotify", ContentType: models.ContentTypeTrack, ID: "1", Artists: []string{"a"}},
	}
	in.Targets.Set("tidal", models.TargetResult{Status: models.StatusNotFound})
	in.Targets.Set("deezer", models.TargetResult{Status: models.StatusOK, Artists: []string{"x"}})
	b, err := models.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out models.ConvertResponse
	if err := models.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if got := out.Targets.Keys(); len(got) != 2 || got[0] != "tidal" || got[1] != "deezer" {
		t.Fatalf("Keys() = %v", got)
	}
	if r, _ := out.Targets.Get("tidal"); r.Artists != nil || r.Alternatives != nil {
		t.Fatalf("null lists did not decode to nil: %+v", r)
	}
	if out.Source.Artists[0] != "a" {
		t.Fatalf("source = %+v", out.Source)
	}
}
