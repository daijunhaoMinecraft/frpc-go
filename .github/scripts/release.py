"""Build one release archive or print the matrix and metadata for GitHub Actions."""

import argparse
import json
import os
from pathlib import Path
import re
import subprocess
import tarfile
import tempfile
import zipfile


TARGETS = (
    "windows-amd64", "windows-arm64", "windows-386",
    "darwin-amd64", "darwin-arm64",
    "linux-amd64", "linux-arm64", "linux-386", "linux-armv7",
    "linux-riscv64", "linux-loong64",
)
DOCS = ("LICENSE", "README.md", "README.en.md", "VERSION", "CHANGELOG.md")
NUMBER = r"(?:0|[1-9][0-9]*)"
VERSION = re.compile(rf"{NUMBER}\.{NUMBER}\.{NUMBER}(?:-(?:alpha|beta|rc)\.{NUMBER})?")


def read_version():
    version = Path("VERSION").read_text(encoding="utf-8").strip()
    if not VERSION.fullmatch(version):
        raise ValueError("VERSION must be X.Y.Z or X.Y.Z-{alpha,beta,rc}.N without a v prefix")
    return version


def release_notes(version, changelog):
    sections = re.split(r"(?m)^##[ \t]+", changelog)[1:]
    heading = re.compile(rf"\[{re.escape(version)}\](?: - \d{{4}}-\d{{2}}-\d{{2}})?")
    matches = []
    for section in sections:
        title, _, body = section.partition("\n")
        if heading.fullmatch(title.strip()):
            matches.append(body.strip())
    if len(matches) != 1 or not matches[0]:
        raise ValueError(f"CHANGELOG.md must have exactly one non-empty '## [{version}]' section")
    return matches[0] + "\n"


def archive_name(version, target):
    extension = "zip" if target.startswith("windows-") else "tar.gz"
    return f"frpc-go-v{version}-{target}.{extension}"


def prepare(version):
    notes = release_notes(version, Path("CHANGELOG.md").read_text(encoding="utf-8"))
    Path("dist").mkdir(exist_ok=True)
    Path("dist/notes.md").write_text(notes, encoding="utf-8", newline="\n")
    print(f"tag=v{version}")
    print("targets=" + json.dumps(TARGETS))
    print("archives=" + json.dumps([archive_name(version, t) for t in TARGETS]))


def package(binary, version, target):
    # Only the explicit distribution files are eligible. Never archive the
    # working tree, which can contain accounts, databases and local .env files.
    web = Path("frontend/dist")
    if not (web / "index.html").is_file() or not any((web / "assets").glob("*.js")):
        raise ValueError("Build frontend/dist before packaging")
    files = [Path(name) for name in DOCS] + sorted(p for p in web.rglob("*") if p.is_file())
    if any(p.is_symlink() or not p.is_file() for p in files):
        raise ValueError("A distribution file is missing or is a symbolic link")

    folder = f"frpc-go-v{version}-{target}"
    entries = [(binary, f"{folder}/{binary.name}")]
    entries.extend((path, f"{folder}/{path.as_posix()}") for path in files)
    output = Path("dist/packages") / archive_name(version, target)
    output.parent.mkdir(parents=True, exist_ok=True)
    if output.suffix == ".zip":
        with zipfile.ZipFile(output, "w", zipfile.ZIP_DEFLATED) as archive:
            for path, name in entries:
                archive.write(path, name)
    else:
        with tarfile.open(output, "w:gz", compresslevel=6) as archive:
            for path, name in entries:
                info = archive.gettarinfo(str(path), name)
                info.mode = 0o755 if path == binary else 0o644
                info.uid = info.gid = 0
                info.uname = info.gname = ""
                with path.open("rb") as source:
                    archive.addfile(info, source)
    return output


def build(version, target):
    goos, arch = target.split("-")
    env = dict(os.environ, GOOS=goos, GOARCH=arch, CGO_ENABLED="0")
    if arch == "armv7":
        env.update(GOARCH="arm", GOARM="7")
    with tempfile.TemporaryDirectory() as tmp:
        binary = Path(tmp) / ("frpc-go.exe" if goos == "windows" else "frpc-go")
        subprocess.run(
            ["go", "build", "-mod=readonly", "-trimpath", "-buildvcs=false",
             "-ldflags=-s -w", "-o", binary, "."],
            env=env, check=True,
        )
        print(package(binary, version, target))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    commands.add_parser("prepare")
    commands.add_parser("build").add_argument("target", choices=TARGETS)
    args = parser.parse_args()
    if args.command == "prepare":
        prepare(read_version())
    else:
        build(read_version(), args.target)
