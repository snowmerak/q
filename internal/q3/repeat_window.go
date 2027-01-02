package q3

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode"

	llm "github.com/snowmerak/q/v3/pkg/llm"
)

// Observations live only for the duration of a scan. Do not persist file
// contents, command lines or arguments in the prompt replay metadata.
type observation struct {
	toolSample
	at                     int
	failure                string
	protected, exactResult bool
	exit                   int
	testSummary            string
	argsWords, resultWords map[string]struct{}
}

func observe(at int, sample toolSample) observation {
	o := observation{toolSample: sample, at: at}
	switch {
	case o.name == "remember" && sample.result == "unknown memory key":
		o.failure = "unknown memory key"
	case strings.HasPrefix(o.result, "tool failed: stale "):
		o.failure = "stale anchor"
	case strings.HasPrefix(o.result, "Error: user denied"):
		o.failure = "user denied action"
	case strings.HasPrefix(o.result, "Error:"):
		o.failure = "request error"
	case strings.HasPrefix(o.result, "tool failed:"):
		o.failure = "tool failure"
	case o.name == "wait" || o.name == "cmd_status" || o.name == "run_command" && o.result != "running":
		var job struct {
			Exit   int `json:"exit_code"`
			Output string
			Error  string
		}
		if json.Unmarshal([]byte(o.result), &job) == nil {
			if job.Exit != 0 || job.Error != "" {
				o.failure = "command failed"
			}
			o.exit = job.Exit
			o.testSummary = testFailures.FindString(job.Output)
			// Ignore offsets and elapsed metadata when comparing command output.
			o.result = string(promptJSON([]any{job.Exit, job.Output, job.Error}))
		}
	}
	// A changed file, completed command or successful mutation cannot be
	// discarded as an insertion in an otherwise similar sequence.
	o.exactResult = o.failure != "" && o.failure != "command failed"
	switch o.name {
	case "run_command", "read_file", "loom_read", "list_directory",
		"write_file", "edit_file", "move_path", "remove_path", "copy_path", "create_directory", "remember":
		o.exactResult = true
	}
	o.protected = o.exactResult || o.name == "wait" || o.name == "cmd_status"
	return o
}

// Tokenize lazily and bound work for long results. Only similar search
// arguments may change targets. Reads, pages and writes must agree exactly.
func words(text string) map[string]struct{} {
	out := make(map[string]struct{})
	for w := range strings.FieldsFuncSeq(text, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && r != '_'
	}) {
		out[strings.ToLower(w)] = struct{}{}
		if len(out) == 512 {
			break
		}
	}
	return out
}

func overlap(a, b string, left, right *map[string]struct{}) int {
	if a == b {
		return 100
	}
	if *left == nil {
		*left = words(a)
	}
	if *right == nil {
		*right = words(b)
	}
	x, y := *left, *right
	if len(x) > len(y) {
		x, y = y, x
	}
	common := 0
	for token := range x {
		if _, ok := y[token]; ok {
			common++
		}
	}
	return common * 100 / max(1, len(x)+len(y)-common)
}

var testFailures = regexp.MustCompile(`(?i)\b(?:[0-9]+\s+(?:failed|failures?)|(?:failed|failures?)[:= ]+[0-9]+)\b`)

// Tool alignment accounts for 30 points, arguments 25, output 30 and
// failure class 15. Veto changes that carry fresh evidence before scoring.
func matchCall(a, b *observation) int {
	if a.name != b.name || a.failure != b.failure || a.exit != b.exit || a.testSummary != b.testSummary {
		return 0
	}
	if a.toolSample == b.toolSample {
		return 100
	}
	if a.args != b.args && (a.searchScope == "" || a.searchScope != b.searchScope) {
		return 0
	}
	if a.result != b.result && a.exactResult {
		return 0
	}
	results := overlap(a.result, b.result, &a.resultWords, &b.resultWords)
	if results < repeatThreshold {
		return 0
	}
	args := overlap(a.args, b.args, &a.argsWords, &b.argsWords)
	return 45 + (25*args+30*results)/100
}

// Weighted longest common subsequence. The score of each prefix pair is
// reusable for every candidate width. Gaps cost a position in the denominator.
type alignment [maxCycle + 1][maxCycle + 1]int

func align(a, b []observation) alignment {
	var dp alignment
	for i := 0; i <= len(a); i++ {
		for j := 0; j <= len(b); j++ {
			if i == 0 && j == 0 {
				continue
			}
			best := -10000
			if i > 0 && !a[i-1].protected {
				best = dp[i-1][j]
			}
			if j > 0 && !b[j-1].protected {
				best = max(best, dp[i][j-1])
			}
			if i > 0 && j > 0 {
				if score := matchCall(&a[i-1], &b[j-1]); score > 0 {
					best = max(best, dp[i-1][j-1]+score)
				}
			}
			dp[i][j] = best
		}
	}
	return dp
}

func (d *alignment) similarity(i, j int) int {
	return max(0, d[i][j]) / max(i, j)
}

type repeatWindow struct {
	width, similarity int
}

// Compare three disjoint segments ending at the latest result. At 75%
// similarity, a segment of length n can align to at most 4n/3 calls.
func findRepeat(recent []observation) repeatWindow {
	var best repeatWindow
	for width := 1; width <= maxCycle; width++ {
		short := (width*repeatThreshold + 99) / 100
		if width+2*short > len(recent) {
			break
		}
		long := min(maxCycle, width*100/repeatThreshold)
		current := recent[:width]
		prev := align(current, recent[width:min(len(recent), width+long)])
		for n := short; n <= long && width+n+short <= len(recent); n++ {
			score := prev.similarity(width, n)
			if score < repeatThreshold || score <= best.similarity {
				continue
			}
			start := width + n
			first := align(current, recent[start:min(len(recent), start+long)])
			for m := short; m <= long && start+m <= len(recent); m++ {
				sim := min(score, first.similarity(width, m))
				if sim >= repeatThreshold && sim > best.similarity {
					best = repeatWindow{width, sim}
					if sim == 100 {
						return best
					}
				}
			}
		}
	}
	return best
}

func scanRepeat(history []llm.Message, nudges []int) ([]observation, repeatWindow) {
	recent := recentTools(history)
	if len(recent) < 3 {
		return recent, repeatWindow{}
	}
	// Don't let alignment explain away newly discovered evidence as an
	// optional detour. An isolated intermediate lookup can still be skipped.
	previous := map[string]*observation{}
	for i := len(recent) - 1; i >= 0; i-- {
		call := &recent[i]
		if prior := previous[call.name]; !call.protected && prior != nil && matchCall(call, prior) == 0 {
			call.protected = true
		}
		previous[call.name] = call
	}
	recent[0].protected = true
	fresh := len(recent)
	for _, at := range slices.Backward(nudges) {
		if at >= 0 && at < len(history) && history[at].Role == llm.RoleTool {
			for fresh > 0 && recent[fresh-1].at <= at {
				fresh--
			}
			break
		}
	}
	return recent, findRepeat(recent[:fresh])
}
