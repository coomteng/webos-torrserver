package subs

import (
	"encoding/json"
	"os"
	"testing"
)

// The 15 results assrt.net returned for this film on 2026-12-06, judged against the YIFY
// BluRay rip that was being watched.
func TestMatchNameRealSearch(t *testing.T) {
	raw, err := os.ReadFile("testdata/match/devils_advocate_search.json")
	if err != nil {
		t.Fatal(err)
	}
	var data struct {
		Video   string
		Results []struct {
			ID    string
			Title string
			Files []string
		}
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	want := map[string]Match{
		"663595": {Level: MatchLikely, Reason: "same", Sub: "bluray", Video: "bluray"},
		"624197": {Level: MatchMaybe, Reason: "edition", Sub: "unrated"},
		"461404": {Level: MatchMaybe, Reason: "edition", Sub: "dc+unrated"},
		"461405": {Level: MatchMaybe, Reason: "edition", Sub: "dc+unrated"},
		"451023": {}, // no title, no file names: nothing to compare
		"451024": {},
		"402276": {Level: MatchUnlikely, Reason: "source", Sub: "hdtv", Video: "bluray"},
		"308648": {Level: MatchNo, Reason: "parts"},
		"308650": {Level: MatchNo, Reason: "parts"},
		"302238": {Level: MatchUnlikely, Reason: "source", Sub: "hdtv", Video: "bluray"},
		"302239": {Level: MatchUnlikely, Reason: "source", Sub: "hdtv", Video: "bluray"},
		"311997": {Level: MatchMaybe, Reason: "edition", Sub: "unrated"},
		"224129": {Level: MatchMaybe, Reason: "edition", Sub: "unrated"},
		"217305": {Level: MatchMaybe, Reason: "edition", Sub: "dc+unrated"},
		"128495": {Level: MatchNo, Reason: "parts"},
	}
	if len(data.Results) != len(want) {
		t.Fatalf("fixture has %d results, want %d", len(data.Results), len(want))
	}
	for _, r := range data.Results {
		if got := MatchName(data.Video, r.Title, r.Files); got != want[r.ID] {
			t.Errorf("%s %q %v:\n got %+v\nwant %+v", r.ID, r.Title, r.Files, got, want[r.ID])
		}
	}
}

func TestMatchName(t *testing.T) {
	const web = "Mayday.2026.1080p.WEB.h264-ETHEL.mkv"
	const episode = "Tulsa.King.S03E04.1080p.WEBRip.x265-KONTRAST.mkv"
	cases := []struct {
		name, video, title string
		files              []string
		want               Match
	}{
		{"same release group", web, "", []string{"Mayday.2026.1080p.WEB.h264-ETHEL.chs.srt"},
			Match{Level: MatchLikely, Reason: "group", Sub: "ETHEL"}},
		{"WEB-DL and WEBRip are one source", web, "Mayday 2026 2160p AMZN WEB-DL DDP5.1 H.265-FLUX", nil,
			Match{Level: MatchLikely, Reason: "same", Sub: "web", Video: "web"}},
		{"BluRay subtitle for a WEB video", web, "Mayday.2026.BluRay.1080p.x264-SPARKS", nil,
			Match{Level: MatchUnlikely, Reason: "source", Sub: "bluray", Video: "web"}},
		{"a package that covers both sources", web, "Mayday 2026 BluRay / WEB-DL", nil,
			Match{Level: MatchLikely, Reason: "same", Sub: "web", Video: "web"}},
		{"extended video, plain subtitle", "Dune.2021.EXTENDED.1080p.BluRay.x264-GRP.mkv", "Dune 2021 1080p BluRay x264", nil,
			Match{Level: MatchMaybe, Reason: "edition", Video: "extended"}},
		{"same edition on both sides", "Dune.2021.EXTENDED.1080p.BluRay.x264-GRP.mkv", "沙丘 加长版 Dune 2021 BluRay", nil,
			Match{Level: MatchLikely, Reason: "same", Sub: "bluray", Video: "bluray"}},
		{"the episode is in the package", episode, "Tulsa King S03 WEBRip",
			[]string{"Tulsa.King.S03E03.WEBRip.srt", "Tulsa.King.S03E04.WEBRip.srt"},
			Match{Level: MatchLikely, Reason: "same", Sub: "web", Video: "web"}},
		{"another episode only", episode, "", []string{"Tulsa.King.S03E05.1080p.WEBRip.x265-KONTRAST.srt"},
			Match{Level: MatchNo, Reason: "episode", Sub: "S03E05", Video: "S03E04"}},
		{"another season only", episode, "Tulsa King S02E04 WEBRip", nil,
			Match{Level: MatchNo, Reason: "episode", Sub: "S02E04", Video: "S03E04"}},
		{"camera copy", web, "Mayday 2026 HDCAM x264", nil,
			Match{Level: MatchUnlikely, Reason: "source", Sub: "cam", Video: "web"}},
		{"group compared without case, shown as the video spells it", "Mayday.2026.1080p.WEB.h264-EtHeL.mkv", "", []string{"mayday.2026.1080p.web.h264-ethel.简体.srt"},
			Match{Level: MatchLikely, Reason: "group", Sub: "EtHeL"}},
		{"WEB-DL is not a release group", "Mayday.2026.1080p.WEB-DL.mkv", "Mayday 2026 1080p WEB-DL", nil,
			Match{Level: MatchLikely, Reason: "same", Sub: "web", Video: "web"}},
		{"odd letters do not break it", "İstanbul.2020.BluRay-GRP.mkv", "İstanbul 2020 BluRay-grp", nil,
			Match{Level: MatchLikely, Reason: "group", Sub: "GRP"}},
		{"video name without a source", "movie.mkv", "Mayday 2026 1080p BluRay", nil, Match{}},
		{"subtitle name without a source", web, "空难 Mayday (2026)", []string{"Mayday.chs.srt"}, Match{}},
		{"a .ts video is not a telesync", "Mayday.2026.1080p.BluRay.ts", "Mayday 2026 BluRay", nil,
			Match{Level: MatchLikely, Reason: "same", Sub: "bluray", Video: "bluray"}},
		{"split subtitle for a split video is not judged on parts", "Old.Film.1990.DVDRip.CD1.avi", "Old Film 1990 DVDRip", []string{"Old.Film.CD1.srt", "Old.Film.CD2.srt"},
			Match{Level: MatchLikely, Reason: "same", Sub: "dvd", Video: "dvd"}},
	}
	for _, c := range cases {
		if got := MatchName(c.video, c.title, c.files); got != c.want {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestSortByMatch(t *testing.T) {
	levels := []string{MatchNo, "", MatchMaybe, MatchUnlikely, MatchLikely, MatchMaybe, ""}
	results := make([]Result, len(levels))
	for i, l := range levels {
		results[i] = Result{ID: string(rune('a' + i)), Match: &Match{Level: l}}
	}
	SortByMatch(results)
	got := ""
	for _, r := range results {
		got += r.ID
	}
	// likely, maybe (in their order), cannot tell (in their order), unlikely, no
	if got != "ecfbgda" {
		t.Errorf("order %q, want %q", got, "ecfbgda")
	}
}
