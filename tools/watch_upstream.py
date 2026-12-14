#!/usr/bin/env python3
"""Checks FFmpeg, rtpengine and OpenSIPS for new releases in the series
Ckiiya SBC uses, and updates packaging/versions.env (with checksums) and
packaging/opensips.lock. Prints one line per change. Used by the
"Watch upstream" workflow; safe to run by hand."""
import hashlib, json, os, re, sys, urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
ENV = ROOT / "packaging/versions.env"
OSLOCK = ROOT / "packaging/opensips.lock"
TOKEN = os.environ.get("GITHUB_TOKEN", "")


def get(url, accept=None):
    req = urllib.request.Request(url, headers={"User-Agent": "ckiiya-sbc-watch"})
    if TOKEN and "api.github.com" in url:
        req.add_header("Authorization", "Bearer " + TOKEN)
    if accept:
        req.add_header("Accept", accept)
    with urllib.request.urlopen(req, timeout=120) as r:
        return r.read()


def sha256_of(url):
    h = hashlib.sha256()
    req = urllib.request.Request(url, headers={"User-Agent": "ckiiya-sbc-watch"})
    with urllib.request.urlopen(req, timeout=600) as r:
        for chunk in iter(lambda: r.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def tags(repo):
    out, page = [], 1
    while page < 30:
        batch = json.loads(get(f"https://api.github.com/repos/{repo}/tags?per_page=100&page={page}"))
        if not batch:
            break
        out += [t["name"] for t in batch]
        page += 1
    return out


def vkey(v):
    return [int(x) for x in re.findall(r"\d+", v)]


def latest_in_series(candidates, current, prefix, depth):
    """Newest tag sharing the first `depth` numbers with current."""
    cur = vkey(current)
    best = current
    for t in candidates:
        if not re.fullmatch(prefix + r"\d+(\.\d+)+", t):
            continue
        k = vkey(t)
        if k[:depth] == cur[:depth] and k > vkey(best):
            best = t
    return best


def main():
    env = dict(l.split("=", 1) for l in ENV.read_text().splitlines() if "=" in l and not l.startswith("#"))
    text = ENV.read_text()
    changes = []

    def setvar(name, value):
        nonlocal text
        text = re.sub(rf"^{name}=.*$", f"{name}={value}", text, flags=re.M)

    # FFmpeg: same major.minor (e.g. 7.1.x); a new major needs a person.
    ff = env["FFMPEG_VERSION"]
    ff_tags = [t[1:] for t in tags("FFmpeg/FFmpeg") if t.startswith("n")]
    new = latest_in_series(ff_tags, ff, "", 2)
    if new != ff or not env.get("FFMPEG_SHA256"):
        setvar("FFMPEG_VERSION", new)
        setvar("FFMPEG_SHA256", sha256_of(f"https://ffmpeg.org/releases/ffmpeg-{new}.tar.xz"))
        if new != ff:
            changes.append(f"FFmpeg {ff} -> {new}")
    newer_major = [t for t in ff_tags if re.fullmatch(r"\d+\.\d+(\.\d+)?", t) and vkey(t)[:2] > vkey(ff)[:2]]
    if newer_major:
        print(f"note: FFmpeg {max(newer_major, key=vkey)} exists (new series; update by hand after testing)", file=sys.stderr)

    # rtpengine: same mrX.Y series.
    rt = env["RTPENGINE_VERSION"]
    new = latest_in_series(tags("sipwise/rtpengine"), rt, "mr", 2)
    if new != rt or not env.get("RTPENGINE_SHA256"):
        setvar("RTPENGINE_VERSION", new)
        setvar("RTPENGINE_SHA256", sha256_of(f"https://github.com/sipwise/rtpengine/archive/refs/tags/{new}.tar.gz"))
        if new != rt:
            changes.append(f"rtpengine {rt} -> {new}")

    # OpenSIPS: newest package in the series repository.
    series = env["OPENSIPS_SERIES"]
    idx = get(f"https://apt.opensips.org/dists/bookworm/{series}-releases/binary-amd64/Packages").decode()
    versions = re.findall(r"^Package: opensips\nVersion: (\S+)", idx, flags=re.M)
    if not versions:
        versions = [m.group(1) for m in re.finditer(r"Package: opensips\n(?:.*\n)*?Version: (\S+)", idx)]
    if versions:
        newest = max(versions, key=vkey)
        old = OSLOCK.read_text().strip() if OSLOCK.exists() else ""
        if newest != old:
            OSLOCK.write_text(newest + "\n")
            changes.append(f"OpenSIPS {old or '(none)'} -> {newest}")

    ENV.write_text(text)
    for c in changes:
        print(c)


if __name__ == "__main__":
    main()
