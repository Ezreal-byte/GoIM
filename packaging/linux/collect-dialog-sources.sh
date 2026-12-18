#!/usr/bin/env bash
# Usage: collect-dialog-sources.sh OUTPUT.tar.xz RUNTIME...
# Every runtime is a built lib/goim/file-dialog directory. The architectures
# share their source packages, so one archive covers all of them. apt sources
# must include deb-src for the same repositories as the builds.
set -euo pipefail
output=$(realpath -m "${1:?Pass the output archive}")
shift
(( $# > 0 )) || { echo 'Pass at least one file-dialog runtime' >&2; exit 2; }
mkdir -p "$(dirname "$output")"
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
mkdir "$work/sources"
for runtime in "$@"; do
    runtime=$(cd "$runtime" && pwd)
    arch=$(cat "$runtime/architecture")
    [[ $arch =~ ^[a-z0-9]+$ ]]
    cp "$runtime/packages.tsv" "$work/sources/packages-$arch.tsv"
    cp "$runtime"/sources/* "$runtime/README.md" "$work/sources/"
    awk -F '\t' 'NF == 4 {print $3 "=" $4}' "$runtime/packages.tsv" >> "$work/requested.txt"
done
sort -u -o "$work/requested.txt" "$work/requested.txt"
mapfile -t requested < "$work/requested.txt"
cd "$work/sources"
apt-get source --download-only "${requested[@]}"
for entry in "${requested[@]}"; do
    package=${entry%%=*} version=${entry#*=}
    test -s "${package}_${version#*:}.dsc" || { echo "Missing source package: $entry" >&2; exit 1; }
done
# The source tarballs are already compressed; a fast multithreaded pass keeps
# the archive the same size as a slow single-threaded one.
tar -cf - . | xz -T0 -6 > "$output"
(cd "$(dirname "$output")" && sha256sum "$(basename "$output")" > "$(basename "$output").sha256")
