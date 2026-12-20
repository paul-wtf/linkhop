package server

import (
	"slices"
	"strings"
	"testing"

	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

type jsonObject = map[string]any

func firstItem() any {
	type Item struct {
		A string `json:"a"`
	}
	return Item{}
}

func secondItem() any {
	type Item struct {
		B int `json:"b"`
	}
	return Item{}
}

func TestSpecRejectsSchemaNameCollision(t *testing.T) {
	_, err := buildSpec("test", []any{firstItem(), secondItem()}, nil)
	if err == nil || !strings.Contains(err.Error(), `"Item"`) {
		t.Fatalf("err = %v, want a collision on Item", err)
	}
	if _, err := buildSpec("test", []any{firstItem(), firstItem()}, nil); err != nil {
		t.Errorf("same type twice: %v", err)
	}
}

func decodeSpec(t *testing.T) jsonObject {
	t.Helper()
	b, err := Spec("test")
	if err != nil {
		t.Fatal(err)
	}
	var spec jsonObject
	if err := models.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	return spec
}

func dig(t *testing.T, v any, path ...string) any {
	t.Helper()
	for i, key := range path {
		obj, ok := v.(jsonObject)
		if !ok {
			t.Fatalf("%v is not an object", path[:i])
		}
		if v, ok = obj[key]; !ok {
			t.Fatalf("%v missing", path[:i+1])
		}
	}
	return v
}

func schemaOf(t *testing.T, spec jsonObject, name string) jsonObject {
	t.Helper()
	return dig(t, spec, "components", "schemas", name).(jsonObject)
}

func stringsOf(v any) []string {
	var out []string
	if list, ok := v.([]any); ok {
		for _, item := range list {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
	}
	if s, ok := v.(string); ok {
		out = append(out, s)
	}
	return out
}

func TestSpecSchemaNames(t *testing.T) {
	spec := decodeSpec(t)
	if got := spec["openapi"]; got != "3.1.0" {
		t.Errorf("openapi = %v", got)
	}
	if got := dig(t, spec, "info", "title"); got != "linkhop" {
		t.Errorf("title = %v", got)
	}
	if got := dig(t, spec, "info", "version"); got != "test" {
		t.Errorf("version = %v", got)
	}

	want := []string{
		"ConvertResponse", "ServicesResponse", "ServiceInfo", "TargetResult", "SearchResponse",
		"SearchResult", "BatchConvertItem", "BatchConvertResponse", "BatchConvertRequest",
		"PlaylistMeta", "PlaylistTrackResult", "PlaylistResponse", "SourceContent", "CacheInfo",
		"ShareInfo", "ErrorBody", "HealthResponse", "ErrorResponse",
	}
	var got []string
	for name := range dig(t, spec, "components", "schemas").(jsonObject) {
		got = append(got, name)
	}
	if slices.Sort(got); !slices.Equal(got, slices.Sorted(slices.Values(want))) {
		t.Errorf("schemas = %v, want %v", got, want)
	}

	targets := dig(t, schemaOf(t, spec, "ConvertResponse"), "properties", "targets").(jsonObject)
	if got := stringsOf(targets["type"]); !slices.Equal(got, []string{"object"}) {
		t.Errorf("targets type = %v, want object", got)
	}
	if got := dig(t, targets, "additionalProperties", "$ref"); got != "#/components/schemas/TargetResult" {
		t.Errorf("targets additionalProperties = %v", got)
	}

	alternatives := dig(t, schemaOf(t, spec, "TargetResult"), "properties", "alternatives").(jsonObject)
	if got := stringsOf(alternatives["type"]); !slices.Contains(got, "array") || !slices.Contains(got, "null") {
		t.Errorf("alternatives type = %v, want array and null", got)
	}
	if got := dig(t, alternatives, "items", "$ref"); got != "#/components/schemas/TargetResult" {
		t.Errorf("alternatives items = %v", got)
	}
}

func TestSpecFollowsPydanticRequiredAndNullable(t *testing.T) {
	spec := decodeSpec(t)

	required := func(schema string) []string {
		return stringsOf(schemaOf(t, spec, schema)["required"])
	}
	prop := func(schema, name string) jsonObject {
		return dig(t, schemaOf(t, spec, schema), "properties", name).(jsonObject)
	}

	wantRequired := map[string][]string{
		"SourceContent":        {"service", "type", "id", "url", "title", "artists"},
		"TargetResult":         {"status"},
		"ConvertResponse":      {"source", "targets", "cache"},
		"SearchResult":         {"service", "type", "url", "title", "artists"},
		"ServiceInfo":          {"id", "name", "capabilities"},
		"HealthResponse":       {"status", "redis", "postgres"},
		"ErrorBody":            {"code", "message"},
		"BatchConvertRequest":  nil,
		"BatchConvertItem":     {"url", "status"},
		"BatchConvertResponse": {"items"},
		"PlaylistMeta":         {"service", "id", "url", "title", "total_tracks", "limit"},
		"PlaylistTrackResult":  {"index", "url", "title", "artists", "status"},
		"PlaylistResponse":     {"playlist", "tracks"},
	}
	for schema, want := range wantRequired {
		got := slices.Sorted(slices.Values(required(schema)))
		if !slices.Equal(got, slices.Sorted(slices.Values(want))) {
			t.Errorf("%s required = %v, want %v", schema, got, want)
		}
	}

	if got := stringsOf(prop("SourceContent", "artists")["type"]); !slices.Equal(got, []string{"array"}) {
		t.Errorf("SourceContent.artists type = %v, want array only", got)
	}
	if got := stringsOf(prop("SourceContent", "album")["type"]); !slices.Contains(got, "null") {
		t.Errorf("SourceContent.album type = %v, want nullable", got)
	}
	if got := prop("SourceContent", "artwork")["default"]; got != "" {
		t.Errorf("SourceContent.artwork default = %#v, want empty string", got)
	}
	if got := prop("BatchConvertRequest", "share")["default"]; got != false {
		t.Errorf("BatchConvertRequest.share default = %#v, want false", got)
	}

	share := prop("ConvertResponse", "share")
	var refs, nulls int
	alternativesOf, _ := share["anyOf"].([]any)
	for _, alt := range alternativesOf {
		switch {
		case alt.(jsonObject)["$ref"] == "#/components/schemas/ShareInfo":
			refs++
		case alt.(jsonObject)["type"] == "null":
			nulls++
		}
	}
	if refs != 1 || nulls != 1 {
		t.Errorf("ConvertResponse.share = %v, want anyOf ShareInfo and null", share)
	}
	for _, p := range []jsonObject{share, prop("BatchConvertItem", "result"), prop("PlaylistTrackResult", "error")} {
		if _, ok := p["type"]; ok {
			t.Errorf("nullable reference %v has a type beside anyOf, which rules out null", p)
		}
		alts, _ := p["anyOf"].([]any)
		for _, alt := range alts {
			if o := alt.(jsonObject); o["$ref"] != nil && o["type"] != nil {
				t.Errorf("reference %v carries a type", o)
			}
		}
	}

	if got := stringsOf(prop("TargetResult", "status")["enum"]); !slices.Equal(got, []string{"ok", "ok_low", "not_found", "error"}) {
		t.Errorf("TargetResult.status enum = %v", got)
	}
	match := prop("TargetResult", "match")
	if enum, _ := match["enum"].([]any); len(enum) != 4 || !slices.Contains(enum, nil) {
		t.Errorf("TargetResult.match enum = %v, want three values and null", enum)
	}
	if got := stringsOf(dig(t, prop("ServiceInfo", "capabilities"), "items", "enum")); !slices.Equal(got, []string{"track", "album", "artist"}) {
		t.Errorf("ServiceInfo.capabilities items enum = %v", got)
	}
}

func queryParams(t *testing.T, op jsonObject) map[string]jsonObject {
	t.Helper()
	params := map[string]jsonObject{}
	for _, p := range op["parameters"].([]any) {
		params[p.(jsonObject)["name"].(string)] = p.(jsonObject)
	}
	return params
}

func TestSpecSearchMatchAndBatch(t *testing.T) {
	spec := decodeSpec(t)

	search := dig(t, spec, "paths", "/api/v1/search", "get").(jsonObject)
	if search["operationId"] != "search_api_v1_search_get" || search["summary"] != "Search" || !slices.Equal(stringsOf(search["tags"]), []string{"search"}) {
		t.Errorf("search = %v", search)
	}
	params := queryParams(t, search)
	q := params["q"]
	if q == nil || q["in"] != "query" || q["required"] != true || q["description"] != "Title, artist or album" ||
		dig(t, q, "schema", "minLength") != float64(2) || dig(t, q, "schema", "maxLength") != float64(100) {
		t.Errorf("q parameter = %v", q)
	}
	if p := params["X-API-Key"]; p == nil || p["in"] != "header" {
		t.Errorf("X-API-Key parameter = %v", p)
	}
	if got := dig(t, search, "responses", "200", "content", "application/json", "schema", "$ref"); got != "#/components/schemas/SearchResponse" {
		t.Errorf("search response = %v", got)
	}

	match := dig(t, spec, "paths", "/api/v1/match", "get").(jsonObject)
	if match["operationId"] != "match_api_v1_match_get" || match["summary"] != "Match" || !slices.Equal(stringsOf(match["tags"]), []string{"match"}) {
		t.Errorf("match = %v", match)
	}
	params = queryParams(t, match)
	if p := params["type"]; p == nil || p["required"] == true || dig(t, p, "schema", "default") != "track" ||
		!slices.Equal(stringsOf(dig(t, p, "schema", "enum")), []string{"track", "album", "artist"}) {
		t.Errorf("type parameter = %v", p)
	}
	for name, max := range map[string]float64{"title": 200, "artist": 200, "album": 200} {
		p := params[name]
		if p == nil || p["required"] == true || dig(t, p, "schema", "maxLength") != max {
			t.Errorf("%s parameter = %v", name, p)
		}
	}
	for name, min := range map[string]float64{"title": 1, "artist": 1} {
		if got := dig(t, params[name], "schema", "minLength"); got != min {
			t.Errorf("%s minLength = %v", name, got)
		}
	}
	if p := params["share"]; p == nil || dig(t, p, "schema", "default") != false {
		t.Errorf("share parameter = %v", p)
	}
	if got := dig(t, match, "responses", "200", "content", "application/json", "schema", "$ref"); got != "#/components/schemas/ConvertResponse" {
		t.Errorf("match response = %v", got)
	}

	batch := dig(t, spec, "paths", "/api/v1/convert/batch", "post").(jsonObject)
	if batch["operationId"] != "convert_batch_api_v1_convert_batch_post" || batch["summary"] != "Convert Batch" || !slices.Equal(stringsOf(batch["tags"]), []string{"batch"}) {
		t.Errorf("batch = %v", batch)
	}
	if got := dig(t, batch, "requestBody", "content", "application/json", "schema", "$ref"); got != "#/components/schemas/BatchConvertRequest" {
		t.Errorf("batch request body = %v", got)
	}
	if got := dig(t, batch, "requestBody", "required"); got != true {
		t.Errorf("batch request body required = %v, want true as FastAPI emitted", got)
	}
	if p := queryParams(t, batch)["X-API-Key"]; p == nil || p["in"] != "header" {
		t.Errorf("batch X-API-Key parameter = %v", p)
	}
	if got := dig(t, batch, "responses", "200", "content", "application/json", "schema", "$ref"); got != "#/components/schemas/BatchConvertResponse" {
		t.Errorf("batch response = %v", got)
	}
	if got := dig(t, batch, "responses", "422", "content", "application/json", "schema", "$ref"); got != "#/components/schemas/ErrorResponse" {
		t.Errorf("batch 422 = %v", got)
	}
}

func TestSpecOperations(t *testing.T) {
	spec := decodeSpec(t)
	for path, id := range map[string]string{
		"/api/v1/health":         "health_api_v1_health_get",
		"/api/v1/services":       "list_services_api_v1_services_get",
		"/api/v1/convert":        "convert_api_v1_convert_get",
		"/api/v1/c/{short_id}":   "open_share_api_v1_c__short_id__get",
		"/api/v1/convert/stream": "convert_stream_api_v1_convert_stream_get",
	} {
		op := dig(t, spec, "paths", path, "get").(jsonObject)
		if op["operationId"] != id {
			t.Errorf("%s operationId = %v, want %s", path, op["operationId"], id)
		}
		if _, ok := op["description"]; ok && path != "/api/v1/convert/stream" {
			t.Errorf("%s has an empty description", path)
		}
	}
	convert := dig(t, spec, "paths", "/api/v1/convert", "get").(jsonObject)
	if got := dig(t, convert, "responses", "200", "content", "application/json", "schema", "$ref"); got != "#/components/schemas/ConvertResponse" {
		t.Errorf("convert response = %v", got)
	}
	if got := dig(t, convert, "responses", "422", "content", "application/json", "schema", "$ref"); got != "#/components/schemas/ErrorResponse" {
		t.Errorf("convert 422 = %v", got)
	}
	params := map[string]jsonObject{}
	for _, p := range convert["parameters"].([]any) {
		params[p.(jsonObject)["name"].(string)] = p.(jsonObject)
	}
	if p := params["url"]; p == nil || p["in"] != "query" || p["required"] != true || p["description"] != "Music-service URL" {
		t.Errorf("url parameter = %v", p)
	}
	if p := params["targets"]; p == nil || p["required"] == true || !slices.Contains(stringsOf(dig(t, p, "schema", "type")), "null") {
		t.Errorf("targets parameter = %v", p)
	}
	if p := params["share"]; p == nil || dig(t, p, "schema", "default") != false {
		t.Errorf("share parameter = %v", p)
	}
	if p := params["X-API-Key"]; p == nil || p["in"] != "header" {
		t.Errorf("X-API-Key parameter = %v", p)
	}
	share := dig(t, spec, "paths", "/api/v1/c/{short_id}", "get").(jsonObject)
	if got := dig(t, share, "tags"); !slices.Equal(stringsOf(got), []string{"share"}) {
		t.Errorf("share tags = %v", got)
	}
	stream := dig(t, spec, "paths", "/api/v1/convert/stream", "get", "responses", "200").(jsonObject)
	if _, ok := stream["content"]; ok {
		t.Errorf("stream 200 = %v, want no content as FastAPI emitted for a StreamingResponse", stream)
	}
	if got := dig(t, spec, "paths", "/api/v1/health", "get", "responses", "200", "content", "application/json", "schema", "$ref"); got != "#/components/schemas/HealthResponse" {
		t.Errorf("health response = %v", got)
	}
	for _, hidden := range []string{"/api/v1/metrics", "/api/v1/opensearch.xml", "/api/v1/openapi.json"} {
		if _, ok := dig(t, spec, "paths").(jsonObject)[hidden]; ok {
			t.Errorf("%s is in the spec; FastAPI hid it", hidden)
		}
	}
	for _, hidden := range []string{"/c/{short_id}", "/c/{short_id}/og.png"} {
		if _, ok := dig(t, spec, "paths").(jsonObject)[hidden]; ok {
			t.Errorf("%s is in the spec; FastAPI hid it", hidden)
		}
	}
}

func TestSpecListsOEmbed(t *testing.T) {
	op := dig(t, decodeSpec(t), "paths", "/api/v1/oembed", "get").(jsonObject)
	if op["operationId"] != "oembed_api_v1_oembed_get" || op["summary"] != "Oembed" || !slices.Equal(stringsOf(op["tags"]), []string{"share"}) {
		t.Errorf("oembed = %v", op)
	}
	params := queryParams(t, op)
	if p := params["url"]; p == nil || p["in"] != "query" || p["required"] != true || p["description"] != "Share page URL (/c/<short_id>)" {
		t.Errorf("url parameter = %v", p)
	}
	if p := params["format"]; p == nil || p["required"] == true || dig(t, p, "schema", "default") != "json" {
		t.Errorf("format parameter = %v", p)
	}
	if _, ok := params["X-API-Key"]; ok || len(params) != 2 {
		t.Errorf("oembed parameters = %v, want url and format only", params)
	}
	body := dig(t, op, "responses", "200", "content", "application/json", "schema").(jsonObject)
	if got := stringsOf(body["type"]); !slices.Equal(got, []string{"object"}) {
		t.Errorf("oembed response type = %v", got)
	}
	if got := dig(t, op, "responses", "422", "content", "application/json", "schema", "$ref"); got != "#/components/schemas/ErrorResponse" {
		t.Errorf("oembed 422 = %v", got)
	}
}
