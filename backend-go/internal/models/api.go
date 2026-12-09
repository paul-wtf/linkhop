package models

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
	Service     string
	ContentType ContentType
	ID          string
	URL         string
	Title       string
	Artists     []string
	Album       string
	DurationMS  int
	ISRC        string
	UPC         string
	Artwork     string
	PreviewURL  string
	AlbumURL    string
}

type TargetResult struct {
	Status       Status
	URL          string
	Confidence   float32
	Match        MatchType
	Message      string
	Title        string
	Artists      []string
	Alternatives []TargetResult
}

type ShareInfo struct {
	ID  string
	URL string
}

type CacheInfo struct {
	Hit        bool
	TTLSeconds int
}

type ConvertResponse struct {
	Source  SourceContent
	Targets map[string]TargetResult
	Cache   CacheInfo
	Share   ShareInfo
	Opens   int
}

type SearchResult struct {
	Service string
	Type    ContentType
	URL     string
	Title   string
	Artists []string
	Album   string
	Artwork string
}

type SearchResponse []SearchResult

type ServiceInfo struct {
	ID           string
	Name         string
	Capabilities []ContentType
}

type ServiceResponse []ServiceInfo

type HealthResponse struct {
	Status   HealthStatus
	Redis    bool
	Postgres bool
}

type ErrorBody struct {
	Code    string
	Message string
}

type ErrorResponse struct {
	Error   ErrorBody
	Message string
}

type BatchConvertRequest struct {
	URLs    []string
	Text    string
	Targets []string
	Share   bool
}

type BatchConvertItem struct {
	URL    string
	Status ConversionStatus
	Result ConvertResponse
	Error  ErrorBody
}
