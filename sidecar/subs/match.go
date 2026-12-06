package subs

import (
	"regexp"
	"sort"
	"strings"
)

// Levels of a Match, best first. The empty level means the names give nothing to compare.
const (
	MatchLikely   = "likely"
	MatchMaybe    = "maybe"
	MatchUnlikely = "unlikely"
	MatchNo       = "no"
)

// Match says how well a subtitle package fits a video, judging by their names alone. It is a
// hint for choosing what to download: release names are often wrong about the cut, so the
// timing check after the download (CheckTiming) has the last word.
//
// Reason is a code the UI words in its own language; Sub and Video carry what was compared:
//
//	parts    the subtitle is split into CD1/CD2…, the video is one file
//	episode  another episode                        Sub "S03E05"      Video "S03E04"
//	source   made from another source               Sub "hdtv"        Video "bluray"
//	edition  same source, another cut is named      Sub "dc+unrated"  Video ""
//	group    same source and release group          Sub "ETHEL"
//	same     same source, no other cut named        Sub "bluray"      Video "bluray"
type Match struct {
	Level  string `json:"level"`
	Reason string `json:"reason"`
	Sub    string `json:"sub,omitempty"`
	Video  string `json:"video,omitempty"`
}

// What a release was made from, in the order they are reported. WEB-DL and WEBRip of one
// film share their timing, so they are one source here.
var matchSources = []struct {
	key string
	re  *regexp.Regexp
}{
	{"bluray", regexp.MustCompile(`blu-?ray|bdrip|brrip|remux|蓝光|\bbd(?:1080p|720p|2160p)`)},
	{"web", regexp.MustCompile(`web-?dl|webrip|\bweb\b|\bamzn\b|\bnf\b|netflix|\bdsnp\b|\bhmax\b|\batvp\b|itunes`)},
	{"hdtv", regexp.MustCompile(`hdtv|pdtv`)},
	{"dvd", regexp.MustCompile(`dvdrip|dvdscr|\bdvd\d?\b`)},
	{"hdrip", regexp.MustCompile(`hdrip`)},
	// no bare "ts": it is also a video file extension
	{"cam", regexp.MustCompile(`\bcam\b|hdcam|camrip|\bhdts\b|telesync`)},
}

// Named cuts of a film; different cuts differ in length, so their subtitles do not fit.
var matchEditions = []struct {
	key string
	re  *regexp.Regexp
}{
	{"dc", regexp.MustCompile(`director'?s?[ .]cut|\bdc\b|导演剪辑`)},
	{"extended", regexp.MustCompile(`\bextended\b|加长`)},
	{"imax", regexp.MustCompile(`\bimax\b`)},
	{"remastered", regexp.MustCompile(`\bremastered\b|修复`)},
	{"theatrical", regexp.MustCompile(`\btheatrical\b|院线`)},
	{"uncut", regexp.MustCompile(`\buncut\b`)},
	{"unrated", regexp.MustCompile(`\bunrated\b|未分级`)},
}

var (
	// "CD1", "cd 2", "3CD": one film cut into several files
	matchPartsRe = regexp.MustCompile(`(?:^|[^a-z0-9])cd ?[1-9]|[^a-z0-9][2-9] ?cd(?:[^a-z0-9]|$)`)
	matchExtRe   = regexp.MustCompile(`(?i)\.(?:mkv|mp4|avi|ts|m2ts|mov|wmv|webm|srt|ass|ssa|vtt|sub|zip|rar)$`)
	// language marks that follow the release group in a subtitle file name
	matchLangTailRe = regexp.MustCompile(`(?i)[. _-](?:chs|cht|chi|eng|zh|en|sc|tc|简体|繁体|英文|中英|双语)(?:&(?:chs|cht|eng))?$`)
	matchGroupRe    = regexp.MustCompile(`(?i)-([a-z0-9]{2,15})$`)
	// endings that follow a hyphen without being a release group: WEB-DL, Blu-ray, DTS-HD, DTS-MA
	notGroups = map[string]bool{"dl": true, "ray": true, "hd": true, "ma": true, "rip": true, "es": true}
)

// nameTraits is what a release name says about the copy it belongs to.
type nameTraits struct {
	sources  []string
	editions []string
	parts    bool
	episodes []Episode
	group    string // as written; compared without case
}

// matchStem drops a name's file extension and treats "_" as a separator.
func matchStem(name string) string {
	stem := matchExtRe.ReplaceAllString(strings.TrimSpace(name), "")
	return strings.ReplaceAll(stem, "_", " ")
}

// groupOf is the release group a name ends with ("…x264-ETHEL.chs.srt" -> "ETHEL"), "" if none.
func groupOf(stem string) string {
	for matchLangTailRe.MatchString(stem) {
		stem = matchLangTailRe.ReplaceAllString(stem, "")
	}
	m := matchGroupRe.FindStringSubmatch(stem)
	if m == nil || notGroups[strings.ToLower(m[1])] {
		return ""
	}
	return m[1]
}

// traitsOf merges what all the given names say (a package has a title and several files).
func traitsOf(names ...string) nameTraits {
	var t nameTraits
	has := func(list []string, key string) bool {
		for _, k := range list {
			if k == key {
				return true
			}
		}
		return false
	}
	for _, name := range names {
		original := matchStem(name)
		stem := strings.ToLower(original)
		if stem == "" {
			continue
		}
		for _, s := range matchSources {
			if !has(t.sources, s.key) && s.re.MatchString(stem) {
				t.sources = append(t.sources, s.key)
			}
		}
		for _, e := range matchEditions {
			if !has(t.editions, e.key) && e.re.MatchString(stem) {
				t.editions = append(t.editions, e.key)
			}
		}
		t.parts = t.parts || matchPartsRe.MatchString(stem)
		if ep, ok := ParseEpisode(name); ok {
			t.episodes = append(t.episodes, ep)
		}
		if t.group == "" {
			t.group = groupOf(original)
		}
	}
	sort.Strings(t.editions)
	return t
}

func (e Episode) String() string {
	if e.Season > 0 {
		return sprintf("S%02dE%02d", e.Season, e.Number)
	}
	return sprintf("E%02d", e.Number)
}

// sameEpisode treats a missing season (0) as "any season".
func sameEpisode(a, b Episode) bool {
	return a.Number == b.Number && (a.Season == b.Season || a.Season == 0 || b.Season == 0)
}

// firstShared is the first of a's entries that b also has, "" when there is none.
func firstShared(a, b []string) string {
	for _, x := range a {
		for _, y := range b {
			if x == y {
				return x
			}
		}
	}
	return ""
}

// MatchName compares a video file name with a subtitle package's title and file names.
func MatchName(video, title string, files []string) Match {
	v := traitsOf(video)
	s := traitsOf(append([]string{title}, files...)...)

	if s.parts && !v.parts {
		return Match{Level: MatchNo, Reason: "parts"}
	}
	if len(v.episodes) > 0 && len(s.episodes) > 0 {
		found := false
		for _, ep := range s.episodes {
			found = found || sameEpisode(ep, v.episodes[0])
		}
		if !found {
			return Match{Level: MatchNo, Reason: "episode", Sub: s.episodes[0].String(), Video: v.episodes[0].String()}
		}
	}
	shared := firstShared(v.sources, s.sources)
	if len(v.sources) > 0 && len(s.sources) > 0 && shared == "" {
		return Match{Level: MatchUnlikely, Reason: "source", Sub: strings.Join(s.sources, "+"), Video: strings.Join(v.sources, "+")}
	}
	if subEd, videoEd := strings.Join(s.editions, "+"), strings.Join(v.editions, "+"); subEd != videoEd {
		return Match{Level: MatchMaybe, Reason: "edition", Sub: subEd, Video: videoEd}
	}
	if shared == "" {
		return Match{} // one side does not name its source
	}
	if v.group != "" && strings.EqualFold(v.group, s.group) {
		return Match{Level: MatchLikely, Reason: "group", Sub: v.group}
	}
	return Match{Level: MatchLikely, Reason: "same", Sub: shared, Video: shared}
}

// matchRank orders levels for display: likely, maybe, cannot tell, unlikely, no.
func matchRank(m *Match) int {
	if m == nil {
		return 2
	}
	switch m.Level {
	case MatchLikely:
		return 0
	case MatchMaybe:
		return 1
	case MatchUnlikely:
		return 3
	case MatchNo:
		return 4
	}
	return 2
}

// SortByMatch puts the results most likely to fit first; equals keep the source's order.
func SortByMatch(results []Result) {
	sort.SliceStable(results, func(i, j int) bool {
		return matchRank(results[i].Match) < matchRank(results[j].Match)
	})
}
