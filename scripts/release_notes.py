"""Write the GitHub release body from a promoted CHANGELOG section."""

from __future__ import annotations

import argparse
import re
import sys
from pathlib import Path

HEADING = re.compile(r"^## \[(?P<version>[^\]]+)\]")
BLOCK_END = re.compile(r"^(?:## |\[[^\]]+\]:)")
REPOSITORY = "https://github.com/phillarmonic/drun"


def find_section(lines: list[str], version: str) -> tuple[int, int]:
    for index, line in enumerate(lines):
        match = HEADING.match(line)
        if match and match.group("version").removeprefix("v") == version:
            end = len(lines)
            for candidate in range(index + 1, len(lines)):
                if BLOCK_END.match(lines[candidate]):
                    end = candidate
                    break
            return index, end
    raise SystemExit(f"CHANGELOG.md has no '## [{version}]' section")


def previous_release(lines: list[str], start: int) -> str | None:
    for line in lines[start:]:
        match = HEADING.match(line)
        if match:
            return match.group("version").removeprefix("v")
    return None


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--changelog", default="CHANGELOG.md")
    parser.add_argument("--version", required=True)
    parser.add_argument("--out", required=True)
    args = parser.parse_args()

    version = args.version.removeprefix("v")
    lines = Path(args.changelog).read_text(encoding="utf-8").splitlines()
    start, end = find_section(lines, version)
    body = "\n".join(lines[start + 1 : end]).strip()
    if not body:
        raise SystemExit(f"CHANGELOG.md section for {version} is empty")

    previous = previous_release(lines, end)
    if previous:
        body += f"\n\n**Full diff:** [{previous}...{version}]({REPOSITORY}/compare/v{previous}...v{version})"

    out = Path(args.out)
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text(body + "\n", encoding="utf-8")
    print(f"wrote {out}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
