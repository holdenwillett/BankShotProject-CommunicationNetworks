package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const timing = "run_id,round_id,bounce_id,delay_ms,p1_ack_ms,p2_ack_ms,delta_ms,status\n" +
	"run-a,1,1,0,10.000,12.000,2.000,complete\n" +
	"run-b,1,1,100,10.000,110.500,100.500,complete\n"

const deliveryLog = "remote_addr,type,run_id,round_id,seq,hold_ms,enqueued_ms,released_ms,written_ms,actual_hold_ms\n" +
	"a,start,run-b,1,1,100.000,2.000,102.002,102.100,100.002\n"

func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestRun(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"20261201-run.csv":      timing,
		"delivery-20261201.csv": deliveryLog,
		"notes.txt":             "not a csv; ignored when a directory is given",
	})
	tests := []struct {
		name     string
		args     []string
		wantCode int
		wantOut  []string // substrings of stdout
		notOut   []string
		wantErr  string // substring of stderr
	}{
		{"no arguments prints usage", nil, 2, nil, nil, "usage"},
		{"a directory reads every CSV in it", []string{dir}, 0,
			[]string{"| 0 ms | 1 / 1 | 2.0 (2.0 to 2.0) | 0.0 |", "| 100 ms | 1 / 1 | 100.5", "| 100 | 1 | 100.002"}, nil, ""},
		{"files by name", []string{filepath.Join(dir, "20261201-run.csv")}, 0,
			[]string{"| 0 ms |"}, []string{"Queue hold"}, ""},
		{"-run keeps one experiment", []string{"-run", "run-b", dir}, 0,
			[]string{"| 100 ms | 1 / 1"}, []string{"| 0 ms |"}, ""},
		{"-map keeps one map (old files have none)", []string{"-map", "center-block", writeFiles(t, map[string]string{
			"v2.csv": "run_id,round_id,bounce_id,delay_ms,p1_ack_ms,p2_ack_ms,delta_ms,status,map_id\n" +
				"run-c,1,1,0,1,2,1,complete,open-table\nrun-c,2,2,200,1,202,201,complete,center-block\n",
			"old.csv": timing,
		})}, 0, []string{"| 200 ms | 1 / 1 |"}, []string{"| 0 ms |", "| 100 ms |"}, ""},
		{"a missing file is an error", []string{filepath.Join(dir, "nope.csv")}, 1, nil, nil, "nope.csv"},
		{"a non-log CSV is an error", []string{writeFiles(t, map[string]string{"x.csv": "a,b\n1,2\n"})}, 1, nil, nil,
			"not a bankshot timing or delivery log"},
		{"an empty directory is an error", []string{t.TempDir()}, 1, nil, nil, "no .csv files"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out, errOut strings.Builder
			if code := run(tt.args, &out, &errOut); code != tt.wantCode {
				t.Fatalf("exit %d, want %d; stderr: %s", code, tt.wantCode, errOut.String())
			}
			for _, s := range tt.wantOut {
				if !strings.Contains(out.String(), s) {
					t.Errorf("stdout lacks %q:\n%s", s, out.String())
				}
			}
			for _, s := range tt.notOut {
				if strings.Contains(out.String(), s) {
					t.Errorf("stdout has %q:\n%s", s, out.String())
				}
			}
			if !strings.Contains(errOut.String(), tt.wantErr) {
				t.Errorf("stderr = %q, want it to contain %q", errOut.String(), tt.wantErr)
			}
		})
	}
}
