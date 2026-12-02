// Command summarize prints the report's results tables from the server's CSV
// logs: per P2 delay, complete/attempted bounces and the median and range of
// the ACK gap (docs/IMPLEMENTATION_PLAN.md §7), and, from -debug delivery logs,
// how long the hold queue really held messages (Process Log A5).
//
//	go run ./cmd/summarize logs/homelab                 # every .csv in a folder
//	go run ./cmd/summarize -run 20261201-220600-525f logs/homelab
//	go run ./cmd/summarize -map open-table logs/homelab
//	go run ./cmd/summarize logs/a.csv logs/delivery-b.csv
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"bankshot/server/analysis"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("summarize", flag.ContinueOnError)
	fs.SetOutput(stderr)
	runID := fs.String("run", "", "only rows from this run ID")
	mapID := fs.String("map", "", "only timing rows from this map (logs from before maps have none)")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: summarize [-run RUN_ID] [-map MAP_ID] FILE.csv|DIR ...")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() == 0 {
		fs.Usage()
		return 2
	}

	paths, err := expand(fs.Args())
	if err != nil {
		fmt.Fprintln(stderr, "summarize:", err)
		return 1
	}
	rep := analysis.NewReport(analysis.Filter{RunID: *runID, MapID: *mapID})
	for _, p := range paths {
		if err := addFile(rep, p); err != nil {
			fmt.Fprintln(stderr, "summarize:", err)
			return 1
		}
	}
	if err := rep.WriteMarkdown(stdout); err != nil {
		fmt.Fprintln(stderr, "summarize:", err)
		return 1
	}
	return 0
}

// expand replaces each directory with the .csv files directly inside it.
func expand(args []string) ([]string, error) {
	var out []string
	for _, a := range args {
		info, err := os.Stat(a)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			out = append(out, a)
			continue
		}
		matches, err := filepath.Glob(filepath.Join(a, "*.csv"))
		if err != nil {
			return nil, err
		}
		if len(matches) == 0 {
			return nil, fmt.Errorf("%s: no .csv files", a)
		}
		out = append(out, matches...)
	}
	return out, nil
}

func addFile(rep *analysis.Report, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return rep.Add(path, f)
}
