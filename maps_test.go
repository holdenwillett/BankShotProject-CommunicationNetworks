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
	if len(ms) != 5 {
		t.Fatalf("map pool has %d maps, want 5 (Holden, Dec 2)", len(ms))
	}
	for _, m := range ms {
		if m.Surface != "wood" && m.Surface != "tile" {
			t.Errorf("%s: surface %q, want wood or tile (Holden, Dec 2)", m.ID, m.Surface)
		}
	}
	if _, ok := pool.ByID("open-table"); !ok {
		t.Error(`no "open-table" map: it is the default for evidence runs (Process Log A15)`)
	}
}
