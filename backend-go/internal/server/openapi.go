package server

import (
	"errors"
	"fmt"
	"net/http"
	"reflect"

	"github.com/swaggest/jsonschema-go"
	"github.com/swaggest/openapi-go"
	"github.com/swaggest/openapi-go/openapi31"

	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

const componentsPrefix = "#/components/schemas/"

type apiResponse struct {
	Status      int
	Body        any
	ContentType string
	Description string
}

type apiOperation struct {
	Method      string
	Path        string
	ID          string
	Summary     string
	Description string
	Tags        []string
	Request     any
	RequestBody any
	Responses   []apiResponse
}

// Listed on their own so that every schema the frontend imports is in the document, whichever routes reference it.
var apiSchemas = []any{
	models.ConvertResponse{},
	models.ServicesResponse{},
	models.SearchResponse{},
	models.BatchConvertRequest{},
	models.BatchConvertResponse{},
	models.PlaylistResponse{},
	models.ErrorResponse{},
	models.HealthResponse{},
}

type rateLimitedParams struct {
	APIKey *string `header:"X-API-Key"`
}

type convertParams struct {
	URL     string  `query:"url" required:"true" description:"Music-service URL"`
	Targets *string `query:"targets" description:"Comma-separated list of target service ids"`
	Share   bool    `query:"share" default:"false" description:"If true, produce a share short-id"`
	rateLimitedParams
}

type convertStreamParams struct {
	URL string `query:"url" required:"true" description:"Music-service URL"`
	rateLimitedParams
}

type searchParams struct {
	Q string `query:"q" required:"true" minLength:"2" maxLength:"100" description:"Title, artist or album"`
	rateLimitedParams
}

type matchParams struct {
	Type    string  `query:"type" default:"track" enum:"track,album,artist" description:"Content type to match"`
	Title   *string `query:"title" minLength:"1" maxLength:"200" description:"Track, album, or artist name"`
	Artist  *string `query:"artist" minLength:"1" maxLength:"200" description:"Artist name"`
	Album   *string `query:"album" maxLength:"200" description:"Optional album name hint for tracks"`
	Targets *string `query:"targets" description:"Comma-separated list of target service ids"`
	Share   bool    `query:"share" default:"false" description:"If true, produce a share short-id"`
	rateLimitedParams
}

type playlistParams struct {
	URL     string  `query:"url" required:"true" description:"Public playlist URL"`
	Limit   int     `query:"limit" default:"50" minimum:"1" maximum:"100"`
	Targets *string `query:"targets" description:"Comma-separated target service ids"`
	rateLimitedParams
}

type oembedParams struct {
	URL    string `query:"url" required:"true" description:"Share page URL (/c/<short_id>)"`
	Format string `query:"format" default:"json"`
}

type shareParams struct {
	ShortID string `path:"short_id"`
	rateLimitedParams
}

var validationError = apiResponse{Status: http.StatusUnprocessableEntity, Body: models.ErrorResponse{}, Description: "Validation Error"}

var apiOperations = []apiOperation{
	{
		Method:    http.MethodGet,
		Path:      "/api/v1/health",
		ID:        "health_api_v1_health_get",
		Summary:   "Health",
		Tags:      []string{"health"},
		Responses: []apiResponse{{Status: http.StatusOK, Body: models.HealthResponse{}}},
	},
	{
		Method:    http.MethodGet,
		Path:      "/api/v1/services",
		ID:        "list_services_api_v1_services_get",
		Summary:   "List Services",
		Tags:      []string{"services"},
		Responses: []apiResponse{{Status: http.StatusOK, Body: models.ServicesResponse{}}},
	},
	{
		Method:      http.MethodGet,
		Path:        "/api/v1/convert/stream",
		ID:          "convert_stream_api_v1_convert_stream_get",
		Summary:     "Convert Stream",
		Description: "Server-sent events: `source`, one `target` per service as it answers, then\n`done` with the same body as `/convert`.",
		Tags:        []string{"convert"},
		Request:     convertStreamParams{},
		Responses:   []apiResponse{{Status: http.StatusOK}, validationError},
	},
	{
		Method:    http.MethodGet,
		Path:      "/api/v1/convert",
		ID:        "convert_api_v1_convert_get",
		Summary:   "Convert",
		Tags:      []string{"convert"},
		Request:   convertParams{},
		Responses: []apiResponse{{Status: http.StatusOK, Body: models.ConvertResponse{}}, validationError},
	},
	{
		Method:      http.MethodPost,
		Path:        "/api/v1/convert/batch",
		ID:          "convert_batch_api_v1_convert_batch_post",
		Summary:     "Convert Batch",
		Tags:        []string{"batch"},
		Request:     rateLimitedParams{},
		RequestBody: models.BatchConvertRequest{},
		Responses:   []apiResponse{{Status: http.StatusOK, Body: models.BatchConvertResponse{}}, validationError},
	},
	{
		Method:    http.MethodGet,
		Path:      "/api/v1/match",
		ID:        "match_api_v1_match_get",
		Summary:   "Match",
		Tags:      []string{"match"},
		Request:   matchParams{},
		Responses: []apiResponse{{Status: http.StatusOK, Body: models.ConvertResponse{}}, validationError},
	},
	{
		Method:    http.MethodGet,
		Path:      "/api/v1/c/{short_id}",
		ID:        "open_share_api_v1_c__short_id__get",
		Summary:   "Open Share",
		Tags:      []string{"share"},
		Request:   shareParams{},
		Responses: []apiResponse{{Status: http.StatusOK, Body: models.ConvertResponse{}}, validationError},
	},
	{
		Method:    http.MethodGet,
		Path:      "/api/v1/playlist/stream",
		ID:        "playlist_stream_api_v1_playlist_stream_get",
		Summary:   "Playlist Stream",
		Tags:      []string{"playlist"},
		Request:   playlistParams{},
		Responses: []apiResponse{{Status: http.StatusOK}, validationError},
	},
	{
		Method:    http.MethodGet,
		Path:      "/api/v1/playlist",
		ID:        "playlist_api_v1_playlist_get",
		Summary:   "Playlist",
		Tags:      []string{"playlist"},
		Request:   playlistParams{},
		Responses: []apiResponse{{Status: http.StatusOK, Body: models.PlaylistResponse{}}, validationError},
	},
	{
		Method:    http.MethodGet,
		Path:      "/api/v1/search",
		ID:        "search_api_v1_search_get",
		Summary:   "Search",
		Tags:      []string{"search"},
		Request:   searchParams{},
		Responses: []apiResponse{{Status: http.StatusOK, Body: models.SearchResponse{}}, validationError},
	},
	{
		Method:    http.MethodGet,
		Path:      "/api/v1/oembed",
		ID:        "oembed_api_v1_oembed_get",
		Summary:   "Oembed",
		Tags:      []string{"share"},
		Request:   oembedParams{},
		Responses: []apiResponse{{Status: http.StatusOK, Body: map[string]any{}}, validationError},
	},
}

func Spec(version string) ([]byte, error) {
	return buildSpec(version, apiSchemas, apiOperations)
}

func buildSpec(version string, schemas []any, operations []apiOperation) ([]byte, error) {
	var names schemaNames
	r := openapi31.NewReflector()
	r.Spec.Info.WithTitle("linkhop").WithVersion(version)
	r.DefaultOptions = append(r.DefaultOptions,
		jsonschema.InterceptDefName(names.claim),
		func(rc *jsonschema.ReflectContext) { rc.EnvelopNullability = true },
		jsonschema.InterceptProp(dropTypeBesideNullableRef),
	)
	r.AddTypeMapping(models.TargetMap{}, map[string]models.TargetResult{})
	for _, literal := range []any{models.Status(""), models.HealthStatus(""), models.ConversionStatus(""), models.ContentType(""), models.MatchType("")} {
		r.InlineDefinition(literal)
	}

	for _, v := range schemas {
		if err := addSchema(r, v); err != nil {
			return nil, err
		}
	}
	for _, op := range operations {
		if err := addOperation(r, op); err != nil {
			return nil, err
		}
	}
	if err := errors.Join(names.errs...); err != nil {
		return nil, err
	}
	return r.Spec.MarshalJSON()
}

// schemaNames hands out unprefixed schema names and records a clash, because the reflector keeps the first schema under a name and drops the rest.
type schemaNames struct {
	types map[string]reflect.Type
	errs  []error
}

func (n *schemaNames) claim(t reflect.Type, _ string) string {
	name := t.Name()
	if name == "" {
		return ""
	}
	if n.types == nil {
		n.types = map[string]reflect.Type{}
	}
	switch prev, ok := n.types[name]; {
	case !ok:
		n.types[name] = t
	case prev != t:
		n.errs = append(n.errs, fmt.Errorf("openapi: schema name %q used by %v and %v", name, prev, t))
	}
	return name
}

// swaggest leaves the referenced type next to the anyOf it builds for a nullable reference, and "type": "object" would rule out null.
func dropTypeBesideNullableRef(p jsonschema.InterceptPropParams) error {
	if !p.Processed || p.PropertySchema == nil || len(p.PropertySchema.AnyOf) == 0 {
		return nil
	}
	p.PropertySchema.Type = nil
	for _, alt := range p.PropertySchema.AnyOf {
		if alt.TypeObject != nil && alt.TypeObject.Ref != nil {
			alt.TypeObject.Type = nil
		}
	}
	return nil
}

func addSchema(r *openapi31.Reflector, v any) error {
	var convErr error
	_, err := r.Reflect(v,
		jsonschema.RootRef,
		jsonschema.DefinitionsPrefix(componentsPrefix),
		jsonschema.CollectDefinitions(func(name string, s jsonschema.Schema) {
			components := r.SpecEns().ComponentsEns()
			if _, ok := components.Schemas[name]; ok {
				return
			}
			sm, err := s.ToSchemaOrBool().ToSimpleMap()
			if err != nil {
				convErr = err
				return
			}
			components.WithSchemasItem(name, sm)
		}),
	)
	if err != nil {
		return err
	}
	return convErr
}

func addOperation(r *openapi31.Reflector, op apiOperation) error {
	oc, err := r.NewOperationContext(op.Method, op.Path)
	if err != nil {
		return err
	}
	oc.SetID(op.ID)
	oc.SetSummary(op.Summary)
	if op.Description != "" {
		oc.SetDescription(op.Description)
	}
	oc.SetTags(op.Tags...)
	if op.Request != nil {
		oc.AddReqStructure(op.Request)
	}
	if op.RequestBody != nil {
		oc.AddReqStructure(op.RequestBody, openapi.WithCustomize(func(cor openapi.ContentOrReference) {
			if body, ok := cor.(*openapi31.RequestBodyOrReference); ok {
				body.RequestBodyEns().WithRequired(true)
			}
		}))
	}
	for _, resp := range op.Responses {
		description := resp.Description
		if description == "" && resp.Status < 300 {
			description = "Successful Response"
		}
		oc.AddRespStructure(resp.Body, func(cu *openapi.ContentUnit) {
			cu.HTTPStatus = resp.Status
			cu.Description = description
			if resp.ContentType != "" {
				cu.ContentType = resp.ContentType
			}
		})
	}
	return r.AddOperation(oc)
}
