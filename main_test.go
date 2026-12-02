package main

import (
	"errors"
	"io/fs"
	"net"
	"net/http"
	"reflect"
	"regexp"
	"testing"
	"time"
)

func TestJoinURLs(t *testing.T) {
	ips := []net.IP{net.IPv4(127, 0, 0, 1), net.IPv4(192, 168, 50, 218), net.IPv4(100, 72, 178, 85)}
	tests := []struct {
		name string
		ln   *net.TCPAddr
		ips  []net.IP
		want []string
	}{
		{"wildcard lists LAN and labelled Tailscale, skips loopback",
			&net.TCPAddr{IP: net.IPv4zero, Port: 8090}, ips,
			[]string{"http://192.168.50.218:8090", "http://100.72.178.85:8090  (Tailscale: play only, not for measurements)"}},
		{"IPv6 wildcard too", &net.TCPAddr{IP: net.IPv6unspecified, Port: 8080}, ips[:2],
			[]string{"http://192.168.50.218:8080"}},
		{"bound address only", &net.TCPAddr{IP: net.IPv4(10, 0, 0, 5), Port: 8080}, ips,
			[]string{"http://10.0.0.5:8080"}},
		{"no addresses", &net.TCPAddr{IP: net.IPv4zero, Port: 8080}, ips[:1],
			[]string{"http://127.0.0.1:8080  (no network address found)"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := joinURLs(tt.ln, tt.ips); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestNewRunID(t *testing.T) {
	re := regexp.MustCompile(`^\d{8}-\d{6}-[0-9a-f]{4}$`)
	seen := map[string]bool{}
	for i := 0; i < 5; i++ {
		id := newRunID()
		if !re.MatchString(id) {
			t.Errorf("run ID %q has the wrong shape", id)
		}
		seen[id] = true
	}
	// Same second, random suffix: five identical IDs would mean no randomness.
	if len(seen) < 2 {
		t.Errorf("five run IDs in a row were all equal: %v", seen)
	}
}

func TestEmbeddedClient(t *testing.T) {
	static, err := staticFS("")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"index.html", "client.js", "render.js", "fixture.js"} {
		if _, err := fs.Stat(static, f); err != nil {
			t.Errorf("embedded client missing %s: %v", f, err)
		}
	}
	if _, err := staticFS("/does/not/exist"); err == nil {
		t.Error("-public with a missing directory accepted")
	}
}

// Review finding 3: a client that sends headers slowly must not hold a
// goroutine forever (gosec G112). WebSockets are hijacked after the upgrade,
// so this does not limit game connections.
func TestNewHTTPServerHasHeaderTimeout(t *testing.T) {
	h := http.NotFoundHandler()
	srv := newHTTPServer(h)
	if srv.ReadHeaderTimeout != 10*time.Second {
		t.Errorf("ReadHeaderTimeout = %v, want 10s", srv.ReadHeaderTimeout)
	}
	if srv.Handler == nil {
		t.Error("handler not set")
	}
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("no entropy") }

// Review finding 6: if the random source fails, the run ID still has the
// documented shape and differs between runs started in the same second.
func TestRunIDFallsBackWhenRandomFails(t *testing.T) {
	re := regexp.MustCompile(`^\d{8}-\d{6}-[0-9a-f]{4}$`)
	t0 := time.Date(2026, 12, 1, 21, 30, 5, 123_456_789, time.Local)
	a := runIDFrom(failingReader{}, t0)
	b := runIDFrom(failingReader{}, t0.Add(time.Millisecond))
	if !re.MatchString(a) || !re.MatchString(b) {
		t.Fatalf("run IDs %q, %q have the wrong shape", a, b)
	}
	if a[:15] != "20261201-213005" || a == b {
		t.Errorf("run IDs %q, %q: want the start time and distinct suffixes", a, b)
	}
}
