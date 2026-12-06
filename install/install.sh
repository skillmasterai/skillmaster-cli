#!/bin/sh
# Installs the SkillMaster AI CLI on macOS and Linux.
#
# The artifact names, the checksum file and this script's behaviour are specified in
# skillmaster-cli/RELEASE.md §7; that document is the authority, this file is the implementation.
#
# **Picking the package is deterministic work, so it is done here rather than by a person or a
# model.** An architecture this script does not recognise is a refusal, not a guess: it used to fall
# back to amd64 "because Apple Silicon runs x86_64 under Rosetta 2", but macOS only ever reports
# `arm64` or `x86_64`, so that branch was unreachable — and everything that does reach it (i686,
# armv7l, riscv64, s390x) cannot execute an amd64 binary at all. Installing one there replaced a
# working command with a file that cannot exec.
set -eu

BASE_URL="${SKILLMASTER_DL_URL:-https://dl.skillmasterai.com}"
# An override exists for testing and for a mirror; the default is the only address users see.

say() { printf '%s\n' "$*"; }
# **Own the name.** An exported `tmp` from the caller's shell must not be reported as this run's
# directory before mktemp has run.
tmp=""
die() { printf 'install: %s\n' "$*" >&2; if [ -n "${tmp:-}" ]; then printf '（临时文件留在 %s）\n' "$tmp" >&2; fi; exit 1; }

# `set -u` turns a missing HOME into `install.sh: 17: HOME: parameter not set` — no `install:`
# prefix, no hint at what to do. Agent sandboxes run this with a stripped environment, so say it.
# A caller that supplies `SKILLMASTER_INSTALL_DIR` does not need HOME at all, which is why this is
# a check rather than `${HOME:?}`: that form would refuse the very case it should accept.
if [ -z "${SKILLMASTER_INSTALL_DIR:-}" ] && [ -z "${HOME:-}" ]; then
  die "HOME 没有设置，无法决定安装目录（设 SKILLMASTER_INSTALL_DIR 也可以）"
fi
INSTALL_DIR="${SKILLMASTER_INSTALL_DIR:-$HOME/.local/bin}"

# **Pin https only when the base is https.** The override exists for mirrors and for local test
# servers; `--proto '=https'` on an `http://` override refuses every download, which is how the
# published script and the install page would disagree about what a mirror may be.
case "$BASE_URL" in
  https://*) proto="--proto =https --proto-redir =https" ;;
  *) proto="" ;;
esac

# --- 1. Pick the package -----------------------------------------------------

system="$(uname -s)"
machine="$(uname -m)"

case "$system" in
  Darwin) os=darwin ;;
  Linux)  os=linux ;;
  *) die "不支持的系统：${system}（这个脚本只装 macOS 与 Linux；Windows 用 install.ps1）" ;;
esac

case "$machine" in
  arm64|aarch64) arch=arm64 ;;
  x86_64|amd64)  arch=amd64 ;;
  *)
    die "认不出架构「${machine}」，没有为它构建的包。产物清单与手工安装步骤见 ${BASE_URL%/}/skillmaster.md —— 如果那边也没有，这个平台暂时装不了。"
    ;;
esac

artifact="skillmaster_${os}_${arch}.tar.gz"

# --- 2. Fetch the package and the checksums ---------------------------------

command -v curl >/dev/null 2>&1 || die "需要 curl（没有它下不了包）"

# **An explicit template.** In the agent sandboxes this installer runs in, `mktemp -d` without one
# asks macOS for the per-user temp directory (`/var/folders/...`), which the sandbox refuses; a
# template under `$TMPDIR` (the writable one the sandbox provides) is what works.
tmp="$(mktemp -d "${TMPDIR:-/tmp}/skillmaster-install.XXXXXX")" ||
  die "建不了临时目录：${TMPDIR:-/tmp}（如果沙箱拒绝了这次写入，请在你自己的终端里重新运行这条命令）"
# **No cleanup trap** (ADR 0250): deleting the temp directory is a file delete, and a sandbox stops
# to ask about it. The directory stays under $TMPDIR for the OS to clear; nothing of the person's is
# in it.
# **In-place copy is not atomic.** If the process is killed while `cp` is writing, the installed
# binary can be half a file with no backup. Say that instead of leaving a silent broken command.
trap 'say "安装被中断；如果 $INSTALL_DIR/skmr 已存在，它可能不完整，请重跑安装。" >&2; exit 130' INT TERM

say "下载 $BASE_URL/$artifact"
# No `--retry-all-errors`: it needs curl 7.71, and the machines most likely to run this are the
# oldest ones. A 404 is not retried either way; `--retry` already covers the transient cases.
curl $proto -fsSL --retry 3 --retry-delay 2 -o "$tmp/$artifact" "$BASE_URL/$artifact" ||
  die "下载失败：$BASE_URL/${artifact}（网络，或这个平台暂时没有产物）"
# **A caller that already verified the manifest passes it in.** The page verifies a signed
# `checksums.txt` and then runs this script; without this, the script would download a fresh
# copy from the same origin and the signed one would protect nothing.
sums="${SKILLMASTER_CHECKSUMS:-}"
if [ -n "$sums" ]; then
  [ -f "$sums" ] || die "SKILLMASTER_CHECKSUMS 指向的文件不存在：$sums"
else
  sums="$tmp/checksums.txt"
  curl $proto -fsSL --retry 3 --retry-delay 2 -o "$sums" "$BASE_URL/checksums.txt" ||
    die "下载失败：$BASE_URL/checksums.txt"
fi

# --- 3. Check the checksum ---------------------------------------------------

want="$(awk -v name="$artifact" '$2 == name { print $1 }' "$sums")"
[ -n "$want" ] || die "checksums.txt 里没有 $artifact 这一行"

if command -v sha256sum >/dev/null 2>&1; then
  got="$(sha256sum "$tmp/$artifact" | awk '{ print $1 }')"
elif command -v shasum >/dev/null 2>&1; then
  got="$(shasum -a 256 "$tmp/$artifact" | awk '{ print $1 }')"
else
  die "需要 sha256sum 或 shasum 来核对校验和"
fi

[ "$want" = "$got" ] || die "校验和不符：${artifact}（期望 ${want}，实际 ${got}）——已停止，没有安装"
say "校验和正确"

# --- 4. Unpack and install ---------------------------------------------------

tar -xzf "$tmp/$artifact" -C "$tmp" || die "解包失败：$artifact"

mkdir -p "$INSTALL_DIR" || die "建不了安装目录：$INSTALL_DIR"
# **Later lines are commands a person or an agent will paste.** A relative override would stop
# meaning the same thing after `cd`, and an unquoted path with a space would split into two words.
resolved="$(cd "$INSTALL_DIR" && pwd)" || die "解析不了安装目录：$INSTALL_DIR"
INSTALL_DIR="$resolved"
# **Write the executable in place first.** A sandbox can allow writing a file and still refuse to
# rename over an existing one: replacing a name needs the delete the allowlist deliberately omits
# (WorkBuddy 5.8.6, measured 2026-11-11) — and this installer is often run by an agent. The
# `--version` probe below runs after this, and no skmr process is running while it runs.
# The staged + rename form stays as a fallback for the case where writing over a busy executable is
# refused (Linux `ETXTBSY`); outside a sandbox it is the more atomic of the two.
if ! cp "$tmp/skmr" "$INSTALL_DIR/skmr" 2>/dev/null; then
  cp "$tmp/skmr" "$INSTALL_DIR/skmr.new" ||
    die "复制失败：$INSTALL_DIR（如果这次执行被沙箱拒绝，请在你自己的终端里重新运行这条命令；如果写下了半成品，它在 $INSTALL_DIR/skmr.new，$INSTALL_DIR/skmr 也可能只写了一半）"
  chmod 755 "$INSTALL_DIR/skmr.new" ||
    die "改不了 $INSTALL_DIR/skmr.new 的权限：如果这次执行被沙箱拒绝，请在你自己的终端里重新运行这条命令（暂存文件留在 $INSTALL_DIR/skmr.new）"
  mv -f "$INSTALL_DIR/skmr.new" "$INSTALL_DIR/skmr" ||
    die "写不进 $INSTALL_DIR/skmr，也改不了名：如果这次执行被沙箱拒绝，请在你自己的终端里重新运行这条命令（暂存文件留在 $INSTALL_DIR/skmr.new；$INSTALL_DIR/skmr 也可能只写了一半）"
else
  chmod 755 "$INSTALL_DIR/skmr" ||
    die "改不了 $INSTALL_DIR/skmr 的权限：如果这次执行被沙箱拒绝，请在你自己的终端里重新运行这条命令"
fi

# --- 5. Say what to do next ---------------------------------------------------

say ""
say "已安装到 $INSTALL_DIR/skmr"

case ":$PATH:" in
  *":$INSTALL_DIR:"*) ;;
  *)
    say ""
    say "$INSTALL_DIR 不在 PATH 里。把它加进去（选你用的 shell）："
    say "  echo 'export PATH=\"$INSTALL_DIR:\$PATH\"' >> ~/.zshrc    # 或 ~/.bashrc"
    say "  然后重开一个终端。"
    ;;
esac

say ""
"$INSTALL_DIR/skmr" --version || die "装好了但跑不起来：$INSTALL_DIR/skmr --version"

# --- 8. Offer to configure the agent sandboxes ------------------------------
#
# **The installer prints; it never reads a terminal.** A consent prompt on `/dev/tty` cannot be
# answered here, and a prompt nobody sees is worse than a sentence. Whether to run `self doctor --fix`
# is the user's decision; a person running it gives consent by running it. The keys, paths and
# backups stay in `skmr self doctor --fix` (ADR 0186). No `/dev/tty`, no `[Y/n]`, and a failed read can
# never be taken as "yes".
#
# **Only print this when there is something to configure.** A terminal-only user with none of these
# tools installed should not be handed a security question about them.
has_clients() {
  # No HOME, no client directories to look at — and `set -u` would abort on the first `$HOME` below.
  [ -n "${HOME:-}" ] || return 1
  for dir in \
    "$HOME/.workbuddy" \
    "${CLAUDE_CONFIG_DIR:-$HOME/.claude}" \
    "${CODEX_HOME:-$HOME/.codex}" \
    "$HOME/.gemini" \
    "$HOME/.cursor" \
    "$HOME/.config/devin" \
    "$HOME/.config/zed" \
    "${COPILOT_HOME:-$HOME/.copilot}"
  do
    if [ -d "$dir" ]; then
      return 0
    fi
  done
  return 1
}

print_sandbox_step() {
  say ""
  say "可选：让 SkillMaster AI 在这些 AI 工具里正常干活，不用每次用都弹窗问你。"
  say "这一步不会自动执行；是否执行由你决定，并且请在你自己的终端里运行。"
  say ""
  say "先看会改什么："
  say "  \"$INSTALL_DIR/skmr\" self doctor --fix --dry-run"
  say "确认后再运行："
  say "  \"$INSTALL_DIR/skmr\" self doctor --fix"
  say "以后想撤回条目："
  say "  \"$INSTALL_DIR/skmr\" self doctor --fix --undo"
  say "（为放行打开的开关不会还原，输出也会说明；Codex 与 Gemini 的例外也以 --dry-run 的输出为准。）"
}

if has_clients; then
  print_sandbox_step
else
  say ""
  say "没有检测到带沙箱配置的 AI 工具（Claude Code、WorkBuddy、Codex 等）。"
  say "如果你用的是 Cline、Aider 这类，运行 \"$INSTALL_DIR/skmr\" self doctor --fix 会打印替代做法。"
fi

say ""
say "客户端默认最多每 24 小时检查一次更新，下载的更新包按 checksums.txt 校验。"
say "不想自动更新：在 shell 配置里设 SKILLMASTER_AUTO_UPDATE=0。"

say ""
say "登录检查本身也可能触发每天最多一次的上报（只有状态和枚举，没有路径、正文或设备标识；SKILLMASTER_REPORT=0 可关）。"
say "然后确认登录："
say "  \"$INSTALL_DIR/skmr\" auth status --brief"
say "  stdout 只有「已登录」或「未登录」；未登录时退出码 1；凭据失效（未认证/闲置/到期/被撤销）4；其他原因看 stderr。stdout 为空说明连状态都没拿到，不要当成未登录。未登录就运行下面这条，把打印的链接交给用户点批准："
say "  \"$INSTALL_DIR/skmr\" auth login"
say "  想看账号/设备/到期，由用户自己运行 \"$INSTALL_DIR/skmr\" auth status；安装流程不要展开这些信息。"
say ""
say "下一步（可选）：把守则写进 Agent 每次新会话都会读的全局说明，让 Skill 在需要时被想起。"
say "先问用户这个文件在哪（让用户或 Agent 给出路径，不要猜）；只改那一个文件。"
say "把正文给用户看（\"$INSTALL_DIR/skmr\" self rule print 的 stdout），并用用户听得懂的话说明："
say "  写了以后，新开对话会先在用户加过的 Skill 里找最合适的；不够用时从精选技能里挑候选；涉及个人隐私会先问；"
say "  它只是文字说明，不改权限、不含可执行代码；写前备份，随时可以关掉。"
say "  上报：CLI 每天最多一次把「这台机器默认位置有没有守则」报给平台，只有状态和枚举（哪个 Agent、是否存在、版本、是否拒绝、CLI 版本、操作系统），没有路径、正文或设备标识；设 SKILLMASTER_REPORT=0 可关。"
say "等用户明确同意后再写；用户不想开就停在这里，并运行 \"$INSTALL_DIR/skmr\" self rule decline，以后不再自动问。"
say "  取正文：\"$INSTALL_DIR/skmr\" self rule print    # 只把 stdout 写进文件"
say "  回读：\"$INSTALL_DIR/skmr\" self rule check <路径>    # 要看到「当前」且没有旧段"
say "  让 Agent 写之前先备份；Cursor 的 .mdc 先写好 frontmatter，写完让用户重载窗口，项目要在主目录下。"
say "写守则不需要登录。"
say ""
say "新人引导（问一次）：装完问一句「要不要走一遍新人引导（约 10 分钟）？」；有提问控件就用「现在开始（推荐）」/「以后再说」，没有就用文字问；用户不想走就停，不要替他决定。想走就让他新开一个会话，把这句话粘进去："
say "  带我走一遍 SkillMaster AI 的新人引导"
say "  （引导在新会话里走；当前会话不用跑 startup。）"
say "云端 / 远程 Agent（每开一个会话就是新环境）不在这一版的安装范围：请换一台本地电脑或本机 Agent。"
