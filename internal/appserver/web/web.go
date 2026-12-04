// Package web holds the player page.
package web

import "embed"

//go:embed index.html browse.js player.js hls.min.js
var FS embed.FS
