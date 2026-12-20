package youtubemusic

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
)

// Recorded from InnerTube browse on 2026-12-20; the expected values come from ytmusicapi 1.12 parsing the same response.
const recordedPlaylistID = "PL_DShJ-tffMd_RR3xY1FlEwCML2Zb-sK3"

var recordedVideoIDs = []string{
	"LfgNorryffc", "jJ3q6EW4-8w", "ND-4SmGaGyU", "Q3-mKpBumO4", "WflAReA2cqs", "m0lmO-nVMz0", "_pZI_VILEf4",
	"RgcwGpvUdZI", "Jb53YofCpcs", "qPV9FRsHAGc", "r5P-4fx05zM", "GxjZ2sJCMtI", "xtVR6vVFaks", "VGxFnYrRjwA",
	"TC73RAFpRmg", "dAfEiYtpztQ", "HRsC2g79V3Y", "HR06738Pm-E", "wCq2sj1zBQg", "Cl5Vkd4N03Q", "Ls1d3sZS-KA",
	"NmQAW7VtSHc", "KMxYUaq2TUA", "-_QNJI4eBAE", "nNkIcU7KCpM", "YgCJS2o-HrU", "DnVizeT9BYs",
}

func watchURLs(ids []string) []string {
	urls := make([]string, len(ids))
	for i, id := range ids {
		urls[i] = "https://music.youtube.com/watch?v=" + id
	}
	return urls
}

func trackURLs(tracks []adapters.PlaylistTrack) []string {
	urls := make([]string, len(tracks))
	for i, t := range tracks {
		urls[i] = t.URL
	}
	return urls
}

func assertTrack(t *testing.T, got, want adapters.PlaylistTrack) {
	t.Helper()
	if got.URL != want.URL || got.Title != want.Title || !slices.Equal(got.Artists, want.Artists) ||
		!equalPtr(got.Album, want.Album) || !equalPtr(got.DurationMS, want.DurationMS) || got.Artwork != want.Artwork {
		t.Errorf("track = %+v (album %v, duration %v), want %+v", got, ptrValue(got.Album), ptrValue(got.DurationMS), want)
	}
}

func equalPtr[T comparable](a, b *T) bool {
	return (a == nil) == (b == nil) && (a == nil || *a == *b)
}

func ptrValue[T any](p *T) any {
	if p == nil {
		return nil
	}
	return *p
}

func TestPlaylistFromRecordedBrowse(t *testing.T) {
	a, rec := newFakeYTM(t, nil, map[string]http.HandlerFunc{
		"POST /youtubei/v1/browse": respond(fixture(t, "browse_playlist.json")),
	})

	got, err := a.Playlist(context.Background(), recordedPlaylistID, 50)
	if err != nil || got == nil {
		t.Fatalf("Playlist = %v, %v", got, err)
	}
	if got.Service != "youtube_music" || got.ID != recordedPlaylistID ||
		got.URL != "https://music.youtube.com/playlist?list="+recordedPlaylistID || got.Title != "Kavinsky Nightcall - Radio" ||
		ptrValue(got.Owner) != "A Meekins" || got.TotalTracks != 28 ||
		got.Artwork != "https://yt3.googleusercontent.com/9Mi8HjL1bZerX33Dx5BsghfTjyjCZy2H0v8dmjo3dBjWeVozNkW9FTJdnTG-afrup-USVGm1hrg=s1200" {
		t.Errorf("playlist = %+v", got)
	}
	if urls := trackURLs(got.Tracks); !slices.Equal(urls, watchURLs(recordedVideoIDs)) {
		t.Fatalf("tracks = %v", urls)
	}
	assertTrack(t, got.Tracks[0], adapters.PlaylistTrack{
		URL: "https://music.youtube.com/watch?v=LfgNorryffc", Title: "Nightcall", Artists: []string{"Kavinsky"},
		Album: new("OutRun"), DurationMS: new(258000),
		Artwork: "https://yt3.googleusercontent.com/FzXe6xIBzYoS63IhWzAAXzZEmiKxpbkom3uRcQyJz-_igaUHE-tBmfdDq9jFz4ZrFrGzOGcloB4EjsFh2w=w120-h120-l90-rj",
	})
	assertTrack(t, got.Tracks[3], adapters.PlaylistTrack{
		URL: "https://music.youtube.com/watch?v=Q3-mKpBumO4", Title: "A Real Hero", Artists: []string{"College", "Electric Youth"},
		Album: new("Innerworld (Deluxe Edition)"), DurationMS: new(268000),
		Artwork: "https://yt3.googleusercontent.com/wtv1zROSnKAXzUjFG28KXvFffXXrdw-kZ7fdYT0pfcjmWowgxKn86q182fdeNycv848n-LDaqWNWMkUg=w120-h120-l90-rj",
	})
	assertTrack(t, got.Tracks[4], adapters.PlaylistTrack{
		URL: "https://music.youtube.com/watch?v=WflAReA2cqs", Title: "Under Your Spell - Desire (Drive)", Artists: []string{"Luis Cuevas"},
		DurationMS: new(234000),
		Artwork:    "https://i.ytimg.com/vi/WflAReA2cqs/hqdefault.jpg?sqp=-oaymwEWCJADEOEBIAQqCggAEOADGC0guwJIWg&rs=AMzJL3nDd6mn4gRxheH5haTQQo5j4m8V7w",
	})

	calls := rec.calls("/youtubei/v1/browse")
	if len(calls) != 1 || calls[0].body["browseId"] != "VL"+recordedPlaylistID {
		t.Fatalf("browse calls = %+v", calls)
	}
}

func TestPlaylistSkipsUnplayableItemsAfterApplyingTheLimit(t *testing.T) {
	a, _ := newFakeYTM(t, nil, map[string]http.HandlerFunc{
		"POST /youtubei/v1/browse": respond(fixture(t, "browse_playlist.json")),
	})
	got, err := a.Playlist(context.Background(), recordedPlaylistID, 13)
	if err != nil || got == nil {
		t.Fatalf("Playlist = %v, %v", got, err)
	}
	if urls := trackURLs(got.Tracks); !slices.Equal(urls, watchURLs(recordedVideoIDs[:12])) {
		t.Errorf("tracks = %v", urls)
	}
}

func TestPlaylistKeepsAVLPrefix(t *testing.T) {
	a, rec := newFakeYTM(t, nil, map[string]http.HandlerFunc{
		"POST /youtubei/v1/browse": respond(fixture(t, "browse_playlist.json")),
	})
	if _, err := a.Playlist(context.Background(), "VL"+recordedPlaylistID, 5); err != nil {
		t.Fatal(err)
	}
	if calls := rec.calls("/youtubei/v1/browse"); len(calls) != 1 || calls[0].body["browseId"] != "VL"+recordedPlaylistID {
		t.Fatalf("browse calls = %+v", calls)
	}
}

func TestPlaylistUnknown(t *testing.T) {
	a, _ := newFakeYTM(t, nil, map[string]http.HandlerFunc{
		"POST /youtubei/v1/browse": respond(fixture(t, "browse_playlist_unknown.json")),
	})
	got, err := a.Playlist(context.Background(), "PLzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz", 50)
	if got != nil || err != nil {
		t.Fatalf("Playlist = %+v, %v, want nil, nil", got, err)
	}
}

func listItem(videoID, title, artist, album, duration string) map[string]any {
	run := func(text string, endpoint map[string]any) map[string]any {
		r := map[string]any{"text": text}
		if endpoint != nil {
			r["navigationEndpoint"] = endpoint
		}
		return r
	}
	browse := func(id, pageType string) map[string]any {
		return map[string]any{"browseEndpoint": map[string]any{
			"browseId": id,
			"browseEndpointContextSupportedConfigs": map[string]any{
				"browseEndpointContextMusicConfig": map[string]any{"pageType": pageType},
			},
		}}
	}
	column := func(runs ...map[string]any) map[string]any {
		return map[string]any{"musicResponsiveListItemFlexColumnRenderer": map[string]any{"text": map[string]any{"runs": runs}}}
	}
	return map[string]any{"musicResponsiveListItemRenderer": map[string]any{
		"overlay": map[string]any{"musicItemThumbnailOverlayRenderer": map[string]any{"content": map[string]any{
			"musicPlayButtonRenderer": map[string]any{"playNavigationEndpoint": map[string]any{"watchEndpoint": map[string]any{"videoId": videoID}}},
		}}},
		"flexColumns": []any{
			column(run(title, map[string]any{"watchEndpoint": map[string]any{"videoId": videoID}})),
			column(run(artist, browse("UC"+artist, "MUSIC_PAGE_TYPE_ARTIST"))),
			column(run(album, browse("MPREb_"+album, "MUSIC_PAGE_TYPE_ALBUM"))),
		},
		"fixedColumns": []any{map[string]any{"musicResponsiveListItemFixedColumnRenderer": map[string]any{
			"text": map[string]any{"runs": []any{map[string]any{"text": duration}}},
		}}},
	}}
}

func continuationItem(token string) map[string]any {
	return map[string]any{"continuationItemRenderer": map[string]any{
		"continuationEndpoint": map[string]any{"continuationCommand": map[string]any{"token": token}},
	}}
}

func browsePage(t *testing.T, header map[string]any, items ...any) string {
	t.Helper()
	page := map[string]any{"contents": map[string]any{"twoColumnBrowseResultsRenderer": map[string]any{
		"tabs": []any{map[string]any{"tabRenderer": map[string]any{"content": map[string]any{
			"sectionListRenderer": map[string]any{"contents": []any{map[string]any{"musicResponsiveHeaderRenderer": header}}},
		}}}},
		"secondaryContents": map[string]any{"sectionListRenderer": map[string]any{"contents": []any{
			map[string]any{"musicPlaylistShelfRenderer": map[string]any{"contents": items}},
		}}},
	}}}
	return marshalJSON(t, page)
}

func continuationPage(t *testing.T, items ...any) string {
	t.Helper()
	return marshalJSON(t, map[string]any{"onResponseReceivedActions": []any{
		map[string]any{"appendContinuationItemsAction": map[string]any{"continuationItems": items}},
	}})
}

func marshalJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

var syntheticHeader = map[string]any{
	"title":          map[string]any{"runs": []any{map[string]any{"text": "Long"}, map[string]any{"text": " list"}}},
	"secondSubtitle": map[string]any{"runs": []any{map[string]any{"text": "1,204 songs"}}},
}

func TestPlaylistFollowsContinuationsUntilTheLimit(t *testing.T) {
	var pages []string
	a, rec := newFakeYTM(t, nil, map[string]http.HandlerFunc{
		"POST /youtubei/v1/browse": func(w http.ResponseWriter, r *http.Request) {
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			switch body["continuation"] {
			case nil:
				w.Write([]byte(pages[0]))
			case "tok1":
				w.Write([]byte(pages[1]))
			default:
				t.Errorf("unexpected continuation %v", body["continuation"])
				w.Write([]byte(pages[2]))
			}
		},
	})
	pages = []string{
		browsePage(t, syntheticHeader, listItem("aaaaaaaaaa1", "One", "A", "X", "3:05"), listItem("aaaaaaaaaa2", "Two", "B", "Y", "1:02:03"), continuationItem("tok1")),
		continuationPage(t, listItem("", "Song deleted", "C", "Z", "1:00"), listItem("aaaaaaaaaa3", "Three", "C", "Z", "0:59"),
			listItem("aaaaaaaaaa4", "Four", "D", "W", "2:00"), continuationItem("tok2")),
		continuationPage(t, listItem("aaaaaaaaaa5", "Five", "E", "V", "2:00")),
	}

	got, err := a.Playlist(context.Background(), "PLlong", 3)
	if err != nil || got == nil {
		t.Fatalf("Playlist = %v, %v", got, err)
	}
	if got.Title != "Long list" || got.TotalTracks != 1204 || got.Owner != nil || got.Artwork != "" {
		t.Errorf("playlist = %+v", got)
	}
	if urls := trackURLs(got.Tracks); !slices.Equal(urls, watchURLs([]string{"aaaaaaaaaa1", "aaaaaaaaaa2", "aaaaaaaaaa3"})) {
		t.Fatalf("tracks = %v", urls)
	}
	assertTrack(t, got.Tracks[1], adapters.PlaylistTrack{
		URL: "https://music.youtube.com/watch?v=aaaaaaaaaa2", Title: "Two", Artists: []string{"B"}, Album: new("Y"), DurationMS: new(3723000),
	})
	calls := rec.calls("/youtubei/v1/browse")
	if len(calls) != 2 {
		t.Fatalf("browse calls = %d, want the first page and one continuation", len(calls))
	}
	if _, ok := calls[1].body["browseId"]; ok || calls[1].body["continuation"] != "tok1" || calls[1].body["context"] == nil {
		t.Errorf("continuation body = %v", calls[1].body)
	}
}

func TestPlaylistReadsPastAPageOfDeletedSongs(t *testing.T) {
	pages := map[any]string{
		nil:    browsePage(t, syntheticHeader, listItem("aaaaaaaaaa1", "One", "A", "X", "3:05"), continuationItem("tok1")),
		"tok1": continuationPage(t, listItem("", "Song deleted", "B", "Y", "1:00"), listItem("", "Song deleted", "C", "Z", "1:00"), continuationItem("tok2")),
		"tok2": continuationPage(t, listItem("aaaaaaaaaa2", "Two", "D", "W", "2:00")),
	}
	a, rec := newFakeYTM(t, nil, map[string]http.HandlerFunc{
		"POST /youtubei/v1/browse": func(w http.ResponseWriter, r *http.Request) {
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			w.Write([]byte(pages[body["continuation"]]))
		},
	})
	got, err := a.Playlist(context.Background(), "PLdeleted", 50)
	if err != nil || got == nil {
		t.Fatalf("Playlist = %v, %v", got, err)
	}
	if urls := trackURLs(got.Tracks); !slices.Equal(urls, watchURLs([]string{"aaaaaaaaaa1", "aaaaaaaaaa2"})) {
		t.Errorf("tracks = %v", urls)
	}
	if n := len(rec.calls("/youtubei/v1/browse")); n != 3 {
		t.Errorf("browse calls = %d, want 3", n)
	}
}

func TestPlaylistStopsWhenDeletedSongsRepeatTheirToken(t *testing.T) {
	first := browsePage(t, syntheticHeader, listItem("aaaaaaaaaa1", "One", "A", "X", "3:05"), continuationItem("loop"))
	again := continuationPage(t, listItem("", "Song deleted", "B", "Y", "1:00"), continuationItem("loop"))
	a, rec := newFakeYTM(t, nil, map[string]http.HandlerFunc{
		"POST /youtubei/v1/browse": func(w http.ResponseWriter, r *http.Request) {
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			if body["continuation"] == nil {
				w.Write([]byte(first))
				return
			}
			w.Write([]byte(again))
		},
	})
	got, err := a.Playlist(context.Background(), "PLloop", 50)
	if err != nil || got == nil {
		t.Fatalf("Playlist = %v, %v", got, err)
	}
	if n := len(rec.calls("/youtubei/v1/browse")); n != 2 {
		t.Errorf("browse calls = %d, want 2", n)
	}
}

func TestPlaylistStopsAfterLimitItemsOfDeletedSongs(t *testing.T) {
	first := browsePage(t, syntheticHeader, listItem("aaaaaaaaaa1", "One", "A", "X", "3:05"), continuationItem("tok0"))
	calls := 0
	a, rec := newFakeYTM(t, nil, map[string]http.HandlerFunc{
		"POST /youtubei/v1/browse": func(w http.ResponseWriter, r *http.Request) {
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			if body["continuation"] == nil {
				w.Write([]byte(first))
				return
			}
			calls++
			w.Write([]byte(continuationPage(t, listItem("", "Song deleted", "B", "Y", "1:00"), continuationItem(fmt.Sprintf("tok%d", calls)))))
		},
	})
	got, err := a.Playlist(context.Background(), "PLdeep", 5)
	if err != nil || got == nil {
		t.Fatalf("Playlist = %v, %v", got, err)
	}
	if n := len(rec.calls("/youtubei/v1/browse")); n != 5 {
		t.Errorf("browse calls = %d, want 5 (one page and four deleted songs reach the limit)", n)
	}
}

func TestPlaylistCountsFetchedTracksWithoutATrackCount(t *testing.T) {
	executor := map[string]any{"continuationItemRenderer": map[string]any{"continuationEndpoint": map[string]any{
		"commandExecutorCommand": map[string]any{"commands": []any{
			map[string]any{"playlistVotingRefreshPopupCommand": map[string]any{}},
			map[string]any{"continuationCommand": map[string]any{"request": "CONTINUATION_REQUEST_TYPE_BROWSE", "token": "tok1"}},
		}},
	}}}
	header := map[string]any{"title": map[string]any{"runs": []any{map[string]any{"text": "Untitled count"}}}}
	first := browsePage(t, header, listItem("aaaaaaaaaa1", "One", "A", "X", "3:05"), executor)
	next := continuationPage(t, listItem("aaaaaaaaaa2", "Two", "B", "Y", "3:05"))
	a, _ := newFakeYTM(t, nil, map[string]http.HandlerFunc{
		"POST /youtubei/v1/browse": func(w http.ResponseWriter, r *http.Request) {
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			if body["continuation"] == "tok1" {
				w.Write([]byte(next))
				return
			}
			w.Write([]byte(first))
		},
	})
	got, err := a.Playlist(context.Background(), "PLx", 50)
	if err != nil || got == nil {
		t.Fatalf("Playlist = %v, %v", got, err)
	}
	if got.TotalTracks != 2 || len(got.Tracks) != 2 {
		t.Errorf("total = %d, tracks = %v", got.TotalTracks, trackURLs(got.Tracks))
	}
}

func TestPlaylistFromADetailHeader(t *testing.T) {
	page := marshalJSON(t, map[string]any{
		"header": map[string]any{"musicDetailHeaderRenderer": map[string]any{
			"title":          map[string]any{"runs": []any{map[string]any{"text": "Old layout"}}},
			"secondSubtitle": map[string]any{"runs": []any{map[string]any{"text": "12 songs"}, map[string]any{"text": " • "}, map[string]any{"text": "40 minutes"}}},
			"thumbnail": map[string]any{"croppedSquareThumbnailRenderer": map[string]any{"thumbnail": map[string]any{
				"thumbnails": []any{map[string]any{"url": "small", "width": 60}, map[string]any{"url": "large", "width": 544}},
			}}},
		}},
		"contents": map[string]any{"singleColumnBrowseResultsRenderer": map[string]any{"tabs": []any{
			map[string]any{"tabRenderer": map[string]any{"content": map[string]any{"sectionListRenderer": map[string]any{"contents": []any{
				map[string]any{"musicPlaylistShelfRenderer": map[string]any{"contents": []any{listItem("aaaaaaaaaa1", "One", "A", "X", "3:05")}}},
			}}}}},
		}}},
	})
	a, _ := newFakeYTM(t, nil, map[string]http.HandlerFunc{"POST /youtubei/v1/browse": respond(page)})
	got, err := a.Playlist(context.Background(), "PLold", 50)
	if err != nil || got == nil {
		t.Fatalf("Playlist = %v, %v", got, err)
	}
	if got.Title != "Old layout" || got.TotalTracks != 12 || got.Artwork != "large" || len(got.Tracks) != 1 {
		t.Errorf("playlist = %+v", got)
	}
}

func TestParseDuration(t *testing.T) {
	tests := []struct {
		in   string
		want *int
	}{
		{"3:45", new(225)},
		{" 1:02:03 ", new(3723)},
		{"1:00:00:05", new(5)},
		{"45", new(45)},
		{"", nil},
		{" ", nil},
		{"2,343", nil},
		{"3:", nil},
	}
	for _, tt := range tests {
		if got := parseDuration(tt.in); !equalPtr(got, tt.want) {
			t.Errorf("parseDuration(%q) = %v, want %v", tt.in, ptrValue(got), ptrValue(tt.want))
		}
	}
}
