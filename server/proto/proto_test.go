package proto

import (
	"encoding/json"
	"testing"
)

// The expected strings use the exact field names public/client.js reads
// (msg.playerId, msg.nextDelay, msg.arena.tankRadius, ...). A rename on either
// side must fail here, not silently drop messages (Process Log A13).
func TestOutboundJSONMatchesClient(t *testing.T) {
	common := Common{RunID: "run-a", RoundID: 2, Seq: 9, Tick: 42, DelayMs: 100}
	tests := []struct {
		name string
		msg  any
		want string
	}{
		{"welcome", Welcome{Type: TypeWelcome, PlayerID: "P1", Host: true, RunID: "run-a", Room: RoomWaiting, NextDelay: 0, NextFirstTo: 3},
			`{"type":"welcome","playerId":"P1","host":true,"runId":"run-a","room":"waiting","nextDelay":0,"nextFirstTo":3}`},
		{"lobby with message", Lobby{Type: TypeLobby, Room: RoomWaiting, NextDelay: 200, PlayerID: "P1", Host: true, RunID: "run-b", NextFirstTo: 5, Message: "Opponent left."},
			`{"type":"lobby","room":"waiting","nextDelay":200,"playerId":"P1","host":true,"runId":"run-b","nextFirstTo":5,"message":"Opponent left."}`},
		{"lobby guest without message", Lobby{Type: TypeLobby, Room: RoomFinished, NextDelay: 0, PlayerID: "P2", Host: false, RunID: "run-a", NextFirstTo: 1},
			`{"type":"lobby","room":"finished","nextDelay":0,"playerId":"P2","host":false,"runId":"run-a","nextFirstTo":1}`},
		{"welcome with a map choice", Welcome{Type: TypeWelcome, PlayerID: "P2", RunID: "run-a", Room: RoomWaiting, NextDelay: 100, NextMap: "open-table", NextFirstTo: 3},
			`{"type":"welcome","playerId":"P2","host":false,"runId":"run-a","room":"waiting","nextDelay":100,"nextMap":"open-table","nextFirstTo":3}`},
		{"lobby with a map choice", Lobby{Type: TypeLobby, Room: RoomFinished, NextDelay: 0, PlayerID: "P1", Host: true, RunID: "run-a", NextMap: MapRandom, NextFirstTo: 3},
			`{"type":"lobby","room":"finished","nextDelay":0,"playerId":"P1","host":true,"runId":"run-a","nextMap":"random","nextFirstTo":3}`},
		{"start with a map", Start{Type: TypeStart, Common: common,
			Arena: Arena{Width: 960, Height: 540, TankRadius: 18, ShellRadius: 5},
			Map: &MapInfo{ID: "desk", Name: "Desk", Surface: "wood",
				Obstacles: []Obstacle{{X: 480, Y: 150, Length: 170, Width: 14, Rotation: 0, Kind: "pencil"}}},
			Match: Match{FirstTo: 3, Score: Score{P1: 1, P2: 0}},
			Tanks: []Tank{}, Shells: []Shell{},
			Pickups: []Pickup{{ID: 1, Kind: "missile", X: 300, Y: 400}}, Walls: []Wall{}},
			`{"type":"start","runId":"run-a","roundId":2,"seq":9,"tick":42,"delayMs":100,` +
				`"arena":{"width":960,"height":540,"tankRadius":18,"shellRadius":5},` +
				`"map":{"id":"desk","name":"Desk","surface":"wood",` +
				`"obstacles":[{"x":480,"y":150,"length":170,"width":14,"rotation":0,"kind":"pencil"}]},` +
				`"match":{"firstTo":3,"score":{"P1":1,"P2":0},"winner":null},` +
				`"tanks":[],"shells":[],"pickups":[{"id":1,"kind":"missile","x":300,"y":400}],"walls":[]}`},
		{"full", Notice{Type: TypeFull, Message: "Room is full."},
			`{"type":"full","message":"Room is full."}`},
		{"start", Start{Type: TypeStart, Common: common,
			Arena:  Arena{Width: 960, Height: 540, TankRadius: 18, ShellRadius: 5},
			Match:  Match{FirstTo: 1},
			Tanks:  []Tank{{ID: "P1", X: 160, Y: 270, Heading: 0, Alive: true, Ammo: 3, Hearts: 3}},
			Shells: []Shell{}, Pickups: []Pickup{}, Walls: []Wall{}},
			`{"type":"start","runId":"run-a","roundId":2,"seq":9,"tick":42,"delayMs":100,` +
				`"arena":{"width":960,"height":540,"tankRadius":18,"shellRadius":5},` +
				`"match":{"firstTo":1,"score":{"P1":0,"P2":0},"winner":null},` +
				`"tanks":[{"id":"P1","x":160,"y":270,"heading":0,"alive":true,` +
				`"ammo":3,"reload":0,"power":"","hearts":3,"boost":0}],"shells":[],"pickups":[],"walls":[]}`},
		{"state", State{Type: TypeState, Common: common,
			Tanks: []Tank{{ID: "P2", X: 800, Y: 270, Heading: 3.142, Alive: true,
				Ammo: 0, Reload: 1.25, Power: "wall", Hearts: 6, Boost: 4.5}},
			Shells: []Shell{{ID: 3, X: 1.5, Y: 2.25, VX: -320, VY: 0, Owner: "P2"},
				{ID: 4, X: 10, Y: 20, VX: 260, VY: 0, Owner: "P1", Missile: true}},
			Pickups: []Pickup{}, Walls: []Wall{{X: 700, Y: 233, Length: 84, Width: 10}}},
			`{"type":"state","runId":"run-a","roundId":2,"seq":9,"tick":42,"delayMs":100,` +
				`"tanks":[{"id":"P2","x":800,"y":270,"heading":3.142,"alive":true,` +
				`"ammo":0,"reload":1.25,"power":"wall","hearts":6,"boost":4.5}],` +
				`"shells":[{"id":3,"x":1.5,"y":2.25,"vx":-320,"vy":0,"owner":"P2"},` +
				`{"id":4,"x":10,"y":20,"vx":260,"vy":0,"owner":"P1","missile":true}],` +
				`"pickups":[],"walls":[{"x":700,"y":233,"length":84,"width":10}]}`},
		{"end with a winner", End{Type: TypeEnd, Common: common, Winner: Opt("P2"), Shooter: Opt("P1"), Eliminated: Opt("P1"),
			Match: Match{FirstTo: 3, Score: Score{P1: 1, P2: 3}, Winner: Opt("P2")},
			Tanks: []Tank{{ID: "P1", X: 77, Y: 270, Heading: 3.142, Alive: false}}, Shells: []Shell{}},
			`{"type":"end","runId":"run-a","roundId":2,"seq":9,"tick":42,"delayMs":100,` +
				`"winner":"P2","shooter":"P1","eliminated":"P1","cause":null,` +
				`"match":{"firstTo":3,"score":{"P1":1,"P2":3},"winner":"P2"},` +
				`"tanks":[{"id":"P1","x":77,"y":270,"heading":3.142,"alive":false,` +
				`"ammo":0,"reload":0,"power":"","hearts":0,"boost":0}],"shells":[]}`},
		{"end by a power-up", End{Type: TypeEnd, Common: common, Winner: Opt("P1"), Shooter: Opt("P1"), Eliminated: Opt("P2"),
			Cause: Opt("gauntlet"), Match: Match{FirstTo: 1, Score: Score{P1: 1}, Winner: Opt("P1")},
			Tanks: []Tank{}, Shells: []Shell{}},
			`{"type":"end","runId":"run-a","roundId":2,"seq":9,"tick":42,"delayMs":100,` +
				`"winner":"P1","shooter":"P1","eliminated":"P2","cause":"gauntlet",` +
				`"match":{"firstTo":1,"score":{"P1":1,"P2":0},"winner":"P1"},"tanks":[],"shells":[]}`},
		{"end in a draw sends nulls", End{Type: TypeEnd, Common: common, Match: Match{FirstTo: 3, Score: Score{P1: 2, P2: 2}},
			Tanks: []Tank{}, Shells: []Shell{}},
			`{"type":"end","runId":"run-a","roundId":2,"seq":9,"tick":42,"delayMs":100,` +
				`"winner":null,"shooter":null,"eliminated":null,"cause":null,` +
				`"match":{"firstTo":3,"score":{"P1":2,"P2":2},"winner":null},"tanks":[],"shells":[]}`},
		{"fx", FX{Type: TypeFX, Common: common, Kind: "explosion", X: 955, Y: 270, R: 70, Owner: "P1"},
			`{"type":"fx","runId":"run-a","roundId":2,"seq":9,"tick":42,"delayMs":100,` +
				`"kind":"explosion","x":955,"y":270,"r":70,"owner":"P1"}`},
		{"fx pickup", FX{Type: TypeFX, Common: common, Kind: "pickup", X: 300, Y: 400, Owner: "P2", Power: "speed"},
			`{"type":"fx","runId":"run-a","roundId":2,"seq":9,"tick":42,"delayMs":100,` +
				`"kind":"pickup","x":300,"y":400,"owner":"P2","power":"speed"}`},
		{"bounce", Bounce{Type: TypeBounce, Common: common, BounceID: 7, ShellID: 3, X: 955, Y: 100.5, VX: -320, VY: 12},
			`{"type":"bounce","runId":"run-a","roundId":2,"seq":9,"tick":42,"delayMs":100,` +
				`"bounceId":7,"shellId":3,"x":955,"y":100.5,"vx":-320,"vy":12}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, err := json.Marshal(tt.msg)
			if err != nil {
				t.Fatal(err)
			}
			if string(b) != tt.want {
				t.Errorf("got  %s\nwant %s", b, tt.want)
			}
		})
	}
}

// Inputs are written exactly as public/client.js sends them.
func TestInboundDecodesClientMessages(t *testing.T) {
	tests := []struct {
		in   string
		want Inbound
	}{
		{`{"type":"input","roundId":3,"drive":-1,"turn":1}`, Inbound{Type: TypeInput, RoundID: 3, Drive: -1, Turn: 1}},
		{`{"type":"fire","roundId":3}`, Inbound{Type: TypeFire, RoundID: 3}},
		{`{"type":"setDelay","delayMs":200}`, Inbound{Type: TypeSetDelay, DelayMs: 200}},
		{`{"type":"restart","roundId":3,"delayMs":100}`, Inbound{Type: TypeRestart, RoundID: 3, DelayMs: 100}},
		{`{"type":"setMap","mapId":"four-pillars"}`, Inbound{Type: TypeSetMap, MapID: "four-pillars"}},
		{`{"type":"setFirstTo","firstTo":5}`, Inbound{Type: TypeSetFirstTo, FirstTo: 5}},
		{`{"type":"use","roundId":3}`, Inbound{Type: TypeUse, RoundID: 3}},
		{`{"type":"bounceDrawn","runId":"run-a","roundId":3,"bounceId":12}`,
			Inbound{Type: TypeBounceDrawn, RunID: "run-a", RoundID: 3, BounceID: 12}},
	}
	for _, tt := range tests {
		t.Run(tt.want.Type, func(t *testing.T) {
			var got Inbound
			if err := json.Unmarshal([]byte(tt.in), &got); err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestOpt(t *testing.T) {
	if Opt("") != nil {
		t.Error(`Opt("") != nil`)
	}
	if p := Opt("P1"); p == nil || *p != "P1" {
		t.Errorf(`Opt("P1") = %v`, p)
	}
}

func TestRounding(t *testing.T) {
	tests := []struct {
		name     string
		fn       func(float64) float64
		in, want float64
	}{
		{"R2 down", R2, 1.234, 1.23},
		{"R2 up", R2, 1.235001, 1.24},
		{"R2 negative", R2, -320.004, -320},
		{"R3", R3, 3.14159, 3.142},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.fn(tt.in); got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}
