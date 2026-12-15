#!/usr/bin/env python3
"""需求文档校验。

由 `tools/kb_sync.py --verify-requirements` 调用，也可单独执行：
  python3 tools/req_check.py

校验五类问题：
  1. 文档头部 `> 状态：xxx` 缺失或非法；
  2. 需求索引（requirements/README.md）缺行，或状态与文档不一致；
  3. 需求编号格式不合规（基线 `FR-<域>-<序号>`，改造 `RQ-<YYYYMMDD>-<序号>`）或重复；
  4. 验收标准为空或为占位符（「待定」「TODO」等）；
  5. 实现锚点断链：文档不存在、章节不存在、文件不存在、符号不存在。

锚点符号以源码中的真实标识符为准，而不是 SYMBOLS.md——
后者只收录函数/类型/常量，不收录结构体字段与接收者方法。
"""
import argparse
import re
import sys
from pathlib import Path

import kb_sync

ROOT = Path(__file__).resolve().parent.parent
REQ_DIR = ROOT / "requirements"

REQ_STATUSES = {"待确认", "已确认", "进行中", "已完成", "已作废"}
DELIVERY_STATES = {"已实现", "部分实现", "未实现", "未验证"}
PROGRESS_STATES = {"TODO", "DOING"}
ALL_STATES = DELIVERY_STATES | PROGRESS_STATES
UNFINISHED_STATES = PROGRESS_STATES | {"部分实现", "未实现", "未验证"}
BLANK_VALUES = {"待定", "无", "tbd", "todo", "-", "—", "n/a"}
FR_ID_RE = re.compile(r"^FR-[A-Z]+-\d+$")
RQ_ID_RE = re.compile(r"^RQ-\d{8}-\d+$")
IDENT_RE = re.compile(r"[A-Za-z_$][\w$]*")
ANCHOR_IDENT_RE = re.compile(r"^[A-Za-z_$][\w$]*(\.[A-Za-z_$][\w$]*)*$")
FILE_TOKEN_RE = re.compile(r"\.(py|js|go|sh|html|css|json)$")


def verify(req_dir=None, out=sys.stdout, err=sys.stderr):
    req_dir = Path(req_dir) if req_dir else REQ_DIR
    if not req_dir.is_dir():
        print("[verify-requirements] requirements/ 目录不存在。", file=err)
        return 1

    docs = _doc_index(req_dir)
    files = _file_basename_index()
    idents = _source_identifiers()
    if not idents:
        print("[verify-requirements] 源码扫描结果为空，无法校验锚点符号。"
              "请确认在项目根目录执行。", file=err)
        return 1

    headings = {}
    index_status = _index_statuses(req_dir)
    errors = []
    checked = total = 0

    for md in sorted(req_dir.glob("*.md")):
        if md.name.startswith("_") or md.name == "README.md":
            continue
        rel_md = _rel(md)
        text = md.read_text(encoding="utf-8")
        checked += 1

        status = _doc_status(text)
        if status not in REQ_STATUSES:
            errors.append(f"{rel_md} 头部状态缺失或非法 → {status or '无'}")
        listed = index_status.get(md.name)
        if not listed:
            errors.append(f"requirements/README.md 索引缺少 {md.name} 一行")
        elif listed != status:
            errors.append(
                f"{rel_md} 状态与索引不一致 → 文档「{status}」/ 索引「{listed}」")

        seen = set()
        req_ids = []
        for lineno, rid, cells in _req_rows(text):
            total += 1
            if rid in seen:
                errors.append(f"{rel_md}:{lineno} 编号重复 → {rid}")
            seen.add(rid)
            req_ids.append(rid)
            if not (FR_ID_RE.match(rid) or RQ_ID_RE.match(rid)):
                errors.append(f"{rel_md}:{lineno} 编号格式不合规 → {rid}")
            if rid.startswith("FR-NONE-"):
                if len(cells) < 3 or _is_blank(cells[2]):
                    errors.append(f"{rel_md}:{lineno} 缺少「不做」的理由 → {rid}")
                continue
            if len(cells) < 4:
                errors.append(f"{rel_md}:{lineno} 缺少验收标准或锚点列 → {rid}")
                continue
            if _is_blank(cells[1]):
                errors.append(f"{rel_md}:{lineno} 需求描述为空 → {rid}")
            if _is_blank(cells[2]):
                errors.append(f"{rel_md}:{lineno} 验收标准为空或为占位符 → {rid}")
            _check_anchor_cell(cells[3], lineno, rel_md, rid,
                               docs, files, idents, headings, errors)

        if req_ids and status == "已完成":
            delivered = _delivery_rows(text)
            for rid in req_ids:
                if rid not in delivered:
                    errors.append(f"{rel_md} 交付核对缺少 {rid} 的状态与证据")
                elif delivered[rid] not in DELIVERY_STATES:
                    errors.append(f"{rel_md} {rid} 交付状态非法 → {delivered[rid]}")

    if errors:
        print(f"[verify-requirements] 发现 {len(errors)} 处问题：", file=err)
        for e in errors:
            print(f"  {e}", file=err)
        return 1

    print(f"[verify-requirements] 通过。检查了 {checked} 份需求文档、"
          f"{total} 条需求，编号/验收标准/锚点/索引均合规。", file=out)
    return 0


def check_todo(req_dir=None, out=sys.stdout, err=sys.stderr):
    """列出未完成的需求进度标记，供 git commit 前自查。

    未完成 = 交付核对表状态 ∈ {TODO, DOING, 部分实现, 未实现, 未验证}，
    或文档头部状态为「进行中」。返回 0 表示无未完成项，1 表示存在未完成项。
    """
    req_dir = Path(req_dir) if req_dir else REQ_DIR
    if not req_dir.is_dir():
        print("[check-todo] requirements/ 目录不存在。", file=err)
        return 1

    unfinished = []
    for md in sorted(req_dir.glob("*.md")):
        if md.name.startswith("_") or md.name == "README.md":
            continue
        rel_md = _rel(md)
        text = md.read_text(encoding="utf-8")
        if _doc_status(text) == "进行中":
            unfinished.append(f"{rel_md} 文档状态「进行中」")
        for lineno, line in enumerate(text.splitlines(), 1):
            s = line.strip()
            if not s.startswith("|"):
                continue
            cells = [c.strip() for c in s.strip("|").split("|")]
            if len(cells) < 2:
                continue
            rid = cells[0].strip("`").strip()
            if not (RQ_ID_RE.match(rid) or FR_ID_RE.match(rid)):
                continue
            state = cells[1].strip()
            if state in UNFINISHED_STATES:
                unfinished.append(f"{rel_md}:{lineno} {rid} 进度「{state}」")

    if unfinished:
        print(f"[check-todo] 发现 {len(unfinished)} 项未完成：", file=err)
        for item in unfinished:
            print(f"  {item}", file=err)
        return 1

    print("[check-todo] 无未完成项。", file=out)
    return 0


def _rel(path):
    """相对仓库根显示路径；目录在仓库外时退回文件名，避免 relative_to 抛错。"""
    try:
        return path.relative_to(ROOT).as_posix()
    except ValueError:
        return path.name


def _is_blank(cell):
    t = cell.strip().strip("`").strip()
    return not t or t.lower() in BLANK_VALUES


def _doc_status(text):
    m = re.search(r"^>\s*状态：\s*(\S+)", text, re.MULTILINE)
    return m.group(1).strip() if m else ""


def _index_statuses(req_dir):
    idx = {}
    readme = req_dir / "README.md"
    if not readme.exists():
        return idx
    for line in readme.read_text(encoding="utf-8").splitlines():
        if not line.strip().startswith("|"):
            continue
        cells = [c.strip() for c in line.strip().strip("|").split("|")]
        if len(cells) < 3:
            continue
        m = re.search(r"\(([^)]+\.md)\)", cells[1])
        if m:
            idx[Path(m.group(1)).name] = cells[2].strip("`").strip()
    return idx


def _req_rows(text):
    """抽取需求清单行：首列形似需求编号、且不是交付核对行的表格行。

    首列以 FR-/RQ- 开头但格式不合规时也返回，交由调用方报「编号格式不合规」，
    避免坏编号被静默跳过。
    """
    for lineno, line in enumerate(text.splitlines(), 1):
        s = line.strip()
        if not s.startswith("|"):
            continue
        cells = [c.strip() for c in s.strip("|").split("|")]
        if len(cells) < 2:
            continue
        rid = cells[0].strip("`").strip()
        if not (rid.startswith("FR-") or rid.startswith("RQ-")):
            continue
        if cells[1].strip() in ALL_STATES:
            continue
        yield lineno, rid, cells


def _delivery_rows(text):
    """抽取交付核对表：编号 → 状态。"""
    out = {}
    for line in text.splitlines():
        s = line.strip()
        if not s.startswith("|"):
            continue
        cells = [c.strip() for c in s.strip("|").split("|")]
        if len(cells) < 2:
            continue
        rid = cells[0].strip("`").strip()
        if RQ_ID_RE.match(rid) or FR_ID_RE.match(rid):
            out[rid] = cells[1].strip()
    return out


def _doc_index(req_dir):
    idx = {}
    for base in (kb_sync.KB, ROOT, ROOT / ".trae" / "rules", req_dir):
        if not base.is_dir():
            continue
        for md in base.glob("*.md"):
            idx.setdefault(md.name, []).append(md)
    return idx


def _file_basename_index():
    names = set()
    for rel, p in kb_sync.iter_sources():
        names.add(rel)
        names.add(p.name)
    for extra in kb_sync.SCAN_FILES:
        names.add(extra)
        names.add(extra.rsplit("/", 1)[-1])
    return names


def _source_identifiers():
    idents = set()
    for _rel, p in kb_sync.iter_sources():
        try:
            text = p.read_text(encoding="utf-8", errors="ignore")
        except OSError:
            continue
        idents.update(IDENT_RE.findall(text))
    return idents


def _slug(text):
    t = text.strip().lower()
    t = re.sub(r"[^\w\u4e00-\u9fff \-]", "", t)
    t = re.sub(r"\s+", "-", t)
    t = re.sub(r"-{2,}", "-", t)
    return t.strip("-")


def _markdown_headings(path, cache):
    if path in cache:
        return cache[path]
    try:
        text = path.read_text(encoding="utf-8", errors="ignore")
    except OSError:
        cache[path] = []
        return []
    slugs = []
    for line in text.splitlines():
        m = re.match(r"^(#{1,6})\s+(.*)$", line)
        if m:
            slugs.append(_slug(m.group(2)))
    cache[path] = slugs
    return slugs


def _anchor_matches(want, slugs):
    """章节锚点匹配：忽略标题序号前缀，允许双向前缀。"""
    for s in slugs:
        for cand in {s, re.sub(r"^\d+-", "", s)}:
            if cand and (cand == want or cand.startswith(want)
                         or want.startswith(cand)):
                return True
    return False


def _check_anchor_cell(cell, lineno, rel_md, rid, docs, files, idents,
                       headings, errors):
    tokens = [t.strip() for t in re.findall(r"`([^`]+)`", cell)]
    if not tokens:
        errors.append(f"{rel_md}:{lineno} {rid} 实现锚点为空或未用反引号包裹")
        return
    for tok in tokens:
        if "#" in tok and tok.split("#", 1)[0].endswith(".md"):
            doc, _, anchor = tok.partition("#")
            cands = docs.get(Path(doc).name)
            if not cands:
                errors.append(f"{rel_md}:{lineno} {rid} 锚点文档不存在 → {doc}")
                continue
            if not anchor:
                continue
            want = _slug(anchor)
            slugs = [s for c in cands for s in _markdown_headings(c, headings)]
            if not _anchor_matches(want, slugs):
                errors.append(f"{rel_md}:{lineno} {rid} 章节锚点不存在 → {tok}")
        elif FILE_TOKEN_RE.search(tok):
            if "/" in tok:
                if not (ROOT / tok).exists() and not kb_sync._unavailable(tok):
                    errors.append(f"{rel_md}:{lineno} {rid} 锚点文件不存在 → {tok}")
            elif tok not in files:
                errors.append(f"{rel_md}:{lineno} {rid} 锚点文件不存在 → {tok}")
        elif ANCHOR_IDENT_RE.match(tok):
            missing = [p for p in tok.split(".") if p not in idents]
            if missing:
                errors.append(f"{rel_md}:{lineno} {rid} 锚点符号不存在 → {tok}")


def main(argv=None):
    ap = argparse.ArgumentParser(description="需求文档校验")
    ap.add_argument("--dir", default=None, help="需求目录，默认 requirements/")
    ap.add_argument("--check-todo", action="store_true",
                    help="只列出未完成的需求进度标记（git commit 前自查）")
    args = ap.parse_args(argv)
    if args.check_todo:
        return check_todo(args.dir)
    return verify(args.dir)


if __name__ == "__main__":
    sys.exit(main())