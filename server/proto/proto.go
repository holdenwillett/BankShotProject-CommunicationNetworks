// Package proto defines the JSON messages in docs/PROTOCOL.md. Field tags here
// must match what public/client.js reads; proto_test.go pins them.
package proto

import "math"

// Room status values.
const (
	RoomWaiting  = "waiting"
	RoomPlaying  = "playing"
	RoomFinished = "finished"
)

// Server → browser message types.
const (
	TypeWelcome = "welcome"
	TypeLobby   = "lobby"
	TypeFull    = "full"
	TypeError   = "error"
	TypeStart   = "start"
	TypeState   = "state"
	TypeBounce  = "bounce"
	TypeEnd     = "end"
	TypeFX      = "fx"
)

// Browser → server message types.
const (
	TypeInput       = "input"
	TypeFire        = "fire"
	TypeSetDelay    = "setDelay"
	TypeRestart     = "restart"
	TypeBounceDrawn = "bounceDrawn"
	TypeSetMap      = "setMap"
	TypeSetFirstTo  = "setFirstTo"
	TypeUse         = "use"
)

// MapRandom as nextMap / setMap.mapId: a random map each round, never the
// same one twice in a row.
const MapRandom = "random"

// Arena is sent in start.
type Arena struct {
	Width       float64 `json:"width"`
	Height      float64 `json:"height"`
	TankRadius  float64 `json:"tankRadius"`
	ShellRadius float64 `json:"shellRadius"`
}

// Tank is a tank pose and what its player's HUD shows: shots left in the
// burst, reload and speed-boost seconds left, the held power-up and the mega
// hearts left.
type Tank struct {
	ID      string  `json:"id"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	Heading float64 `json:"heading"`
	Alive   bool    `json:"alive"`
	Ammo    int     `json:"ammo"`
	Reload  float64 `json:"reload"`
	Power   string  `json:"power"`
	Hearts  int     `json:"hearts"`
	Boost   float64 `json:"boost"`
	Frozen  float64 `json:"frozen,omitempty"` // freeze ray: seconds left
}

// Shell is a live shell; Missile marks a missile power-up.
type Shell struct {
	ID      int     `json:"id"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	VX      float64 `json:"vx"`
	VY      float64 `json:"vy"`
	Owner   string  `json:"owner"`
	Missile bool    `json:"missile,omitempty"`
}

// Pickup is a power-up on the field.
type Pickup struct {
	ID   int     `json:"id"`
	Kind string  `json:"kind"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
}

// Wall is one piece of a wall power-up's cage.
type Wall struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Length float64 `json:"length"`
	Width  float64 `json:"width"`
}

// Welcome is the first message to a seated browser.
type Welcome struct {
	Type        string `json:"type"`
	PlayerID    string `json:"playerId"`
	Host        bool   `json:"host"`
	RunID       string `json:"runId"`
	Room        string `json:"room"`
	NextDelay   int    `json:"nextDelay"`
	NextMap     string `json:"nextMap,omitempty"` // map ID or "random"; omitted without a map pool
	NextFirstTo int    `json:"nextFirstTo"`       // round wins the next match is played to
}

// Lobby updates lobby state, echoes setDelay, and announces host promotion.
// The server always fills the seat fields so the client never keeps a stale one.
type Lobby struct {
	Type        string `json:"type"`
	Room        string `json:"room"`
	NextDelay   int    `json:"nextDelay"`
	PlayerID    string `json:"playerId"`
	Host        bool   `json:"host"`
	RunID       string `json:"runId"`
	NextMap     string `json:"nextMap,omitempty"` // map ID or "random"; omitted without a map pool
	NextFirstTo int    `json:"nextFirstTo"`
	Message     string `json:"message,omitempty"`
}

// Notice is a full or error message.
type Notice struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

// Common is the header every gameplay message carries.
type Common struct {
	RunID   string `json:"runId"`
	RoundID int    `json:"roundId"`
	Seq     int64  `json:"seq"`
	Tick    int64  `json:"tick"`
	DelayMs int    `json:"delayMs"`
}

// Obstacle is a solid box on the map, as in public/maps.json.
type Obstacle struct {
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	Length   float64 `json:"length"`
	Width    float64 `json:"width"`
	Rotation float64 `json:"rotation"`
	Kind     string  `json:"kind,omitempty"`
}

// MapInfo is the round's map in start. Obstacles is never null.
type MapInfo struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Surface   string     `json:"surface"`
	Obstacles []Obstacle `json:"obstacles"`
}

// Start begins a round.
type Start struct {
	Type string `json:"type"`
	Common
	Arena   Arena    `json:"arena"`
	Map     *MapInfo `json:"map,omitempty"`
	Match   Match    `json:"match"`
	Tanks   []Tank   `json:"tanks"`
	Shells  []Shell  `json:"shells"`
	Pickups []Pickup `json:"pickups"`
	Walls   []Wall   `json:"walls"`
	Mines   []Mine   `json:"mines,omitempty"`
}

// State is a periodic snapshot.
type State struct {
	Type string `json:"type"`
	Common
	Tanks   []Tank   `json:"tanks"`
	Shells  []Shell  `json:"shells"`
	Pickups []Pickup `json:"pickups"`
	Walls   []Wall   `json:"walls"`
	Mines   []Mine   `json:"mines,omitempty"`
}

// FX is a one-off effect for the browsers to animate (docs/PROTOCOL.md).
// Like a bounce it is sent from the tick it happens, but never logged.
type FX struct {
	Type string `json:"type"`
	Common
	Kind   string       `json:"kind"`
	X      float64      `json:"x"`
	Y      float64      `json:"y"`
	R      float64      `json:"r,omitempty"`
	Owner  string       `json:"owner,omitempty"`
	Target string       `json:"target,omitempty"`
	Power  string       `json:"power,omitempty"`
	Hearts int          `json:"hearts,omitempty"` // hurt: hearts left
	Dur    float64      `json:"dur,omitempty"`    // cage, nuke, freeze: seconds the show lasts
	Points [][2]float64 `json:"points,omitempty"` // laser: the beam path
}

// Bounce is one wall contact. X, Y is the shell center at contact; VX, VY is
// the outgoing velocity.
type Bounce struct {
	Type string `json:"type"`
	Common
	BounceID int     `json:"bounceId"`
	ShellID  int     `json:"shellId"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	VX       float64 `json:"vx"`
	VY       float64 `json:"vy"`
}

// End finishes a round. Winner, Shooter and Eliminated are null for a draw
// (both tanks hit in the same tick).
type End struct {
	Type string `json:"type"`
	Common
	Winner     *string `json:"winner"`
	Shooter    *string `json:"shooter"`
	Eliminated *string `json:"eliminated"`
	Cause      *string `json:"cause"` // null for a plain shell; missile, gauntlet or turret
	Match      Match   `json:"match"` // score after this round
	Tanks      []Tank  `json:"tanks"`
	Shells     []Shell `json:"shells"`
}

// Match is the score of the match a round belongs to: first to FirstTo round
// wins. Winner is null until a player reaches FirstTo.
type Match struct {
	FirstTo int     `json:"firstTo"`
	Score   Score   `json:"score"`
	Winner  *string `json:"winner"`
}

// Score counts round wins; a draw scores for nobody.
type Score struct {
	P1 int `json:"P1"`
	P2 int `json:"P2"`
}

// Opt returns nil for "" (sent as JSON null) and a pointer to s otherwise.
func Opt(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// Inbound is any browser → server message. Fields a type does not use are zero.
type Inbound struct {
	Type     string `json:"type"`
	RoundID  int    `json:"roundId"`
	Drive    int    `json:"drive"`
	Turn     int    `json:"turn"`
	DelayMs  int    `json:"delayMs"`
	RunID    string `json:"runId"`
	BounceID int    `json:"bounceId"`
	MapID    string `json:"mapId"`
	FirstTo  int    `json:"firstTo"`
}

// R2 rounds to 2 decimals so captured frames stay short and readable.
func R2(v float64) float64 { return math.Round(v*100) / 100 }

// R3 rounds to 3 decimals (headings).
func R3(v float64) float64 { return math.Round(v*1000) / 1000 }

// Mine is a dropped mine on the field; Armed says whether it can go off yet.
type Mine struct {
	ID    int     `json:"id"`
	Owner string  `json:"owner"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	Armed bool    `json:"armed"`
}
