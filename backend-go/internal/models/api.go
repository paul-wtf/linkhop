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

type SourceContent struct {
	Service     string      `json:"service"`
	ContentType ContentType `json:"type"`
	ID          string      `json:"id"`
	URL         string      `json:"url"`
	Title       string      `json:"title"`
	Artists     []string    `json:"artists"`
	Album       *string     `json:"album"`
	DurationMS  *int        `json:"duration_ms"`
	ISRC        *string     `json:"isrc"`
	UPC         *string     `json:"upc"`
	Artwork     string      `json:"artwork"`
	PreviewURL  *string     `json:"preview_url"`
	AlbumURL    *string     `json:"album_url"`
}

type TargetResult struct {
	Status       Status         `json:"status"`
	URL          *string        `json:"url"`
	Confidence   *float64       `json:"confidence"`
	Match        *MatchType     `json:"match"`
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
	ID  string `json:"id"`
	URL string `json:"url"`
}

type CacheInfo struct {
	Hit        bool `json:"hit"`
	TTLSeconds int  `json:"ttl_seconds"`
}

type ConvertResponse struct {
	Source  SourceContent `json:"source"`
	Targets TargetMap     `json:"targets"`
	Cache   CacheInfo     `json:"cache"`
	Share   *ShareInfo    `json:"share"`
	Opens   *int          `json:"opens"`
}

type SearchResult struct {
	Service string      `json:"service"`
	Type    ContentType `json:"type"`
	URL     string      `json:"url"`
	Title   string      `json:"title"`
	Artists []string    `json:"artists"`
	Album   *string     `json:"album"`
	Artwork string      `json:"artwork"`
}

type SearchResponse struct {
	Results []SearchResult `json:"results"`
}

type ServiceInfo struct {
	ID           string        `json:"id"`
	Name         string        `json:"name"`
	Capabilities []ContentType `json:"capabilities"`
}

type ServicesResponse struct {
	Services []ServiceInfo `json:"services"`
}

type HealthResponse struct {
	Status   HealthStatus `json:"status"`
	Redis    bool         `json:"redis"`
	Postgres bool         `json:"postgres"`
}

type ErrorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type ErrorResponse struct {
	Error ErrorBody `json:"error"`
}

type BatchConvertRequest struct {
	URLs    []string `json:"urls"`
	Text    *string  `json:"text"`
	Targets []string `json:"targets"`
	Share   bool     `json:"share"`
}

type BatchConvertItem struct {
	URL    string           `json:"url"`
	Status ConversionStatus `json:"status"`
	Result *ConvertResponse `json:"result"`
	Error  *ErrorBody       `json:"error"`
}

type BatchConvertResponse struct {
	Items     []BatchConvertItem `json:"items"`
	Truncated bool               `json:"truncated"`
}

type PlaylistMeta struct {
	Service     string  `json:"service"`
	ID          string  `json:"id"`
	URL         string  `json:"url"`
	Title       string  `json:"title"`
	Owner       *string `json:"owner"`
	Artwork     string  `json:"artwork"`
	TotalTracks int     `json:"total_tracks"`
	Limit       int     `json:"limit"`
	Truncated   bool    `json:"truncated"`
}

type PlaylistTrackResult struct {
	Index      int              `json:"index"`
	URL        string           `json:"url"`
	Title      string           `json:"title"`
	Artists    []string         `json:"artists"`
	Album      *string          `json:"album"`
	DurationMS *int             `json:"duration_ms"`
	Artwork    string           `json:"artwork"`
	Status     ConversionStatus `json:"status"`
	Result     *ConvertResponse `json:"result"`
	Error      *ErrorBody       `json:"error"`
}

type PlaylistResponse struct {
	Playlist PlaylistMeta          `json:"playlist"`
	Tracks   []PlaylistTrackResult `json:"tracks"`
}
