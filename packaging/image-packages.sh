#!/bin/sh
# Prints the Debian packages listed in the image's mkosi configs (all
# profiles), one per line, without the locally built ones.
cd "$(dirname "$0")/../image"
awk '
	/^\[/ { inpk = 0 }
	/^Packages=/ { inpk = 1; sub(/^Packages=/, ""); }
	inpk && /^[A-Za-z]+=/ && !/^Packages=/ { inpk = 0 }
	inpk { n = split($0, a, /[ \t]+/); for (i = 1; i <= n; i++) if (a[i] != "") print a[i] }
' mkosi.conf mkosi.conf.d/*.conf | grep -v -E '^(ckiiya-|opensips)' | sort -u
