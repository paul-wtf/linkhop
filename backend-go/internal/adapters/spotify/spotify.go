package spotify

type image struct {
	URL string `json:"url"`
}

type artist struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type album struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Images      []image  `json:"images"`
	Artists     []artist `json:"artists"`
	ExternalIDs struct {
		UPC string `json:"upc"`
	} `json:"external_ids"`
	ExternalURLs struct {
		Spotify string `json:"spotify"`
	} `json:"external_urls"`
}

type track struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	DurationMS  int      `json:"duration_ms"`
	Artists     []artist `json:"artists"`
	Album       album    `json:"album"`
	ExternalIDs struct {
		ISRC string `json:"isrc"`
	} `json:"external_ids"`
	ExternalURLs struct {
		Spotify string `json:"spotify"`
	} `json:"external_urls"`
}
