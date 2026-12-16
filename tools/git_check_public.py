#!/usr/bin/env python3
"""提交门禁检查：列出「不该进版本控制」的文件。

由提交前自检调用，也可单独执行：
  python3 tools/git_check_public.py

检查两类遗漏（对应提交门禁纪律 C4）：
  1. 历史遗留：已被 git 跟踪、但不在「公开白名单」内的文件（应 `git rm --cached` 并补 `.gitignore`）；
  2. 新增未归类：未被跟踪、也未被 .gitignore 忽略、且不在白名单内的文件（须用户决定提交还是忽略）。

公开白名单与项目规则的「目录归属分类表」保持一致，改归属时两处同步改。
存在任何命中时以退出码 1 结束，全部通过时退出码 0。
"""
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent

# 公开可提交的顶层目录（其余顶层目录默认不提交）
PUBLIC_DIRS = {
    "go",        # 公开仓主体代码
    "tools",     # 公开辅助脚本
    ".github",   # CI 工作流
}

# 公开可提交的根文件
PUBLIC_FILES = {
    ".gitignore",
    "LICENSE",
    "README.md",
    "release.sh",
    "DirectoryV3.xml",
}

# docs/ 默认忽略，仅此一份公开
DOCS_WHITELIST = {
    "docs/PLUGIN_DEVELOPER_GUIDE.md",
}


def _run(args):
    return subprocess.run(
        args, cwd=str(ROOT), text=True, capture_output=True, check=False
    )


def is_public(path):
    """判断一个仓库内路径是否在公开白名单内。"""
    if path in PUBLIC_FILES:
        return True
    if path in DOCS_WHITELIST:
        return True
    top = path.split("/", 1)[0]
    return top in PUBLIC_DIRS


def tracked_not_public():
    """返回「已被 git 跟踪但不在公开白名单」的文件列表。"""
    proc = _run(["git", "ls-files"])
    if proc.returncode != 0:
        print("[git_check_public] git ls-files 失败：", proc.stderr.strip(), file=sys.stderr)
        sys.exit(2)
    return [ln for ln in proc.stdout.splitlines() if ln and not is_public(ln)]


def untracked_unignored():
    """返回「新增未跟踪、未被忽略、不在白名单」的文件列表。

    `git status --porcelain` 默认不显示被 .gitignore 忽略的文件，
    因此这里出现的 `??`（未跟踪）即「新增且未被忽略」，需用户决定归属。
    """
    proc = _run(["git", "status", "--porcelain"])
    if proc.returncode != 0:
        print("[git_check_public] git status 失败：", proc.stderr.strip(), file=sys.stderr)
        sys.exit(2)
    paths = []
    for ln in proc.stdout.splitlines():
        code = ln[:2]
        path = ln[3:].strip()
        if code.startswith("??") and not is_public(path):
            paths.append(path)
    return paths


def main():
    legacy = tracked_not_public()
    fresh = untracked_unignored()
    problems = 0

    if legacy:
        problems += 1
        print("[git_check_public] 历史遗留：以下文件已被跟踪但不在公开白名单，"
              "应 `git rm -r --cached <路径>` 并补 `.gitignore`：")
        for p in legacy:
            print("  - " + p)

    if fresh:
        problems += 1
        print("[git_check_public] 新增未归类：以下文件未跟踪、未被忽略、也不在公开白名单，"
              "须先确认「提交」或「忽略」后再处理：")
        for p in fresh:
            print("  - " + p)

    if problems:
        print("[git_check_public] 存在 {} 类问题，提交前需先处理。".format(problems))
        sys.exit(1)

    print("[git_check_public] 通过：无「被跟踪但不在白名单」与「新增未归类」文件。")
    return 0


if __name__ == "__main__":
    sys.exit(main())