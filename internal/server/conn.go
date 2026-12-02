package server

import (
	"context"
	"net"
	"net/http"
)

type connKey struct{}

// WithConn (http.Server.ConnContext) keeps each request's connection where a handler can reach it.
func WithConn(ctx context.Context, c net.Conn) context.Context {
	return context.WithValue(ctx, connKey{}, c)
}

// smallSendBuffer: a Game mode stream's connection holds little unsent. Windows otherwise takes
// whatever FFmpeg writes and queues it while the 3DS's Wi-Fi drains it -- fine for a film, but in
// a live game every queued picture is stale (measured: ~0.3 s from the screen to Big Top's output,
// ~1 s to the 3DS). With a small buffer FFmpeg waits instead, and the screen grabber's next
// picture is the screen as it is then.
func smallSendBuffer(r *http.Request) {
	if c, ok := r.Context().Value(connKey{}).(*net.TCPConn); ok {
		c.SetWriteBuffer(32 << 10)
	}
}
