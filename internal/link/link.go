// Package link is the client's connection to the guild's server: hello, the member's state on change and as a
// heartbeat, the commander view's roster, pings, and reconnecting forever. It never blocks detection: the newest
// state wins.
package link

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"math/rand/v2"
	"sort"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/ygibiteo/zzz/internal/track"
	"github.com/ygibiteo/zzz/protocol"
)

const (
	dialTimeout  = 10 * time.Second
	helloWait    = 5 * time.Second // for the welcome after hello
	writeTimeout = 5 * time.Second
	// A ping every 10 s, answered within 5 s, finds a dead connection (a sleeping PC, a dropped Wi-Fi) that TCP
	// alone would take minutes to notice.
	pingEvery = 10 * time.Second
	pongWait  = 5 * time.Second
	// The state goes out every 5 s even unchanged: the server marks a member offline after 20 s of silence.
	heartbeat  = 5 * time.Second
	minSendGap = 500 * time.Millisecond // at most 2 states a second; the newest wins
	tickEvery  = 100 * time.Millisecond // how often the session looks for a newer state to send
	fullRetry  = 30 * time.Second       // after the server said it is full
)

// Config is what the member set. A link with no URL, name or UID waits.
type Config struct {
	URL      string // as typed; see Address
	Password string
	Name     string
	Squad    int
	UID      string
	App      string // zzz's version
}

// Status says how the connection is doing, in words for the chip and the settings page.
type Status struct {
	Online  bool
	Text    string // "online", "connecting", "offline, retrying", or why the server refused
	Refused bool   // the server refused this config: nothing is retried until it changes
	Since   time.Time
}

// Roster is what the commander view shows: every member and the last casts, on the server's clock.
type Roster struct {
	Members  []protocol.MemberView // sorted by name
	Casts    []protocol.CastView   // oldest first
	Offset   time.Duration         // server clock minus this PC's
	You      string                // this member's id
	Received bool                  // a roster has arrived since watching started
}

// Link runs in its own goroutines; its methods are safe to call from any goroutine.
type Link struct {
	mu  sync.Mutex // guards every field below but wake
	cfg Config
	// cfgGen counts config changes: a session started under an older count closes and reconnects with the new one.
	cfgGen  int
	view    track.View
	viewSet bool // false until the first view: nothing is sent before it
	watch   bool
	status  Status
	members map[string]protocol.MemberView // by member id
	casts   []protocol.CastView
	offset  time.Duration
	you     string
	gotRost bool
	// wake nudges the running session or wait; it holds one nudge, so nudges never block and pile up into one.
	wake chan struct{}
}

// New makes a link; Run starts it.
func New() *Link {
	return &Link{wake: make(chan struct{}, 1), members: map[string]protocol.MemberView{},
		status: Status{Text: "connecting", Since: time.Now()}}
}

// SetConfig changes the settings; a change reconnects.
func (l *Link) SetConfig(c Config) {
	l.mu.Lock()
	if c != l.cfg {
		l.cfg, l.cfgGen = c, l.cfgGen+1
	}
	l.mu.Unlock()
	l.poke()
}

// SetView gives the member's newest state. It never blocks: the session picks it up on its next tick and only the
// newest view is kept.
func (l *Link) SetView(v track.View) {
	l.mu.Lock()
	l.view, l.viewSet = v, true
	l.mu.Unlock()
}

// SetWatch switches the commander view's roster stream on or off.
func (l *Link) SetWatch(on bool) {
	l.mu.Lock()
	l.watch = on
	if !on {
		l.gotRost = false
	}
	l.mu.Unlock()
	l.poke()
}

// Status is the connection's status.
func (l *Link) Status() Status {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.status
}

// Roster is a copy of the roster.
func (l *Link) Roster() Roster {
	l.mu.Lock()
	defer l.mu.Unlock()
	r := Roster{Casts: append([]protocol.CastView(nil), l.casts...), Offset: l.offset, You: l.you, Received: l.gotRost}
	for _, m := range l.members {
		r.Members = append(r.Members, m)
	}
	sort.Slice(r.Members, func(i, j int) bool { return r.Members[i].Name < r.Members[j].Name })
	return r
}

// poke wakes the session or wait loop without blocking; one waiting nudge is enough.
func (l *Link) poke() {
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

// setStatus changes the status, and Since only when something in it changes.
func (l *Link) setStatus(online bool, text string, refused bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.status.Online != online || l.status.Text != text || l.status.Refused != refused {
		l.status = Status{Online: online, Text: text, Refused: refused, Since: time.Now()}
	}
}

// Run connects and reconnects until ctx ends: after 1, 2 and 4 s, then every 5 s ±20%, forever.
func (l *Link) Run(ctx context.Context) {
	attempt := 0
	for ctx.Err() == nil {
		l.mu.Lock()
		cfg, gen := l.cfg, l.cfgGen
		l.mu.Unlock()
		if msg := missing(cfg); msg != "" {
			l.setStatus(false, msg, false)
			l.waitChange(ctx, gen, 0)
			continue
		}
		// An address that can't be a server's comes only from a hand-edited settings.json (the page refuses it).
		// Retrying can't fix it, so it waits for new settings like a refusal, with the error shown.
		if _, err := Address(cfg.URL); err != nil {
			l.setStatus(false, err.Error(), true)
			l.waitChange(ctx, gen, 0)
			continue
		}
		connected, err := l.session(ctx, cfg, gen)
		if ctx.Err() != nil {
			return
		}
		l.mu.Lock()
		changed := l.cfgGen != gen
		l.mu.Unlock()
		if changed {
			// New settings: connect with them at once.
			attempt = 0
			continue
		}
		// The backoff starts over only after a connection the server welcomed, so a server that takes connections but
		// never welcomes them is still retried slowly.
		if connected {
			attempt = 0
		}
		wait := backoff(attempt)
		attempt++
		var ce websocket.CloseError
		switch {
		case errors.As(err, &ce) && refuses(ce.Code):
			// Retrying can't help, and retrying a wrong password would lock the guild's address out on the server.
			log.Printf("link: refused by the server: %s", ce.Reason)
			l.setStatus(false, ce.Reason, true)
			l.waitChange(ctx, gen, 0)
			continue
		case errors.As(err, &ce) && ce.Code == protocol.CloseFull:
			l.setStatus(false, "the server is full, retrying", false)
			wait = fullRetry
		case errors.As(err, &ce) && ce.Code == websocket.StatusGoingAway:
			// The server closes everyone with 1001 when it stops; it is usually back within seconds.
			l.setStatus(false, "the server is restarting", false)
			wait = time.Second
		case connected:
			log.Printf("link: disconnected: %v", err)
			l.setStatus(false, "offline, retrying", false)
		default:
			l.setStatus(false, "can't reach the server, retrying", false)
		}
		l.waitChange(ctx, gen, wait)
	}
}

// refuses lists the close codes after which the same settings would be refused again.
func refuses(code websocket.StatusCode) bool {
	switch code {
	case protocol.CloseBadPassword, protocol.CloseVersion, protocol.CloseBadHello, protocol.CloseReplaced:
		return true
	}
	return false
}

// missing says what the member still has to set before zzz can connect, or "" when nothing is missing.
func missing(c Config) string {
	switch {
	case c.URL == "":
		return "set the server address in Settings"
	case c.Name == "":
		return "set your name in Settings"
	case c.UID == "":
		return "waiting for your UID: open the game, or type it in Settings"
	}
	return ""
}

// waitChange waits for d (0: forever) or until the settings change.
func (l *Link) waitChange(ctx context.Context, gen int, d time.Duration) {
	var timeout <-chan time.Time
	if d > 0 {
		t := time.NewTimer(d)
		defer t.Stop()
		timeout = t.C
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-timeout:
			return
		case <-l.wake:
			l.mu.Lock()
			changed := l.cfgGen != gen
			l.mu.Unlock()
			if changed {
				return
			}
		}
	}
}

// backoff is the wait before the next attempt: 1, 2 and 4 s, then 5 s ±20%. The randomness spreads a guild's
// reconnects after a server restart, so 30 clients don't all knock at the same instant.
func backoff(attempt int) time.Duration {
	if attempt < 3 {
		return time.Second << attempt
	}
	return time.Duration(float64(5*time.Second) * (0.8 + 0.4*rand.Float64()))
}

// session is one connection. connected says whether the server welcomed it.
func (l *Link) session(ctx context.Context, cfg Config, gen int) (bool, error) {
	// Run has checked the address already.
	addr, err := Address(cfg.URL)
	if err != nil {
		return false, err
	}
	l.setStatus(false, "connecting", false)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	dctx, dcancel := context.WithTimeout(ctx, dialTimeout)
	conn, _, err := websocket.Dial(dctx, addr, nil)
	dcancel()
	if err != nil {
		return false, err
	}
	defer conn.CloseNow()
	conn.SetReadLimit(protocol.MaxServerMessage)

	// Reading runs in its own goroutine for the whole session: the library handles pongs and close frames only
	// while a Read is waiting, so Ping and Close need it. The loop below gets the messages through msgs.
	msgs := make(chan []byte, 64)
	readErr := make(chan error, 1)
	go func() {
		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				readErr <- err
				return
			}
			select {
			case msgs <- data:
			case <-ctx.Done():
				return
			}
		}
	}()

	hello := protocol.Hello{T: protocol.THello, V: protocol.Version, App: cfg.App, Password: cfg.Password, UID: cfg.UID, Name: cfg.Name, Squad: cfg.Squad}
	if err := write(ctx, conn, hello); err != nil {
		return false, err
	}
	select {
	case err := <-readErr:
		return false, err
	case <-time.After(helloWait):
		return false, errors.New("no welcome from the server")
	case data := <-msgs:
		var w protocol.Welcome
		if json.Unmarshal(data, &w) != nil || w.T != protocol.TWelcome {
			return false, errors.New("no welcome from the server")
		}
		l.mu.Lock()
		l.offset, l.you = time.Until(time.UnixMilli(w.ServerNow)), w.You
		l.mu.Unlock()
	}
	log.Print("link: online")
	l.setStatus(true, "online", false)

	// Each session starts from nothing, as the server may have restarted: the first state goes out at once, and
	// watch again if it is on.
	var lastView track.View
	var lastSent, lastPing time.Time
	sentOnce, watching := false, false
	// A ping waits for its pong, so it runs in a goroutine and reports here. With a ping every 10 s and 5 s to
	// answer, only one is ever in flight, and the buffer of 1 lets it finish after the session ended.
	pongs := make(chan error, 1)
	tick := time.NewTicker(tickEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			conn.Close(websocket.StatusNormalClosure, "")
			return true, ctx.Err()
		case err := <-readErr:
			return true, err
		case err := <-pongs:
			if err != nil {
				return true, err
			}
		case data := <-msgs:
			l.receive(data)
		case <-l.wake:
		case <-tick.C:
		}
		now := time.Now()
		l.mu.Lock()
		view, viewSet, watch, cfgChanged := l.view, l.viewSet, l.watch, l.cfgGen != gen
		l.mu.Unlock()
		if cfgChanged {
			conn.Close(websocket.StatusNormalClosure, "settings changed")
			return true, errors.New("settings changed")
		}
		if watch != watching {
			if err := write(ctx, conn, protocol.Watch{T: protocol.TWatch, On: watch}); err != nil {
				return true, err
			}
			watching = watch
		}
		// The newest state goes out when it says something new (at most twice a second) and every 5 s anyway.
		if viewSet && now.Sub(lastSent) >= minSendGap && (!sentOnce || view.Differs(lastView) || now.Sub(lastSent) >= heartbeat) {
			if err := write(ctx, conn, view.State(now)); err != nil {
				return true, err
			}
			lastView, lastSent, sentOnce = view, now, true
		}
		if now.Sub(lastPing) >= pingEvery {
			lastPing = now
			go func() {
				pctx, cancel := context.WithTimeout(ctx, pongWait)
				defer cancel()
				pongs <- conn.Ping(pctx)
			}()
		}
	}
}

// receive applies a roster, member, cast or left message.
func (l *Link) receive(data []byte) {
	var head struct {
		T         string `json:"t"`
		ServerNow int64  `json:"serverNow"`
	}
	if json.Unmarshal(data, &head) != nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if head.ServerNow != 0 {
		// The newest server time keeps the countdowns on the server's clock, so wrong PC clocks don't matter.
		l.offset = time.Until(time.UnixMilli(head.ServerNow))
	}
	switch head.T {
	case protocol.TRoster:
		var r protocol.Roster
		if json.Unmarshal(data, &r) != nil {
			return
		}
		l.members = map[string]protocol.MemberView{}
		for _, m := range r.Members {
			l.members[m.ID] = m
		}
		l.casts, l.gotRost = r.Casts, true
	case protocol.TMember:
		var m protocol.Member
		if json.Unmarshal(data, &m) == nil {
			l.members[m.Member.ID] = m.Member
		}
	case protocol.TCast:
		var c protocol.Cast
		if json.Unmarshal(data, &c) == nil {
			// Kept like the server's feed, by time and the newest 6, so a later roster doesn't change what's shown.
			// A cast reported late (after a reconnect) can be older than ones already here.
			l.casts = append(l.casts, c.Cast)
			sort.SliceStable(l.casts, func(i, j int) bool { return l.casts[i].At < l.casts[j].At })
			if len(l.casts) > 6 {
				l.casts = l.casts[len(l.casts)-6:]
			}
		}
	case protocol.TLeft:
		var left protocol.Left
		if json.Unmarshal(data, &left) == nil {
			delete(l.members, left.ID)
		}
	}
}

// write sends one message as a JSON text frame; a write that takes over 5 s means the connection is dead.
func write(ctx context.Context, conn *websocket.Conn, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	wctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	return conn.Write(wctx, websocket.MessageText, b)
}
