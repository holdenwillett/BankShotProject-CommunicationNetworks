// Command bankshot is the Bankshot game server: it serves the browser client
// in public/ and runs the authoritative game over a WebSocket on the same port.
//
//	go run .                      # laptop: http://<LAN-IP>:8080
//	./bankshot -addr :8090        # homelab
package main

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"math"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"bankshot/server/delivery"
	"bankshot/server/game"
	"bankshot/server/maps"
	"bankshot/server/measure"
	"bankshot/server/room"
	"bankshot/server/web"
)

//go:embed public
var embedded embed.FS

const (
	tickRate      = 60              // simulation steps per second
	snapshotEvery = 3               // 60 / 3 = 20 Hz state broadcasts
	rowTimeout    = 5 * time.Second // unconfirmed bounce rows are written after this (plan §5)
)

func main() {
	addr := flag.String("addr", ":8080", "listen address (host:port); the homelab uses :8090")
	logDir := flag.String("logdir", "logs", "directory for <runId>.csv timing logs")
	publicDir := flag.String("public", "", "serve the browser client from this directory instead of the "+
		"copy built into the binary (use ./public while editing the client)")
	testShell := flag.Bool("test-shell", false, "place one demo shell (owned by P1) at round start so a bounce "+
		"happens without firing; it can hit a tank like any other shell")
	mapChoice := flag.String("map", "random", "map for the first round and after: a map ID from public/maps.json, "+
		"or \"random\" for a random map each round (the host can change it between rounds)")
	evidence := flag.Bool("evidence", false, "evidence runs: every map plays with no props and no power-ups, so the "+
		"0/100/200 ms rounds share one identical layout (Process Log A15)")
	debug := flag.Bool("debug", false, "also write <logdir>/delivery-<start>.csv: enqueue, release and write "+
		"times of every message sent, to check the P2 hold (plan §6, Process Log A5)")
	flag.Parse()

	log.SetPrefix("[bankshot] ")
	log.SetFlags(log.Ltime | log.Lmicroseconds)
	if err := run(*addr, *logDir, *publicDir, *mapChoice, *testShell, *debug, *evidence); err != nil {
		log.Fatal(err)
	}
}

func run(addr, logDir, publicDir, mapChoice string, testShell, debug, evidence bool) error {
	start := time.Now() // time.Since reads Go's monotonic clock
	clock := func() time.Duration { return time.Since(start) }

	static, err := staticFS(publicDir)
	if err != nil {
		return err
	}
	// The same maps.json the browser draws from, so prop edges agree.
	pool, err := maps.Load(static, "maps.json", game.DefaultConfig())
	if err != nil {
		return err
	}
	csvw, err := measure.NewCSVWriter(logDir)
	if err != nil {
		return err
	}
	var onSent func(string, delivery.Sent)
	if debug {
		path := filepath.Join(logDir, "delivery-"+time.Now().Format("20060102-150405")+".csv")
		dlog, err := delivery.NewDebugLog(path)
		if err != nil {
			csvw.Close()
			return err
		}
		defer func() {
			if err := dlog.Close(); err != nil {
				log.Printf("delivery log: %v", err)
			}
		}()
		onSent = dlog.Record
		log.Printf("debug: delivery times in %s", path)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg := room.Config{
		Game:          game.DefaultConfig(),
		TickRate:      tickRate,
		SnapshotEvery: snapshotEvery,
		NewRunID:      newRunID,
		Logf:          log.Printf,
		Clock:         clock,
		RowTimeout:    rowTimeout,
		Maps:          pool,
		DefaultMap:    mapChoice,
		Evidence:      evidence,
	}
	if evidence {
		log.Printf("evidence mode: no props, no power-ups")
	}
	if testShell {
		// Same opening shot as the offline fixture: a slight angle so the
		// reflection passes clear of both tanks.
		a := -0.35
		cfg.TestShell = &room.TestShell{X: 200, Y: 270, VX: math.Cos(a) * cfg.Game.ShellSpeed, VY: math.Sin(a) * cfg.Game.ShellSpeed}
	}
	rm, err := room.New(cfg, measure.NewLog(csvw))
	if err != nil {
		csvw.Close()
		return err
	}
	hub := room.NewHub(rm, time.Second/tickRate)
	hubDone := make(chan struct{})
	go func() { hub.Run(ctx); close(hubDone) }()

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		stop()
		<-hubDone
		csvw.Close()
		return fmt.Errorf("listen on %s: %w", addr, err)
	}
	srv := newHTTPServer(web.NewHandler(ctx, hub, static, clock, log.Printf, onSent))
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()

	log.Printf("timing logs in %s", logDir)
	for _, u := range joinURLs(ln.Addr().(*net.TCPAddr), localIPs()) {
		log.Printf("join at %s", u)
	}
	log.Printf("Ctrl-C to stop")

	select {
	case <-ctx.Done():
		log.Printf("shutting down")
	case err = <-serveErr:
		stop()
	}
	shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if serr := srv.Shutdown(shutCtx); serr != nil {
		log.Printf("http shutdown: %v", serr) // e.g. timed out; the hub still finalizes rows below
	}
	<-hubDone // pending rows finalized
	if cerr := csvw.Close(); cerr != nil {
		err = errors.Join(err, cerr)
	}
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	return err
}

// newHTTPServer serves h. ReadHeaderTimeout stops a client that sends its
// request headers slowly from holding a connection open indefinitely; game
// WebSockets are hijacked after the upgrade, so it does not limit them.
func newHTTPServer(h http.Handler) *http.Server {
	return &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
}

func staticFS(dir string) (fs.FS, error) {
	if dir != "" {
		if _, err := os.Stat(dir); err != nil {
			return nil, fmt.Errorf("-public: %w", err)
		}
		return os.DirFS(dir), nil
	}
	return fs.Sub(embedded, "public")
}

// newRunID is sortable by start time and unique across quick restarts, e.g.
// 20261201-213005-a1b2.
func newRunID() string { return runIDFrom(rand.Reader, time.Now()) }

// runIDFrom builds a run ID from now and two random bytes. If the random
// source fails, the suffix comes from now's nanoseconds instead, so IDs keep
// their shape and still differ between runs started in the same second.
func runIDFrom(random io.Reader, now time.Time) string {
	var b [2]byte
	if _, err := io.ReadFull(random, b[:]); err != nil {
		n := now.Nanosecond()
		b = [2]byte{byte(n >> 16), byte(n >> 8)}
	}
	return now.Format("20060102-150405") + "-" + hex.EncodeToString(b[:])
}

// localIPs lists this machine's IPv4 addresses on interfaces that are up.
func localIPs() []net.IP {
	var ips []net.IP
	ifaces, _ := net.Interfaces()
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil {
				ips = append(ips, n.IP.To4())
			}
		}
	}
	return ips
}

var tailscaleNet = &net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}

// joinURLs is what the second laptop types. A wildcard listener lists every
// non-loopback address, Tailscale ones labelled; otherwise just the bound one.
func joinURLs(ln *net.TCPAddr, ips []net.IP) []string {
	url := func(ip net.IP) string {
		return fmt.Sprintf("http://%s", net.JoinHostPort(ip.String(), fmt.Sprint(ln.Port)))
	}
	if !ln.IP.IsUnspecified() {
		return []string{url(ln.IP)}
	}
	var out []string
	for _, ip := range ips {
		switch {
		case ip.IsLoopback():
			continue
		case tailscaleNet.Contains(ip):
			out = append(out, url(ip)+"  (Tailscale: play only, not for measurements)")
		default:
			out = append(out, url(ip))
		}
	}
	if len(out) == 0 {
		out = append(out, url(net.IPv4(127, 0, 0, 1))+"  (no network address found)")
	}
	return out
}
