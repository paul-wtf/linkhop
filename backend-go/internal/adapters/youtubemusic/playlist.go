package youtubemusic

import (
	"cmp"
	"context"
	"regexp"
	"strconv"
	"strings"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
)

var durationText = regexp.MustCompile(`^(\d+:)*\d+:\d+$`)

type playlistEntry struct {
	videoID string
	track   adapters.PlaylistTrack
}

var _ adapters.PlaylistFetcher = (*Adapter)(nil)

// Playlist reads a browse response the way ytmusicapi's get_playlist does; an unknown playlist answers 200 without a header.
func (a *Adapter) Playlist(ctx context.Context, id string, limit int) (*adapters.Playlist, error) {
	browseID := id
	if !strings.HasPrefix(browseID, "VL") {
		browseID = "VL" + id
	}
	data, err := a.post(ctx, "browse", map[string]any{"browseId": browseID})
	if err != nil {
		return nil, err
	}
	header := playlistHeader(data)
	if header == nil {
		return nil, nil
	}

	contents := navList(playlistShelf(data), "contents")
	entries, read := playlistEntries(contents)
	seen := map[string]bool{}
	for token := continuationToken(contents); token != "" && !seen[token] && read < limit; {
		seen[token] = true
		page, err := a.post(ctx, "browse", map[string]any{"continuation": token})
		if err != nil {
			return nil, err
		}
		more := navList(page, "onResponseReceivedActions", 0, "appendContinuationItemsAction", "continuationItems")
		parsed, items := playlistEntries(more)
		if items == 0 {
			break
		}
		read += items
		entries = append(entries, parsed...)
		token = continuationToken(more)
	}

	var tracks []adapters.PlaylistTrack
	for _, e := range entries[:min(limit, len(entries))] {
		if e.videoID != "" {
			tracks = append(tracks, e.track)
		}
	}
	return &adapters.Playlist{
		Service:     serviceID,
		ID:          id,
		URL:         webBase + "/playlist?list=" + id,
		Title:       cmp.Or(runsText(nav(header, "title")), "Playlist"),
		Owner:       playlistOwner(header),
		Artwork:     lastThumbnail(playlistThumbnails(header)),
		TotalTracks: cmp.Or(playlistTrackCount(header), len(entries)),
		Tracks:      tracks,
	}, nil
}

func playlistHeader(data map[string]any) any {
	if h := nav(data, "contents", "twoColumnBrowseResultsRenderer", "tabs", 0, "tabRenderer", "content",
		"sectionListRenderer", "contents", 0, "musicResponsiveHeaderRenderer"); h != nil {
		return h
	}
	return nav(data, "header", "musicDetailHeaderRenderer")
}

func playlistShelf(data map[string]any) any {
	if s := nav(data, "contents", "twoColumnBrowseResultsRenderer", "secondaryContents", "sectionListRenderer",
		"contents", 0, "musicPlaylistShelfRenderer"); s != nil {
		return s
	}
	return nav(data, "contents", "singleColumnBrowseResultsRenderer", "tabs", 0, "tabRenderer", "content",
		"sectionListRenderer", "contents", 0, "musicPlaylistShelfRenderer")
}

func runsText(v any) string {
	var b strings.Builder
	for _, run := range navList(v, "runs") {
		b.WriteString(navString(run, "text"))
	}
	return b.String()
}

// A collaborative playlist names its collaborators in the facepile instead of an author.
func playlistOwner(header any) *string {
	face := nav(header, "facepile", "avatarStackViewModel")
	if face == nil {
		return nil
	}
	tag := navString(face, "rendererContext", "commandContext", "onTap", "innertubeCommand", "showEngagementPanelEndpoint", "identifier", "tag")
	if tag == "PAplaylist_collaborate" {
		return nil
	}
	name, ok := nav(face, "text", "content").(string)
	if !ok {
		return nil
	}
	return &name
}

func playlistThumbnails(header any) []any {
	if thumbs := navList(header, "thumbnail", "musicThumbnailRenderer", "thumbnail", "thumbnails"); thumbs != nil {
		return thumbs
	}
	return navList(header, "thumbnail", "croppedSquareThumbnailRenderer", "thumbnail", "thumbnails")
}

// The second subtitle reads "28 tracks • 1 hour", or "734 views • 28 tracks • 1 hour" once it has more than three runs.
func playlistTrackCount(header any) int {
	runs := navList(header, "secondSubtitle", "runs")
	if len(runs) == 0 {
		return 0
	}
	i := 0
	if len(runs) > 3 {
		i = 2
	}
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, navString(runs[i], "text"))
	n, _ := strconv.Atoi(digits)
	return n
}

func lastThumbnail(thumbnails []any) string {
	if len(thumbnails) == 0 {
		return ""
	}
	return navString(thumbnails[len(thumbnails)-1], "url")
}

func continuationToken(items []any) string {
	if len(items) == 0 {
		return ""
	}
	endpoint := nav(items[len(items)-1], "continuationItemRenderer", "continuationEndpoint")
	if token := navString(endpoint, "continuationCommand", "token"); token != "" {
		return token
	}
	for _, command := range navList(endpoint, "commandExecutorCommand", "commands") {
		if navString(command, "continuationCommand", "request") == "CONTINUATION_REQUEST_TYPE_BROWSE" {
			return navString(command, "continuationCommand", "token")
		}
	}
	return ""
}

// playlistEntries also counts the list items it read, deleted songs included, so a page of only deleted songs is not taken for the end.
func playlistEntries(items []any) (entries []playlistEntry, read int) {
	for _, item := range items {
		data := nav(item, "musicResponsiveListItemRenderer")
		if data == nil {
			continue
		}
		read++
		if e, ok := playlistItem(data); ok {
			entries = append(entries, e)
		}
	}
	return entries, read
}

func flexColumn(data any, index int) []any {
	return navList(data, "flexColumns", index, "musicResponsiveListItemFlexColumnRenderer", "text", "runs")
}

// playlistItem ports ytmusicapi's parse_playlist_item: the meaning of each column comes from where its first run links to.
func playlistItem(data any) (playlistEntry, bool) {
	unavailable := navString(data, "musicItemRendererDisplayPolicy") == "MUSIC_ITEM_RENDERER_DISPLAY_POLICY_GREY_OUT"
	titleIdx, artistIdx, albumIdx, durationIdx, unrecognizedIdx := -1, -1, -1, -1, -1
	if unavailable {
		titleIdx, artistIdx, albumIdx = 0, 1, 2
	}
	var channelIdx []int
	for i := range navList(data, "flexColumns") {
		runs := flexColumn(data, i)
		if runs == nil {
			continue
		}
		endpoint := nav(runs, 0, "navigationEndpoint")
		if endpoint == nil {
			if text, ok := nav(runs, 0, "text").(string); ok {
				if durationText.MatchString(text) {
					durationIdx = i
				} else if unrecognizedIdx < 0 {
					unrecognizedIdx = i
				}
			}
			continue
		}
		if nav(endpoint, "watchEndpoint") != nil {
			titleIdx = i
			continue
		}
		if nav(endpoint, "browseEndpoint") == nil {
			continue
		}
		switch navString(endpoint, "browseEndpoint", "browseEndpointContextSupportedConfigs", "browseEndpointContextMusicConfig", "pageType") {
		case "MUSIC_PAGE_TYPE_ARTIST", "MUSIC_PAGE_TYPE_UNKNOWN":
			artistIdx = i
		case "MUSIC_PAGE_TYPE_ALBUM", "MUSIC_PAGE_TYPE_AUDIOBOOK":
			albumIdx = i
		case "MUSIC_PAGE_TYPE_USER_CHANNEL":
			channelIdx = append(channelIdx, i)
		case "MUSIC_PAGE_TYPE_NON_MUSIC_AUDIO_TRACK_PAGE":
			titleIdx = i
		}
	}
	if artistIdx < 0 && unrecognizedIdx >= 0 {
		artistIdx = unrecognizedIdx
	}
	if artistIdx < 0 && len(channelIdx) > 0 {
		artistIdx = channelIdx[len(channelIdx)-1]
	}

	title := ""
	if titleIdx >= 0 {
		title = navString(flexColumn(data, titleIdx), 0, "text")
	}
	if title == "Song deleted" {
		return playlistEntry{}, false
	}

	artists := []string{}
	if artistIdx >= 0 {
		runs := flexColumn(data, artistIdx)
		// Odd runs are the separators between artist names.
		for j := 0; j < len(runs); j += 2 {
			if name := navString(runs[j], "text"); name != "" {
				artists = append(artists, name)
			}
		}
	}

	var album *string
	if albumIdx >= 0 {
		if runs := flexColumn(data, albumIdx); runs != nil {
			album = new(navString(runs, 0, "text"))
		}
	}

	var duration string
	// ytmusicapi tests the index for truth, so a duration in the first column never counts.
	if durationIdx > 0 {
		duration = navString(flexColumn(data, durationIdx), 0, "text")
	}
	if fixed := nav(data, "fixedColumns", 0, "musicResponsiveListItemFixedColumnRenderer", "text"); navList(fixed, "runs") != nil {
		if simple, ok := nav(fixed, "simpleText").(string); ok {
			duration = simple
		} else {
			duration = navString(fixed, "runs", 0, "text")
		}
	}

	videoID := navString(data, "overlay", "musicItemThumbnailOverlayRenderer", "content", "musicPlayButtonRenderer",
		"playNavigationEndpoint", "watchEndpoint", "videoId")
	return playlistEntry{
		videoID: videoID,
		track: adapters.PlaylistTrack{
			URL:        webBase + "/watch?v=" + videoID,
			Title:      title,
			Artists:    artists,
			Album:      album,
			DurationMS: msFromSeconds(parseDuration(duration)),
			Artwork:    lastThumbnail(navList(data, "thumbnail", "musicThumbnailRenderer", "thumbnail", "thumbnails")),
		},
	}, true
}

// parseDuration follows ytmusicapi: "1:02:03" is 3723 seconds, and only the last three parts count.
func parseDuration(text string) *int {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	parts := strings.Split(text, ":")
	for _, p := range parts {
		if p == "" || strings.Trim(p, "0123456789") != "" {
			return nil
		}
	}
	seconds := 0
	for i, multiplier := range []int{1, 60, 3600} {
		if i == len(parts) {
			break
		}
		n, _ := strconv.Atoi(parts[len(parts)-1-i])
		seconds += n * multiplier
	}
	return &seconds
}

func msFromSeconds(seconds *int) *int {
	if seconds == nil {
		return nil
	}
	return new(*seconds * 1000)
}
