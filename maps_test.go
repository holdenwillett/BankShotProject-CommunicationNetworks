package main

// Checks the real map pool in public/maps.json (Holden's layouts,
// docs/PROTOCOL.md) exactly as the server loads it: the copy embedded in the
// binary, through maps.Load, which enforces every geometry rule (props inside
// the arena, tank-sized gaps, clear P1/P2 spawns). The pool's content
// decisions are checked here. It checks spacing only, not whether a map plays
// well (Process Log A17).

import (
	"testing"

	"bankshot/server/game"
	"bankshot/server/maps"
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
