# CLI 发布规范

CLI 怎么编号、发哪些包、放在哪、旧版本怎么办——这张纸是这些问题的**唯一权威**。为什么这么定见
[ADR 0088](../docs/decisions/0088-cli-major-version-is-the-api-generation.md)；某一版到底交付了什么见
[`docs/versions/`](../docs/versions/)。

## 1 · 版本号

| | 含义 |
|---|---|
| 主版本 | **它说的 API 代次**：`1.x` ↔ `/api/v1`，`2.x` ↔ `/api/v2` |
| 次版本 | 同一代次内新增能力 |
| 修订号 | 修缺陷 |

- **首个正式版是 `1.0.0`，不是 `0.x`**——它说的是 v1。
- **同一主版本内，命令面只增不减**：改名用「新名 + 旧名留作别名 + 弃用提示」，删除与语义改变留到下一个主版本。**v29 改的是命令名本身**：`skmr` 是唯一的名字，旧名只在二进制里留一处入口（[ADR 0113](../docs/decisions/0113-the-cli-is-called-skmr.md) 决定 3），不写进文档、也不做弃用提示。
- **版本号只有一个来源：git tag。** 仓库里**不放** `VERSION` 文件——两个来源必然漂。
- `skmr --version` 打印两者：`skmr 1.0.0 (API v1)`。本地 `go run` 没有注入时显示 `dev`。

## 2 · 什么时候发

```
git tag cli/v1.0.0 && git push origin cli/v1.0.0
```

- **只有 `cli/v*` tag 触发构建**，且**只有正式版才上传**：`cli/v1.2.3-rc.1` 这类预发布只构建、留产物。`.github/workflows/cli-release.yml` 就是这件事的实现；合并进 main 只跑测试与构建（部署是另一件事，且只在手动触发时发生），发布节奏与合并节奏解耦。
- **要排练整条流水线，就打一个排练标签，不要另写一份工作流。** `cli/v1.6.2-test`（`-test` / `-test.N`）与正式标签走**同一个工作流、同一段代码**：同样的构建、签名、上传、回读、提升、`version.txt`、逐字节核对，只是整条路径落在 `_test/` 下（`_test/releases/<version>/` → `_test/<名字>` → `_test/version.txt`），站点读的根键一个都不动，版本号守卫也不参与。手动触发（`workflow_dispatch`）是同一条路径：在 `staging` 分支上派发时版本是「正式通道补丁 +1」的 `-test` 候选（即 `Staging Release` 日常发布的那一版），其它 ref 上取 `0.0.0-test.N` 的排练版本。**不要另写一条测试流水线**：抄出来的那份会与这份漂开，漂开的那份绿了证明不了正式那份能用（2026-11-18 起）。
- **标签只认两种形状**：`cli/vX.Y.Z` 与 `cli/vX.Y.Z-rc.N`。别的（例如 `cli/v1.2.3-fix`、`cli/v1.2.3-rc`）直接报错——"带连字符就当预发布"会让一个本该发出去的手滑标签安静地不发版，而运行记录仍是绿的。
- **tag 必须落在 main 的历史里**，流水线第一步校验，不是就拒绝。免得从某个分支的中间态发出一个版本。
- **预发布**用 `cli/v1.1.0-rc.1` 这种形式，**不上传**，只在 CI 里构建留产物供内部试。因此下载站上永远只有正式版。
- **排练失败不升版本号。** `-test` 标签是排练：它只写 `_test/`、不占正式号、没有前进守卫。排练红了就修，**重跑同一个标签**（工作流里 Re-run，或删掉重推同名标签），排到通过为止；通过之后才打对应的正式版本。版本号只在真正发布时前进，不跟着失败上涨（2026-11-18 定：1.6.0、1.6.1 两次失败各消耗了一个号）。
- **不重打同一个版本**。坏了发下一个修订号；不删 tag、不覆盖资产——已经有人下过的东西，不能在同一版本号下变成另一样。**唯一的例外是修复一次失败的上传**：同一个版本号重跑会把同名对象再写一遍，用来把半截的发布补齐。字节由同一次构建产出；重跑意味着重新构建，而 Go 的构建不保证逐位可复现，所以这条例外的前提是「补完一次没传完的发布」，不是「把同一个号当成新版本。

## 3 · 发哪些包

覆盖面要够宽，但架构矩阵不能靠猜。

| 系统 | 架构 | 产物 | 对应的机器 |
|---|---|---|---|
| macOS | arm64 | `skillmaster_darwin_arm64.tar.gz` | Apple Silicon（M1–M4） |
| macOS | amd64 | `skillmaster_darwin_amd64.tar.gz` | Intel Mac |
| Linux | amd64 | `skillmaster_linux_amd64.tar.gz` | 绝大多数服务器与桌面 |
| Linux | arm64 | `skillmaster_linux_arm64.tar.gz` | Graviton / Axion / 树莓派 64 位 |
| Windows | amd64 | `skillmaster_windows_amd64.zip` | 绝大多数 Windows |
| Windows | arm64 | `skillmaster_windows_arm64.zip` | Snapdragon 等 ARM 本 |

**凭什么**（2026-10 调研）：

| 结论 | 依据 |
|---|---|
| Windows 必须发 | 开发者里 Windows 的占比，取两个极端都不小：Stack Overflow 2025（4.9 万人、177 国）职业开发者主用系统 **49.5%**；The Pragmatic Engineer 面向创业公司/大厂的调查是 **12.8%**。无论信哪个都不是可以跳过的份额 |
| Linux 要发 arm64 | ARM 已占被统计 Kubernetes 集群 CPU 的约 **9%**，占 AWS 新增 EC2 实例 **20% 以上** |
| macOS 两个架构都要 | Apple Silicon 已占笔记本 CPU 出货约 **18–19%**，但 Intel Mac 存量仍可观，且 macOS 至今支持部分 Intel 机型 |

**不发 32 位 Windows**：Windows 11 根本没有 32 位版本，Windows 10 已于 2025-10-14 结束支持；Steam 硬件调查里 32 位 Windows 只占 **0.01%**。为它多发一个包，代价是安装说明永久多一条分支。

**同样不发**：`linux/386`（32 位服务器事实不存在）、`linux/arm`（32 位 ARM，树莓派 64 位系统已是主流）、FreeBSD / ppc64le / s390x（企业小众，且没有用户证据）。

**要加一个平台，先拿数据改这张表**，不要顺手编一个。

## 4 · 产物与命名

- **文件名不带版本号**。这样下载地址永久稳定，安装说明不用跟着每次发版改。版本号由二进制自己说。
- **unix 用 `.tar.gz`，Windows 用 `.zip`**——跟 Go 自己和绝大多数项目的做法一致，Windows 上双击就能解。
- 每次发布另有：`checksums.txt`（六个平台包与两个安装脚本的 SHA-256）、`checksums.txt.sigstore.json`、`checksums.txt.minisig`、`minisign.pub`、`install.sh`、`install.ps1`，以及 `version.txt`——站点当前发的是哪一版，只有一行的纯文本，见 §6。
- **同一批文件另存一份在 GitHub Release 与 Gitee**（标签即发布，正式与 beta 都建；排练不建）。存在的理由只有一个：给**没有任何校验工具**的读者一条可执行的核对路径——从下载站与另一个来源各取一份 `checksums.txt` 比较字节。证明的不是签名者是谁，而是两个独立来源没有各说各话。GitHub 在大陆不稳定，Gitee 是那条能打开的；它同时托管源码镜像（`main`），清单放在不合并的 `releases` 分支的 `v<版本>/` 下。Gitee 那一步走 HTTPS + `GITEE_TOKEN`：这个仓库的部署公钥被 Gitee 以「DeployKey does not support push code」拒绝，原因在钥匙类型而非权限开关。

## 5 · 构建参数

```
CGO_ENABLED=0                      静态链接，Alpine 这类 musl 环境不需要额外依赖
-trimpath                          路径不进二进制
-s -w                              去掉调试信息；2026-10-25 实测：darwin/arm64 7.8 MB、
                                   linux/amd64 8.6 MB、windows/amd64 8.5 MB
                                   （不加这两条时 windows/amd64 约 12 MB）
-ldflags "-X …/internal/version.Version=<tag 去掉 cli/v>
          -X …/internal/config.DefaultServer=$SKILLMASTER_PUBLIC_BASE_URL
          -X …/internal/version.UpdateBase=https://dl.skillmasterai.com[/beta]"
```

**服务端地址必须注入**：`config.DefaultServer` 在本地的默认值是 `http://localhost:8080`（注释写明这是有意的——默认指向生产会让一条手滑的命令把凭据递给错的服务器）。发布构建把它覆盖成生产地址；本地构建保持 localhost，需要换地址就在 `.env` 里写 `SKILLMASTER_SERVER`。

**线上地址只在一个地方**：仓库变量 `SKILLMASTER_PUBLIC_BASE_URL`（`https://console.skillmasterai.com`）。流水线把它注入二进制，部署流水线把同一个变量渲染进服务端的 `server.env`，服务端再用它公布 `issuer`——CLI 拨的地址和服务端自称的地址因此是**同一个值**，不是两处要人保持同步的配置。变量为空时构建**直接失败**：一个连 localhost 的正式包比一个没发出来的版本更糟。构建完还有一条断言，从包里把 `linux/amd64` 解出来 `grep` 这个地址——`-X` 指向一个不存在的符号不会报错。

**更新通道必须注入**（v25，[ADR 0103](../docs/decisions/0103-the-cli-updates-itself.md)）：`version.UpdateBase` 是这个二进制自己更新的基址——正式版是 `https://dl.skillmasterai.com`，内测版是它的 `beta/`。下载的文件在 OSS 桶里，`dl.` 是桶的前门；安装脚本与自更新共用这一个地址。**通道是编译进去的，不是运行时读的**：一台机器不会因为读到某个文件就从正式轨被拐到内测轨。没注入的构建空值即「不参与更新」，而它在用户那里与「没有新版本」长得一模一样，所以两个流水线都从包里 `grep` 它，和 `DefaultServer` 同一条断言。

**测试与镜像的接缝**：`SKILLMASTER_UPDATE_BASE` 覆盖更新基址，优先于编译进去的通道——它是给测试和镜像用的，不改变二进制自称属于哪条通道。别把它写进安装说明。

**代次编译进去**：`internal/api` 的 `Generation` 是代次的唯一来源，`APIPrefix` 由它拼出。**非测试代码里的 `"/api/v1…"` 字面量已全部收编**（2026-10-26 复查：一处不剩），此后新增端点一律拼 `APIPrefix`——否则「改一行换代次」是句空话。

## 6 · 存放与访问

| 项 | 值 |
|---|---|
| 地址 | `https://dl.skillmasterai.com/`（安装脚本与自更新都指向它） |
| 存储 | 阿里云 OSS bucket `skillmaster-dl`（华东1，**公共读、不开放写**）。**每个对象上传时带 `--s3-acl public-read`**（rclone 会转成 ACL 头）：走 S3 兼容接口时新对象默认私有，不写这条会让所有下载地址回 403（2026-11-18，`cli/v1.6.0` 与 `v1.6.1` 两次踩到；`--header-upload x-oss-object-acl` 被 rclone 丢掉，别再用） |
| 接入 | `dl.skillmasterai.com` 是 ECS 上 nginx 反代到同一个桶；用户与 agent 都走它。桶的直连地址继续可用，作备用通道（[部署说明](../deploy/README.md)） |
| 证书 | ECS 上的 certbot，**DNS-01**：`dl.` 的 TXT 记录由 `/etc/skillmaster/acme/auth.sh` 写入 Aliyun DNS，续期由 `certbot.timer` 自动完成 |
| `Cache-Control` | **`no-cache`**——键名不带版本号，一缓存就会有人下到上一版；宁可每次回源 |

**不放 GitHub Releases**：目标用户在国内，那个域名对他们不可用。git tag 仍然标记版本历史，但**产物只有一个家**。构建来源证明（attestation）存在 GitHub 上，它证明的是「这些字节由哪条工作流、哪个提交构建」，不是产物的下载地址。

**可验证性**：每次发布同时产出三种独立证明。`checksums.txt.sigstore.json` 是 cosign keyless 签名，绑定本仓库工作流的 GitHub OIDC 身份并记入 Sigstore 透明日志；`checksums.txt.minisig` 是 minisign 签名，配合同次发布的 `minisign.pub`，可以完全离线验证。GitHub 的构建来源证明用 `gh attestation verify <文件> --repo skillmasterai/skillmaster-cli` 核对。三者证明的是不同的事：签名说明「这次发布由谁签」，attestation 说明「这些字节由哪次构建产生」。

**上传顺序**：先六个平台包 → 再 `checksums.txt` → 两个签名文件与公钥 → 两个安装脚本 → 最后 `version.txt`。读端拿到校验和时，它描述的东西已经在位；签名紧跟校验和，因为它是校验和的身份；脚本放最后，因为它一旦可取就该能装成功；`version.txt` 记的是「站点现在发的是哪一版」，只有它担保的东西都到位了才写。

**先暂存，再动线上的键。** 键名不带版本号，一次传到一半就会留下「一版的包 + 另一版的校验和」，那三平台上的安装全部失败。所以先传进 `releases/<版号>/`，在那里逐个核对，再逐个搬到正式键上。S3 没有多对象提交，窗口只能缩短、不能关闭——窗口很短，安装脚本本身会失败退出，重跑同一个 tag 能补齐（见上一条的例外）。

**从本地产物上传，不用服务端复制。** 复制不会带上传头，`Cache-Control` 与对象 ACL 都会丢。

**暂存的前缀是公开的、不会自动清理的。** `releases/<版号>/` 在同一个公共读 bucket 里，所以整份也
可以按地址取到（`https://dl.skillmasterai.com/releases/<版号>/…`）。它同时是**手工恢复**时唯一
现成的来源——但**「重跑旧 tag」不是恢复手段**，那会被下面的守卫直接拒绝。恢复是两步手工动作：
把那一版的十二个对象逐个 `rclone copyto` 回正式键，再把 `version.txt` 改回那个版号（不改就成了
「新标记 + 旧产物」；改回去，那个旧版号也就重新可以发了）。代价值得写下来——每次正式发布会留下
约 50 MB，删旧前缀是手工动作，见 [部署说明](../deploy/README.md)。

**站点只会往前走。** `version.txt` 记着当前发的是哪一版；比它旧的 tag 重跑会被拒绝，否则「重跑上个月那次失败的发布」会把站点悄悄退回旧版，而它自己的校验和比对完全通过。

**为什么不是 OSS 的自定义域名**：`PutCname` 对这个 bucket 一直回 `NoSuchCnameInRecord`，而 CNAME 记录、`_dnsauth` TXT 和 OSS 自己发的 token 全对得上（2026-10-26）。所以 `dl.` 指到那台 ECS，由 nginx 反代到 bucket——bucket 仍然是产物的唯一存放处，换个存放处只改 `deploy/nginx/skillmaster.conf` 里的一行。

**证书为什么走 DNS-01**：两张证书都按 DNS-01 签发与续期，不碰端口 80；代价是 ECS 上留一份只够改 `skillmasterai.com` 解析的 AK，放在 `/etc/skillmaster/acme.env`（`0600 root`）。备案通过后端口 80 已归 nginx，但没验证过 HTTP-01 能否完成，换挑战方式是独立的运维改动。

## 7 · 安装脚本

**判断系统与架构是确定性工作，所以由脚本做，不由人或模型临时判断。**

| 系统 | 读什么 | 映射 |
|---|---|---|
| macOS / Linux | `uname -sm` | `Darwin arm64` → darwin_arm64；`Darwin x86_64` → darwin_amd64；`Linux x86_64` → linux_amd64；`Linux aarch64`\|`arm64` → linux_arm64 |
| Windows | `$env:PROCESSOR_ARCHITEW6432`，为空时退回 `$env:PROCESSOR_ARCHITECTURE` | `AMD64` → windows_amd64；`ARM64` → windows_arm64。**先读前者**：64 位 Windows 上的 32 位 PowerShell 报的是 `x86`，只看它会把一台有包的机器拒之门外 |

**认不出来就拒绝，不猜**：32 位系统（`i686`、`armv7l`、真正的 32 位 Windows）跑不了 64 位程序，装上去只会得到一个起不来的命令，所以脚本报错并指向产物清单。Apple Silicon 在 Rosetta 下 `uname -m` 返回 `x86_64`，会装 amd64 版——那是它**认得出**的架构，不是兜底。

两个脚本共用第 1–4 段（判断平台 → 取包与 `checksums.txt` → 核对 SHA-256 → 解包并装成 **`skmr`**）；第 5 段各自收尾（PATH 与 `--version`）；`install.sh` 之后跳到第 8 步（只有它有）。包里可执行文件也叫 `skmr`，见 §4 与 ADR 0113。

- **PATH**：unix 用 `~/.local/bin`，不要求 sudo；Windows 用 `%LOCALAPPDATA%\SkillMaster\bin`。Windows 这边**经注册表读改写**（`HKCU\Environment`，按 `DoNotExpandEnvironmentNames` 读、按原 `RegistryValueKind` 写回，再自己广播 `WM_SETTINGCHANGE`）——**不用 `setx`**（把长 PATH 截到 1024 字符），也**不用 `[Environment]::SetEnvironmentVariable`**（读时展开、写回 `REG_SZ`，`%JAVA_HOME%\bin` 这类条目从此不再跟随变量）。写 PATH 失败不让安装失败：文件已经就位，只打一句让人手动加。
- **收尾**：打印 `skmr --version`（跑不起来就停在这里）。

**替换二进制时优先原地写，`mv` / `Move-Item` / `File.Replace` 只是退路**：安装脚本经常由 agent 在沙箱里执行，而 WorkBuddy 5.8.6 实测（2026-11-11）允许写文件内容、拒绝 rename 覆盖已有文件；首次安装目标不存在时 rename 能过，升级覆盖已有二进制时不能。原地写失败（例如运行中的二进制在 Linux 上返回 `ETXTBSY`）才退回 staged + 改名，并在失败信息里把这条安装命令交给用户，请他在自己的终端里跑。`skmr self update` 替换的是**正在运行**的二进制，仍用 rename；它在沙箱里失败时同样把命令交给用户。

**原地写没有原子性**：`cp` / `Copy-Item` 一开始写就截断目标，进程被杀、沙箱超时或磁盘满会留下半截二进制，且没有备份；`install.sh` 的 `INT`/`TERM` trap 会提示重跑安装（`install.ps1` 没有 trap）。staged 退路只在复制返回失败时触发，覆盖不了「复制进程被杀」。

**第 8 步只有 macOS / Linux 的 `install.sh` 有**（v62，[ADR 0186](../docs/decisions/0186-the-cli-writes-a-narrow-sandbox-allowlist.md)）：检测到带沙箱配置的 AI 工具时，只打印会改什么与 `--dry-run` / `--fix` / `--undo` 命令，**不读终端、不写配置**；agent 在跑安装时先用 `AskUserQuestion` 问用户，同意后运行 `"$INSTALL_DIR/skmr" self doctor --fix`（打印时带引号，路径含空格也能直接执行），人在终端运行这条命令即视为同意。收尾顺序：**先确认登录，再讲守则**（写守则本身不需要登录）。登录用 `auth status --brief`：stdout 只有「已登录 / 未登录」，未登录时退出码 1，凭据失效（未认证/闲置/到期/被撤销）4；要看账号详情时由用户自己运行全量 `auth status`。守则这一步：说明收益与写入位置，**不要求原样复述、不强制选项卡**；首次写入给全文、征得同意并备份后，把 `self rule print` 的 stdout 写进用户或 Agent 指定的路径；回读 `self rule check <路径>` 要看到「当前」，若列出 `新增` / `修改` 行就按清单改完，再运行 `self rule check <路径> --remember` 记下已应用。后续版本只按提示里的差异改新增/修改的行，并告诉用户改了什么；删除的行不补，用户自己改过的行不覆盖。用户拒绝则运行 `self rule decline`（只拒绝这一版，`--undo` 恢复）。新人引导**问一次**，用户不想走就停，不要强制。Windows 的 `install.ps1` 暂不做第 8 步，装完用它的绝对路径手动跑 `self doctor --fix`，再走同样的登录、守则与引导步骤。

**用法**：

```
curl -fsSL https://dl.skillmasterai.com/install.sh | sh     # macOS / Linux
# Windows：照 https://dl.skillmasterai.com/skillmaster.md 那一块做——它先把 install.ps1 落到
# 本地、按已校验的清单核对指纹，再运行。**不要写 `irm … | iex`**：PowerShell 5.1 对没有 charset
# 的响应按 ISO-8859-1 解码，脚本里的中文会变成乱码，BOM 也救不了这条路（BOM 只管读文件）。
```

**信任边界**：脚本与包在同一个域名下，能改包的人也能改脚本——一行式 `curl | sh` / `irm | iex` 不会带来它本来就没有的安全，它们只是最短路径。安装页给出的验证流程是：先核对 `checksums.txt` 的签名或构建来源证明，再核对脚本的 SHA-256，最后把已核对的清单传给安装器（`SKILLMASTER_CHECKSUMS`）。

## 8 · beta 通道（[ADR 0099](../docs/decisions/0099-the-cli-has-a-beta-channel.md)，2026-11-18 起并入同一条流水线）

**beta 是同一个工作流的另一个渠道，由标签决定**，不再有一条独立的工作流：

```
git tag cli/v1.6.3-beta.1 && git push origin cli/v1.6.3-beta.1
```

它跑的就是 `.github/workflows/cli-release.yml`：同样的构建、同样的签名、同样的暂存与回读，只是前缀换成 `beta/`、二进制里编译进 `beta/` 的更新地址、标记里带上提交号。正式线的根键一个都不动。

**为什么不再单独一条。** 之前 `cli-beta.yml` 是本文件的 446 行副本。两条上传路径意味着每个修复都要改两遍：2026-11-18 那次 ACL 修复，两条都改了；只改一条的话，另一条会继续把私有对象当成发布成功。

| 项 | 值 |
|---|---|
| 版本串 | 取自标签：`1.6.3-beta.1`。同一提交的正式构建叫 `1.6.3`；beta 标签不占正式号 |
| 构建身份 | 提交号。`skmr --version` 打印 `skmr 1.6.3-beta.1 (a1b2c3d) (API v1)` |
| 落在哪 | 桶的 `beta/` 下的十二个对象 + `beta/version.txt`（内容 `1.6.3-beta.1 (a1b2c3d)`）+ `beta/releases/1.6.3-beta.1/` 暂存区 |
| 怎么装 | `curl -fsSL https://dl.skillmasterai.com/beta/install.sh \| SKILLMASTER_DL_URL=https://dl.skillmasterai.com/beta sh` |
| 怎么更新 | 自动更新（v25）按编进去的 `beta/` 通道检查；也可以重跑那条安装命令，看 `--version` 的提交号变没变 |
| 证明身份 | `gh attestation verify <文件> --repo skillmasterai/skillmaster-cli --signer-workflow skillmasterai/skillmaster-cli/.github/workflows/cli-release.yml` |
| 承诺 | 只有一条：装上的构建说得出来自哪次提交。命令面、状态、数据都不保证 |

**每个 beta 标签是一次构建**，版本串本身就区分它们，标记里的提交号再确认一次。正式线那条「站点只会往前走」（§2）不适用于 beta：beta 随时可以被更新的标签覆盖。

**不要用 beta 的地址做任何「稳定」的事**：它是内测出口，可以随时换掉或关掉。关掉时删 `beta/` 前缀即可——正式站点一个键都不用动，工作流也不用动。

## 9 · 换代与退役

服务端换到新一代时，新旧两代**并行一段时间**；旧代退役后，旧路径返回 **410** 与 `{"error":{"code":"api_generation_retired","message":"…"}}`（契约见 [ADR 0219](../docs/decisions/0219-generation-retirement-uses-the-error-envelope.md)）。CLI 认这个码（v79 已实现），渲染成一句能照着做的事：「这个 CLI 说的是 API v1，服务器已经只支持更新的 API 版本。按 https://dl.skillmasterai.com/skillmaster.md 重装。」**`error.message` 必须携带同一句指引**——1.0–1.4 不认识这个码，服务端不写句子，存量用户就只看到状态码。**服务端侧仍待换代时实现**——今天只有 v1，返回 410 的路径还不存在。

**410 而不是 404**：那个地址存在过。404 会让人往「拼错了」或「被删了」上想。

**升级不在 v1 的范围内**：v1 没有自动更新；v25 起 CLI 按编进去的通道自查更新（[ADR 0103](../docs/decisions/0103-the-cli-updates-itself.md)）。CLI 主动叫人重装的场合，是收到上面那个码。

## 10 · 未验证与已知限制

- **Windows 没有真机实测过，但从 `1.5.0` 起宣称支持。** `windows/amd64` 与 `windows/arm64` 能交叉编译出来（2026-10-25；不加 `-s -w` 时 12 MB / 11 MB，加了之后 amd64 是 8.5 MB），Windows 上的首次登录、`install.ps1` 的 PATH 写入、`.zip` 解包 —— **都没有在真实 Windows 上跑过**。2026-11-16 的决定与欠账见 [ADR 0218](../docs/decisions/0218-windows-is-claimed-without-a-real-machine.md) 与 [v79 test-plan](../docs/versions/v79-cli-1-5-formal/test-plan.md) §已知问题 K1；这里的「支持」指包能构建、安装说明覆盖 Windows，真机验收仍未执行。
- **32 位 Windows / 32 位 Linux / FreeBSD / ppc64le / s390x 不发**，理由见 §3。
