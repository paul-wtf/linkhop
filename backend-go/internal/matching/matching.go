package matching

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

const (
	qualifierMismatchPenalty = 0.25
	titleMismatchFactor      = 0.7
)

// Python's \s is unicode.IsSpace plus U+001C..U+001F; Go's \s is ASCII-only.
const spaceClass = `[\t-\r\x1c-\x1f \x{85}\x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}]`

var (
	bracketRE = regexp.MustCompile(spaceClass + `*[(\[]([^()\[\]]+)[)\]]`)
	dashRE    = regexp.MustCompile(spaceClass + `+[-\x{2013}\x{2014}]` + spaceClass + `+(.+)\n?$`)

	// Python's re.IGNORECASE also lets U+0130 and U+0131 match "i".
	inlineFeatRE = regexp.MustCompile(`(?i)` + spaceClass + `+(?:feat\.?|ft\.?|featur[i\x{130}\x{131}]ng)` + spaceClass + `+(.+)\n?$`)
	featPrefixRE = regexp.MustCompile(`^(?:feat|ft|featuring|with)\s+(.+)$`)
	remasterRE   = regexp.MustCompile(`\bremaster(?:ed)?\b`)
)

type qualifiers uint16

const (
	qualLive qualifiers = 1 << iota
	qualAcoustic
	qualRemix
	qualInstrumental
	qualKaraoke
	qualSpedUp
	qualSlowed
	qualDemo
	qualAcapella
)

var qualifierPatterns = []struct {
	bit qualifiers
	re  *regexp.Regexp
}{
	{qualLive, regexp.MustCompile(`\blive\b`)},
	{qualAcoustic, regexp.MustCompile(`\b(?:acoustic|unplugged)\b`)},
	{qualRemix, regexp.MustCompile(`\b(?:remix|(?:radio|club|extended|dub|vip|bootleg)\s+mix)\b`)},
	{qualInstrumental, regexp.MustCompile(`\binstrumental\b`)},
	{qualKaraoke, regexp.MustCompile(`\b(?:karaoke|tribute)\b`)},
	{qualSpedUp, regexp.MustCompile(`\b(?:sped\s+up|speed\s+up|nightcore)\b`)},
	{qualSlowed, regexp.MustCompile(`\bslowed\b`)},
	{qualDemo, regexp.MustCompile(`\bdemo\b`)},
	{qualAcapella, regexp.MustCompile(`\b(?:a\s+capp?ella|acapp?ella)\b`)},
}

// Some services return "A feat. B" as one artist name, others split it.
var artistStopwords = map[string]bool{"feat": true, "ft": true, "featuring": true, "with": true, "and": true}

type tokenSet map[string]struct{}

func (s tokenSet) add(tokens []string) {
	for _, t := range tokens {
		if t != "" && !artistStopwords[t] {
			s[t] = struct{}{}
		}
	}
}

func (s tokenSet) union(o tokenSet) tokenSet {
	out := make(tokenSet, len(s)+len(o))
	for t := range s {
		out[t] = struct{}{}
	}
	for t := range o {
		out[t] = struct{}{}
	}
	return out
}

func isWord(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r)
}

func isCased(r rune) bool {
	return unicode.IsUpper(r) || unicode.IsLower(r) || unicode.IsTitle(r) ||
		unicode.Is(unicode.Other_Lowercase, r) || unicode.Is(unicode.Other_Uppercase, r)
}

func isCaseIgnorable(r rune) bool {
	return unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf, unicode.Lm, unicode.Sk)
}

// PyLower follows Python's str.lower(), which unicode.ToLower does not: U+03A3 becomes a final sigma at the end of a word and U+0130 becomes "i" plus U+0307.
func PyLower(s string) string {
	runes := []rune(s)
	var b strings.Builder
	for i, r := range runes {
		switch r {
		case 'Σ':
			b.WriteRune(lowerSigma(runes, i))
		case 'İ':
			b.WriteString("i̇")
		default:
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

func lowerSigma(runes []rune, i int) rune {
	j := i - 1
	for j >= 0 && isCaseIgnorable(runes[j]) {
		j--
	}
	if j < 0 || !isCased(runes[j]) {
		return 'σ'
	}
	j = i + 1
	for j < len(runes) && isCaseIgnorable(runes[j]) {
		j++
	}
	if j < len(runes) && isCased(runes[j]) {
		return 'σ'
	}
	return 'ς'
}

func normalize(s string) string {
	var b strings.Builder
	pendingSpace := false
	for _, r := range norm.NFKD.String(s) {
		if norm.NFKD.PropertiesString(string(r)).CCC() != 0 {
			continue
		}
		if !isWord(r) {
			pendingSpace = b.Len() > 0
			continue
		}
		if pendingSpace {
			b.WriteByte(' ')
			pendingSpace = false
		}
		b.WriteRune(r)
	}
	return PyLower(b.String())
}

// Go's \b is ASCII-only, and every non-ASCII rune left after normalize is a word rune.
func asciiWordMask(s string) string {
	return strings.Map(func(r rune) rune {
		if r < utf8.RuneSelf {
			return r
		}
		return '0'
	}, s)
}

func classifySegment(segment string) (strip bool, quals qualifiers, feat []string) {
	text := normalize(segment)
	if text == "" {
		return false, 0, nil
	}
	masked := asciiWordMask(text)
	for _, q := range qualifierPatterns {
		if q.re.MatchString(masked) {
			quals |= q.bit
		}
	}
	if quals != 0 {
		return true, quals, nil
	}
	if m := featPrefixRE.FindStringSubmatch(text); m != nil {
		return true, 0, strings.Fields(m[1])
	}
	return remasterRE.MatchString(masked), 0, nil
}

type parsedTitle struct {
	base  string
	quals qualifiers
	feat  tokenSet
}

func parseTitle(raw string) parsedTitle {
	var quals qualifiers
	feat := tokenSet{}

	var cleaned strings.Builder
	last := 0
	for _, m := range bracketRE.FindAllStringSubmatchIndex(raw, -1) {
		strip, q, f := classifySegment(raw[m[2]:m[3]])
		if !strip {
			continue
		}
		quals |= q
		feat.add(f)
		cleaned.WriteString(raw[last:m[0]])
		cleaned.WriteByte(' ')
		last = m[1]
	}
	cleaned.WriteString(raw[last:])
	text := cleaned.String()

	for {
		m := dashRE.FindStringSubmatchIndex(text)
		if m == nil {
			break
		}
		strip, q, f := classifySegment(text[m[2]:m[3]])
		if !strip {
			break
		}
		quals |= q
		feat.add(f)
		text = text[:m[0]]
	}

	if m := inlineFeatRE.FindStringSubmatchIndex(text); m != nil && normalize(text[:m[0]]) != "" {
		feat.add(strings.Fields(normalize(text[m[2]:m[3]])))
		text = text[:m[0]]
	}

	base := normalize(text)
	if base == "" {
		return parsedTitle{base: normalize(raw)}
	}
	return parsedTitle{base: base, quals: quals, feat: feat}
}

func artistTokens(names []string) tokenSet {
	out := tokenSet{}
	for _, name := range names {
		out.add(strings.Fields(normalize(name)))
	}
	return out
}

func tokenJaccard(a, b tokenSet) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	inter := 0
	for t := range a {
		if _, ok := b[t]; ok {
			inter++
		}
	}
	return float64(inter) / float64(len(a)+len(b)-inter)
}

func titleScore(a, b parsedTitle) float64 {
	if a.base == "" || b.base == "" {
		return 0
	}
	sim := sequenceRatio(a.base, b.base)
	if a.quals != b.quals {
		sim *= titleMismatchFactor
	}
	return sim
}

func TitleSimilarity(a, b string) float64 {
	return titleScore(parseTitle(a), parseTitle(b))
}

func ArtistOverlap(a, b []string) float64 {
	return tokenJaccard(artistTokens(a), artistTokens(b))
}

func DurationScore(a, b *int) float64 {
	if a == nil || b == nil {
		return 0.5
	}
	diffSeconds := float64(max(*a, *b)-min(*a, *b)) / 1000
	return math.Max(0, 1.0-diffSeconds/10.0)
}

func ScoreCandidate(source, candidate models.ResolvedContent, match models.MatchType) float64 {
	if match == models.MatchISRC || match == models.MatchUPC {
		return 1.0
	}
	pa, pb := parseTitle(source.Title), parseTitle(candidate.Title)
	title := titleScore(pa, pb)

	ta, tb := artistTokens(source.Artists), artistTokens(candidate.Artists)
	artists := math.Max(tokenJaccard(ta, tb), tokenJaccard(ta.union(pa.feat), tb.union(pb.feat)))

	// The float64() conversions stop the compiler fusing multiply and add into an FMA, which rounds differently from Python.
	var score float64
	if source.DurationMS == nil || candidate.DurationMS == nil {
		score = float64(title*0.5) + float64(artists*0.5)
	} else {
		dur := DurationScore(source.DurationMS, candidate.DurationMS)
		score = float64(title*0.4) + float64(artists*0.4) + float64(dur*0.2)
	}

	if pa.quals != pb.quals {
		score = math.Max(0, score-qualifierMismatchPenalty)
	}
	return roundTo3(score)
}

// Python's round() rounds the exact binary value half to even; math.Round rounds half away from zero.
func roundTo3(x float64) float64 {
	r, _ := strconv.ParseFloat(strconv.FormatFloat(x, 'f', 3, 64), 64)
	return r
}

func ThresholdStatus(confidence float64) models.Status {
	switch {
	case confidence >= 0.7:
		return models.StatusOK
	case confidence >= 0.4:
		return models.StatusOKLow
	default:
		return models.StatusNotFound
	}
}
