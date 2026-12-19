// Command bench-search compares local CLI and embedded grep paths over a Git snapshot.
package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"

	gg "github.com/ironpark/ggrep"
)

var (
	repo     = flag.String("repo", "../..", "Q repository")
	rev      = flag.String("rev", "HEAD", "source revision")
	copies   = flag.Int("copies", 1, "copies of the tracked source tree")
	runs     = flag.Int("runs", 21, "timed rounds per query")
	cli      = flag.String("gg", "", "optional gg executable")
	parallel = flag.Bool("parallel", false, "also benchmark bounded parallel reads via os.Root")
	ctx      = context.Background()
)
var patterns = []string{"ValidateModelGroups", "인증", "func .*Search", "[0-9]{5}", "NoSuchSymbol_Q_42f130"}

type result struct {
	Pattern, Mode     string
	Lines, Candidates int
	MedianMS, P95MS   float64
	SamplesMS         []float64
}
type report struct {
	Revision, Go, Platform, RG, GG string
	Threads, Copies, Files         int
	SourceBytes, IndexBytes        int64
	BuildMS, ReopenMS              float64
	UpdatesMS                      []float64
	Results                        []result
}

func check(err error) {
	if err != nil {
		panic(err)
	}
}
func output(cmd *exec.Cmd) []byte {
	cmd.Stderr = os.Stderr
	b, err := cmd.Output()
	check(err)
	return b
}

func snapshot(dir string, r *report) {
	r.Revision = strings.TrimSpace(string(output(exec.Command("git", "-C", *repo, "rev-parse", "--verify", *rev+"^{commit}"))))
	data := output(exec.Command("git", "-C", *repo, "-c", "core.autocrlf=false", "archive", "--format=zip", r.Revision, "--", "*.go", "*.md", "*.ts", "*.tsx", "*.js", "*.css"))
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	check(err)
	for _, f := range z.File {
		if !f.Mode().IsRegular() {
			continue
		}
		path, err := filepath.Localize(f.Name)
		check(err)
		rd, err := f.Open()
		check(err)
		b, err := io.ReadAll(rd)
		check(err)
		check(rd.Close())
		for i := range *copies {
			name := filepath.Join(dir, strconv.Itoa(i), path)
			check(os.MkdirAll(filepath.Dir(name), 0700))
			check(os.WriteFile(name, b, 0600))
			r.Files++
			r.SourceBytes += int64(len(b))
		}
	}
}

// Compare sorted path, 1-based line number and complete matching line, outside timing.
func shell(bin, dir, p string) ([]string, float64) {
	cmd := exec.Command(bin, "--no-config", "--no-ignore", "--color=never", "--no-heading", "-n", "-H", "-e", p, ".")
	cmd.Dir = dir
	cmd.Stderr = os.Stderr
	start := now()
	b, err := cmd.Output()
	ms := elapsed(start)
	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 1 {
		check(err)
	} else if len(b) > 0 {
		panic("unexpected CLI output on no match")
	}
	var lines []string
	for _, s := range strings.Split(string(b), "\n") {
		if s == "" {
			continue
		}
		path, tail, ok := strings.Cut(s, ":")
		if !ok {
			panic(s)
		}
		lines = append(lines, filepath.ToSlash(filepath.Clean(path))+":"+strings.TrimSuffix(tail, "\r"))
	}
	return lines, ms
}

// Explicit file arguments to WalkFS are processed sequentially. Compare that
// with bounded workers using one compiled engine and os.Root for each read.
func parallelFiles(root *os.Root, paths []string, p string, opts []gg.Option) []gg.Match {
	if len(paths) == 0 {
		return nil
	}
	engine, err := gg.Compile(p, opts...)
	check(err)
	fsys := root.FS()
	out := make([][]gg.Match, len(paths))
	jobs := make(chan int, min(len(paths), 64))
	var wg sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), len(paths)) {
		wg.Go(func() {
			for i := range jobs {
				m, err := engine.SearchFileFS(fsys, paths[i])
				check(err)
				out[i] = m
			}
		})
	}
	for i := range paths {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	return slices.Concat(out...)
}

func search(mode, p, dir string, root *os.Root, idx *gg.Index) ([]string, float64) {
	switch mode {
	case "rg":
		return shell("rg", dir, p)
	case "gg":
		return shell(*cli, dir, p)
	}
	opts := []gg.Option{gg.WithNoIgnore(), gg.WithErrorHandler(func(path string, err error) { panic(fmt.Errorf("%s: %w", path, err)) })}
	var matches []gg.Match
	var err error
	start := now()
	switch mode {
	case "strictFS", "parallelFS":
		var paths []string
		paths, _, err = idx.Candidates(ctx, p, opts...)
		if err == nil && len(paths) > 0 {
			if mode == "parallelFS" {
				matches = parallelFiles(root, paths, p, opts)
			} else {
				matches, err = gg.SearchFS(ctx, root.FS(), p, paths, opts...)
			}
		}
	case "rootFS":
		matches, err = gg.SearchFS(ctx, root.FS(), p, nil, opts...)
	case "scan":
		matches, err = gg.Search(ctx, p, []string{dir}, opts...)
	default:
		matches, err = idx.Search(ctx, p, opts...)
	}
	ms := elapsed(start)
	check(err)
	lines := make([]string, 0, len(matches))
	for _, m := range matches {
		path := m.Path
		if filepath.IsAbs(path) {
			path, err = filepath.Rel(dir, path)
			check(err)
		}
		lines = append(lines, filepath.ToSlash(filepath.Clean(path))+":"+strconv.Itoa(m.LineNumber)+":"+strings.TrimSuffix(m.Line, "\r"))
	}
	return lines, ms
}

func verify(want, got []string, mode, p string) {
	slices.Sort(got)
	if !slices.Equal(want, got) {
		fmt.Fprintf(os.Stderr, "%s %q: expected %d, got %d\n", mode, p, len(want), len(got))
		for i := 0; i < min(len(want), len(got)); i++ {
			if want[i] != got[i] {
				fmt.Fprintf(os.Stderr, "%.110q != %.110q\n", want[i], got[i])
				break
			}
		}
		panic("search result mismatch")
	}
}

func main() {
	flag.Parse()
	if *copies < 1 || *runs < 1 {
		panic("copies and runs must be positive")
	}
	r := report{Copies: *copies, Go: runtime.Version(), Platform: runtime.GOOS + "/" + runtime.GOARCH, Threads: runtime.GOMAXPROCS(0)}
	r.RG = strings.Split(string(output(exec.Command("rg", "--version"))), "\n")[0]
	modes := []string{"rg", "scan", "rootFS", "strict", "manual", "strictFS"}
	if *parallel {
		modes = append(modes, "parallelFS")
	}
	if *cli != "" {
		var err error
		*cli, err = filepath.Abs(*cli)
		check(err)
		r.GG = strings.TrimSpace(string(output(exec.Command(*cli, "--version"))))
		modes = append(modes, "gg")
	}
	tmp, err := os.MkdirTemp("", "q-grep-")
	check(err)
	defer os.RemoveAll(tmp)
	dir := filepath.Join(tmp, "src")
	snapshot(dir, &r)
	root, err := os.OpenRoot(dir)
	check(err)
	defer root.Close()
	cache := filepath.Join(tmp, "cache")
	opts := []gg.IndexOption{gg.WithIndexCacheDir(cache), gg.WithIndexScope(gg.IndexScope{NoIgnore: true})}
	t := now()
	strict, err := gg.OpenIndex(ctx, dir, opts...)
	check(err)
	r.BuildMS = elapsed(t)
	defer strict.Close()
	check(filepath.Walk(cache, func(_ string, fi os.FileInfo, e error) error {
		if e != nil {
			return e
		}
		if fi.Mode().IsRegular() {
			r.IndexBytes += fi.Size()
		}
		return nil
	}))
	t = now()
	manual, err := gg.OpenIndex(ctx, dir, append(opts, gg.WithRefreshMode(gg.RefreshManual))...)
	check(err)
	r.ReopenMS = elapsed(t)
	defer manual.Close()
	fmt.Fprintf(os.Stderr, "%d files, %d bytes, build %.2f ms, index %d bytes\n", r.Files, r.SourceBytes, r.BuildMS, r.IndexBytes)
	for _, p := range patterns {
		want, _ := shell("rg", dir, p)
		slices.Sort(want)
		if (len(want) == 0) != (p == patterns[len(patterns)-1]) {
			panic("unexpected reference results: " + p)
		}
		cand, _, err := manual.Candidates(ctx, p, gg.WithNoIgnore())
		check(err)
		samples := make(map[string][]float64)
		// Rotate order so no engine always pays the first or last cost.
		for round := 0; round <= *runs; round++ {
			for i := range modes {
				mode := modes[(i+round)%len(modes)]
				idx := strict
				if mode == "manual" {
					idx = manual
				}
				got, ms := search(mode, p, dir, root, idx)
				verify(want, got, mode, p)
				if round > 0 {
					samples[mode] = append(samples[mode], ms)
				}
			}
		}
		for _, mode := range modes {
			a := slices.Clone(samples[mode])
			slices.Sort(a)
			res := result{p, mode, len(want), len(cand), a[(len(a)-1)/2], a[int(math.Ceil(.95*float64(len(a))))-1], samples[mode]}
			r.Results = append(r.Results, res)
			fmt.Fprintf(os.Stderr, "%20s %7s %5d hits %5d candidates %8.3f / %8.3f ms\n", p, mode, len(want), len(cand), res.MedianMS, res.P95MS)
		}
	}
	// Alternate insertion/removal of a previously absent term in a temporary copy.
	rel := "0/pkg/task/files.go"
	file := filepath.Join(dir, rel)
	original, err := os.ReadFile(file)
	check(err)
	for i := range *runs {
		b := original
		if i%2 == 0 {
			b = append(b, []byte("\n// QBenchEditedIdentifier\n")...)
		}
		check(os.WriteFile(file, b, 0600))
		start := now()
		check(manual.Invalidate(rel))
		r.UpdatesMS = append(r.UpdatesMS, elapsed(start))
		m, err := manual.Search(ctx, "QBenchEditedIdentifier", gg.WithNoIgnore())
		check(err)
		if len(m) != 1-i%2 {
			panic("stale results after invalidation")
		}
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	check(enc.Encode(r))
}
