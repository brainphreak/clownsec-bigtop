// Package web holds the player page.
package web

import "embed"

//go:embed index.html browse.js player.js vr.js vrlib.js party.js glasses.js hls.min.js
var FS embed.FS
