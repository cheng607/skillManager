#!/usr/bin/env python3
"""生成 winget-pkgs 的多文件清单（版本 / 安装器 / 两种语言）。

模板在 tools/win/winget/templates/，占位符只有两个：{{VERSION}} 与 {{SHA256}}。
产物默认写到 tools/win/winget/manifests/<首字母>/SkillM/SkillM/<版本>/，
目录层级与 winget-pkgs 仓库里的完全一致，复制过去即可提 PR。

用法：
    python tools/win/winget/gen-manifests.py --sha256-file dist/SHA256SUMS.txt
    python tools/win/winget/gen-manifests.py --version 0.4.0 --sha256 <64 位十六进制>
    python tools/win/winget/gen-manifests.py --check        # 只比对，不写盘

为什么不直接用 wingetcreate：它要联网、要 GitHub token，且会把清单重排成自己的
风格（丢掉手写的描述分段）。这里模板是手写的，生成器只替换版本与校验和，
所以「提交上去的文本」和「仓库里审阅的文本」逐字一致。
"""

from __future__ import annotations

import argparse
import re
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[2]
PUBLISHER = "SkillM"
NAME = "SkillM"
TEMPLATES = HERE / "templates"
SHA_RE = re.compile(r"^([0-9a-fA-F]{64})\s+\*?(.+)$")


def read_version(explicit: str | None) -> str:
    if explicit:
        return explicit.strip().lstrip("v")
    path = ROOT / "VERSION"
    if not path.is_file():
        sys.exit(f"找不到 {path}；用 --version 指定版本")
    return path.read_text(encoding="utf-8").strip()


def read_sha(explicit: str | None, checksum_file: Path | None, version: str) -> str:
    if explicit:
        sha = explicit.strip()
        if not re.fullmatch(r"[0-9a-fA-F]{64}", sha):
            sys.exit("--sha256 必须是 64 位十六进制")
        return sha.upper()
    if checksum_file is None:
        checksum_file = ROOT / "dist" / "SHA256SUMS.txt"
    if not checksum_file.is_file():
        sys.exit(
            f"找不到校验和文件 {checksum_file}（dist/SHA256SUMS.txt）\n"
            f"从发布页取：https://github.com/cheng607/skillManager/releases/download/v{version}/SHA256SUMS.txt\n"
            "或者用 --sha256 直接给值"
        )
    wanted = f"SkillM-Setup-{version}.exe"
    found: list[tuple[str, str]] = []
    for line in checksum_file.read_text(encoding="utf-8").splitlines():
        m = SHA_RE.match(line.strip())
        if m:
            found.append((m.group(1).upper(), m.group(2).strip()))
    for sha, name in found:
        if name == wanted:
            return sha
    listing = "、".join(n for _, n in found) or "（空文件）"
    sys.exit(f"{checksum_file} 里没有 {wanted}，只有：{listing}")


def render(template: Path, version: str, sha: str) -> str:
    text = template.read_text(encoding="utf-8")
    text = text.replace("{{VERSION}}", version).replace("{{SHA256}}", sha)
    if "{{" in text:
        left = re.findall(r"\{\{\w+\}\}", text)
        sys.exit(f"{template.name} 里还有没替换的占位符：{left}")
    return text if text.endswith("\n") else text + "\n"


def main() -> int:
    ap = argparse.ArgumentParser(description="生成 winget-pkgs 清单")
    ap.add_argument("--version", help="版本号，默认读仓库根的 VERSION")
    ap.add_argument("--sha256", help="安装包的 SHA-256（大写小写都行）")
    ap.add_argument("--sha256-file", type=Path, help="校验和文件，默认 dist/SHA256SUMS.txt")
    ap.add_argument("--out", type=Path, help="输出目录，默认 manifests/<首字母>/<发布者>/<名称>/<版本>")
    ap.add_argument("--check", action="store_true", help="只比对已有产物，有差异时返回非零")
    args = ap.parse_args()

    version = read_version(args.version)
    sha = read_sha(args.sha256, args.sha256_file, version)
    out = args.out or (HERE / "manifests" / PUBLISHER[0].lower() / PUBLISHER / NAME / version)

    drift: list[str] = []
    for template in sorted(TEMPLATES.glob("*.yaml")):
        text = render(template, version, sha)
        target = out / template.name
        if args.check:
            current = target.read_text(encoding="utf-8") if target.is_file() else None
            if current != text:
                drift.append(str(target))
            continue
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_text(text, encoding="utf-8", newline="\n")
        try:
            shown = target.relative_to(ROOT)
        except ValueError:
            shown = target  # --out 指到仓库外
        print(f"  wrote {shown}")

    if args.check:
        if drift:
            print("清单与模板不一致：", *drift, sep="\n  ")
            return 1
        print(f"{version} 的清单与模板一致")
        return 0

    print()
    print(f"下一步：winget validate --manifest \"{out}\"")
    print(f"提交路径：manifests/{PUBLISHER[0].lower()}/{PUBLISHER}/{NAME}/{version}/")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
