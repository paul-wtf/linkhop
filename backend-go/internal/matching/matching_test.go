package matching

import (
	"math"
	"strings"
	"testing"

	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

type item struct {
	title   string
	artists []string
	dur     *int
}

func (i item) content() models.ResolvedContent {
	return models.ResolvedContent{
		Service:     "spotify",
		ContentType: models.ContentTypeTrack,
		ID:          "x",
		Title:       i.title,
		Artists:     i.artists,
		DurationMS:  i.dur,
	}
}

func near(t *testing.T, label string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) >= 1e-9 {
		t.Errorf("%s = %v, want %v", label, got, want)
	}
}

func meta(title string, artists []string, durationMS int) item {
	return item{title, artists, &durationMS}
}

func noDuration(title string, artists []string) item {
	return item{title, artists, nil}
}

var (
	pangram               = "The quick brown fox jumps over the lazy dog while the five boxing wizards jump quickly and pack my box with five dozen liquor jugs, sphinx of black quartz judge my vow, how vexingly quick daft zebras jump, bright vixens jump dozy fowl quack, jackdaws love my big sphinx of quartz"
	longTitle             = (pangram + pangram)[:250]
	longTitleEdited       = replaceAt(longTitle, 100, "#")
	mixedTitle            = strings.Repeat("Nightcall ", 10) + strings.Repeat("Quasar Zeta Orchestra ", 7)
	mixedTitleEdited      = replaceAt(mixedTitle, 50, "Q")
	repetitiveTitle       = strings.Repeat("abcdefghij", 25)
	repetitiveTitleEdited = replaceAt(repetitiveTitle, 120, "z")
)

func replaceAt(s string, i int, r string) string {
	return s[:i] + r + s[i+1:]
}

func TestPyLowerFollowsPythonStrLower(t *testing.T) {
	for in, want := range map[string]string{
		"ΕΛΛΑΣ":    "ελλας",
		"ΟΔΥΣΣΕΥΣ": "οδυσσευς",
		"Σ":        "σ",
		"ΑΣ ΒΣ":    "ας βς",
		"İstanbul": "i\xcc\x87stanbul",
		"KAVINSKY": "kavinsky",
		"Ünï":      "ünï",
		"":         "",
	} {
		if got := PyLower(in); got != want {
			t.Errorf("PyLower(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTitleSimilarity(t *testing.T) {
	for _, tc := range titleSimilarityParity {
		near(t, "TitleSimilarity("+tc.a+", "+tc.b+")", TitleSimilarity(tc.a, tc.b), tc.want)
	}

	if got := TitleSimilarity("Nightcall", "night-call!"); got <= 0.85 {
		t.Errorf("case and punctuation: %v, want > 0.85", got)
	}
	if got := TitleSimilarity("Nightcall", "Daybreak"); got >= 0.3 {
		t.Errorf("different titles: %v, want < 0.3", got)
	}
	near(t, "perfect", TitleSimilarity("Nightcall", "Nightcall"), 1.0)
}

func TestTitleSimilarityEmptyNormalisation(t *testing.T) {
	near(t, "symbols vs title", TitleSimilarity("🎵🎶", "Nightcall"), 0.0)
	near(t, "symbols vs symbols", TitleSimilarity("🎵🎶", "🎵🎶"), 0.0)
}

func TestTitleSimilarityIgnoresFeatAndRemasterTags(t *testing.T) {
	for _, title := range []string{
		"Nightcall (feat. Lovefoxxx)",
		"Nightcall [ft. Lovefoxxx]",
		"Nightcall feat. Lovefoxxx",
		"Nightcall (2011 Remaster)",
		"Nightcall - Remastered 2020",
	} {
		near(t, title, TitleSimilarity(title, "Nightcall"), 1.0)
	}
}

func TestTitleSimilarityQualifierWordAsTitle(t *testing.T) {
	near(t, "Live", TitleSimilarity("Live", "Live"), 1.0)
	near(t, "(Remix)", TitleSimilarity("(Remix)", "Remix"), 1.0)
}

func TestArtistOverlap(t *testing.T) {
	for _, tc := range artistOverlapParity {
		near(t, strings.Join(tc.a, "+")+" vs "+strings.Join(tc.b, "+"), ArtistOverlap(tc.a, tc.b), tc.want)
	}

	near(t, "exact", ArtistOverlap([]string{"Kavinsky"}, []string{"Kavinsky"}), 1.0)
	if got := ArtistOverlap([]string{"Kavinsky", "Daft Punk"}, []string{"Kavinsky"}); got <= 0 || got >= 1 {
		t.Errorf("partial overlap = %v, want within (0, 1)", got)
	}
	near(t, "none", ArtistOverlap([]string{"Kavinsky"}, []string{"Other"}), 0.0)
	near(t, "empty left", ArtistOverlap(nil, []string{"Kavinsky"}), 0.0)
	near(t, "empty right", ArtistOverlap([]string{"Kavinsky"}, nil), 0.0)
	near(t, "feat joined", ArtistOverlap([]string{"Kavinsky feat. Daft Punk"}, []string{"Kavinsky", "Daft Punk"}), 1.0)
	if got := ArtistOverlap([]string{"Kavinsky ft Daft Punk"}, []string{"Kavinsky"}); got <= 0.3 {
		t.Errorf("ft joined = %v, want > 0.3", got)
	}
}

func TestDurationScore(t *testing.T) {
	for _, tc := range durationParity {
		near(t, "DurationScore", DurationScore(tc.a, tc.b), tc.want)
	}

	near(t, "exact", DurationScore(new(257000), new(257000)), 1.0)
	if got := DurationScore(new(257000), new(252000)); got <= 0.4 || got >= 0.6 {
		t.Errorf("5s apart = %v, want within (0.4, 0.6)", got)
	}
	near(t, "30s apart", DurationScore(new(257000), new(227000)), 0.0)
	near(t, "left missing", DurationScore(nil, new(257000)), 0.5)
	near(t, "right missing", DurationScore(new(257000), nil), 0.5)
	near(t, "both missing", DurationScore(nil, nil), 0.5)
}

func TestScoreCandidate(t *testing.T) {
	for _, tc := range scoreParity {
		label := tc.source.title + " vs " + tc.candidate.title
		got := ScoreCandidate(tc.source.content(), tc.candidate.content(), tc.match)
		near(t, label, got, tc.want)
	}
}

func TestScoreCandidatePerfectMetadata(t *testing.T) {
	a := meta("Nightcall", []string{"Kavinsky"}, 257000)
	if got := ScoreCandidate(a.content(), a.content(), models.MatchMetadata); got < 0.95 {
		t.Errorf("perfect metadata = %v, want >= 0.95", got)
	}
}

func TestScoreCandidateIDMatchIsAlwaysOne(t *testing.T) {
	wrong := meta("wrong", []string{"also wrong"}, 1)
	other := meta("Nightcall", []string{"Kavinsky"}, 257000)
	for _, match := range []models.MatchType{models.MatchISRC, models.MatchUPC} {
		near(t, string(match), ScoreCandidate(wrong.content(), other.content(), match), 1.0)
	}
}

func TestScoreCandidateAlbumAndArtistReachOne(t *testing.T) {
	album := noDuration("OutRun", []string{"Kavinsky"})
	near(t, "album", ScoreCandidate(album.content(), album.content(), models.MatchMetadata), 1.0)

	artist := noDuration("Kavinsky", []string{"Kavinsky"})
	near(t, "artist", ScoreCandidate(artist.content(), artist.content(), models.MatchMetadata), 1.0)
}

func TestScoreCandidateFeatTagsDoNotPenalise(t *testing.T) {
	src := meta("Nightcall (feat. Lovefoxxx)", []string{"Kavinsky"}, 257000)
	split := meta("Nightcall", []string{"Kavinsky", "Lovefoxxx"}, 257000)
	primary := meta("Nightcall", []string{"Kavinsky"}, 257000)
	near(t, "split", ScoreCandidate(src.content(), split.content(), models.MatchMetadata), 1.0)
	near(t, "primary", ScoreCandidate(src.content(), primary.content(), models.MatchMetadata), 1.0)
}

func TestScoreCandidateQualifierMismatchNeverOK(t *testing.T) {
	studio := meta("Nightcall", []string{"Kavinsky"}, 257000)
	for _, variant := range []string{
		"Nightcall (Live)",
		"Nightcall - Acoustic Version",
		"Nightcall (Club Remix)",
		"Nightcall [Instrumental]",
		"Nightcall (Sped Up)",
		"Nightcall (Slowed + Reverb)",
	} {
		cand := meta(variant, []string{"Kavinsky"}, 257000)
		score := ScoreCandidate(studio.content(), cand.content(), models.MatchMetadata)
		if ThresholdStatus(score) == models.StatusOK {
			t.Errorf("%s scored %v", variant, score)
		}
	}
}

func TestScoreCandidateKaraokeCoverIsRejected(t *testing.T) {
	studio := meta("Nightcall", []string{"Kavinsky"}, 257000)
	cover := meta("Nightcall (Karaoke Version)", []string{"Karaoke Stars"}, 257000)
	score := ScoreCandidate(studio.content(), cover.content(), models.MatchMetadata)
	if got := ThresholdStatus(score); got != models.StatusNotFound {
		t.Errorf("karaoke cover: status %q (score %v), want not_found", got, score)
	}
}

func TestScoreCandidateMatchingQualifiersScoreHigh(t *testing.T) {
	a := meta("Nightcall (Live)", []string{"Kavinsky"}, 257000)
	b := meta("Nightcall - Live at Brixton", []string{"Kavinsky"}, 257000)
	near(t, "title", TitleSimilarity(a.title, b.title), 1.0)
	near(t, "score", ScoreCandidate(a.content(), b.content(), models.MatchMetadata), 1.0)
}

func TestThresholdStatus(t *testing.T) {
	for _, tc := range []struct {
		confidence float64
		want       models.Status
	}{
		{1.0, models.StatusOK},
		{0.8, models.StatusOK},
		{0.7, models.StatusOK},
		{0.69999, models.StatusOKLow},
		{0.5, models.StatusOKLow},
		{0.4, models.StatusOKLow},
		{0.39999, models.StatusNotFound},
		{0.3, models.StatusNotFound},
		{0, models.StatusNotFound},
	} {
		if got := ThresholdStatus(tc.confidence); got != tc.want {
			t.Errorf("ThresholdStatus(%v) = %q, want %q", tc.confidence, got, tc.want)
		}
	}
}

func TestSequenceRatio(t *testing.T) {
	for _, tc := range sequenceRatioParity {
		near(t, "sequenceRatio", sequenceRatio(tc.a, tc.b), tc.want)
	}
}

var titleSimilarityParity = []struct {
	a, b string
	want float64
}{
	{"Café del Mar", "Cafe Del Mar", 1.0},
	{"Song (feat. X)", "Song", 1.0},
	{"Song - Live", "Song", 0.7},
	{"Song (Remastered 2011)", "Song", 1.0},
	{"Nightcall", "Nightcall (Live)", 0.7},
	{longTitle, longTitleEdited, 0.4065040650406504},
	{longTitleEdited, longTitle, 0.4065040650406504},
	{repetitiveTitle, repetitiveTitleEdited, 0.48},
	{mixedTitle, mixedTitleEdited, 0.1976284584980237},
	{longTitle, longTitle, 1.0},
	{"Ça plane pour moi", "Ca plane pour moi", 1.0},
	{"", "", 0.0},
	{"", "Song", 0.0},
	{"Song", "", 0.0},
	{"ΟΔΥΣΣΕΥΣ", "Οδυσσευς", 1.0},
	{"ΟΔΥΣΣΕΥΣ", "οδυσσευσ", 0.875},
	{"ΑΣ ΒΣ", "ας βς", 1.0},
	{"Song featurıng X", "Song", 1.0},
	{"Song FEATURİNG X", "Song", 1.0},
	{"Song - Live\n", "Song", 0.7},
	{"Song feat. X\n", "Song", 1.0},
	{"Song (Live)", "Song", 0.7},
	{"Song\u000b-\u000bLive", "Song", 0.7},
	{"Song\u001c-\u001cLive", "Song", 0.7},
	{"Song　-　Live", "Song", 0.7},
	{"Song (feat. X)", "Song", 1.0},
	{"夜に駆ける", "夜に駆ける (Live)", 0.7},
	{"कि", "की", 1.0},
	{"Ｎｉｇｈｔｃａｌｌ", "Nightcall", 1.0},
	{"ﬁnal", "final", 1.0},
	{"Song (liveø)", "Song", 0.5714285714285714},
	{"Song (live)", "Song", 0.7},
	{"Song live", "Song", 0.6153846153846154},
	{"Song (Olive)", "Song", 0.5714285714285714},
	{"Song - Live", "Song (Acoustic)", 0.7},
	{"Song ft. X", "Song", 1.0},
	{"Song Ft X", "Song", 1.0},
	{"Song FEATURING X", "Song", 1.0},
	{"Song (with Y)", "Song", 1.0},
	{"(feat. X)", "Song", 0.0},
	{"(feat. X)", "(feat. X)", 1.0},
	{"Song [Remix]", "Song", 0.7},
	{"Song (Club Remix)", "Song (Radio Mix)", 1.0},
	{"Song (Sped Up)", "Song (Nightcore)", 1.0},
	{"Song (A Cappella)", "Song", 0.7},
	{"Song (Slowed + Reverb)", "Song", 0.7},
	{"Song (Demo)", "Song (Unplugged)", 0.7},
	{"Song (Karaoke Version)", "Song (Tribute)", 1.0},
	{"Song (Instrumental)", "Song", 0.7},
	{"Song - 2011 Remaster", "Song", 1.0},
	{"Song - Remastered - Live", "Song", 0.7},
	{"Song - Not a qualifier", "Song", 0.3333333333333333},
	{"Song (Part 2)", "Song (Part 2)", 1.0},
	{"A - B", "A", 0.5},
	{"Song – Live", "Song", 0.7},
	{"Song — Live", "Song", 0.7},
	{"Song (Live) (feat. X)", "Song", 0.7},
	{"Song - Live\n - Demo", "Song (Live)", 0.7},
	{"Song - Live\n - Demo", "Song (Live) [Demo]", 1.0},
	{"Song - Live\n - Demo", "Song", 0.7},
	{"Song [Live] [Remastered]", "Song", 0.7},
	{"Song ((Live))", "Song", 0.7},
	{"Song (Live]", "Song", 0.7},
	{"Song_(Live)", "Song", 0.6222222222222221},
	{"Ünïcödé Tïtle", "Unicode Title", 1.0},
	{"Straße", "Strasse", 0.7692307692307693},
	{"İstanbul", "Istanbul", 1.0},
	{"Nightcall", "night-call!", 0.9473684210526315},
	{"Nightcall", "Daybreak", 0.11764705882352941},
	{"🎵🎶", "Nightcall", 0.0},
	{"🎵🎶", "🎵🎶", 0.0},
	{"Live", "Live", 1.0},
	{"(Remix)", "Remix", 1.0},
	{"Nightcall (feat. Lovefoxxx)", "Nightcall", 1.0},
	{"Nightcall [ft. Lovefoxxx]", "Nightcall", 1.0},
	{"Nightcall feat. Lovefoxxx", "Nightcall", 1.0},
	{"Nightcall (2011 Remaster)", "Nightcall", 1.0},
	{"Nightcall - Remastered 2020", "Nightcall", 1.0},
	{"Nightcall (Live)", "Nightcall - Live at Brixton", 1.0},
	{"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaab", 0.9523809523809523},
	{"abcabcabcabcabc", "cbacbacbacba", 0.4444444444444444},
	{"Hello World Hello World", "World Hello World Hello", 0.7391304347826086},
}

var artistOverlapParity = []struct {
	a, b []string
	want float64
}{
	{[]string{"Kavinsky feat. Daft Punk"}, []string{"Kavinsky", "Daft Punk"}, 1.0},
	{[]string{"A feat. B"}, []string{"A", "B"}, 1.0},
	{[]string{"Kavinsky ft Daft Punk"}, []string{"Kavinsky"}, 0.3333333333333333},
	{[]string{"Kavinsky"}, []string{"Kavinsky"}, 1.0},
	{[]string{"Kavinsky", "Daft Punk"}, []string{"Kavinsky"}, 0.3333333333333333},
	{[]string{"Kavinsky"}, []string{"Other"}, 0.0},
	{nil, []string{"Kavinsky"}, 0.0},
	{[]string{"Kavinsky"}, nil, 0.0},
	{nil, nil, 0.0},
	{[]string{"Beyoncé"}, []string{"Beyonce"}, 1.0},
	{[]string{"AC/DC"}, []string{"AC DC"}, 1.0},
	{[]string{"A & B"}, []string{"A and B"}, 1.0},
	{[]string{"Simon with Garfunkel"}, []string{"Simon", "Garfunkel"}, 1.0},
	{[]string{"ΣΑΣ"}, []string{"σας"}, 1.0},
	{[]string{"Sigur Rós"}, []string{"Sigur Ros"}, 1.0},
	{[]string{"feat"}, []string{"ft"}, 0.0},
	{[]string{"Björk", "Sjón"}, []string{"Bjork"}, 0.5},
}

var scoreParity = []struct {
	source, candidate item
	match             models.MatchType
	want              float64
}{
	{item{"Nightcall", []string{"Kavinsky"}, new(257000)}, item{"Nightcall", []string{"Kavinsky"}, new(257000)}, models.MatchMetadata, 1.0},
	{item{"Nightcall", []string{"Kavinsky"}, new(257000)}, item{"Nightcall", []string{"Kavinsky"}, new(261000)}, models.MatchMetadata, 0.92},
	{item{"Nightcall", []string{"Kavinsky"}, new(257000)}, item{"Nightcall", []string{"Kavinsky"}, new(268000)}, models.MatchMetadata, 0.8},
	{item{"Nightcall", []string{"Kavinsky"}, new(257000)}, item{"Nightcall", []string{"Kavinsky"}, new(252000)}, models.MatchMetadata, 0.9},
	{item{"Nightcall", []string{"Kavinsky"}, new(257000)}, item{"Nightcall", []string{"Kavinsky"}, nil}, models.MatchMetadata, 1.0},
	{item{"Nightcall", []string{"Kavinsky"}, nil}, item{"Nightcall", []string{"Kavinsky"}, new(257000)}, models.MatchMetadata, 1.0},
	{item{"wrong", []string{"also wrong"}, new(1)}, item{"Nightcall", []string{"Kavinsky"}, new(257000)}, models.MatchISRC, 1.0},
	{item{"wrong", []string{"also wrong"}, new(1)}, item{"Nightcall", []string{"Kavinsky"}, new(257000)}, models.MatchUPC, 1.0},
	{item{"Nightcall (feat. Lovefoxxx)", []string{"Kavinsky"}, new(257000)}, item{"Nightcall", []string{"Kavinsky", "Lovefoxxx"}, new(257000)}, models.MatchMetadata, 1.0},
	{item{"Nightcall (feat. Lovefoxxx)", []string{"Kavinsky"}, nil}, item{"Nightcall", []string{"Kavinsky"}, nil}, models.MatchMetadata, 1.0},
	{item{"Nightcall", []string{"Kavinsky"}, new(257000)}, item{"Nightcall (Live)", []string{"Kavinsky"}, new(257000)}, models.MatchMetadata, 0.63},
	{item{"Nightcall", []string{"Kavinsky"}, new(257000)}, item{"Nightcall - Acoustic Version", []string{"Kavinsky"}, new(257000)}, models.MatchMetadata, 0.63},
	{item{"Nightcall", []string{"Kavinsky"}, new(257000)}, item{"Nightcall (Club Remix)", []string{"Kavinsky"}, new(257000)}, models.MatchMetadata, 0.63},
	{item{"Nightcall", []string{"Kavinsky"}, new(257000)}, item{"Nightcall [Instrumental]", []string{"Kavinsky"}, new(257000)}, models.MatchMetadata, 0.63},
	{item{"Nightcall", []string{"Kavinsky"}, new(257000)}, item{"Nightcall (Sped Up)", []string{"Kavinsky"}, new(257000)}, models.MatchMetadata, 0.63},
	{item{"Nightcall", []string{"Kavinsky"}, new(257000)}, item{"Nightcall (Slowed + Reverb)", []string{"Kavinsky"}, new(257000)}, models.MatchMetadata, 0.63},
	{item{"Nightcall", []string{"Kavinsky"}, new(257000)}, item{"Nightcall (Karaoke Version)", []string{"Karaoke Stars"}, new(257000)}, models.MatchMetadata, 0.23},
	{item{"Nightcall (Live)", []string{"Kavinsky"}, new(257000)}, item{"Nightcall - Live at Brixton", []string{"Kavinsky"}, new(257000)}, models.MatchMetadata, 1.0},
	{item{"Café del Mar", []string{"Energy 52"}, nil}, item{"Cafe Del Mar", []string{"Energy 52"}, nil}, models.MatchMetadata, 1.0},
	{item{"Song (feat. X)", []string{"A feat. B"}, new(200000)}, item{"Song", []string{"A", "B"}, new(203000)}, models.MatchMetadata, 0.94},
	{item{"Song", []string{"A"}, new(200000)}, item{"Song", []string{"B"}, new(200000)}, models.MatchMetadata, 0.6},
	{item{"🎵🎶", []string{"A"}, new(200000)}, item{"🎵🎶", []string{"A"}, new(200000)}, models.MatchMetadata, 0.6},
	{item{"", nil, nil}, item{"", nil, nil}, models.MatchMetadata, 0.0},
	{item{"Nightcall", nil, new(257000)}, item{"Nightcall", []string{"Kavinsky"}, new(257000)}, models.MatchMetadata, 0.6},
	{item{longTitle, []string{"A"}, nil}, item{longTitleEdited, []string{"A"}, nil}, models.MatchMetadata, 0.703},
	{item{repetitiveTitle, []string{"A"}, nil}, item{repetitiveTitleEdited, []string{"A"}, nil}, models.MatchMetadata, 0.74},
	{item{"OutRun", []string{"Kavinsky"}, nil}, item{"OutRun", []string{"Kavinsky"}, nil}, models.MatchMetadata, 1.0},
	{item{"OutRun", []string{"Kavinsky"}, nil}, item{"Out Run (Deluxe Edition)", []string{"Kavinsky"}, nil}, models.MatchMetadata, 0.714},
	{item{"OutRun", []string{"Kavinsky"}, nil}, item{"OutRun (Live)", []string{"Kavinsky"}, nil}, models.MatchMetadata, 0.6},
	{item{"OutRun", []string{"Kavinsky"}, nil}, item{"Outrun", []string{"Kavinsky", "Guest"}, nil}, models.MatchMetadata, 0.75},
	{item{"Kavinsky", []string{"Kavinsky"}, nil}, item{"Kavinsky", []string{"Kavinsky"}, nil}, models.MatchMetadata, 1.0},
	{item{"abcdefgh (Live)", []string{"X"}, nil}, item{"xyzwvuts", []string{"Y"}, nil}, models.MatchMetadata, 0.0},
	{item{"Song", []string{"X"}, nil}, item{"Song (Live)", []string{"Y"}, nil}, models.MatchMetadata, 0.1},
	{item{"abcdefgh", []string{"X"}, nil}, item{"axyzwvut", []string{"Y"}, nil}, models.MatchMetadata, 0.062},
	{item{"abcdefgh", []string{"X"}, nil}, item{"axyzwvut", []string{"X"}, nil}, models.MatchMetadata, 0.562},
	{item{"abcdefgh", []string{"X Y Z W"}, nil}, item{"axyzwvut", []string{"X"}, nil}, models.MatchMetadata, 0.188},
	{item{"abcdefgh", []string{"X"}, nil}, item{"abcxyzwv", []string{"X"}, nil}, models.MatchMetadata, 0.688},
	{item{"abcdefgh", []string{"X Y Z W"}, nil}, item{"abcxyzwv", []string{"X"}, nil}, models.MatchMetadata, 0.312},
	{item{"abcdefgh", []string{"X"}, nil}, item{"abcdexyz", []string{"X"}, nil}, models.MatchMetadata, 0.812},
	{item{"abcdefgh", []string{"X Y Z W"}, nil}, item{"abcdexyz", []string{"X"}, nil}, models.MatchMetadata, 0.438},
	{item{"abcdefgh", []string{"X"}, nil}, item{"abcdefgx", []string{"X"}, nil}, models.MatchMetadata, 0.938},
}

var durationParity = []struct {
	a, b *int
	want float64
}{
	{new(257000), new(257000), 1.0},
	{new(257000), new(261000), 0.6},
	{new(257000), new(268000), 0.0},
	{new(257000), new(252000), 0.5},
	{new(0), new(4000), 0.6},
	{new(0), new(11000), 0.0},
	{new(0), new(10000), 0.0},
	{new(1000), new(1500), 0.95},
	{nil, new(5), 0.5},
	{new(5), nil, 0.5},
	{nil, nil, 0.5},
}

var sequenceRatioParity = []struct {
	a, b string
	want float64
}{
	{"abcd", "bcde", 0.75},
	{"", "", 1.0},
	{"a", "", 0.0},
	{"private Thread currentThread;", "private volatile Thread currentThread;", 0.8656716417910447},
	{"日本語日本語", "日本日本語語", 0.6666666666666666},
	{"😀a😀b", "😀b😀a", 0.5},
	{longTitle, longTitleEdited, 0.4},
	{repetitiveTitle, repetitiveTitleEdited, 0.48},
	{mixedTitle, mixedTitleEdited, 0.1968503937007874},
	{strings.Repeat("x", 199) + "y", "y" + strings.Repeat("x", 199), 0.005},
	{strings.Repeat("x", 200) + "y", "y" + strings.Repeat("x", 200), 0.004975124378109453},
	{strings.Repeat("ab", 100), strings.Repeat("ba", 100), 0.0},
	{strings.Repeat("ab", 99) + "c", strings.Repeat("cb", 99) + "a", 0.010050251256281407},
	{"QQQ", strings.Repeat("z", 100) + "QQQ" + strings.Repeat("z", 97), 0.029556650246305417},
	{"QQQQ", strings.Repeat("z", 100) + "QQQQ" + strings.Repeat("z", 96), 0.0},
	{"aaaQ", strings.Repeat("a", 240) + "Q", 0.0326530612244898},
	{"Qaaa", "Q" + strings.Repeat("a", 240), 0.0326530612244898},
	{"xaaaQaaay", strings.Repeat("a", 100) + "Q" + strings.Repeat("a", 140) + "z", 0.055776892430278883},
}
