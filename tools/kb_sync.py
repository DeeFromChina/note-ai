
#!/usr/bin/env python3
"""项目知识库同步工具。

四个子命令：
  --check               比对源文件哈希，报告变更文件与受影响的知识库章节
  --update              重建 SYMBOLS.md 与 .kb-manifest.json
  --verify              校验知识库中引用的路径与符号是否真实存在
  --verify-requirements 校验需求文档的编号、验收标准、实现锚点与索引完整性

用法：
  python3 tools/kb_sync.py --check
  python3 tools/kb_sync.py --update
  python3 tools/kb_sync.py --verify
  python3 tools/kb_sync.py --verify-requirements
"""
import argparse
import hashlib
import json
import re
import sys
from datetime import datetime
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
KB = ROOT / "knowledge"
MANIFEST = KB / ".kb-manifest.json"
SYMBOLS = KB / "SYMBOLS.md"
ALERTS = KB / ".kb-alerts.json"

MISS_SYNC_THRESHOLD = 3
SUSTAIN_SECONDS = 1800
STALE_DAYS = 30

SCAN_DIRS = ["go/cmd", "go/internal", "go/pow-solver", "tools", "docs"]
SCAN_FILES = [
    "release.sh",
    "go/build.sh",
    "go/pow-solver/build.sh",
    "go/internal/web/assets/js/state.js",
    "go/internal/web/assets/js/core.js",
    "go/internal/web/assets/js/sessions.js",
    "go/internal/web/assets/js/chat.js",
    "go/internal/web/assets/js/composer.js",
    "go/internal/web/assets/js/deepseek.js",
    "go/internal/web/assets/js/articles.js",
    "go/internal/web/assets/js/plugins.js",
    "go/internal/web/assets/js/plugins-market.js",
    "go/internal/web/assets/js/plugins-center.js",
    "go/internal/web/assets/js/plugins-panel.js",
    "go/internal/web/assets/js/main.js",
    "go/internal/web/assets/css/base.css",
    "go/internal/web/assets/css/layout.css",
    "go/internal/web/assets/css/article.css",
    "go/internal/web/assets/css/sidebar.css",
    "go/internal/web/assets/css/chat.css",
    "go/internal/web/assets/css/topic.css",
    "go/internal/web/assets/css/responsive.css",
]
DOC_DIRS = ["docs"]
LOCAL_ONLY_ROOTS = {"docs"}
SCAN_SUFFIX = {".py", ".js", ".html", ".go", ".sh"}
SKIP_PARTS = {
    "__pycache__",
    ".venv",
    "venv",
    "site-packages",
    ".git",
    ".idea",
    ".pytest_cache",
    "node_modules",
    "build",
    "dist",
    "out",
    "logs",
    "testdata",
    "assets",
}

PY_SYM = re.compile(
    r"^(?:async\s+)?def\s+([A-Za-z_]\w*)|^class\s+([A-Za-z_]\w*)|^([A-Z_][A-Z0-9_]*)\s*[:=]"
)
JS_SYM = re.compile(
    r"^\s*(?:async\s+)?function\s+([A-Za-z_$][\w$]*)|^\s*(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*="
)
GO_SYM = re.compile(
    r"^func\s+(?:\([^)]*\)\s*)?(\w+)"
    r"|^type\s+(\w+)\s+(?:struct|interface)\b"
    r"|^const\s+(\w+)"
    r"|^var\s+(\w+)"
    r"|^[\t ]+([A-Z][\w]*)\s*(?:[A-Za-z_]\w*\s*)?=[^=]"
)
SH_SYM = re.compile(r"^([A-Za-z_]\w*)\s*\(\)\s*\{")

KB_MAP_HEADER = re.compile(r"^[ \t]*<!--\s*kb-sources:\s*(.+?)\s*-->[ \t]*$", re.MULTILINE)


def sha1_of(path: Path) -> str:
    h = hashlib.sha1()
    h.update(path.read_bytes())
    return h.hexdigest()


def iter_sources():
    seen = set()
    for d in SCAN_DIRS:
        base = ROOT / d
        if not base.exists():
            continue
        for p in base.rglob("*"):
            if not p.is_file() or p.suffix not in SCAN_SUFFIX:
                continue
            if SKIP_PARTS & set(p.parts):
                continue
            rel = p.relative_to(ROOT).as_posix()
            if rel not in seen:
                seen.add(rel)
                yield rel, p
    for f in SCAN_FILES:
        p = ROOT / f
        if p.exists() and f not in seen:
            seen.add(f)
            yield f, p


def extract_symbols(path: Path):
    try:
        lines = path.read_text(encoding="utf-8", errors="ignore").splitlines()
    except OSError:
        return []
    suffix = path.suffix
    pat = {".py": PY_SYM, ".js": JS_SYM, ".html": JS_SYM,
           ".go": GO_SYM, ".sh": SH_SYM}.get(suffix)
    if not pat:
        return []
    out = []
    for i, line in enumerate(lines, 1):
        m = pat.match(line)
        if not m:
            continue
        groups = [g for g in m.groups() if g]
        if not groups:
            continue
        name = groups[0]
        if suffix == ".py":
            kind = "class" if line.startswith("class ") else (
                "const" if name.isupper() else "function")
        elif suffix in (".js", ".html"):
            kind = "function" if re.match(r"^\s*(?:async\s+)?function\s", line) else "const"
        elif suffix == ".go":
            kind = "function" if line.startswith("func ") else (
                "type" if line.startswith("type ") else "const")
        else:
            kind = "function"
        out.append({"name": name, "kind": kind, "line": i})
    return out


def load_manifest():
    if not MANIFEST.exists():
        return None
    try:
        return json.loads(MANIFEST.read_text(encoding="utf-8"))
    except (json.JSONDecodeError, OSError):
        return None


def build_sources():
    sources = {}
    for rel, p in iter_sources():
        try:
            text = p.read_text(encoding="utf-8", errors="ignore")
        except OSError:
            continue
        sources[rel] = {
            "sha1": sha1_of(p),
            "mtime": int(p.stat().st_mtime),
            "lines": text.count("\n") + (1 if text and not text.endswith("\n") else 0),
            "symbols": extract_symbols(p),
        }
    return sources


def collect_kb_map(sources=None):
    """收集每份知识库文档依赖的源文件。

    优先使用文档正文中实际出现的源文件路径（自动推导，避免手写声明漏项）；
    若正文未出现任何源文件路径，则回退到头部 <!-- kb-sources: ... --> 声明。
    覆盖 knowledge/*.md 与 DOC_DIRS 下的全部 Markdown 文档。
    """
    src_rels = sorted(sources or {})
    generated = {SYMBOLS.name}
    kb_map = {}
    docs = list(sorted(KB.glob("*.md")))
    for d in DOC_DIRS:
        base = ROOT / d
        if base.is_dir():
            docs.extend(sorted(base.rglob("*.md")))
    for md in docs:
        if md.name in generated:
            continue
        try:
            text = md.read_text(encoding="utf-8")
        except OSError:
            continue
        rel_md = md.relative_to(ROOT).as_posix()
        derived = [s for s in src_rels if s in text]
        if derived:
            kb_map[rel_md] = derived
            continue
        for line in text.splitlines():
            m = KB_MAP_HEADER.match(line)
            if m:
                paths = [x.strip() for x in m.group(1).split(",") if x.strip()]
                kb_map[rel_md] = paths
                break
    return kb_map


def write_manifest(sources, kb_map):
    data = {
        "version": 1,
        "generatedAt": datetime.now().isoformat(timespec="seconds"),
        "root": ".",
        "sources": sources,
        "kbMap": kb_map,
    }
    MANIFEST.write_text(json.dumps(data, ensure_ascii=False, indent=2) + "\n",
                        encoding="utf-8")


def load_alerts():
    try:
        return json.loads(ALERTS.read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return {"misses": 0, "firstMissAt": None, "lastAlertAt": None, "alertCount": 0}


def save_alerts(state):
    ALERTS.write_text(json.dumps(state, ensure_ascii=False, indent=2) + "\n",
                      encoding="utf-8")


def _now():
    return datetime.now()


def note_drift_seen(drift_files):
    state = load_alerts()
    if state.get("firstMissAt") is None:
        state["firstMissAt"] = _now().isoformat(timespec="seconds")
    state["misses"] = int(state.get("misses") or 0) + 1
    state["lastDriftAt"] = _now().isoformat(timespec="seconds")
    state["lastDriftFiles"] = sorted(drift_files)[:20]
    save_alerts(state)
    return state


def note_drift_cleared():
    state = load_alerts()
    state["misses"] = 0
    state["firstMissAt"] = None
    state["lastDriftFiles"] = []
    save_alerts(state)


def maybe_remind(state):
    misses = int(state.get("misses") or 0)
    if misses < MISS_SYNC_THRESHOLD:
        return None
    first = state.get("firstMissAt")
    try:
        first_dt = datetime.fromisoformat(first) if first else None
    except ValueError:
        first_dt = None
    if first_dt and (_now() - first_dt).total_seconds() < SUSTAIN_SECONDS:
        return None
    last = state.get("lastAlertAt")
    try:
        last_dt = datetime.fromisoformat(last) if last else None
    except ValueError:
        last_dt = None
    if last_dt and (_now() - last_dt).total_seconds() < SUSTAIN_SECONDS:
        return None
    state["lastAlertAt"] = _now().isoformat(timespec="seconds")
    state["alertCount"] = int(state.get("alertCount") or 0) + 1
    save_alerts(state)
    return (
        f"\n{'=' * 66}\n"
        f"[提醒] 知识库已连续 {misses} 次检测到未同步的代码改动（阈值 {MISS_SYNC_THRESHOLD}）。\n"
        f"       建议在提交前执行 --check，保持知识库与代码同步。\n"
        f"       评估完成后可执行 --ack-remind 清除本条提醒状态。\n"
        f"{'=' * 66}"
    )


def cmd_ack():
    state = load_alerts()
    state["misses"] = 0
    state["firstMissAt"] = None
    state["lastAlertAt"] = None
    state["lastDriftFiles"] = []
    state["ackedAt"] = _now().isoformat(timespec="seconds")
    save_alerts(state)
    print("[ack] 已清除未同步计数与提醒状态。若后续再次累计到阈值，会重新提醒。")
    return 0


def render_symbols(sources):
    out = [
        "# 全量符号表（自动生成）",
        "",
        "> 本文件由 `tools/kb_sync.py --update` 生成，**请勿手工编辑**。",
        "> 用途：把 `INDEX.md` 里的 `符号:名称` 锚点解析成具体行号。",
        f"> 生成时间：{datetime.now().isoformat(timespec='seconds')}",
        "",
        f"共 {len(sources)} 个源文件。",
        "",
    ]
    for rel in sorted(sources):
        meta = sources[rel]
        syms = meta.get("symbols") or []
        out.append(f"## {rel}")
        out.append("")
        out.append(f"- 行数：{meta['lines']}")
        out.append(f"- sha1：`{meta['sha1'][:12]}`")
        out.append("")
        if not syms:
            out.append("_（无可提取符号）_")
            out.append("")
            continue
        out.append("| 符号 | 类型 | 行号 |")
        out.append("|---|---|---|")
        for s in syms:
            out.append(f"| `{s['name']}` | {s['kind']} | {s['line']} |")
        out.append("")
    return "\n".join(out)


def sync_doc_headers(kb_map):
    """把自动推导出的依赖回写到文档头部 <!-- kb-sources: ... -->。

    保证声明与正文永久一致，避免手写漏项导致 --check 漏报受影响文档。
    """
    updated = 0
    for rel_md, deps in kb_map.items():
        md = ROOT / rel_md
        try:
            text = md.read_text(encoding="utf-8")
        except OSError:
            continue
        line = "<!-- kb-sources: " + ", ".join(deps) + " -->"
        text = KB_MAP_HEADER.sub("", text)
        text = re.sub(r"\n{3,}", "\n\n", text)
        lines = text.splitlines(keepends=True)
        insert_at = 0
        for i, ln in enumerate(lines[:3]):
            if ln.startswith("# "):
                insert_at = i + 1
                break
        if insert_at and insert_at < len(lines) and lines[insert_at].strip() == "":
            insert_at += 1
        block = [line + "\n"]
        if not (insert_at < len(lines) and lines[insert_at].strip() == ""):
            block.append("\n")
        lines[insert_at:insert_at] = block
        text = "".join(lines)
        md.write_text(text, encoding="utf-8")
        updated += 1
    return updated


def cmd_update():
    sources = build_sources()
    kb_map = collect_kb_map(sources)
    write_manifest(sources, kb_map)
    SYMBOLS.write_text(render_symbols(sources), encoding="utf-8")
    note_drift_cleared()
    total = sum(len(v.get("symbols") or []) for v in sources.values())
    print(f"[update] 源文件 {len(sources)} 个，符号 {total} 条")
    print(f"[update] 已写入 {MANIFEST.relative_to(ROOT)}")
    print(f"[update] 已写入 {SYMBOLS.relative_to(ROOT)}")
    if kb_map:
        print(f"[update] 识别到 {len(kb_map)} 份知识库文档的源文件依赖")
        headers = sync_doc_headers(kb_map)
        if headers:
            print(f"[update] 已回写 {headers} 份文档的 kb-sources 头部声明")
    else:
        print("[update] 提示：尚无知识库文档引用源文件，"
              "变更时将无法定位受影响章节")
    return 0


def cmd_check():
    old = load_manifest()
    if not old:
        print("[check] 未找到 manifest，请先运行 --update", file=sys.stderr)
        return 2
    new = build_sources()
    old_src = old.get("sources") or {}
    kb_map = old.get("kbMap") or {}

    added, removed, changed = [], [], []
    for rel in new:
        if rel not in old_src:
            added.append(rel)
        elif new[rel]["sha1"] != old_src[rel].get("sha1"):
            changed.append(rel)
    for rel in old_src:
        if rel not in new:
            removed.append(rel)

    if not (added or removed or changed):
        note_drift_cleared()
        print(f"[check] 无漂移。{len(new)} 个源文件与 manifest 一致。")
        return 0

    state = note_drift_seen(set(added) | set(removed) | set(changed))
    print(f"[check] 检测到漂移：新增 {len(added)} / 删除 {len(removed)} / 修改 {len(changed)}")

    if added:
        print("\n新增源文件：")
        for r in sorted(added):
            print(f"  + {r}")

    if removed:
        print("\n删除源文件：")
        for r in sorted(removed):
            print(f"  - {r}")

    if changed:
        print("\n修改源文件（含符号增删）：")
        for r in sorted(changed):
            before = {s["name"] for s in (old_src[r].get("symbols") or [])}
            after = {s["name"] for s in (new[r].get("symbols") or [])}
            gone = sorted(before - after)
            came = sorted(after - before)
            note = ""
            if gone:
                note += f" 删除符号: {', '.join(gone)}"
            if came:
                note += f" 新增符号: {', '.join(came)}"
            print(f"  ~ {r}{note if note else '（符号未变，仅内容变更）'}")

    touched = {}
    drift_set = set(added) | set(removed) | set(changed)
    for kb_doc, deps in kb_map.items():
        hit = sorted(drift_set & set(deps))
        if hit:
            touched[kb_doc] = hit

    if touched:
        print("\n受影响的知识库文档（需人工复核语义描述）：")
        for doc, hit in sorted(touched.items()):
            print(f"  * {doc}")
            for h in hit:
                print(f"      ← {h}")
    else:
        print("\n提示：没有知识库文档声明依赖上述文件，请检查 kb-sources 声明是否遗漏。")

    print("\n下一步：python3 tools/kb_sync.py --update")
    reminder = maybe_remind(state)
    if reminder:
        print(reminder)
    return 1


def _clean_path(cell: str) -> str:
    cell = cell.strip().strip("`")
    if "（" in cell:
        cell = cell.split("（", 1)[0].strip()
    if not cell or " " in cell or cell.startswith(("符号:", "章节:", "_(")):
        return ""
    if not re.search(r"\.(py|js|java|html|md|sh|xml|json|go)$", cell):
        return ""
    return cell


def _unavailable(path_str: str) -> bool:
    """目标位于本地参考目录、且该目录在当前检出中整体缺失时返回 True。

    `docs/` 被 `.gitignore` 排除，不随仓库分发；
    INDEX.md 等被跟踪文档可以引用它，但在干净检出里无法校验，
    此时应跳过而非误报断链。
    """
    top = path_str.split("/", 1)[0]
    return top in LOCAL_ONLY_ROOTS and not (ROOT / top).exists()


def _check_doc_links(md: Path, text: str, rel_md: str) -> list:
    errors = []
    for m in re.finditer(r"\[([^\]]+)\]\(([^)\s]+)\)", text):
        link = m.group(2)
        if link.startswith(("http://", "https://", "mailto:")):
            continue
        lineno = text[:m.start()].count("\n") + 1
        path_part, _, anchor = link.partition("#")
        if not path_part:
            continue
        target = (md.parent / path_part).resolve()
        if not target.exists() and not _unavailable(path_part):
            errors.append(f"{rel_md}:{lineno} 链接目标不存在 → {link}")
    return errors


def _cell_paths(cell: str) -> list:
    """从一个表格单元格里提取所有文件路径（支持 `a.py`、`b.py` 并列写法）。"""
    cell = cell.strip()
    if "（" in cell:
        cell = cell.split("（", 1)[0]
    out = []
    for part in re.split(r"[、,]", cell):
        t = _clean_path(part)
        if t:
            out.append(t)
    return out


def _check_doc_tables(md: Path, text: str, rel_md: str, sources: dict) -> list:
    """校验文档表格中的文件路径与 `符号:xxx` 锚点是否真实存在。"""
    errors = []
    for lineno, line in enumerate(text.splitlines(), 1):
        if "|" not in line:
            continue
        cells = [c.strip() for c in line.strip().strip("|").split("|")]
        if len(cells) < 2:
            continue
        for cell in cells:
            for target in _cell_paths(cell):
                if _unavailable(target):
                    continue
                if target.startswith("../") or target.startswith("./"):
                    resolved = (md.parent / target).resolve()
                    if not resolved.exists():
                        errors.append(f"{rel_md}:{lineno} 路径不存在 → {target}")
                elif "/" in target:
                    if not (ROOT / target).exists():
                        errors.append(f"{rel_md}:{lineno} 路径不存在 → {target}")
        line_paths = [t for c in cells for t in _cell_paths(c) if "/" in t]
        for cell in cells:
            for m in re.finditer(r"符号:([A-Za-z_$][\w$]*)", cell):
                names = [m.group(1)]
                rest = cell[m.end():].split("）", 1)[0]
                for part in re.split(r"[/、,]", rest):
                    p = part.strip().strip("`")
                    if re.fullmatch(r"[A-Za-z_$][\w$]*", p):
                        names.append(p)
                own = [t for t in _cell_paths(cell) if "/" in t]
                target = own[0] if own else (
                    line_paths[0] if len(line_paths) == 1 else None)
                if not target:
                    errors.append(f"{rel_md}:{lineno} 符号 `{names[0]}` 未找到所属文件")
                    continue
                if _unavailable(target):
                    continue
                known = {s["name"] for s in sources.get(target, {}).get("symbols", [])}
                for name in names:
                    if name not in known:
                        errors.append(f"{rel_md}:{lineno} 符号不存在 → {name} @ {target}")
    return errors


def _iter_doc_paths():
    docs = sorted(KB.glob("*.md"))
    for d in DOC_DIRS:
        base = ROOT / d
        if base.is_dir():
            docs.extend(sorted(base.rglob("*.md")))
    return docs


def cmd_verify():
    errors = []
    srcs = dict(iter_sources())
    sources = {rel: {"symbols": extract_symbols(p)} for rel, p in srcs.items()}
    doc_count = 0

    for md in _iter_doc_paths():
        text = md.read_text(encoding="utf-8")
        rel_md = md.relative_to(ROOT).as_posix()
        doc_count += 1
        if re.search(r"<!--\s*kb-verify:\s*skip.*?-->", text):
            continue
        errors.extend(_check_doc_tables(md, text, rel_md, sources))
        errors.extend(_check_doc_links(md, text, rel_md))

    if errors:
        print(f"[verify] 发现 {len(errors)} 处断链：", file=sys.stderr)
        for e in errors:
            print(f"  {e}", file=sys.stderr)
        return 1

    print(f"[verify] 通过。检查了 {len(srcs)} 个源文件、{doc_count} 份文档，无断链。")
    return 0


def cmd_verify_requirements():
    """校验需求文档，实现见 tools/req_check.py（按职责拆分，避免单文件超 800 行）。"""
    import req_check
    return req_check.verify()


def main(argv=None):
    ap = argparse.ArgumentParser(description="项目知识库同步工具")
    g = ap.add_mutually_exclusive_group(required=True)
    g.add_argument("--check", action="store_true", help="检测源码漂移")
    g.add_argument("--update", action="store_true", help="重建符号表与 manifest")
    g.add_argument("--verify", action="store_true", help="校验知识库断链")
    g.add_argument("--verify-requirements", action="store_true",
                   help="校验需求文档编号、验收标准、锚点与索引")
    g.add_argument("--ack-remind", action="store_true",
                   help="清除「未同步次数」与提醒状态")
    args = ap.parse_args(argv)
    if args.update:
        return cmd_update()
    if args.check:
        return cmd_check()
    if args.verify_requirements:
        return cmd_verify_requirements()
    if args.ack_remind:
        return cmd_ack()
    return cmd_verify()


if __name__ == "__main__":
    sys.exit(main())