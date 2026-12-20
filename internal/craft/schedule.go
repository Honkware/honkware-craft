package craft

import (
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Honkware/lilskil/internal/output"
)

type splitMix64 struct {
	state uint64
}

func (r *splitMix64) nextU64() uint64 {
	r.state += 0x9e3779b97f4a7c15
	z := r.state
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

func (r *splitMix64) nextF64() float64 {
	v := r.nextU64() >> 11
	return float64(v) * (1.0 / float64(uint64(1)<<53))
}

func (r *splitMix64) expovariate(rate float64) float64 {
	u := math.Max(1.0-r.nextF64(), 1e-12)
	return -math.Log(u) / rate
}

func (r *splitMix64) rangeInt(n int) int {
	if n <= 0 {
		return 0
	}
	return int(r.nextU64() % uint64(n))
}

func (r *splitMix64) rangeI64(lo, hi int64) int64 {
	if hi <= lo {
		return lo
	}
	span := uint64(hi - lo + 1)
	return lo + int64(r.nextU64()%span)
}

func loadLocation(spec string) (*time.Location, error) {
	s := strings.TrimSpace(spec)
	if s == "" || strings.EqualFold(s, "UTC") || strings.EqualFold(s, "GMT") || s == "Z" {
		return time.UTC, nil
	}
	if len(s) >= 5 && (s[0] == '+' || s[0] == '-') {
		sign := 1
		if s[0] == '-' {
			sign = -1
		}
		digits := strings.ReplaceAll(s[1:], ":", "")
		if len(digits) == 4 {
			hh, err1 := strconv.Atoi(digits[:2])
			mm, err2 := strconv.Atoi(digits[2:])
			if err1 == nil && err2 == nil && hh <= 23 && mm <= 59 {
				return time.FixedZone(s, sign*(hh*3600+mm*60)), nil
			}
		}
	}
	loc, err := time.LoadLocation(s)
	if err != nil {
		return nil, fmt.Errorf("unknown timezone %q: %w", spec, err)
	}
	return loc, nil
}

func parseISOTimestamp(raw string, loc *time.Location) (int64, error) {
	s := strings.TrimSpace(raw)
	layouts := []string{
		time.RFC3339,
		"2006-01-02T15:04:05-0700",
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if strings.Contains(layout, "Z") || strings.Contains(layout, "-07") {
			if t, err := time.Parse(layout, s); err == nil {
				return t.UTC().Unix(), nil
			}
		} else {
			if t, err := time.ParseInLocation(layout, s, loc); err == nil {
				return t.UTC().Unix(), nil
			}
		}
	}
	return 0, fmt.Errorf("invalid timestamp %q", raw)
}

func circadianProfile(name string) ([24]float64, [7]float64, bool) {
	switch name {
	case "office":
		return [24]float64{0.03, 0.01, 0.01, 0.01, 0.01, 0.02, 0.06, 0.16, 0.44, 0.78, 0.96, 0.88, 0.52, 0.86, 1.00, 0.98, 0.80, 0.48, 0.22, 0.14, 0.10, 0.08, 0.06, 0.04},
			[7]float64{0.92, 1.00, 0.96, 0.94, 0.84, 0.24, 0.20}, true
	case "evening":
		return [24]float64{0.24, 0.12, 0.05, 0.02, 0.01, 0.01, 0.02, 0.04, 0.08, 0.14, 0.18, 0.18, 0.16, 0.20, 0.26, 0.30, 0.38, 0.56, 0.80, 0.96, 1.00, 0.94, 0.74, 0.44},
			[7]float64{0.72, 0.76, 0.80, 0.78, 0.74, 1.00, 0.95}, true
	case "indie":
		return [24]float64{0.14, 0.07, 0.03, 0.01, 0.01, 0.02, 0.05, 0.14, 0.35, 0.62, 0.84, 0.86, 0.68, 0.80, 0.94, 1.00, 0.92, 0.78, 0.68, 0.72, 0.68, 0.54, 0.36, 0.22},
			[7]float64{0.90, 0.94, 0.96, 0.92, 0.88, 0.84, 0.78}, true
	case "mixed":
		return [24]float64{0.08, 0.04, 0.02, 0.01, 0.01, 0.02, 0.06, 0.15, 0.38, 0.65, 0.82, 0.78, 0.52, 0.74, 0.88, 0.86, 0.74, 0.58, 0.52, 0.62, 0.68, 0.58, 0.36, 0.18},
			[7]float64{0.90, 1.00, 0.96, 0.94, 0.86, 0.58, 0.52}, true
	case "sprint":
		return [24]float64{0.22, 0.14, 0.08, 0.04, 0.02, 0.03, 0.06, 0.18, 0.45, 0.75, 0.92, 0.94, 0.78, 0.90, 1.00, 0.98, 0.92, 0.82, 0.74, 0.76, 0.72, 0.62, 0.46, 0.30},
			[7]float64{0.95, 1.00, 1.00, 0.98, 0.96, 0.88, 0.85}, true
	default:
		return [24]float64{}, [7]float64{}, false
	}
}

func localHourWeekday(utcSec int64, loc *time.Location) (int, int) {
	t := time.Unix(utcSec, 0).In(loc)
	// Convert Go Sunday=0..Saturday=6 into Monday=0..Sunday=6
	wd := (int(t.Weekday()) + 6) % 7
	return t.Hour(), wd
}

func simulateHawkes(startTS int64, totalSec, baseRate float64, loc *time.Location, hours [24]float64, weekdays [7]float64, rng *splitMix64) []float64 {
	// Subcritical branching (eta = 0.58, ~38 min intra-session decay).
	const beta = 1.0 / (38.0 * 60.0)
	const alpha = 0.58 * beta

	var offsets []float64
	t := 0.0

	for t < totalSec {
		exc := 0.0
		for i := len(offsets) - 1; i >= 0; i-- {
			delta := t - offsets[i]
			if delta > 21600.0 {
				break
			}
			exc += alpha * math.Exp(-beta*delta)
		}
		upper := baseRate + exc
		if upper <= 0 {
			break
		}
		t += rng.expovariate(upper)
		if t >= totalSec {
			break
		}

		candTS := startTS + int64(math.Round(t))
		hh, wd := localHourWeekday(candTS, loc)
		excCand := 0.0
		for i := len(offsets) - 1; i >= 0; i-- {
			delta := t - offsets[i]
			if delta > 21600.0 {
				break
			}
			excCand += alpha * math.Exp(-beta*delta)
		}
		intensity := hours[hh] * weekdays[wd]
		lam := baseRate*intensity + excCand*(0.25+0.75*intensity)
		if rng.nextF64() <= math.Min(lam/upper, 1.0) {
			offsets = append(offsets, t)
		}
	}
	return offsets
}

func trimPreservingBursts(offsets []float64, count int, rng *splitMix64) []float64 {
	if len(offsets) <= count {
		return offsets
	}
	var sessions [][]float64
	for _, t := range offsets {
		if len(sessions) == 0 || t-sessions[len(sessions)-1][len(sessions[len(sessions)-1])-1] > 14400.0 {
			sessions = append(sessions, []float64{t})
		} else {
			last := len(sessions) - 1
			sessions[last] = append(sessions[last], t)
		}
	}
	total := len(offsets)
	excess := total - count
	for excess > 0 {
		var nonEmpty []int
		var small []int
		for idx, s := range sessions {
			if len(s) > 0 {
				nonEmpty = append(nonEmpty, idx)
				if len(s) <= excess && len(s) <= 3 {
					small = append(small, idx)
				}
			}
		}
		if len(nonEmpty) == 0 {
			break
		}
		if len(small) > 0 && excess >= 3 && rng.nextF64() < 0.65 {
			pick := small[rng.rangeInt(len(small))]
			excess -= len(sessions[pick])
			sessions[pick] = nil
		} else {
			pick := nonEmpty[rng.rangeInt(len(nonEmpty))]
			sessions[pick] = sessions[pick][:len(sessions[pick])-1]
			excess--
		}
	}
	kept := make([]float64, 0, count)
	for _, s := range sessions {
		kept = append(kept, s...)
	}
	sort.Float64s(kept)
	if len(kept) > count {
		kept = kept[:count]
	}
	return kept
}

type scheduleSlot struct {
	Index         int    `json:"index"`
	AuthorDate    string `json:"author_date"`
	CommitterDate string `json:"committer_date"`
	NightFixSlot  bool   `json:"night_fix_slot"`
	SizeHint      string `json:"size_hint"`
	MsgStyle      string `json:"msg_style"`
}

func formatISOTZ(utcSec int64, loc *time.Location) string {
	return time.Unix(utcSec, 0).In(loc).Format("2006-01-02T15:04:05-0700")
}

// RunSchedule executes `lilskil schedule` to generate a Hawkes-process circadian commit schedule.
func RunSchedule(args []string) int {
	startS := ""
	endS := ""
	targetCount := 0
	tzS := "UTC"
	profileS := "office"
	amendRate := 0.0
	hasSeed := false
	var seedVal uint64
	var afterRepos []string

	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-h" || a == "--help":
			fmt.Println("usage: lilskil schedule --start YYYY-MM-DD --end YYYY-MM-DD --count N [--tz IANA_OR_OFFSET] [--profile office|evening|indie|mixed|sprint] [--amend-rate F] [--seed U64] [--after-repo PATH]...")
			return 0
		case a == "--start" && i+1 < len(args):
			i++
			startS = args[i]
		case strings.HasPrefix(a, "--start="):
			startS = strings.TrimPrefix(a, "--start=")
		case a == "--end" && i+1 < len(args):
			i++
			endS = args[i]
		case strings.HasPrefix(a, "--end="):
			endS = strings.TrimPrefix(a, "--end=")
		case a == "--count" && i+1 < len(args):
			i++
			if v, err := strconv.Atoi(args[i]); err == nil {
				targetCount = v
			}
		case strings.HasPrefix(a, "--count="):
			if v, err := strconv.Atoi(strings.TrimPrefix(a, "--count=")); err == nil {
				targetCount = v
			}
		case a == "--tz" && i+1 < len(args):
			i++
			tzS = args[i]
		case strings.HasPrefix(a, "--tz="):
			tzS = strings.TrimPrefix(a, "--tz=")
		case a == "--profile" && i+1 < len(args):
			i++
			profileS = args[i]
		case strings.HasPrefix(a, "--profile="):
			profileS = strings.TrimPrefix(a, "--profile=")
		case a == "--amend-rate" && i+1 < len(args):
			i++
			if v, err := strconv.ParseFloat(args[i], 64); err == nil {
				amendRate = v
			}
		case strings.HasPrefix(a, "--amend-rate="):
			if v, err := strconv.ParseFloat(strings.TrimPrefix(a, "--amend-rate="), 64); err == nil {
				amendRate = v
			}
		case a == "--seed" && i+1 < len(args):
			i++
			if v, err := strconv.ParseUint(args[i], 10, 64); err == nil {
				seedVal = v
				hasSeed = true
			}
		case strings.HasPrefix(a, "--seed="):
			if v, err := strconv.ParseUint(strings.TrimPrefix(a, "--seed="), 10, 64); err == nil {
				seedVal = v
				hasSeed = true
			}
		case a == "--after-repo" && i+1 < len(args):
			i++
			afterRepos = append(afterRepos, args[i])
		case strings.HasPrefix(a, "--after-repo="):
			afterRepos = append(afterRepos, strings.TrimPrefix(a, "--after-repo="))
		default:
			fmt.Fprintf(os.Stderr, "error: unknown flag %q\n", a)
			return 2
		}
	}

	if targetCount <= 0 {
		fmt.Fprintln(os.Stderr, "error: --count must be a positive integer")
		return 2
	}
	if startS == "" || endS == "" {
		fmt.Fprintln(os.Stderr, "error: --start and --end are required")
		return 2
	}
	hours, weekdays, ok := circadianProfile(profileS)
	if !ok {
		fmt.Fprintf(os.Stderr, "error: unknown profile %q; expected office, evening, indie, mixed, or sprint\n", profileS)
		return 2
	}
	loc, err := loadLocation(tzS)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 2
	}
	startTS, err := parseISOTimestamp(startS, loc)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 2
	}
	endTS, err := parseISOTimestamp(endS, loc)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 2
	}

	// Clamp strictly after each --after-repo tip + 300s
	for _, depRepo := range afterRepos {
		rc, out := runGit(depRepo, "log", "-1", "--format=%ct")
		if rc != 0 {
			fmt.Fprintf(os.Stderr, "error: failed to read tip commit timestamp from --after-repo %s\n", depRepo)
			return 2
		}
		depTip, err := strconv.ParseInt(strings.TrimSpace(out), 10, 64)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: invalid commit timestamp from --after-repo %s: %s\n", depRepo, strings.TrimSpace(out))
			return 2
		}
		if depTip+300 > startTS {
			startTS = depTip + 300
		}
	}

	if startTS >= endTS {
		fmt.Fprintf(os.Stderr, "error: effective start timestamp (%d) must precede end timestamp (%d)\n", startTS, endTS)
		return 2
	}
	totalSec := float64(endTS - startTS)
	if totalSec <= float64(targetCount*60) {
		fmt.Fprintln(os.Stderr, "error: time window too narrow for requested commit count")
		return 2
	}

	if !hasSeed {
		seedVal = uint64(time.Now().UnixNano()) ^ (uint64(os.Getpid()) * 0x9e3779b97f4a7c15)
	}
	rng := &splitMix64{state: seedVal}

	meanH := 0.0
	for _, v := range hours {
		meanH += v
	}
	meanH /= 24.0
	meanW := 0.0
	for _, v := range weekdays {
		meanW += v
	}
	meanW /= 7.0
	rate := (float64(targetCount) * 1.15 * 0.48) / (totalSec * math.Max(meanH*meanW, 0.05))

	var best []float64
	for iter := 0; iter < 18; iter++ {
		sim := simulateHawkes(startTS, totalSec, rate, loc, hours, weekdays, rng)
		simLen := len(sim)
		if simLen >= targetCount && simLen <= int(float64(targetCount)*1.35)+3 {
			best = sim
			break
		}
		if len(best) == 0 || absDiff(simLen, targetCount) < absDiff(len(best), targetCount) {
			best = sim
		}
		if simLen < targetCount {
			rate *= 1.35
		} else {
			rate *= 0.78
		}
	}

	offsets := best
	sort.Float64s(offsets)
	if len(offsets) > targetCount {
		offsets = trimPreservingBursts(offsets, targetCount, rng)
	}
	for len(offsets) < targetCount {
		if len(offsets) > 0 && rng.nextF64() < 0.55 {
			anchor := offsets[rng.rangeInt(len(offsets))]
			cand := anchor + 300.0 + rng.nextF64()*3300.0
			if cand >= 0 && cand < totalSec {
				offsets = append(offsets, cand)
				continue
			}
		}
		u := rng.nextF64() * totalSec
		candTS := startTS + int64(math.Round(u))
		hh, wd := localHourWeekday(candTS, loc)
		if rng.nextF64() <= hours[hh]*weekdays[wd] {
			offsets = append(offsets, u)
		}
	}
	sort.Float64s(offsets)

	rawTS := make([]int64, len(offsets))
	for i, off := range offsets {
		ts := startTS + int64(off)
		if ts < startTS {
			ts = startTS
		}
		if ts > endTS {
			ts = endTS
		}
		rawTS[i] = ts
	}

	const minGap int64 = 45
	for k := 1; k < len(rawTS); k++ {
		if rawTS[k] < rawTS[k-1]+minGap {
			rawTS[k] = rawTS[k-1] + rng.rangeI64(minGap, minGap+120)
		}
	}
	if len(rawTS) > 0 && rawTS[len(rawTS)-1] > endTS {
		rawTS[len(rawTS)-1] = endTS
		for k := len(rawTS) - 2; k >= 0; k-- {
			if rawTS[k] > rawTS[k+1]-minGap {
				rawTS[k] = rawTS[k+1] - minGap
			}
		}
	}

	// Cap :00-second timestamps at <= 5% while preserving strict monotonicity.
	var zeroIdxs []int
	for i, t := range rawTS {
		if t%60 == 0 {
			zeroIdxs = append(zeroIdxs, i)
		}
	}
	allowedZeros := max((len(rawTS)*5)/100, 1)
	if len(zeroIdxs) > allowedZeros {
		for _, idx := range zeroIdxs[allowedZeros:] {
			lo := startTS
			if idx > 0 {
				lo = rawTS[idx-1] + 1
			}
			hi := endTS
			if idx+1 < len(rawTS) {
				hi = rawTS[idx+1] - 1
			}
			if hi-lo >= 2 {
				sign := int64(1)
				if rng.nextU64()&1 == 0 {
					sign = -1
				}
				shifted := rawTS[idx] + sign*rng.rangeI64(1, 19)
				if shifted < lo {
					shifted = lo
				}
				if shifted > hi {
					shifted = hi
				}
				if shifted%60 == 0 && shifted+1 <= hi {
					shifted++
				}
				rawTS[idx] = shifted
			}
		}
	}

	slots := make([]scheduleSlot, len(rawTS))
	for idx, ts := range rawTS {
		hh, _ := localHourWeekday(ts, loc)
		nightFix := hh < 4
		commitTS := ts
		if amendRate > 0 && rng.nextF64() < amendRate {
			nextBound := endTS
			if idx+1 < len(rawTS) {
				nextBound = rawTS[idx+1] - 1
			}
			delta := rng.rangeI64(25, 420)
			if ts+delta <= nextBound {
				commitTS = ts + delta
			}
		}
		var sizeHint string
		switch {
		case idx == 0:
			sizeHint = "large"
		case nightFix:
			sizeHint = "small"
		default:
			r := rng.nextF64()
			if r < 0.72 {
				sizeHint = "small"
			} else if r < 0.92 {
				sizeHint = "medium"
			} else {
				sizeHint = "large"
			}
		}
		mr := rng.nextF64()
		msgStyle := "terse"
		if mr < 0.56 {
			msgStyle = "what_why"
		} else if mr < 0.84 {
			msgStyle = "what"
		}

		slots[idx] = scheduleSlot{
			Index:         idx,
			AuthorDate:    formatISOTZ(ts, loc),
			CommitterDate: formatISOTZ(commitTS, loc),
			NightFixSlot:  nightFix,
			SizeHint:      sizeHint,
			MsgStyle:      msgStyle,
		}
	}

	_ = output.WriteJSON(os.Stdout, slots) // best-effort: stdout/temp I/O
	return 0
}

func absDiff(a, b int) int {
	if a > b {
		return a - b
	}
	return b - a
}
