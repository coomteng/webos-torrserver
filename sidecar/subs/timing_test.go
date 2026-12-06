package subs

import (
	"encoding/json"
	"math"
	"math/rand"
	"os"
	"sort"
	"testing"
)

// Two subtitles saved for one film on 2026-12-06 (The Devil's Advocate, 8635.8 s): sub1 from a
// plain BluRay release, sub2 from one labelled UNRATED. Both fit the film.
type cueFixture struct {
	VideoSecs float64 `json:"video_secs"`
	Sub1      struct{ Cues [][2]float64 }
	Sub2      struct{ Cues [][2]float64 }
}

func loadCues(t *testing.T) (film float64, sub1, sub2 []Cue) {
	t.Helper()
	raw, err := os.ReadFile("testdata/match/devils_advocate_cues.json")
	if err != nil {
		t.Fatal(err)
	}
	var f cueFixture
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	conv := func(in [][2]float64) []Cue {
		out := make([]Cue, len(in))
		for i, c := range in {
			out[i] = Cue{Start: int(math.Round(c[0] * 1000)), End: int(math.Round(c[1] * 1000))}
		}
		return out
	}
	return f.VideoSecs, conv(f.Sub1.Cues), conv(f.Sub2.Cues)
}

// remap moves every cue through f, which works in seconds (a shift, a frame-rate stretch,
// an inserted scene).
func remap(cues []Cue, f func(float64) float64) []Cue {
	ms := func(v int) int { return int(math.Round(f(float64(v)/1000) * 1000)) }
	out := make([]Cue, len(cues))
	for i, c := range cues {
		out[i] = Cue{Start: ms(c.Start), End: ms(c.End)}
	}
	return out
}

func TestCheckTimingAgainstTheFilm(t *testing.T) {
	film, sub1, sub2 := loadCues(t)
	for name, cues := range map[string][]Cue{"sub1": sub1, "sub2": sub2} {
		if got := CheckTiming(cues, film, nil); got.Level != TimingMaybe || got.Reason != "length" || got.Percent != 96 {
			t.Errorf("%s alone: %+v, want maybe/length at 96%%", name, got)
		}
	}
	// sub2's last cue ends at 8273.6 s, 362.2 s before the film does.
	// 7 minutes of extra scenes: the subtitle runs 58 s past the end of the film
	long := remap(sub2, func(s float64) float64 { return s + 420 })
	if got := CheckTiming(long, film, nil); got.Level != TimingNo || got.Reason != "longer" || got.Secs != 58 {
		t.Errorf("longer than the film: %+v, want no/longer by 58 s", got)
	}
	// a subtitle that stops at 71% of the film: another cut, or only one part
	short := remap(sub2, func(s float64) float64 { return s * 0.74 })
	if got := CheckTiming(short, film, nil); got.Level != TimingUnlikely || got.Reason != "shorter" || got.Percent != 71 {
		t.Errorf("much shorter: %+v, want unlikely/shorter at 71%%", got)
	}
	// up to 30 s past the end is credits music or a trailing notice
	if got := CheckTiming(remap(sub2, func(s float64) float64 { return s + 380 }), film, nil); got.Reason != "length" || got.Percent != 100 {
		t.Errorf("18 s past the end: %+v, want length at 100%%", got)
	}
	if got := CheckTiming(sub1, 0, nil); got != (Timing{}) {
		t.Errorf("unknown film length and no reference: %+v, want the zero value", got)
	}
	if got := CheckTiming(nil, film, sub1); got != (Timing{}) {
		t.Errorf("no cues: %+v, want the zero value", got)
	}
}

func TestCheckTimingAgainstAReference(t *testing.T) {
	film, sub1, sub2 := loadCues(t)
	stretch := func(k float64) func(float64) float64 { return func(s float64) float64 { return s * k } }
	shift := func(d float64) func(float64) float64 { return func(s float64) float64 { return s + d } }
	rng := rand.New(rand.NewSource(1))
	unrelated := make([]Cue, 2100)
	for i := range unrelated {
		s := 40000 + rng.Intn(8160000)
		unrelated[i] = Cue{Start: s, End: s + 2000}
	}
	sort.Slice(unrelated, func(i, j int) bool { return unrelated[i].Start < unrelated[j].Start })
	cases := []struct {
		name   string
		cues   []Cue
		level  string
		reason string
		secs   float64 // expected offset; NaN: not checked
	}{
		{"the UNRATED-labelled subtitle is in sync with the plain one", sub2, TimingFits, "aligned", math.NaN()},
		{"identical", sub1, TimingFits, "aligned", 0},
		{"the reference itself, 5 s late", remap(sub1, shift(5)), TimingMaybe, "offset", 5},
		{"the reference itself, 2.5 s early", remap(sub1, shift(-2.5)), TimingMaybe, "offset", -2.5},
		{"1.5 s late throughout", remap(sub2, shift(1.5)), TimingMaybe, "offset", 1.65},
		{"4 s early throughout", remap(sub2, shift(-4)), TimingMaybe, "offset", -3.85},
		{"45 s late throughout", remap(sub2, shift(45)), TimingMaybe, "offset", 45.15},
		{"timed for 25 fps", remap(sub2, stretch(25/23.976)), TimingNo, "differs", math.NaN()},
		{"timed for 23.976 fps, the film is 25", remap(sub2, stretch(23.976/25)), TimingNo, "differs", math.NaN()},
		{"timed for 24 fps, the film is 23.976", remap(sub2, stretch(24/23.976)), TimingNo, "differs", math.NaN()},
		{"another film of the same length", unrelated, TimingNo, "differs", math.NaN()},
		{"a cut with 6 minutes inserted at 50 min", remap(sub2, func(s float64) float64 {
			if s < 3000 {
				return s
			}
			return s + 360
		}), TimingNo, "differs", math.NaN()},
	}
	for _, c := range cases {
		// the film is long enough for every case, so only the reference decides
		got := CheckTiming(c.cues, film+600, sub1)
		if got.Level != c.level || got.Reason != c.reason {
			t.Errorf("%s: %+v, want %s/%s", c.name, got, c.level, c.reason)
			continue
		}
		if !math.IsNaN(c.secs) && math.Abs(got.Secs-c.secs) > 0.15 {
			t.Errorf("%s: offset %.2f s, want %.2f s to within 0.15", c.name, got.Secs, c.secs)
		}
	}

	// a reference with too few cues says nothing: fall back to the film's length
	if got := CheckTiming(sub2, film, sub1[:10]); got.Reason != "length" {
		t.Errorf("tiny reference: %+v, want the length verdict", got)
	}
	// a partial subtitle (every fifth cue) still lines up with the reference
	var sparse []Cue
	for i := 0; i < len(sub2); i += 5 {
		sparse = append(sparse, sub2[i])
	}
	if got := CheckTiming(sparse, film, sub1); got.Level != TimingFits || got.Reason != "aligned" {
		t.Errorf("every fifth cue: %+v, want fits/aligned", got)
	}
	// the first 70% of the lines only: in step with the reference, but it stops at 66% of the film
	if got := CheckTiming(sub2[:1499], film, sub1); got.Level != TimingUnlikely || got.Reason != "shorter" || got.Percent != 66 {
		t.Errorf("first 1499 lines: %+v, want unlikely/shorter at 66%%", got)
	}
	// ...which only the film's length can show
	if got := CheckTiming(sub2[:1499], 0, sub1); got.Level != TimingFits || got.Reason != "aligned" {
		t.Errorf("first 1499 lines, film length unknown: %+v, want fits/aligned", got)
	}
	// longer than the film wins over a reference: it cannot fit whatever it lines up with
	if got := CheckTiming(remap(sub2, shift(400)), film, sub1); got.Level != TimingNo || got.Reason != "longer" {
		t.Errorf("400 s late: %+v, want no/longer", got)
	}
}

func TestParseCues(t *testing.T) {
	// what the store keeps is RenderVTT output: ParseCues must read it back
	in := []Cue{{Start: 1000, End: 3500, Text: "你好"}, {Start: 3723250, End: 3725000, Text: "Hi\nthere"}}
	got := ParseCues(RenderVTT(in))
	if len(got) != len(in) {
		t.Fatalf("got %d cues, want %d: %+v", len(got), len(in), got)
	}
	for i := range in {
		if got[i].Start != in[i].Start || got[i].End != in[i].End {
			t.Errorf("cue %d: %d-%d, want %d-%d", i, got[i].Start, got[i].End, in[i].Start, in[i].End)
		}
	}
	if n := len(ParseCues("WEBVTT\n\nno cues here\n")); n != 0 {
		t.Errorf("text without cues gave %d cues", n)
	}
}
