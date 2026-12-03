package main

// Checks the real map pool in public/maps.json (Holden's layouts,
// docs/PROTOCOL.md) exactly as the server loads it: the copy embedded in the
// binary, through maps.Load, which enforces every geometry rule (props inside
// the arena, tank-sized gaps, clear P1/P2 spawns). The pool's content
// decisions are checked here. It checks spacing only, not whether a map plays
// well (Process Log A17).

import (
	"io/fs"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"bankshot/server/game"
	"bankshot/server/maps"
	"bankshot/server/proto"
	"bankshot/server/room"
)

func TestMapPool(t *testing.T) {
	static, err := staticFS("")
	if err != nil {
		t.Fatal(err)
	}
	pool, err := maps.Load(static, "maps.json", game.DefaultConfig())
	if err != nil {
		t.Fatalf("the embedded map pool does not load:\n%v", err)
	}
	ms := pool.Maps()
	if len(ms) != 3 {
		t.Fatalf("map pool has %d maps, want 3 (Holden, Dec 2)", len(ms))
	}
	random := 0
	for _, m := range ms {
		if m.Surface != "wood" && m.Surface != "tile" {
			t.Errorf("%s: surface %q, want wood or tile (Holden, Dec 2)", m.ID, m.Surface)
		}
		if m.Random != nil && m.Random.Count > 0 {
			random++
		}
	}
	if random == 0 {
		t.Error("no map has props at random positions (Holden, Dec 2)")
	}
	// The evidence runs need the same layout every round (Process Log A15):
	// open-table must have no props at all, fixed or random.
	open, ok := pool.ByID("open-table")
	if !ok {
		t.Fatal(`no "open-table" map: it is the default for evidence runs (Process Log A15)`)
	}
	if len(open.Obstacles) != 0 || (open.Random != nil && open.Random.Count > 0) {
		t.Errorf("open-table has props (%d fixed, random %+v); evidence runs need it empty", len(open.Obstacles), open.Random)
	}
}

// The host's map selector in public/index.html sends its option values as
// setMap's mapId, so they must be exactly the pool's IDs, in pool order, plus
// "random" last. A map added to maps.json without a selector option (or the
// other way round) fails here instead of in a refused setMap.
func TestMapSelectMatchesPool(t *testing.T) {
	static, err := staticFS("")
	if err != nil {
		t.Fatal(err)
	}
	pool, err := maps.Load(static, "maps.json", game.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	page, err := fs.ReadFile(static, "index.html")
	if err != nil {
		t.Fatal(err)
	}
	sel := regexp.MustCompile(`(?s)<select id="map-select">(.*?)</select>`).FindSubmatch(page)
	if sel == nil {
		t.Fatal(`index.html has no <select id="map-select"> for the host`)
	}
	type option struct{ value, label string }
	var got []option
	for _, m := range regexp.MustCompile(`<option value="([^"]*)">([^<]*)</option>`).FindAllSubmatch(sel[1], -1) {
		got = append(got, option{string(m[1]), strings.TrimSpace(string(m[2]))})
	}
	var want []option
	for _, m := range pool.Maps() {
		want = append(want, option{m.ID, m.Name})
	}
	want = append(want, option{proto.MapRandom, "Random"})
	if !slices.Equal(got, want) {
		t.Errorf("map-select options\n got %v\nwant %v (maps.json order, then random)", got, want)
	}
}

// The host's "First to" selector sends its option values as setFirstTo, so
// they must be exactly room.AllowedFirstTo, in order.
func TestFirstToSelectMatchesServer(t *testing.T) {
	static, err := staticFS("")
	if err != nil {
		t.Fatal(err)
	}
	page, err := fs.ReadFile(static, "index.html")
	if err != nil {
		t.Fatal(err)
	}
	sel := regexp.MustCompile(`(?s)<select id="firstto-select">(.*?)</select>`).FindSubmatch(page)
	if sel == nil {
		t.Fatal(`index.html has no <select id="firstto-select"> for the host`)
	}
	var got []string
	for _, m := range regexp.MustCompile(`<option value="([^"]*)"`).FindAllSubmatch(sel[1], -1) {
		got = append(got, string(m[1]))
	}
	var want []string
	for _, n := range room.AllowedFirstTo {
		want = append(want, strconv.Itoa(n))
	}
	if !slices.Equal(got, want) {
		t.Errorf("firstto-select options = %v, want %v (room.AllowedFirstTo)", got, want)
	}
}
