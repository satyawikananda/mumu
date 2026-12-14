#!/usr/bin/env python3
"""Stage a built libmpv runtime for the Linux app.

The builder installs libmpv, FFmpeg, libplacebo, libass and the font stack into
one prefix, with symbol links for every SONAME. This script resolves those
links into one flat directory of regular files named after their SONAME, proves
each library searches its own directory and does not need a newer glibc than
the declared baseline, and writes the runtime.json manifest the app and the
release verifier read.

Run on Linux with readelf, as packaging/linux/build-lgpl-runtime.sh does inside
its build container. It is not a user requirement.
"""

import argparse
import hashlib
import json
import os
import re
import shutil
import subprocess

NAME_RE = re.compile(r"^[A-Za-z0-9][A-Za-z0-9+._-]*\.so(\.[0-9]+)*$")
SONAME_RE = re.compile(r"\(SONAME\)[^\[]*\[(.*?)\]")
RUNPATH_RE = re.compile(r"\((?:RUNPATH|RPATH)\)[^\[]*\[(.*?)\]")
VERSION_RE = re.compile(r"Name: (GLIBC|GLIBCXX|CXXABI)_([0-9][0-9.]*)")


def fail(message):
    raise SystemExit("stage-runtime: " + message)


def readelf(*args):
    result = subprocess.run(
        ["readelf", *args], capture_output=True, text=True, check=False
    )
    if result.returncode != 0:
        fail("readelf %s failed: %s" % (" ".join(args), result.stderr.strip()))
    return result.stdout


def soname(path):
    match = SONAME_RE.search(readelf("-d", path))
    return match.group(1) if match else ""


def runpaths(path):
    return RUNPATH_RE.findall(readelf("-d", path))


def versions(path):
    found = {}
    for namespace, version in VERSION_RE.findall(readelf("--version-info", path)):
        current = found.get(namespace)
        if current is None or compare(version, current) > 0:
            found[namespace] = version
    return found


def ensure_origin(path, name):
    """Make a library search its own directory, patching only when needed."""
    if any("$ORIGIN" in entry for entry in runpaths(path)):
        return
    if shutil.which("patchelf") is None:
        fail(
            "%s has no $ORIGIN runpath, and patchelf is not installed to set one"
            % name
        )
    result = subprocess.run(
        ["patchelf", "--set-rpath", "$ORIGIN", path],
        capture_output=True,
        text=True,
        check=False,
    )
    if result.returncode != 0:
        fail("patchelf could not set $ORIGIN on %s: %s" % (name, result.stderr.strip()))
    if not any("$ORIGIN" in entry for entry in runpaths(path)):
        fail("patchelf did not set $ORIGIN on " + name)


def compare(left, right):
    a = [int(part) for part in left.split(".") if part.isdigit()]
    b = [int(part) for part in right.split(".") if part.isdigit()]
    for index in range(max(len(a), len(b))):
        x = a[index] if index < len(a) else 0
        y = b[index] if index < len(b) else 0
        if x != y:
            return 1 if x > y else -1
    return 0


def sha256(path):
    digest = hashlib.sha256()
    with open(path, "rb") as source:
        for block in iter(lambda: source.read(1024 * 1024), b""):
            digest.update(block)
    return digest.hexdigest()


def resolved(libdir):
    """Return SONAME -> regular source path, resolving every symlink."""
    libraries = {}
    for entry in sorted(os.listdir(libdir)):
        if not NAME_RE.match(entry):
            continue
        path = os.path.join(libdir, entry)
        if not os.path.isfile(path):
            continue
        real = os.path.realpath(path)
        name = soname(real) or entry
        if not NAME_RE.match(name):
            fail("%s has SONAME %r, which is not a library name" % (entry, name))
        previous = libraries.get(name)
        if previous is not None and previous != real:
            fail("%s and %s both claim SONAME %s" % (previous, real, name))
        libraries[name] = real
    if not libraries:
        fail("no shared libraries in " + libdir)
    return libraries


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--libdir", required=True, help="installed library directory")
    parser.add_argument("--out", required=True, help="flat runtime output directory")
    parser.add_argument("--include", default="", help="mpv headers to copy")
    parser.add_argument("--include-out", default="", help="header output directory")
    parser.add_argument("--baseline", required=True, help="declared glibc baseline")
    parser.add_argument("--image", default="", help="builder image reference")
    parser.add_argument("--digest", default="", help="builder image digest")
    parser.add_argument("--gcc", default="", help="compiler version")
    parser.add_argument("--meson", default="", help="meson version")
    parser.add_argument("--cmake", default="", help="cmake version")
    parser.add_argument("--source-manifest", default="", help="source pins file")
    args = parser.parse_args()

    libraries = resolved(args.libdir)

    os.makedirs(args.out, exist_ok=True)
    for entry in os.listdir(args.out):
        if NAME_RE.match(entry):
            os.remove(os.path.join(args.out, entry))

    files = []
    widest = {"GLIBC": "", "GLIBCXX": "", "CXXABI": ""}
    for name in sorted(libraries):
        source = libraries[name]
        target = os.path.join(args.out, name)
        shutil.copyfile(source, target)
        os.chmod(target, 0o644)
        # Patch the copy, so runtime.json hashes the file that ships.
        ensure_origin(target, name)

        required = versions(target)
        for namespace, version in required.items():
            if namespace in widest and compare(version, widest[namespace]) > 0:
                widest[namespace] = version
        baseline = args.baseline
        glibc = required.get("GLIBC")
        if glibc and compare(glibc, baseline) > 0:
            fail("%s needs GLIBC_%s, baseline is %s" % (name, glibc, baseline))

        files.append(
            {
                "name": name,
                "bytes": os.path.getsize(target),
                "sha256": sha256(target),
            }
        )

    features = {
        "tls": "openssl",
        "subtitles": "fontconfig",
        "audio": "alsa,pulse",
        "video": "software",
        "gpl": False,
        "glibc": args.baseline,
    }
    for namespace, key in (("GLIBCXX", "glibcxx"), ("CXXABI", "cxxabi")):
        if widest[namespace]:
            features[key] = widest[namespace]

    document = {
        "schema": 1,
        "target": "linux/amd64",
        "features": features,
        "builder": {
            "image": args.image,
            "digest": args.digest,
        },
        "toolchain": {
            "gcc": args.gcc,
            "meson": args.meson,
            "cmake": args.cmake,
        },
        "files": files,
    }
    if args.source_manifest:
        document["source_manifest"] = os.path.basename(args.source_manifest)

    with open(os.path.join(args.out, "runtime.json"), "w", encoding="utf-8") as output:
        json.dump(document, output, indent=2)
        output.write("\n")

    if args.include:
        if not args.include_out:
            fail("--include needs --include-out")
        target = os.path.join(args.include_out, "mpv")
        shutil.rmtree(target, ignore_errors=True)
        shutil.copytree(os.path.join(args.include, "mpv"), target)

    print(
        "staged %d libraries, %d bytes, glibc baseline %s"
        % (len(files), sum(item["bytes"] for item in files), args.baseline)
    )


if __name__ == "__main__":
    try:
        main()
    except OSError as error:
        fail(str(error))
