package models

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
)

type Status string

const (
	StatusOK       Status = "ok"
	StatusOKLow    Status = "ok_low"
	StatusNotFound Status = "not_found"
	StatusError    Status = "error"
)

type HealthStatus string

const (
	HealthStatusOK       HealthStatus = "ok"
	HealthStatusDegraded HealthStatus = "degraded"
)

type ConversionStatus string

const (
	ConversionStatusOK    ConversionStatus = "ok"
	ConversionStatusError ConversionStatus = "error"
)

// Enum feeds the OpenAPI schema; swaggest's jsonschema reflector calls it on every enum type here and in domain.go.
func (Status) Enum() []any { return []any{StatusOK, StatusOKLow, StatusNotFound, StatusError} }

func (HealthStatus) Enum() []any { return []any{HealthStatusOK, HealthStatusDegraded} }

func (ConversionStatus) Enum() []any { return []any{ConversionStatusOK, ConversionStatusError} }

type SourceContent struct {
	Service     string      `json:"service" required:"true"`
	ContentType ContentType `json:"type" required:"true"`
	ID          string      `json:"id" required:"true"`
	URL         string      `json:"url" required:"true"`
	Title       string      `json:"title" required:"true"`
	Artists     []string    `json:"artists" required:"true" nullable:"false"`
	Album       *string     `json:"album"`
	DurationMS  *int        `json:"duration_ms"`
	ISRC        *string     `json:"isrc"`
	UPC         *string     `json:"upc"`
	Artwork     string      `json:"artwork" default:""`
	PreviewURL  *string     `json:"preview_url"`
	AlbumURL    *string     `json:"album_url"`
}

type TargetResult struct {
	Status       Status         `json:"status" required:"true"`
	URL          *string        `json:"url"`
	Confidence   *float64       `json:"confidence"`
	Match        *MatchType     `json:"match" enum:"[\"isrc\",\"upc\",\"metadata\",null]"`
	Message      *string        `json:"message"`
	Title        *string        `json:"title"`
	Artists      []string       `json:"artists"`
	Alternatives []TargetResult `json:"alternatives"`
}

// MarshalJSONTo keeps nil artists and alternatives as null, because Python declares them Optional; every other nil slice encodes as [].
func (r TargetResult) MarshalJSONTo(enc *jsontext.Encoder) error {
	type plain TargetResult
	return json.MarshalEncode(enc, plain(r), json.FormatNilSliceAsNull(true))
}

type ShareInfo struct {
	ID  string `json:"id" required:"true"`
	URL string `json:"url" required:"true"`
}

type CacheInfo struct {
	Hit        bool `json:"hit" required:"true"`
	TTLSeconds int  `json:"ttl_seconds" required:"true"`
}

type ConvertResponse struct {
	Source  SourceContent `json:"source" required:"true"`
	Targets TargetMap     `json:"targets" required:"true" nullable:"false"`
	Cache   CacheInfo     `json:"cache" required:"true"`
	Share   *ShareInfo    `json:"share"`
	Opens   *int          `json:"opens"`
}

type SearchResult struct {
	Service string      `json:"service" required:"true"`
	Type    ContentType `json:"type" required:"true"`
	URL     string      `json:"url" required:"true"`
	Title   string      `json:"title" required:"true"`
	Artists []string    `json:"artists" required:"true" nullable:"false"`
	Album   *string     `json:"album"`
	Artwork string      `json:"artwork" default:""`
}

type SearchResponse struct {
	Results []SearchResult `json:"results" required:"true" nullable:"false"`
}

type ServiceInfo struct {
	ID           string        `json:"id" required:"true"`
	Name         string        `json:"name" required:"true"`
	Capabilities []ContentType `json:"capabilities" required:"true" nullable:"false"`
}

type ServicesResponse struct {
	Services []ServiceInfo `json:"services" required:"true" nullable:"false"`
}

type HealthResponse struct {
	Status   HealthStatus `json:"status" required:"true"`
	Redis    bool         `json:"redis" required:"true"`
	Postgres bool         `json:"postgres" required:"true"`
}

type ErrorBody struct {
	Code    string `json:"code" required:"true"`
	Message string `json:"message" required:"true"`
}

type ErrorResponse struct {
	Error ErrorBody `json:"error" required:"true"`
}

type BatchConvertRequest struct {
	URLs    []string `json:"urls"`
	Text    *string  `json:"text"`
	Targets []string `json:"targets"`
	Share   bool     `json:"share" default:"false"`
}

type BatchConvertItem struct {
	URL    string           `json:"url" required:"true"`
	Status ConversionStatus `json:"status" required:"true"`
	Result *ConvertResponse `json:"result"`
	Error  *ErrorBody       `json:"error"`
}

type BatchConvertResponse struct {
	Items     []BatchConvertItem `json:"items" required:"true" nullable:"false"`
	Truncated bool               `json:"truncated" default:"false"`
}

type PlaylistMeta struct {
	Service     string  `json:"service" required:"true"`
	ID          string  `json:"id" required:"true"`
	URL         string  `json:"url" required:"true"`
	Title       string  `json:"title" required:"true"`
	Owner       *string `json:"owner"`
	Artwork     string  `json:"artwork" default:""`
	TotalTracks int     `json:"total_tracks" required:"true"`
	Limit       int     `json:"limit" required:"true"`
	Truncated   bool    `json:"truncated" default:"false"`
}

type PlaylistTrackResult struct {
	Index      int              `json:"index" required:"true"`
	URL        string           `json:"url" required:"true"`
	Title      string           `json:"title" required:"true"`
	Artists    []string         `json:"artists" required:"true" nullable:"false"`
	Album      *string          `json:"album"`
	DurationMS *int             `json:"duration_ms"`
	Artwork    string           `json:"artwork" default:""`
	Status     ConversionStatus `json:"status" required:"true"`
	Result     *ConvertResponse `json:"result"`
	Error      *ErrorBody       `json:"error"`
}

type PlaylistResponse struct {
	Playlist PlaylistMeta          `json:"playlist" required:"true"`
	Tracks   []PlaylistTrackResult `json:"tracks" required:"true" nullable:"false"`
}
