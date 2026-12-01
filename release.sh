#!/usr/bin/env bash
set -euo pipefail

REPO_SLUG="${REPO_SLUG:-DeeFromChina/note-ai}"
RELEASE_BRANCH="${RELEASE_BRANCH:-main}"
REMOTE="${REMOTE:-origin}"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$SCRIPT_DIR"

VERSION=""
BUMP="patch"
DRY_RUN=0
SKIP_TESTS=0
ASSUME_YES=0

usage() {
  cat <<'EOF'
用法: ./release.sh [版本号] [选项]

发布 Note AI 新版本到 GitHub。脚本会运行测试、同步 README 版本号、
创建并推送 tag，由 GitHub Actions 构建安装包并发布 Release。

参数:
  版本号             可选，形如 0.2.0（不带 v 前缀）。省略时按 --bump 规则自增。

选项:
  --bump <类型>      省略版本号时的自增规则: patch | minor | major（默认 patch）
  --skip-tests       跳过 go test
  --dry-run          只打印将要执行的步骤，不提交、不打 tag、不推送
  -y, --yes          跳过交互确认
  -h, --help         显示帮助

示例:
  ./release.sh                 # 在当前最新 tag 基础上自增 patch 版本
  ./release.sh --bump minor    # 自增 minor 版本
  ./release.sh 0.2.0           # 发布指定版本
  ./release.sh 0.2.0 --dry-run # 演练，不产生任何远端变更
EOF
}

log() { printf '[release] %s\n' "$*"; }
die() { printf '[release] 错误: %s\n' "$*" >&2; exit 1; }

while [ $# -gt 0 ]; do
  case "$1" in
    -h|--help) usage; exit 0 ;;
    --bump)
      [ $# -ge 2 ] || die "--bump 需要一个值: patch | minor | major"
      BUMP="$2"; shift 2 ;;
    --skip-tests) SKIP_TESTS=1; shift ;;
    --dry-run) DRY_RUN=1; shift ;;
    -y|--yes) ASSUME_YES=1; shift ;;
    -*) die "未知选项: $1" ;;
    *)
      [ -z "$VERSION" ] || die "只能指定一个版本号"
      VERSION="$1"; shift ;;
  esac
done

command -v git >/dev/null 2>&1 || die "未找到 git"

GIT_NET_OPTS_STR=""
GITHUB_CANDIDATE_IPS=(140.82.112.3 140.82.113.3 140.82.114.3 140.82.121.3 140.82.112.4)

git_net() {
  if [ -n "$GIT_NET_OPTS_STR" ]; then
    git -c "$GIT_NET_OPTS_STR" "$@"
  else
    git "$@"
  fi
}

probe_resolve_ip() {
  local ip
  for ip in "${GITHUB_CANDIDATE_IPS[@]}"; do
    if curl -s -o /dev/null --max-time 6 --resolve "github.com:443:${ip}" https://github.com; then
      printf '%s' "$ip"
      return 0
    fi
  done
  return 1
}

ensure_remote_reachable() {
  local ip
  if git_net -c http.lowSpeedLimit=1000 -c http.lowSpeedTime=15 \
      ls-remote --tags "$REMOTE" >/dev/null 2>&1; then
    return 0
  fi
  log "直连失败，检测是否为 DNS 污染"
  if ip="$(probe_resolve_ip)"; then
    log "改用直连 IP ${ip}（绕过 DNS 污染）"
    GIT_NET_OPTS_STR="http.curloptResolve=github.com:443:${ip}"
    if git_net ls-remote --tags "$REMOTE" >/dev/null 2>&1; then
      return 0
    fi
  fi
  return 1
}

bump_version() {
  local base="$1" kind="$2"
  local major minor patch
  IFS='.' read -r major minor patch <<<"$base"
  major=$((10#$major))
  minor=$((10#$minor))
  patch=$((10#$patch))
  case "$kind" in
    patch) patch=$((patch + 1)) ;;
    minor) minor=$((minor + 1)); patch=0 ;;
    major) major=$((major + 1)); minor=0; patch=0 ;;
    *) die "--bump 只支持 patch | minor | major，收到: $kind" ;;
  esac
  printf '%s.%s.%s' "$major" "$minor" "$patch"
}

version_gt() {
  local l1 l2 l3 r1 r2 r3
  IFS='.' read -r l1 l2 l3 <<<"$1"
  IFS='.' read -r r1 r2 r3 <<<"$2"
  l1=$((10#$l1)); l2=$((10#$l2)); l3=$((10#$l3))
  r1=$((10#$r1)); r2=$((10#$r2)); r3=$((10#$r3))
  if [ "$l1" -ne "$r1" ]; then
    if [ "$l1" -gt "$r1" ]; then return 0; else return 1; fi
  fi
  if [ "$l2" -ne "$r2" ]; then
    if [ "$l2" -gt "$r2" ]; then return 0; else return 1; fi
  fi
  if [ "$l3" -gt "$r3" ]; then return 0; fi
  return 1
}

pick_latest_version() {
  local local_tags="$1" remote_tags="$2" best="" candidate
  for candidate in $(printf '%s\n' "$local_tags" "$remote_tags" | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$'); do
    candidate="${candidate#v}"
    if [ -z "$best" ] || version_gt "$candidate" "$best"; then
      best="$candidate"
    fi
  done
  printf '%s' "$best"
}

file_mode() {
  local file="$1" mode=""
  if mode="$(stat -f '%Lp' "$file" 2>/dev/null)" && [ -n "$mode" ]; then
    printf '%s' "$mode"
    return 0
  fi
  if mode="$(stat -c '%a' "$file" 2>/dev/null)" && [ -n "$mode" ]; then
    printf '%s' "$mode"
    return 0
  fi
  return 1
}

validate_version() {
  local value="$1"
  [[ "$value" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "版本号格式应为 0.2.0 这样的三段数字，收到: $value"
}

update_readme() {
  local file="README.md" version="$1"
  if [ ! -f "$file" ]; then
    log "警告: 未找到 README.md，跳过版本号同步"
    return 0
  fi
  if ! grep -qE '当前版本 v[0-9]+\.[0-9]+\.[0-9]+' "$file"; then
    log "警告: README.md 中未找到「当前版本 vX.Y.Z」，跳过同步"
    return 0
  fi
  local tmp original_mode
  original_mode="$(file_mode "$file" || true)"
  tmp="$(mktemp)"
  sed -E "s/(当前版本 v)[0-9]+\.[0-9]+\.[0-9]+/\1${version}/" "$file" >"$tmp"
  if [ -n "$original_mode" ]; then
    chmod "$original_mode" "$tmp" 2>/dev/null || true
  fi
  mv "$tmp" "$file"
  log "已更新 README.md 版本号为 v${version}"
}

log "仓库: ${REPO_SLUG}  分支: ${RELEASE_BRANCH}  远端: ${REMOTE}"

branch="$(git rev-parse --abbrev-ref HEAD)"
[ "$branch" = "$RELEASE_BRANCH" ] || die "当前分支是 ${branch}，发布需要切到 ${RELEASE_BRANCH}"

if [ -n "$(git status --porcelain)" ]; then
  git status --short
  die "工作区有未提交改动，请先提交或暂存后再发布"
fi

log "检查远端连通性"
remote_tags=""
remote_names=""
if ensure_remote_reachable; then
  remote_tags="$(git_net ls-remote --tags "$REMOTE" 2>/dev/null || true)"
  remote_names="$(printf '%s\n' "$remote_tags" | sed -n 's|.*refs/tags/||p' | grep -v '\^{}' || true)"
elif [ "$DRY_RUN" -eq 1 ]; then
  log "警告: 无法连接远端，跳过远端 tag 校验（演练模式继续）"
else
  die "无法连接远端 ${REMOTE}。请检查网络或代理后再发布"
fi

local_tags="$(git tag --list 'v*')"
current_version="$(pick_latest_version "$local_tags" "$remote_names")"
if [ -n "$current_version" ]; then
  log "当前最新版本: v${current_version}（取本地与远端较大者）"
else
  current_version="0.0.0"
  log "未发现已有 tag，从 0.0.0 起算"
fi

if [ -z "$VERSION" ]; then
  VERSION="$(bump_version "$current_version" "$BUMP")"
  log "按 ${BUMP} 规则自增得到版本号: ${VERSION}"
fi
validate_version "$VERSION"

new_tag="v${VERSION}"

if printf '%s\n' "$remote_names" | grep -qFx "${new_tag}"; then
  log "远端已存在 tag ${new_tag}，该版本已发布，无需重复发布"
  exit 0
fi

recover_mode=0
if git rev-parse -q --verify "refs/tags/${new_tag}" >/dev/null 2>&1; then
  tag_commit="$(git rev-list -n 1 "refs/tags/${new_tag}")"
  head_commit="$(git rev-parse HEAD)"
  if [ "$tag_commit" = "$head_commit" ]; then
    recover_mode=1
    log "本地 tag ${new_tag} 已指向当前提交，进入续推模式（跳过提交与打 tag）"
  else
    die "本地已存在 tag ${new_tag} 且指向其他提交，请先删除该 tag 后重试"
  fi
fi

if [ "$recover_mode" -eq 0 ] && [ -n "$current_version" ] && [ "$current_version" != "0.0.0" ] \
   && ! version_gt "$VERSION" "$current_version"; then
  die "新版本 ${VERSION} 不大于当前最新版本 ${current_version}，请指定更高的版本号"
fi

log "即将发布 v${VERSION}（当前 v${current_version}）"

if [ "$SKIP_TESTS" -eq 0 ]; then
  log "运行 go test ./..."
  ( cd go && go test ./... )
else
  log "已跳过测试"
fi

if [ "$DRY_RUN" -eq 1 ]; then
  log "演练模式: 不提交、不打 tag、不推送"
  log "将会执行: 更新 README -> git commit -> git tag -a ${new_tag} -> git push ${REMOTE} ${RELEASE_BRANCH} -> git push ${REMOTE} ${new_tag}"
  exit 0
fi

if [ "$ASSUME_YES" -eq 0 ]; then
  printf '[release] 确认发布 v%s 到 %s? [y/N] ' "$VERSION" "$REPO_SLUG"
  if ! read -r reply; then
    printf '\n'
    die "无法读取确认输入（非交互环境请加 -y 跳过确认）"
  fi
  case "$reply" in
    y|Y|yes|YES) ;;
    *) die "已取消发布" ;;
  esac
fi

if [ "$recover_mode" -eq 0 ]; then
  update_readme "$VERSION"
  if [ -f README.md ]; then
    git add README.md
  fi
  if ! git diff --cached --quiet; then
    git commit -m "chore(release): v${VERSION}"
  else
    log "README.md 无变化，跳过提交"
  fi

  git tag -a "$new_tag" -m "Note AI v${VERSION}"
  log "已创建 tag ${new_tag}"
else
  log "续推模式: 复用已有 tag ${new_tag}"
fi

log "推送分支 ${RELEASE_BRANCH}"
git_net push "$REMOTE" "$RELEASE_BRANCH"
log "推送 tag ${new_tag}"
if ! git_net push "$REMOTE" "$new_tag"; then
  die "tag 推送失败。网络恢复后重新执行 ./release.sh ${VERSION} 即可续推，无需重新打 tag"
fi

log "发布已触发，GitHub Actions 正在构建安装包"
log "进度: https://github.com/${REPO_SLUG}/actions"
log "版本页: https://github.com/${REPO_SLUG}/releases/tag/${new_tag}"