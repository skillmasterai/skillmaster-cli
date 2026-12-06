# Installs the SkillMaster AI CLI on Windows.
#
# **This file starts with a UTF-8 BOM, and it has to.** Windows PowerShell 5.1 decodes a BOM-less
# script with the system ANSI codepage — GBK on a Chinese Windows — so the messages below arrive
# as mojibake and a stray byte can break the parse. PowerShell 7 and the CI parser assume UTF-8
# and will not notice if the BOM is removed; the syntax job of `ci.yml` checks the first three
# bytes for that reason. Do not strip it, and do not "fix" the file by saving it as ANSI.
#
# The artifact names, the checksum file and this script's behaviour are specified in
# skillmaster-cli/RELEASE.md §7; that document is the authority, this file is the implementation.
#
# **Picking the package is deterministic work, so it is done here rather than by a person or a
# model.** An architecture this script does not recognise is a refusal, not a guess: 32-bit Windows
# (`x86`) cannot run an amd64 binary, and Windows on ARM gets a real arm64 package, so there is
# nothing left for a fallback to rescue.
#
# Usage: see https://dl.skillmasterai.com/skillmaster.md — the page downloads this file, checks it
# against the signed manifest and then runs it. Do not advertise `irm … | iex` here: PowerShell 5.1
# decodes a response with no charset as ISO-8859-1, so the Chinese below would arrive as mojibake
# even with the BOM (the BOM fixes reading the file, not decoding a string from the wire).
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

# Windows PowerShell 5.1 on .NET Framework 4.5/4.6 negotiates SSL3|TLS1.0 by default, and the
# download host speaks TLS 1.2 and 1.3 only — the first request would die as a generic
# "underlying connection was closed". Harmless on PowerShell 7, where this is already on.
try {
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
} catch { }

# **The BOM fixes parsing, not display.** Write-Host goes through the console's output encoding; on
# a Windows whose code page is not 936 (English, Japanese, …) the CJK below renders as `?`. Asking
# the console for UTF-8 is the documented knob for that; `$OutputEncoding` is a different one (it
# governs text sent *to* native processes). Legacy conhost with a non-CJK font may still box glyphs.
try {
    [Console]::OutputEncoding = [System.Text.Encoding]::UTF8
} catch { }

$BaseUrl = if ($env:SKILLMASTER_DL_URL) { $env:SKILLMASTER_DL_URL } else { 'https://dl.skillmasterai.com' }
$InstallDir = if ($env:SKILLMASTER_INSTALL_DIR) { $env:SKILLMASTER_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA 'SkillMaster\bin' }
# **Owned by this script.** A caller's session may have $tmp/$staged set, and strict mode would
# make Die throw on an unset name instead of printing one line.
$tmp = $null
$staged = $null

function Say([string]$Message) { Write-Host $Message }
# **Console, not Write-Error.** Under `$ErrorActionPreference = 'Stop'`, Write-Error is a
# terminating error, so the `exit 1` after it never ran and the user got a multi-line error record
# pointing at this line instead of the one line that says what happened.
function Die([string]$Message) {
    [Console]::Error.WriteLine("install: $Message")
    if ($tmp) { [Console]::Error.WriteLine("（临时文件留在 $tmp）") }
    if ($staged) { [Console]::Error.WriteLine("（暂存文件留在 $staged）") }
    exit 1
}

# **PowerShell 5.1 has no -MaximumRetryCount on Invoke-WebRequest.** A single transient failure on
# a 100 MB package would otherwise end the install; macOS/Linux already retry in curl. Three tries,
# two seconds apart, and the last error still reaches the caller's Die.
function Invoke-WithRetry([scriptblock]$Action) {
    for ($attempt = 1; $attempt -le 3; $attempt++) {
        try { & $Action; return } catch {
            if ($attempt -eq 3) { throw }
            Start-Sleep -Seconds 2
        }
    }
}

# --- 1. Pick the package -----------------------------------------------------

# **`PROCESSOR_ARCHITEW6432` first.** A 32-bit PowerShell on 64-bit Windows reports
# `PROCESSOR_ARCHITECTURE=x86` and puts the real machine type in the WOW64 variable; reading only
# the first would refuse a machine that has a package it can run.
$machine = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }

$arch = switch ($machine) {
    'ARM64' { 'arm64' }
    'AMD64' { 'amd64' }
    default {
        Die "认不出架构「$machine」，没有为它构建的包（32 位 Windows 跑不了 64 位程序）。产物清单与手工安装步骤见 $($BaseUrl.TrimEnd('/'))/skillmaster.md"
    }
}

$artifact = "skillmaster_windows_$arch.zip"

# --- 2. Fetch the package and the checksums ---------------------------------

# **$tmp stays null until the directory exists**, so Die never claims a leftover for a path that
# was never created.
$tmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("skillmaster-install-" + [System.Guid]::NewGuid().ToString('N'))
try {
    New-Item -ItemType Directory -Path $tmpDir -ErrorAction Stop | Out-Null
    $tmp = $tmpDir
} catch { Die "建不了临时目录：$tmpDir（如果沙箱拒绝了这次写入，请在你自己的终端里重新运行这条命令）" }

try {
    Say "下载 $BaseUrl/$artifact"
    try {
        Invoke-WithRetry { Invoke-WebRequest -Uri "$BaseUrl/$artifact" -OutFile (Join-Path $tmp $artifact) -UseBasicParsing }
    } catch {
        Die "下载失败：$BaseUrl/$artifact（网络，或这个平台暂时没有产物）"
    }
    # **A caller that already verified the manifest passes it in.** The page verifies a signed
    # `checksums.txt` and then runs this script; without this, the script would download a fresh
    # copy from the same origin and the signed one would protect nothing.
    $sums = $env:SKILLMASTER_CHECKSUMS
    if ($sums) {
        if (-not (Test-Path $sums)) { Die "SKILLMASTER_CHECKSUMS 指向的文件不存在：$sums" }
    } else {
        # Its own message: a missing checksums.txt says nothing about whether this platform has a
        # package, and naming the package sends the reader after the wrong thing.
        $sums = Join-Path $tmp 'checksums.txt'
        try {
            Invoke-WithRetry { Invoke-WebRequest -Uri "$BaseUrl/checksums.txt" -OutFile $sums -UseBasicParsing }
        } catch {
            Die "下载失败：$BaseUrl/checksums.txt（包下载成功了，缺的是校验和文件）"
        }
    }

    # --- 3. Check the checksum -----------------------------------------------

    $line = Select-String -Path $sums -Pattern "([0-9a-f]{64})\s+$([regex]::Escape($artifact))$" |
        Select-Object -First 1
    if (-not $line) { Die "checksums.txt 里没有 $artifact 这一行" }
    $want = $line.Matches[0].Groups[1].Value

    $got = (Get-FileHash -Algorithm SHA256 -Path (Join-Path $tmp $artifact)).Hash.ToLowerInvariant()
    if ($want -ne $got) { Die "校验和不符：$artifact（期望 $want，实际 $got）——已停止，没有安装" }
    Say "校验和正确"

    # --- 4. Unpack and install ------------------------------------------------

    try { Expand-Archive -Path (Join-Path $tmp $artifact) -DestinationPath $tmp -Force -ErrorAction Stop }
    catch { Die "解包失败：$artifact" }
    # Named failures, so the installer reports a cause the install page can describe instead of
    # a raw PowerShell exception.
    try { New-Item -ItemType Directory -Path $InstallDir -Force -ErrorAction Stop | Out-Null }
    catch { Die "建不了安装目录：$InstallDir" }
    # The lines printed below are commands the user or an agent will paste; a relative override
    # would stop meaning the same thing after a `Set-Location`. Resolve with PowerShell's own
    # provider, not `[IO.Path]::GetFullPath`: the latter uses the process directory (which
    # `Set-Location` need not update) and treats `~` as a literal character.
    $InstallDir = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($InstallDir)

    # **Write the executable in place first.** A sandbox can allow writing a file and still refuse
    # to rename over an existing one; this installer is often run by an agent (on Windows the
    # sandbox story is less tested, but the shape is the same). No skmr.exe is running while this
    # copy happens — the `--version` probe runs after it.
    # In-place copy is not atomic: killing it midway can leave a truncated skmr.exe with no backup,
    # so the failure message below names the install command as the way to redo it.
    # The staged + Replace/Move form is a fallback for a failed copy (a running exe cannot be
    # replaced this way either — `skmr self update` has a helper for that case, this installer does not).
    # Staged inside the install directory, not in %TEMP%: `File.Replace` wraps ReplaceFile, which
    # fails with ERROR_NOT_SAME_DEVICE across volumes.
    # **The archive's entry is `skmr.exe`** (ADR 0113 决定 2), so this is a plain copy.
    $target = Join-Path $InstallDir 'skmr.exe'
    try {
        Copy-Item -Path (Join-Path $tmp 'skmr.exe') -Destination $target -Force -ErrorAction Stop
    } catch {
        # $staged is named only after the copy succeeds, so a failed copy does not point at a file
        # that was never written.
        $candidate = Join-Path $InstallDir ('skmr.exe.new.' + [System.Guid]::NewGuid().ToString('N'))
        try { Copy-Item -Path (Join-Path $tmp 'skmr.exe') -Destination $candidate -Force -ErrorAction Stop }
        catch {
            if (Test-Path $candidate) { Die "复制失败：$InstallDir（如果这次执行被沙箱拒绝，请在你自己的终端里重新运行这条命令；写了一半的暂存文件在 $candidate）" }
            Die "复制失败：$InstallDir（如果这次执行被沙箱拒绝，请在你自己的终端里重新运行这条命令）"
        }
        $staged = $candidate
        try {
            if (Test-Path $target) {
                [System.IO.File]::Replace($staged, $target, $null)
            } else {
                [System.IO.File]::Move($staged, $target)
            }
            # The staged name is gone; a later failure must not point at it.
            $staged = $null
        } catch {
            Die "写不进 $target，也改不了名：如果这次执行被沙箱拒绝，请在你自己的终端里重新运行这条命令（$target 也可能只写了一半）"
        }
    }

    # --- 5. Say what to do next -----------------------------------------------

    # **Through the registry, keeping the value's type.** `[Environment]::GetEnvironmentVariable`
    # reads the user PATH *expanded* and `SetEnvironmentVariable` writes it back as REG_SZ, so
    # `%JAVA_HOME%\bin` turns into whatever it expanded to during the install — or stays literal
    # while Windows never expands it again. Either way that entry stops following its variable and
    # another tool quietly drops off PATH. Read unexpanded, write back as the same kind.
    # **Nothing in here may end the install.** The binary is already in place; a locked-down
    # registry, a missing HKCU\Environment (OpenSubKey returns $null, it does not throw) or
    # ConstrainedLanguage blocking Add-Type would otherwise abort a successful install and report
    # failure after the files are already written. A PATH we could not update is a sentence.
    $key = $null
    try {
        $key = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey('Environment', $true)
        if (-not $key) {
            Say ""
            Say "没能打开用户 PATH（HKCU\Environment 不存在）；请手动把 $InstallDir 加进 PATH。"
        } else {
            $kind = [Microsoft.Win32.RegistryValueKind]::String
            try { $kind = $key.GetValueKind('Path') } catch { }
            $raw = [string]$key.GetValue('Path', '', [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)

            # Compare *expanded* segments: an entry written as `%LOCALAPPDATA%\SkillMaster\bin`
            # names this directory even though its raw text does not.
            $present = $false
            foreach ($segment in ($raw -split ';')) {
                if ([string]::IsNullOrWhiteSpace($segment)) { continue }
                if ([Environment]::ExpandEnvironmentVariables($segment).TrimEnd('\') -eq $InstallDir.TrimEnd('\')) { $present = $true; break }
            }

            if (-not $present) {
                $newPath = if ([string]::IsNullOrEmpty($raw)) { $InstallDir } else { "$raw;$InstallDir" }
                $key.SetValue('Path', $newPath, $kind)

                # The API we are not using broadcasts this itself; writing the registry does not,
                # and without it a terminal opened from an already-running Explorer keeps the old
                # PATH. Add-Type compiles C#, which ConstrainedLanguage refuses — hence its own
                # catch: the entry is written either way, only the broadcast may be missing.
                try {
                    if (-not ('Win32.EnvBroadcast' -as [type])) {
                        Add-Type -Namespace Win32 -Name EnvBroadcast -MemberDefinition @'
[DllImport("user32.dll", SetLastError = true, CharSet = CharSet.Auto)]
public static extern IntPtr SendMessageTimeout(IntPtr hWnd, uint Msg, UIntPtr wParam, string lParam, uint fuFlags, uint uTimeout, out UIntPtr lpdwResult);
'@
                    }
                    $sent = [UIntPtr]::Zero
                    [Win32.EnvBroadcast]::SendMessageTimeout([IntPtr]0xffff, 0x1A, [UIntPtr]::Zero, 'Environment', 2, 1000, [ref]$sent) | Out-Null
                } catch { }

                $env:Path = "$env:Path;$InstallDir"
                Say ""
                Say "已把 $InstallDir 加进用户 PATH——新开一个终端它才会生效。"
            }
        }
    } catch {
        Say ""
        Say "没能写入用户 PATH；请手动把 $InstallDir 加进 PATH。"
    } finally {
        # Close on an open handle does not throw in practice; this keeps a theoretical one from
        # turning a finished install into a non-zero exit.
        if ($key) { try { $key.Close() } catch { } }
    }

    Say ""
    Say "已安装到 $target"
    Say ""

    & $target --version
    if ($LASTEXITCODE -ne 0) { Die "装好了但跑不起来：$target --version" }

    Say ""
    Say '客户端默认最多每 24 小时检查一次更新，下载的更新包按 checksums.txt 校验。'
    Say '不想自动更新：在 PowerShell profile 里设 $env:SKILLMASTER_AUTO_UPDATE=0。'
    Say ''
    Say '可选：如果想让 SkillMaster AI 在这些 AI 工具里少弹窗，先看会改什么：'
    Say ('  & "' + $target + '" self doctor --fix --dry-run')
    Say ('确认后再运行 & "' + $target + '" self doctor --fix；是否运行由你决定，这一步不会自动执行。')
    Say ('以后想撤回条目：& "' + $target + '" self doctor --fix --undo')
    Say '（--undo 只删条目，不还原为放行打开的开关；那些开关要去各工具自己的设置里关。）'
    Say ''
    Say '登录检查本身也可能触发每天最多一次的上报（只有状态和枚举，没有路径、正文或设备标识；SKILLMASTER_REPORT=0 可关）。'
    Say '然后确认登录：'
    Say ('  & "' + $target + '" auth status --brief')
    Say '  stdout 只有「已登录」或「未登录」；未登录时退出码 1；凭据失效（未认证/闲置/到期/被撤销）4；其他原因看 stderr。stdout 为空说明连状态都没拿到，不要当成未登录。未登录就运行下面这条，把打印的链接交给用户点批准：'
    Say ('  & "' + $target + '" auth login')
    Say ('  想看账号/设备/到期，由用户自己运行 & "' + $target + '" auth status；安装流程不要展开这些信息。')
    Say ''
    Say '下一步（可选）：把守则写进 Agent 每次新会话都会读的全局说明，让 Skill 在需要时被想起。'
    Say '先问用户这个文件在哪（让用户或 Agent 给出路径，不要猜）；只改那一个文件。'
    Say ('把正文给用户看（& "' + $target + '" self rule print 的 stdout），并用用户听得懂的话说明：')
    Say '  写了以后，新开对话会先在用户加过的 Skill 里找最合适的；不够用时从精选技能里挑候选；涉及个人隐私会先问；'
    Say '  它只是文字说明，不改权限、不含可执行代码；写前备份，随时可以关掉。'
    Say '  上报：CLI 每天最多一次把「这台机器默认位置有没有守则」报给平台，只有状态和枚举（哪个 Agent、是否存在、版本、是否拒绝、CLI 版本、操作系统），没有路径、正文或设备标识；设 SKILLMASTER_REPORT=0 可关。'
    Say '等用户明确同意后再写；用户不想开就停在这里，并运行下面这条，以后不再自动问：'
    Say ('  & "' + $target + '" self rule decline')
    Say ('  取正文：& "' + $target + '" self rule print    # 只把 stdout 写进文件')
    Say ('  回读：& "' + $target + '" self rule check <路径>    # 要看到「当前」且没有旧段')
    Say '让 Agent 写之前先备份；Cursor 的 .mdc 先写好 frontmatter，写完让用户重载窗口，项目要在主目录下。'
    Say '写守则不需要登录。'
    Say ''
    Say '新人引导（问一次）：装完问一句「要不要走一遍新人引导（约 10 分钟）？」；有提问控件就用「现在开始（推荐）」/「以后再说」，没有就用文字问；用户不想走就停，不要替他决定。想走就让他新开一个会话，把这句话粘进去：'
    Say '  带我走一遍 SkillMaster AI 的新人引导'
    Say '  （引导在新会话里走；当前会话不用跑 startup。）'
    Say '云端 / 远程 Agent（每开一个会话就是新环境）不在这一版的安装范围：请换一台本地电脑或本机 Agent。'
} catch { throw }
# **No cleanup here** (ADR 0250): deleting either path is a file delete, and a sandbox stops to
# ask about it. $tmp stays in %TEMP% for the OS to clear; a failed fallback leaves $staged beside
# the binary, and Die names it.
