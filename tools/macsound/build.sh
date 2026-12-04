#!/bin/sh
# Builds bigtop-sound (both Mac processors) into internal/server/macsound, where Big Top embeds it.
set -e
cd "$(dirname "$0")"
T=$(mktemp -d)
swiftc -O -target arm64-apple-macos13 main.swift -o "$T/a"
swiftc -O -target x86_64-apple-macos13 main.swift -o "$T/x"
lipo -create "$T/a" "$T/x" -output ../../internal/server/macsound/bigtop-sound
rm -rf "$T"
