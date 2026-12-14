#!/bin/sh
# Publishes what ./build.sh made in dist/ as the GitHub release v<version>: every file, including
# the fixed-name downloads (ClownsecBigTop-windows.zip, clownsec-bigtop-macos-arm64.zip,
# clownsec-bigtop-macos-intel.zip, clownsec-bigtop-x86_64.AppImage) and SHA256SUMS.txt.
#   ./release.sh notes.md
# A draft first, the files uploaded one at a time (one upload of the whole folder can stall for
# many minutes), then published as the latest release -- so nobody is offered a release whose
# files aren't all there yet.
set -e
cd "$(dirname "$0")"
NOTES="$1"
[ -f "$NOTES" ] || { echo "usage: ./release.sh NOTES.md"; exit 1; }
V=$(ls dist/ClownsecBigTop-*.exe 2>/dev/null | sed -n 's/.*ClownsecBigTop-\([0-9]\{6\}\.[0-9]\{4\}\)\.exe$/\1/p' | head -1)
[ -n "$V" ] || { echo "no build in dist/ -- run ./build.sh first"; exit 1; }
for f in ClownsecBigTop-windows.zip clownsec-bigtop-macos-arm64.zip clownsec-bigtop-macos-intel.zip \
    clownsec-bigtop-x86_64.AppImage SHA256SUMS.txt "clownsec-bigtop-$V-x86_64.AppImage"; do
    [ -s "dist/$f" ] || { echo "dist/$f is missing"; exit 1; }
done
(cd dist && shasum -a 256 -c SHA256SUMS.txt >/dev/null) || { echo "dist/ doesn't match SHA256SUMS.txt"; exit 1; }
[ -z "$(git status --porcelain --untracked-files=no)" ] || { echo "commit first (the release points at HEAD)"; exit 1; }
git merge-base --is-ancestor HEAD origin/main 2>/dev/null || { echo "push HEAD to origin/main first"; exit 1; }

gh release create "v$V" --draft --title "Big Top $V" --target "$(git rev-parse HEAD)" -F "$NOTES"
for f in dist/*; do
    echo "uploading $(basename "$f")"
    gh release upload "v$V" "$f" --clobber
done
gh release edit "v$V" --draft=false --latest
echo "released $V: https://github.com/brainphreak/clownsec-bigtop/releases/tag/v$V"
