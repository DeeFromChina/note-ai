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

发布 Note AI 新版本到 GitHub。脚本会运行测试、同步 README 版本号，
在 release/<tag> 分支提交改动，创建 Pull Request 并以 squash 方式合并到
main，然后在合并结果上打 tag 并推送，由 GitHub Actions 构建安装包。

仓库启用了分支保护规则（protect-main），因此代码变更必须经 Pull Request
合并；tag 受 protect-release-tags 保护，推送需要管理员权限。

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
command -v curl >/dev/null 2>&1 || die "未找到 curl（创建与合并 Pull Request 需要）"
command -v python3 >/dev/null 2>&1 || die "未找到 python3（解析 GitHub API 响应需要）"

GIT_NET_OPTS_STR=""
GITHUB_CANDIDATE_IPS=(140.82.112.3 140.82.113.3 140.82.114.3 140.82.121.3 140.82.112.4)

git_net() {
  if [ -n "$GIT_NET_OPTS_STR" ]; then
    git -c "$GIT_NET_OPTS_STR" "$@"
  else
    git "$@"
  fi
}

API_BASE="https://api.github.com/repos/${REPO_SLUG}"
API_CURL_CONFIG=""

api_cleanup() {
  if [ -n "$API_CURL_CONFIG" ] && [ -f "$API_CURL_CONFIG" ]; then
    rm -f "$API_CURL_CONFIG"
    API_CURL_CONFIG=""
  fi
}
trap api_cleanup EXIT

load_api_token() {
  if [ -n "${GITHUB_TOKEN:-}" ]; then
    API_TOKEN="$GITHUB_TOKEN"
    return 0
  fi
  if [ -n "${GH_TOKEN:-}" ]; then
    API_TOKEN="$GH_TOKEN"
    return 0
  fi
  local cred
  cred="$(printf 'protocol=https\nhost=github.com\n\n' | git credential fill 2>/dev/null || true)"
  API_TOKEN="$(printf '%s\n' "$cred" | sed -n 's/^password=//p')"
  [ -n "$API_TOKEN" ] || return 1
  return 0
}

api_setup() {
  if ! load_api_token; then
    die "未找到 GitHub 凭据。请设置 GITHUB_TOKEN 环境变量，或先用 git 完成一次带凭据的推送"
  fi
  API_CURL_CONFIG="$(mktemp)"
  chmod 600 "$API_CURL_CONFIG"
  {
    printf 'header = "Authorization: Bearer %s"\n' "$API_TOKEN"
    printf 'header = "Accept: application/vnd.github+json"\n'
    printf 'header = "X-GitHub-Api-Version: 2022-11-28"\n'
    printf 'user-agent = "note-ai-release-script"\n'
  } >"$API_CURL_CONFIG"
}

api() {
  local method="$1" path="$2" body="${3:-}"
  local url="${API_BASE}${path}"
  local out
  if [ -n "$body" ]; then
    out="$(curl -sS -X "$method" -K "$API_CURL_CONFIG" -d "$body" "$url" 2>&1)"
  else
    out="$(curl -sS -X "$method" -K "$API_CURL_CONFIG" "$url" 2>&1)"
  fi
  printf '%s' "$out"
}

pr_find_open() {
  local head="$1"
  api GET "/pulls?state=open&head=${REPO_SLUG%%/*}:${head}" \
    | python3 -c "
import sys,json
try:
    d=json.load(sys.stdin)
except Exception:
    sys.exit(0)
if isinstance(d,list):
    for p in d:
        if p.get('head',{}).get('ref')=='${head}':
            print(p['number']); break
" 2>/dev/null || true
}

pr_create() {
  local head="$1" title="$2" body="$3"
  api POST "/pulls" "$(python3 -c "
import json,sys
print(json.dumps({'title':sys.argv[1],'head':sys.argv[2],'base':sys.argv[3],'body':sys.argv[4]}))
" "$title" "$head" "$RELEASE_BRANCH" "$body")" \
    | python3 -c "
import sys,json
try:
    d=json.load(sys.stdin)
except Exception:
    sys.exit(0)
if isinstance(d,dict) and d.get('number'):
    print(d['number'])
elif isinstance(d,dict) and d.get('message'):
    sys.stderr.write(d['message']+'\n')
" 2>/dev/null || true
}

pr_merge_squash() {
  local number="$1" title="$2"
  api PUT "/pulls/${number}/merge" "$(python3 -c "
import json,sys
print(json.dumps({'merge_method':'squash','commit_title':sys.argv[1]}))
" "$title")" \
    | python3 -c "
import sys,json
try:
    d=json.load(sys.stdin)
except Exception:
    print('false'); sys.exit(0)
print('true' if d.get('merged') else 'false')
" 2>/dev/null || printf 'false'
}

wait_pr_mergeable() {
  local number="$1" tries="${2:-10}" i state
  for ((i=1; i<=tries; i++)); do
    state="$(api GET "/pulls/${number}" | python3 -c "
import sys,json
try:
    d=json.load(sys.stdin)
except Exception:
    sys.exit(0)
print(d.get('mergeable_state','unknown'))
" 2>/dev/null || true)"
    case "$state" in
      clean|unstable|has_hooks) return 0 ;;
      dirty) return 1 ;;
    esac
    sleep 3
  done
  return 0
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
if [ "$branch" != "$RELEASE_BRANCH" ]; then
  case "$branch" in
    release/*)
      log "当前在发布分支 ${branch}，切回 ${RELEASE_BRANCH} 后继续"
      git checkout "$RELEASE_BRANCH"
      ;;
    *)
      die "当前分支是 ${branch}，发布需要切到 ${RELEASE_BRANCH}"
      ;;
  esac
fi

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
  log "演练模式: 不提交、不打 tag、不推送、不创建 PR"
  log "将会执行: 新建 release/${new_tag} -> 更新 README -> git commit"
  log "           -> 推送 release/${new_tag} -> 创建 PR -> squash 合并到 ${RELEASE_BRANCH}"
  log "           -> 同步本地 ${RELEASE_BRANCH} -> git tag -a ${new_tag} -> 推送 tag"
  exit 0
fi

if [ "$ASSUME_YES" -eq 0 ]; then
  printf '[release] 确认发布 v%s 到 %s（通过 Pull Request 合并）? [y/N] ' "$VERSION" "$REPO_SLUG"
  if ! read -r reply; then
    printf '\n'
    die "无法读取确认输入（非交互环境请加 -y 跳过确认）"
  fi
  case "$reply" in
    y|Y|yes|YES) ;;
    *) die "已取消发布" ;;
  esac
fi

api_setup

release_branch="release/${new_tag}"
pr_title="chore(release): v${VERSION}"
pr_body="发布 v${VERSION}。由 release.sh 自动创建。"

if [ "$recover_mode" -eq 0 ]; then
  log "创建发布分支 ${release_branch}"
  git_net fetch "$REMOTE" "$RELEASE_BRANCH" >/dev/null 2>&1 || true
  git checkout -B "$release_branch" "$RELEASE_BRANCH"

  update_readme "$VERSION"
  if [ -f README.md ]; then
    git add README.md
  fi
  if ! git diff --cached --quiet; then
    git commit -m "$pr_title"
  else
    log "README.md 无变化，跳过提交"
  fi

  log "推送发布分支 ${release_branch}"
  git_net push -u "$REMOTE" "$release_branch"

  pr_number="$(pr_find_open "$release_branch")"
  if [ -z "$pr_number" ]; then
    log "创建 Pull Request"
    pr_number="$(pr_create "$release_branch" "$pr_title" "$pr_body")"
  else
    log "复用已存在的 Pull Request #${pr_number}"
  fi
  [ -n "$pr_number" ] || die "创建 Pull Request 失败，请检查凭据权限（需要 repo 权限）"
  log "Pull Request: https://github.com/${REPO_SLUG}/pull/${pr_number}"

  log "等待 PR 可合并"
  wait_pr_mergeable "$pr_number" || die "PR 存在合并冲突，请手动解决后重试"

  log "squash 合并 PR #${pr_number}"
  merged="$(pr_merge_squash "$pr_number" "$pr_title")"
  [ "$merged" = "true" ] || die "PR 合并失败（可能被分支保护规则阻止），请到 GitHub 页面检查"

  log "切回 ${RELEASE_BRANCH} 并同步远端"
  git checkout "$RELEASE_BRANCH"
  git_net pull --ff-only "$REMOTE" "$RELEASE_BRANCH" \
    || die "同步 ${RELEASE_BRANCH} 失败，请手动 git pull 后重试"

  log "在合并后的提交上创建 tag"
  git tag -a "$new_tag" -m "Note AI v${VERSION}"
else
  log "续推模式: 复用已有 tag ${new_tag}"
fi

log "推送 tag ${new_tag}"
if ! git_net push "$REMOTE" "$new_tag"; then
  die "tag 推送失败。网络恢复后重新执行 ./release.sh ${VERSION} 即可续推，无需重新打 tag"
fi

if [ "$recover_mode" -eq 0 ] && [ -n "${release_branch:-}" ]; then
  log "清理本地发布分支 ${release_branch}"
  git branch -D "$release_branch" >/dev/null 2>&1 || true
fi

log "发布已触发，GitHub Actions 正在构建安装包"
log "进度: https://github.com/${REPO_SLUG}/actions"
log "版本页: https://github.com/${REPO_SLUG}/releases/tag/${new_tag}"