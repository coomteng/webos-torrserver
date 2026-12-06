package subs

import (
	"math"
	"sort"
)

// Levels of a Timing, best first. The empty level means there was nothing to check against.
const (
	TimingFits     = "fits"
	TimingMaybe    = "maybe"
	TimingUnlikely = "unlikely"
	TimingNo       = "no"
)

// Timing says whether a downloaded subtitle's cue times fit the video, judged from the
// film's length and, when there is one, from a subtitle already kept for the same file.
//
// Reason is a code the UI words in its own language:
//
//	longer   the last cue ends Secs seconds after the film does
//	differs  the cues do not line up with the reference at any shift: another cut or frame rate
//	shorter  the last cue ends at Percent % of the film: another cut, or only a part
//	offset   they line up when shifted: this subtitle is Secs seconds late (negative: early)
//	aligned  they line up with the reference subtitle
//	length   the last cue ends at Percent % of the film: the length fits, sync is not known
//	         (level maybe: nothing was found wrong, and nothing confirmed the sync)
//
// The reasons are tried in this order; the first that applies is the verdict.
type Timing struct {
	Level   string  `json:"level"`
	Reason  string  `json:"reason"`
	Secs    float64 `json:"secs,omitempty"`
	Percent int     `json:"percent,omitempty"`
}

// Thresholds. The reference ones were read off two real subtitles of one film: copies of the
// same cut share about 95% of their cue starts within matchTolerance at one offset, anything
// else (other frame rate, other cut, other film) about 30%, which is chance.
const (
	// Credits songs and trailing notices may run this far past the end of the film.
	endSlackSecs = 30
	// A subtitle whose last line comes before this share of the film is another cut or a part.
	minCoverage = 0.80

	matchTolerance  = 0.5  // seconds between two cue starts that count as the same line
	minAlignedShare = 0.70 // of the new subtitle's cues, at the best offset
	maxDriftSecs    = 1.0  // between the offsets of the first and the last third
	alignedSecs     = 1.0  // an offset below this is not worth reporting
	maxOffsetSecs   = 120  // offsets searched, either way
	offsetStepSecs  = 0.25 // coarse search step; refined to offsetFineSecs
	offsetFineSecs  = 0.05
	minReferenceLen = 50 // cues a reference (and a third of the subtitle) needs to mean anything
)

// ParseCues reads the cues back out of stored WebVTT text.
func ParseCues(vtt string) []Cue {
	return parseSRT(stripVTTHeader(vtt), true)
}

// CheckTiming judges cues against a film of filmSecs seconds (0: unknown) and against a
// reference subtitle known to belong to the same file (nil: none).
func CheckTiming(cues []Cue, filmSecs float64, reference []Cue) Timing {
	if len(cues) == 0 {
		return Timing{}
	}
	lastEnd := 0.0
	for _, c := range cues {
		lastEnd = math.Max(lastEnd, float64(c.End)/1000)
	}
	if filmSecs > 0 && lastEnd > filmSecs+endSlackSecs {
		return Timing{Level: TimingNo, Reason: "longer", Secs: math.Round(lastEnd - filmSecs)}
	}
	fromReference, compared := checkAgainstReference(cues, reference)
	if compared && fromReference.Level == TimingNo {
		return fromReference
	}
	// Lining up with the reference does not make a subtitle complete: one that stops well
	// before the film does is a part or another cut, whatever its first lines match.
	percent := 0
	if filmSecs > 0 {
		percent = int(math.Round(lastEnd / filmSecs * 100))
		if lastEnd < filmSecs*minCoverage {
			return Timing{Level: TimingUnlikely, Reason: "shorter", Percent: percent}
		}
	}
	if compared {
		return fromReference
	}
	if filmSecs <= 0 {
		return Timing{}
	}
	return Timing{Level: TimingMaybe, Reason: "length", Percent: percent}
}

// checkAgainstReference compares cue starts with a reference subtitle's. ok is false when
// either side is too small to say anything.
func checkAgainstReference(cues, reference []Cue) (Timing, bool) {
	if len(reference) < minReferenceLen || len(cues) < minReferenceLen {
		return Timing{}, false
	}
	starts, ref := cueStarts(cues), cueStarts(reference)
	offset, share := bestOffset(starts, ref)
	if share < minAlignedShare {
		return Timing{Level: TimingNo, Reason: "differs"}, true
	}
	// The same offset must hold at both ends: a frame-rate difference or an inserted scene
	// keeps the start in step and loses the end.
	third := len(starts) / 3
	if third >= minReferenceLen {
		first, firstShare := bestOffset(starts[:third], ref)
		last, lastShare := bestOffset(starts[len(starts)-third:], ref)
		if firstShare < minAlignedShare || lastShare < minAlignedShare || math.Abs(first-last) > maxDriftSecs {
			return Timing{Level: TimingNo, Reason: "differs"}, true
		}
	}
	if math.Abs(offset) < alignedSecs {
		return Timing{Level: TimingFits, Reason: "aligned"}, true
	}
	return Timing{Level: TimingMaybe, Reason: "offset", Secs: math.Round(offset*10) / 10}, true
}

// cueStarts is every cue's start in seconds, sorted.
func cueStarts(cues []Cue) []float64 {
	out := make([]float64, len(cues))
	for i, c := range cues {
		out[i] = float64(c.Start) / 1000
	}
	sort.Float64s(out)
	return out
}

// bestOffset finds how many seconds starts lag behind ref (negative: lead), as the shift at
// which most of starts land within matchTolerance of a ref entry, and that share of starts.
// Both slices are sorted.
func bestOffset(starts, ref []float64) (offset, share float64) {
	if len(starts) == 0 || len(ref) == 0 {
		return 0, 0
	}
	hitsAt := func(off float64) int {
		n, j := 0, 0
		for _, s := range starts {
			want := s - off
			for j < len(ref) && ref[j] < want-matchTolerance {
				j++
			}
			if j < len(ref) && ref[j] <= want+matchTolerance {
				n++
			}
		}
		return n
	}
	// Every shift within matchTolerance of the true one scores the same, so the best score
	// is a plateau: take its middle, not an edge (an edge is off by up to the tolerance).
	// Among separate plateaus the one nearest zero wins, so a subtitle in sync reports ~0.
	type plateau struct{ from, to float64 }
	scan := func(lo, hi, step float64) (plateau, int) {
		best, bestHits := plateau{}, -1
		cur, curHits, open := plateau{}, -1, false
		closeRun := func() {
			if !open {
				return
			}
			mid, bestMid := (cur.from+cur.to)/2, (best.from+best.to)/2
			if curHits > bestHits || (curHits == bestHits && math.Abs(mid) < math.Abs(bestMid)) {
				best, bestHits = cur, curHits
			}
			open = false
		}
		for k := 0; ; k++ {
			off := lo + float64(k)*step
			if off > hi+step/2 {
				break
			}
			if h := hitsAt(off); open && h == curHits {
				cur.to = off
			} else {
				closeRun()
				cur, curHits, open = plateau{off, off}, h, true
			}
		}
		closeRun()
		return best, bestHits
	}
	coarse, _ := scan(-maxOffsetSecs, maxOffsetSecs, offsetStepSecs)
	// refine both edges of the coarse plateau
	fine, bestHits := scan(coarse.from-offsetStepSecs, coarse.to+offsetStepSecs, offsetFineSecs)
	best := (fine.from + fine.to) / 2
	return best, float64(bestHits) / float64(len(starts))
}
