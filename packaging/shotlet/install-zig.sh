#!/usr/bin/env bash
set -euo pipefail
# The helper keeps libc++ static and targets glibc 2.28, independently of the
# native build host. Use the same verified toolchain on both Linux architectures.
case "$(uname -m)" in
    x86_64) arch=x86_64; digest=02aa270f183da276e5b5920b1dac44a63f1a49e55050ebde3aecc9eb82f93239 ;;
    aarch64) arch=aarch64; digest=958ed7d1e00d0ea76590d27666efbf7a932281b3d7ba0c6b01b0ff26498f667f ;;
    *) echo 'Shotlet requires an amd64 or arm64 Linux builder' >&2; exit 1 ;;
esac
destination=${1:?Pass a toolchain cache directory}
mkdir -p "$destination"
destination=$(cd "$destination" && pwd)
name="zig-${arch}-linux-0.15.2"
archive="$destination/${name}.tar.xz"
# ziglang.org asks automated downloads to use the community mirrors and can be
# very slow from CI. The pinned SHA-256 makes any mirror's copy trustworthy.
sources=(
    "https://pkg.hexops.org/zig/${name}.tar.xz?source=goim-ci"
    "https://zig.linus.dev/zig/${name}.tar.xz?source=goim-ci"
    "https://pkg.earth/zig/${name}.tar.xz?source=goim-ci"
    "https://fs.liujiacai.net/zigbuilds/${name}.tar.xz?source=goim-ci"
    "https://ziglang.org/download/0.15.2/${name}.tar.xz"
)
verified=false
for url in "${sources[@]}"; do
    # Abandon a mirror that stalls below 1 MB/s for 20 seconds.
    if curl --fail --location --silent --show-error --connect-timeout 10 --speed-limit 1048576 --speed-time 20 \
        "$url" -o "$archive" && echo "$digest  $archive" | sha256sum --check --status -; then
        verified=true
        echo "Downloaded $name from ${url%%\?*}" >&2
        break
    fi
    echo "Zig download failed or did not match the pinned digest: ${url%%\?*}" >&2
done
$verified || { echo "No source provided the pinned $name archive" >&2; exit 1; }
tar -xf "$destination/${name}.tar.xz" -C "$destination"
if [[ -n ${GITHUB_PATH:-} ]]; then
    echo "$destination/$name" >> "$GITHUB_PATH"
fi
printf '%s\n' "$destination/$name"
