// Package discovery lets a 3DS find Big Top without typing an address: the console broadcasts
// "CLOWNSEC-BIGTOP?" on the network's UDP port 32501 and every Big Top answers with a line of
// JSON saying who it is and which port its HTTP side is on.
package discovery

import (
	"encoding/json"
	"log"
	"net"
	"strings"
)

const Question = "CLOWNSEC-BIGTOP?"

type Answer struct {
	Service string `json:"service"` // "clownsec-bigtop"
	Name    string `json:"name"`
	ID      string `json:"id"`
	Port    int    `json:"port"`
	Version string `json:"version"`
}

// InputPrefix starts a mirroring input packet (the 3DS's circle pad and buttons as a mouse):
// "BTIN <token> <dx> <dy> <buttons> <wheel>" -- handed to Serve's input func as it came.
const InputPrefix = "BTIN "

// KeyPrefix starts a mirroring keyboard packet (text the 3DS keyboard typed, or one key):
// "BTKEY <token> <seq> T <text>" / "BTKEY <token> <seq> K <key>" -- also handed to input.
const KeyPrefix = "BTKEY "

// PadPrefix starts a mirroring controller packet (the 3DS as an Xbox 360 controller): also input.
const PadPrefix = "BTPAD "

// Serve answers discovery questions until the socket fails. who is called per question so a
// renamed server answers with its new name; input (may be nil) gets mirroring input packets and
// may answer one (the pointer's place).
func Serve(port int, who func() Answer, input func(msg string, from *net.UDPAddr) string) error {
	pc, err := net.ListenUDP("udp4", &net.UDPAddr{Port: port})
	if err != nil {
		return err
	}
	defer pc.Close()
	buf := make([]byte, 2048)
	for {
		n, from, err := pc.ReadFromUDP(buf)
		if err != nil {
			return err
		}
		if input != nil && (strings.HasPrefix(string(buf[:n]), InputPrefix) || strings.HasPrefix(string(buf[:n]), KeyPrefix) ||
			strings.HasPrefix(string(buf[:n]), PadPrefix) || strings.HasPrefix(string(buf[:n]), "BTTIME ")) {
			if ans := input(string(buf[:n]), from); ans != "" {
				pc.WriteToUDP([]byte(ans), from)
			}
			continue
		}
		if !strings.HasPrefix(string(buf[:n]), Question) {
			continue
		}
		b, _ := json.Marshal(who())
		if _, err := pc.WriteToUDP(b, from); err != nil {
			log.Printf("discovery: answer to %v: %v", from, err)
		}
	}
}
