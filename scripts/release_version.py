"""Choose a SemVer release from the current GitHub release and commits on main."""

import json
import os
import re
import subprocess

TAG = re.compile(r"v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)")
CONVENTIONAL = re.compile(r"([a-z]+)(?:\([^\n()]+\))?(!)?: \S")
BREAKING = re.compile(r"^BREAKING[ -]CHANGE: \S", re.MULTILINE)


def latest_release(releases):
    stable = []
    for release in releases:
        if release["draft"] or release["prerelease"]:
            continue
        match = TAG.fullmatch(release["tag_name"])
        if match:
            stable.append((tuple(map(int, match.groups())), release))
    return max(stable, key=lambda item: item[0], default=(None, None))


def next_version(previous, messages):
    if previous is None:
        return "0.1.0"

    bump = None
    for message in messages:
        header = CONVENTIONAL.match(message.partition("\n")[0])
        if not header:
            continue
        kind, breaking = header.groups()
        if breaking or BREAKING.search(message):
            bump = 0
            break
        if kind == "feat":
            bump = 1
        elif kind in {"fix", "perf", "revert"} and bump is None:
            bump = 2

    if bump is None:
        return None
    version = list(previous)
    version[bump] += 1
    version[bump + 1 :] = [0] * (2 - bump)
    return ".".join(map(str, version))


def github_pages(endpoint):
    result = subprocess.check_output(
        ["gh", "api", "--paginate", "--slurp", endpoint], text=True
    )
    return json.loads(result)


def main():
    repo = os.environ["GITHUB_REPOSITORY"]
    sha = os.environ["GITHUB_SHA"]
    releases = github_pages(f"repos/{repo}/releases?per_page=100")
    previous, release = latest_release(item for page in releases for item in page)
    messages = []
    if release:
        tag = release["tag_name"]
        pages = github_pages(f"repos/{repo}/compare/{tag}...{sha}?per_page=100")
        status = pages[0]["status"]
        if status == "behind":
            print(f"A newer commit has already been released as {tag}.")
            return
        if status not in {"ahead", "identical"}:
            raise SystemExit(f"{sha} does not descend from the latest release tag {tag}")
        messages = [
            item["commit"]["message"] for page in pages for item in page["commits"]
        ]

    version = next_version(previous, messages)
    formula_tag = f"v{version}" if version else ""
    if not formula_tag and release:
        asset = f"codex-switch-{release['tag_name'][1:]}.tar"
        if {asset, asset + ".sha256"} <= {item["name"] for item in release["assets"]}:
            formula_tag = release["tag_name"]
    with open(os.environ["GITHUB_OUTPUT"], "a", encoding="utf-8") as output:
        print(f"version={version or ''}", file=output)
        print(f"formula_tag={formula_tag}", file=output)


if __name__ == "__main__":
    main()
