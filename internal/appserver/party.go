package appserver

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"sync"
	"time"
)

// Watching together: a party is one film (or episode, or YouTube video) that several people watch
// at once, in step -- in VR, in a browser, in the apps. They all play the SAME stream (made once,
// 2D -> 3D included: each device draws its own 3D from it), and follow one clock: playing or
// paused, and where. Anyone can play, pause or seek, and everyone follows; while anyone is still
// loading (a seek past what's made starts one new stream for all), everyone waits for them.
//
//	GET    /api/party              the parties going (to join one)
//	POST   /api/party              start one: {client, item, src, stream?, posMs, playing} (a 3DS sends no stream)
//	GET    /api/party/{id}?client= its state now (members poll this about once a second)
//	POST   /api/party/{id}         a change: {client, playing?, posMs?, stream?, item?, src?, waiting?}
//	DELETE /api/party/{id}?client= leave (the stream stops when the last one leaves)

type partyMember struct {
	Seen      time.Time
	Waiting   bool      // loading: everyone holds until it's ready
	WaitSince time.Time // (a wait this old is not held for: a device that never says it's ready can't stop everyone)
}

const partyMaxWait = 15 * time.Second

type party struct {
	ID      string
	Item    json.RawMessage // {id, name, layout, dur}: as the players open it
	Src     string          // 2d, conv, fsbs ... (the stream's kind)
	Stream  json.RawMessage // the shared stream, as /api/play gave it
	Playing bool
	PosMs   int64     // where it was at At (ms into the video)
	At      time.Time // when
	Ver     int64     // changes each time anything does
	Created time.Time
	members map[string]*partyMember
}

type partyView struct {
	ID      string          `json:"id"`
	Item    json.RawMessage `json:"item"`
	Src     string          `json:"src"`
	Stream  json.RawMessage `json:"stream"`
	Playing bool            `json:"playing"`
	Held    bool            `json:"held"`  // someone is loading: everyone waits
	PosMs   int64           `json:"posMs"` // where it is now
	Now     int64           `json:"now"`   // the server's clock (ms), to judge the trip
	Ver     int64           `json:"ver"`
	Members int             `json:"members"`
	Joined  bool            `json:"joined,omitempty"` // a start that joined the party already watching it
}

var parties = struct {
	sync.Mutex
	m map[string]*party
}{m: map[string]*party{}}

const partyGone = 30 * time.Second // a member not heard from this long has left

func (p *party) held() bool {
	for _, m := range p.members {
		if m.Waiting {
			return true
		}
	}
	return false
}

// expireWaits: a member loading for too long no longer holds everyone (the clock carries on from
// where it was held, not jumping ahead)
func (p *party) expireWaits(now time.Time) {
	for _, m := range p.members {
		if m.Waiting && now.Sub(m.WaitSince) > partyMaxWait {
			p.settle(now)
			m.Waiting = false
			p.At = now
			p.Ver++
		}
	}
}

// pos: where it is now (the clock runs only while playing and nobody is loading)
func (p *party) pos(now time.Time) int64 {
	if !p.Playing || p.held() {
		return p.PosMs
	}
	return p.PosMs + now.Sub(p.At).Milliseconds()
}

// settle: the clock fixed at now (before anything that changes how it runs)
func (p *party) settle(now time.Time) { p.PosMs, p.At = p.pos(now), now }

func (p *party) view(now time.Time) partyView {
	return partyView{ID: p.ID, Item: p.Item, Src: p.Src, Stream: p.Stream, Playing: p.Playing, Held: p.held(),
		PosMs: p.pos(now), Now: now.UnixMilli(), Ver: p.Ver, Members: len(p.members)}
}

// prune (locked): members gone quiet leave; a party with nobody left ends (its stream with it)
func (s *Server) prunePartiesLocked(now time.Time) {
	for id, p := range parties.m {
		p.expireWaits(now)
		for c, m := range p.members {
			if now.Sub(m.Seen) > partyGone {
				p.settle(now)
				delete(p.members, c)
				p.Ver++
			}
		}
		if len(p.members) == 0 {
			delete(parties.m, id)
			if sid := streamID(p.Stream); sid != "" {
				s.Streams.Stop(sid)
			}
		}
	}
}

func itemID(raw json.RawMessage) string { return streamID(raw) } // (both have an "id")

func streamID(raw json.RawMessage) string {
	var st struct {
		ID string `json:"id"`
	}
	json.Unmarshal(raw, &st)
	return st.ID
}

// PartyStream: whether a stream is a party's (so one member's stop doesn't end it for the others)
func partyStreamMembers(sid string) int {
	parties.Lock()
	defer parties.Unlock()
	for _, p := range parties.m {
		if streamID(p.Stream) == sid {
			return len(p.members)
		}
	}
	return 0
}

// PartyInfo: a party as the 3DS lists it (Big Top > Watching together)
type PartyInfo struct {
	ID      string
	Item    string // the library item
	Members int
}

// Parties: the parties going, by code
func Parties() []PartyInfo {
	now := time.Now()
	parties.Lock()
	defer parties.Unlock()
	out := []PartyInfo{}
	for _, p := range parties.m {
		n := 0
		for _, m := range p.members {
			if now.Sub(m.Seen) <= partyGone {
				n++
			}
		}
		if n > 0 {
			out = append(out, PartyInfo{ID: p.ID, Item: itemID(p.Item), Members: n})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (s *Server) partyRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/party", s.partyList)
	m.HandleFunc("POST /api/party", s.partyStart)
	m.HandleFunc("GET /api/party/{id}", s.partyGet)
	m.HandleFunc("POST /api/party/{id}", s.partySet)
	m.HandleFunc("DELETE /api/party/{id}", s.partyLeave)
}

func (s *Server) partyList(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	parties.Lock()
	s.prunePartiesLocked(now)
	out := []partyView{}
	for _, p := range parties.m {
		out = append(out, p.view(now))
	}
	parties.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	writeJSON(w, map[string]any{"parties": out})
}

type partyReq struct {
	Client  string          `json:"client"`
	Item    json.RawMessage `json:"item"`
	Src     *string         `json:"src"`
	Stream  json.RawMessage `json:"stream"`
	PosMs   *int64          `json:"posMs"`
	Playing *bool           `json:"playing"`
	Waiting *bool           `json:"waiting"`
}

func (s *Server) partyStart(w http.ResponseWriter, r *http.Request) {
	var q partyReq
	// (no stream: a 3DS started it -- it plays its own 3DS stream; the first browser or headset to join
	// makes the shared one and passes it on, as after a seek past what's made)
	if err := readJSON(r, &q); err != nil || q.Client == "" || len(q.Item) == 0 {
		fail(w, http.StatusBadRequest, errors.New("a party needs a client and an item"))
		return
	}
	now := time.Now()
	p := &party{ID: partyCode(), Item: q.Item, Stream: q.Stream, At: now, Created: now, Ver: 1,
		members: map[string]*partyMember{q.Client: {Seen: now}}}
	if q.Src != nil {
		p.Src = *q.Src
	}
	if q.PosMs != nil {
		p.PosMs = *q.PosMs
	}
	if q.Playing != nil {
		p.Playing = *q.Playing
	}
	parties.Lock()
	// one party per person: starting a new one leaves the old
	for _, o := range parties.m {
		delete(o.members, q.Client)
	}
	s.prunePartiesLocked(now)
	// the same title is being watched together already: join that one (its stream, its place) --
	// two people pressing Together on the same film end up together, and this one's own stream stops
	if id := itemID(q.Item); id != "" {
		for _, o := range parties.m {
			if itemID(o.Item) != id {
				continue
			}
			o.members[q.Client] = &partyMember{Seen: now} // (it says itself when it's loading)
			o.Ver++
			v := o.view(now)
			v.Joined = true
			parties.Unlock()
			if sid := streamID(q.Stream); sid != "" && sid != streamID(o.Stream) {
				s.Streams.Stop(sid)
			}
			writeJSON(w, v)
			return
		}
	}
	for parties.m[p.ID] != nil {
		p.ID = partyCode()
	}
	parties.m[p.ID] = p
	v := p.view(now)
	parties.Unlock()
	writeJSON(w, v)
}

// partyCode: four letters, easy to say ("join BKQM")
func partyCode() string {
	const abc = "BCDFGHJKLMNPQRSTVWXZ"
	b := make([]byte, 4)
	rand.Read(b)
	for i := range b {
		b[i] = abc[int(b[i])%len(abc)]
	}
	return string(b)
}

func (s *Server) partyGet(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	c := r.URL.Query().Get("client")
	parties.Lock()
	s.prunePartiesLocked(now)
	p := parties.m[r.PathValue("id")]
	if p == nil {
		parties.Unlock()
		fail(w, http.StatusNotFound, errors.New("that party has ended"))
		return
	}
	if c != "" {
		if m := p.members[c]; m != nil {
			m.Seen = now
		} else { // joining
			p.members[c] = &partyMember{Seen: now}
			p.Ver++
		}
	}
	v := p.view(now)
	parties.Unlock()
	if st := s.Streams.Get(streamID(v.Stream)); st != nil {
		st.Touch() // kept while the party is on, paused or not
	}
	writeJSON(w, v)
}

func (s *Server) partySet(w http.ResponseWriter, r *http.Request) {
	var q partyReq
	if err := readJSON(r, &q); err != nil || q.Client == "" {
		fail(w, http.StatusBadRequest, errors.New("bad request"))
		return
	}
	now := time.Now()
	parties.Lock()
	p := parties.m[r.PathValue("id")]
	if p == nil {
		parties.Unlock()
		fail(w, http.StatusNotFound, errors.New("that party has ended"))
		return
	}
	m := p.members[q.Client]
	if m == nil {
		m = &partyMember{}
		p.members[q.Client] = m
	}
	m.Seen = now
	p.settle(now)
	var old string
	if len(q.Stream) > 0 {
		if sid := streamID(p.Stream); sid != streamID(q.Stream) {
			old = sid
		}
		p.Stream = q.Stream
	}
	if len(q.Item) > 0 {
		p.Item = q.Item
	}
	if q.Src != nil {
		p.Src = *q.Src
	}
	if q.PosMs != nil {
		p.PosMs = *q.PosMs
	}
	if q.Playing != nil {
		p.Playing = *q.Playing
	}
	if q.Waiting != nil && m.Waiting != *q.Waiting {
		m.Waiting = *q.Waiting
		if m.Waiting {
			m.WaitSince = now
		}
	}
	p.Ver++
	v := p.view(now)
	parties.Unlock()
	if old != "" { // the stream this one replaced (a seek, another title)
		s.Streams.Stop(old)
	}
	writeJSON(w, v)
}

func (s *Server) partyLeave(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	parties.Lock()
	if p := parties.m[r.PathValue("id")]; p != nil {
		p.settle(now)
		delete(p.members, r.URL.Query().Get("client"))
		p.Ver++
	}
	s.prunePartiesLocked(now)
	parties.Unlock()
	writeJSON(w, map[string]bool{"ok": true})
}
