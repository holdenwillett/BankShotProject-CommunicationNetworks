package measure

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestCSVWriterOneFilePerRunHeaderOnce(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "logs") // does not exist yet
	w, err := NewCSVWriter(dir)
	if err != nil {
		t.Fatal(err)
	}
	w.Write(Row{Key: Key{"run-a", 1, 1}, P1: ms(1), P2: ms(3), HasP1: true, HasP2: true})
	w.Write(Row{Key: Key{"run-b", 1, 1}, DelayMs: 200})
	w.Write(Row{Key: Key{"run-a", 1, 2}, P1: ms(2), HasP1: true})
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	header := strings.Join(Header, ",")
	wantA := header + "\nrun-a,1,1,0,1.000,3.000,2.000,complete,\nrun-a,1,2,0,2.000,,,missing_p2,\n"
	if got := readFile(t, Path(dir, "run-a")); got != wantA {
		t.Errorf("run-a.csv =\n%s\nwant\n%s", got, wantA)
	}
	wantB := header + "\nrun-b,1,1,200,,,,missing_both,\n"
	if got := readFile(t, Path(dir, "run-b")); got != wantB {
		t.Errorf("run-b.csv =\n%s\nwant\n%s", got, wantB)
	}
}

func TestCSVWriterAppendsToExistingFile(t *testing.T) {
	dir := t.TempDir()
	for i := 1; i <= 2; i++ {
		w, err := NewCSVWriter(dir)
		if err != nil {
			t.Fatal(err)
		}
		w.Write(Row{Key: Key{"run-a", 1, i}})
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
	}
	got := readFile(t, Path(dir, "run-a"))
	if n := strings.Count(got, "run_id"); n != 1 {
		t.Errorf("header written %d times:\n%s", n, got)
	}
	if n := strings.Count(got, "\n"); n != 3 {
		t.Errorf("got %d lines, want header + 2 rows:\n%s", n, got)
	}
}

func TestNewCSVWriterBadDir(t *testing.T) {
	f := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(f, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := NewCSVWriter(filepath.Join(f, "logs")); err == nil {
		t.Fatal("NewCSVWriter under a regular file succeeded")
	}
}
