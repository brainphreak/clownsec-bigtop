package server

import (
	"fmt"

	"github.com/brainphreak/clownsec-bigtop/internal/appserver"
)

// partyLib: Watching together on the 3DS -- the parties going (started in the apps, the browser or
// VR, or on a 3DS), each its video with the party's code: the 3DS plays its own stream of it and
// follows the party's clock (/app/api/party/{code}).
const partyLib = "party"

func (s *Server) partyEntries(client string) []Entry {
	s.Store.RLock()
	defer s.Store.RUnlock()
	return s.partyEntriesLocked(client)
}

// partyEntriesLocked: (the store read-locked)
func (s *Server) partyEntriesLocked(client string) []Entry {
	list := []Entry{}
	for _, p := range appserver.Parties() {
		it := s.Store.DB.Items[p.Item]
		if it == nil || it.Missing != 0 {
			continue
		}
		e := s.itemEntry(it, client, false)
		e.Party = p.ID
		who := "1 watching"
		if p.Members != 1 {
			who = fmt.Sprintf("%d watching", p.Members)
		}
		head := fmt.Sprintf("Watching together (code %s, %s). Joining plays it in step with them: "+
			"a pause or a seek by anyone is everyone's.", p.ID, who)
		if e.Summary != "" {
			head += " " + e.Summary
		}
		e.Summary = head
		list = append(list, e)
	}
	return list
}
