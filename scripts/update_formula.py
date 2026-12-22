"""Point the Homebrew formula at a verified GitHub release archive."""

import argparse
import hashlib
from pathlib import Path
import re

from release_version import TAG


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("tag")
    parser.add_argument("archive", type=Path)
    parser.add_argument("checksum", type=Path)
    parser.add_argument("repository_url")
    args = parser.parse_args()

    if not TAG.fullmatch(args.tag) or args.archive.name != f"codex-switch-{args.tag[1:]}.tar":
        parser.error("archive name must match the release tag")
    digest = hashlib.sha256(args.archive.read_bytes()).hexdigest()
    if args.checksum.read_text().strip() != f"{digest}  {args.archive.name}":
        parser.error("archive does not match the release checksum")

    formula = Path(__file__).resolve().parent.parent / "Formula" / "codex-switch.rb"
    url = f"{args.repository_url}/releases/download/{args.tag}/{args.archive.name}"
    source, urls = re.subn(r'^  url ".+"$', f'  url "{url}"', formula.read_text(), flags=re.MULTILINE)
    source, hashes = re.subn(
        r'^  sha256 "[0-9a-f]{64}"$', f'  sha256 "{digest}"', source, flags=re.MULTILINE
    )
    if (urls, hashes) != (1, 1):
        parser.error("formula must contain exactly one stable URL and checksum")
    formula.write_text(source)


if __name__ == "__main__":
    main()
