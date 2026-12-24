// Package protocol holds the messages between the zzz client and the guild's server (version 1).
//
// One WebSocket per client at /ws; every message is one JSON text frame with a "t" field. Every message carries
// whole state, never a change to apply, so a lost or coalesced message is harmless. The package uses only the
// standard library, because the server imports it from this module without the client's dependencies.
package protocol

const (
	Version = 1

	// MaxClientMessage is the server's read limit: hello, state and watch are all small.
	MaxClientMessage = 2 << 10
	// MaxServerMessage is the client's read limit (the WebSocket library's default is 32 KB); a 64-member
	// roster is about 16 KB.
	MaxServerMessage = 256 << 10
)

// Close codes (4000–4999 are for applications). The close reason says what to do, e.g. "update zzz".
const (
	CloseBadPassword = 4001
	CloseVersion     = 4002 // client and server speak different protocol versions
	CloseBadHello    = 4003 // no valid hello within 5 s
	CloseFull        = 4004 // 64 connections already
	CloseReplaced    = 4005 // the same UID connected again; the newer connection wins
	CloseFlooding    = 4006 // kept sending more than 4 messages a second
)

// Status is a guild skill's state.
type Status string

const (
	StatusReady       Status = "ready"
	StatusCooling     Status = "cooling"
	StatusUnavailable Status = "unavailable" // blocked: silenced, out of Endurance, ...
	StatusUnknown     Status = "unknown"
)

// Message types, the "t" field.
const (
	THello   = "hello"
	TState   = "state"
	TWatch   = "watch"
	TWelcome = "welcome"
	TRoster  = "roster"
	TMember  = "member"
	TCast    = "cast"
	TLeft    = "left"
)

// ---- Client -> server

// Hello is the first message, within 5 s of connecting. The password never goes in the URL.
type Hello struct {
	T        string `json:"t"`
	V        int    `json:"v"`
	App      string `json:"app"` // the client's version
	Password string `json:"password,omitempty"`
	UID      string `json:"uid"`
	Name     string `json:"name"`
	Squad    int    `json:"squad,omitempty"`
}

// State is the member's whole state: on every change (at most 2 a second, latest wins) and every 5 s.
type State struct {
	T          string   `json:"t"`
	Active     string   `json:"active,omitempty"` // "A" or "B"; "" until recognized
	HUDHidden  bool     `json:"hudHidden"`
	InGuildWar bool     `json:"inGuildWar"`
	Weapons    []Weapon `json:"weapons"` // always 2
}

// Weapon is one of the member's two weapons and its Guild War skill. Times are relative (milliseconds from when the
// message was sent), so the client's clock doesn't matter.
type Weapon struct {
	Slot        string `json:"slot"`       // "A" or "B"
	MartialArt  string `json:"martialArt"` // an id from martial-arts.json; "" until recognized
	Status      Status `json:"status"`
	RemainingMs int    `json:"remainingMs,omitempty"` // cooling only, 0–180000
	Estimated   bool   `json:"estimated"`             // not read right now: off-hand, or the HUD is hidden
	// A cast is sent as state, not as an event: a coalesced or lost message can't lose it, and a reconnect or a
	// server restart can't count it twice.
	LastCastAgoMs int `json:"lastCastAgoMs,omitempty"`
}

// Watch turns the roster stream on or off: the commander view toggle.
type Watch struct {
	T  string `json:"t"`
	On bool   `json:"on"`
}

// ---- Server -> client. Times are server Unix ms; each message has ServerNow, so clients count down on the
// server's clock and PCs with wrong clocks still agree.

// Welcome answers a valid hello.
type Welcome struct {
	T         string `json:"t"`
	V         int    `json:"v"`
	ServerNow int64  `json:"serverNow"`
	You       string `json:"you"` // your member id in roster messages
}

// Roster is the whole guild: to a watcher when it turns watch on, after every reconnect, and after its send
// buffer overflowed (it gets the newest roster, never a backlog).
type Roster struct {
	T         string       `json:"t"`
	ServerNow int64        `json:"serverNow"`
	Members   []MemberView `json:"members"`
	Casts     []CastView   `json:"casts"` // the last 6
}

// Member says one member changed: its state, or it came online or went offline. To watchers only.
type Member struct {
	T         string     `json:"t"`
	ServerNow int64      `json:"serverNow"`
	Member    MemberView `json:"member"`
}

// Cast is a new entry for the recent-casts feed. To watchers only.
type Cast struct {
	T         string   `json:"t"`
	ServerNow int64    `json:"serverNow"`
	Cast      CastView `json:"cast"`
}

// Left drops a member that has been offline for 10 minutes. To watchers only.
type Left struct {
	T  string `json:"t"`
	ID string `json:"id"`
}

// MemberView is a member as watchers see it: its last state with times turned into the server's clock.
type MemberView struct {
	ID    string `json:"id"` // random, assigned by the server for its run; nothing derived from the UID
	Name  string `json:"name"`
	Squad int    `json:"squad,omitempty"`
	// Online turns false when the connection closes or stays silent for 20 s. The server decides it, because it
	// forwards changes, not heartbeats.
	Online     bool         `json:"online"`
	SeenAt     int64        `json:"seenAt"` // the last message: "offline since" when Online is false
	Active     string       `json:"active,omitempty"`
	HUDHidden  bool         `json:"hudHidden"`
	InGuildWar bool         `json:"inGuildWar"`
	Weapons    []WeaponView `json:"weapons"`
}

// WeaponView is a Weapon as watchers see it. A cooling skill whose ReadyAt has passed is ready, though nobody has
// seen it yet.
type WeaponView struct {
	Slot       string `json:"slot"`
	MartialArt string `json:"martialArt"`
	Status     Status `json:"status"`
	ReadyAt    int64  `json:"readyAt,omitempty"` // cooling only: server Unix ms when it is ready again
	Estimated  bool   `json:"estimated"`         // off-hand, HUD hidden, or the member offline
}

// CastView is one entry of the recent-casts feed.
type CastView struct {
	ID         string `json:"id"` // the member
	MartialArt string `json:"martialArt"`
	At         int64  `json:"at"` // server Unix ms
}
