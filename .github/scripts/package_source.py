"""Build the reproducible source archive used by the Homebrew formula."""

import argparse
import io
from pathlib import Path
import re
import tarfile


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("version")
    parser.add_argument("output", type=Path)
    args = parser.parse_args()
    if not re.fullmatch(r"\d+\.\d+\.\d+", args.version):
        parser.error("version must be in MAJOR.MINOR.PATCH format")

    project = Path(__file__).resolve().parents[2]
    name = f"codex-switch-{args.version}"
    output = args.output / f"{name}.tar"
    sources = [project / "go.mod", project / "README.md"]
    for directory in ("cmd", "internal"):
        sources.extend((project / directory).rglob("*.go"))
    for optional in ("go.sum", "LICENSE"):
        candidate = project / optional
        if candidate.is_file():
            sources.append(candidate)

    args.output.mkdir(parents=True, exist_ok=True)
    with tarfile.open(output, "w", format=tarfile.USTAR_FORMAT) as archive:
        for source in sorted(sources):
            data = source.read_bytes()
            entry = tarfile.TarInfo(f"{name}/{source.relative_to(project).as_posix()}")
            entry.size = len(data)
            archive.addfile(entry, io.BytesIO(data))
    print(output)


if __name__ == "__main__":
    main()
