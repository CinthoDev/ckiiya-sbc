#!/bin/sh
# mkdeb.sh ROOT NAME VERSION OUTDIR "DEPENDS" "DESCRIPTION"
# Builds a binary .deb from a staged file tree. Files in ROOT/DEBIAN
# (postinst, conffiles, ...) are kept.
set -eu
root=$1 name=$2 version=$3 outdir=$4 depends=$5 desc=$6
mkdir -p "$root/DEBIAN" "$outdir"
size=$(du -sk --exclude=DEBIAN "$root" | cut -f1)
{
	echo "Package: $name"
	echo "Version: $version"
	echo "Architecture: amd64"
	echo "Maintainer: Ckiiya SBC <noreply@ckiiya.invalid>"
	echo "Installed-Size: $size"
	[ -n "$depends" ] && echo "Depends: $depends"
	echo "Section: net"
	echo "Priority: optional"
	echo "Homepage: https://github.com/CinthoDev/ckiiya-sbc"
	printf "Description: %b\n" "$desc"
} > "$root/DEBIAN/control"
dpkg-deb --root-owner-group -Zxz -b "$root" "$outdir/${name}_${version}_amd64.deb"
