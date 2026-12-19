# ORTG v2

[English](README.md) | **简体中文**

ORTG 为 AI 编码代理维护一份随代码更新的项目纲要，减少反复阅读源码。每个文件一行摘要，状态保存在仓库根的 `ortg.tsv`；模型通过 MCP 读写，hook 负责对账、提醒和改动计划检查。

支持 Claude Code 与 Codex。没有 `ortg.tsv` 的仓库默认不启用，只有用户明确要求创建纲要或运行 `ortg scan` 才建表。

[一句话安装](#一句话安装) · [构建](#获取与构建) · [手动安装](#安装为插件) · [初始化](#初始化一个仓库) · [日常使用](#日常使用) · [常见问题](#常见问题)

## 一句话安装

在 Windows、Linux 或 macOS 上，把这句话发给 **Codex 或 Claude Code 的本地会话**：

```text
安装 https://github.com/dignfei/ortg
```

安装完成后，重启当前代理；如有权限或 hook 信任提示，按提示确认。

## 获取与构建

需要 Go 1.27，只用标准库。Go 较旧时会尝试自动下载工具链；离线环境请提前安装。

```bash
git clone https://github.com/dignfei/ortg.git
cd ortg
CGO_ENABLED=0 go build -ldflags "-s -w" -o build/ortg .
ln -sf "$PWD/build/ortg" /usr/local/bin/ortg
```

也可把二进制放进其他 PATH 目录。Windows Codex 使用下文的安装脚本；若只需要构建 Windows 原生程序，在 PowerShell 中运行：

```powershell
$env:CGO_ENABLED = "0"
go build -ldflags "-s -w" -o build\ortg.exe .
```

修改 PATH 后重开终端和 agent。开发与测试说明见 [AGENTS.md](AGENTS.md)；完整测试使用 `go test ./...`，部分测试需要 `bash` 和 `python`，请在 Linux、macOS 或 WSL 中运行。

## 安装为插件

以下是手动安装命令，在 ORTG 仓库根目录执行。不使用 Windows 安装脚本时，先确保启动 agent 的环境能通过 PATH 找到 `ortg`。

### Claude Code

```bash
claude plugin marketplace add "$PWD"
claude plugin install ortg@ortg
```

### Codex

<details>
<summary>Windows 安装脚本</summary>

从开始菜单打开 PowerShell，在 ORTG 仓库根目录运行：

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install-windows.ps1
```

安装脚本会用 Windows 的 Go 构建 Windows 检出，或用对应发行版的 Go 构建 WSL 检出。脚本将程序装到 MSIX 应用数据目录之外的 `%USERPROFILE%\.ortg\bin`，设置用户 PATH，再安装并验证 Codex 插件。请只在可信的检出目录运行；执行策略参数只对本次 PowerShell 进程有效。若已有与当前源码版本一致的 Windows 原生程序，可加上 `-BinaryPath path\to\ortg.exe`。

</details>

Linux 和 macOS：

```bash
codex plugin marketplace add "$PWD"
codex plugin add ortg@ortg
```

首次启动遇到 “Hooks need review” 时，确认信任本插件后选择 “Trust all and continue”；hooks 内容变化后需要重新确认。

为避免大纲要被截断，在 `~/.codex/config.toml` 的所有 TOML 表之前合并这两项（窗口最终受模型上限约束）：

```toml
model_context_window = 1000000
tool_output_token_limit = 500000
```

Codex 插件自带 MCP 声明，自动设置 `ORTG_AGENT=codex` 并转交自定义 `CODEX_HOME` 和 `ORTG_STATE_DIR`。仅在信任本地 ORTG 时，可为插件服务器设置默认工具审批：

```toml
[plugins."ortg@ortg".mcp_servers.ortg]
default_tools_approval_mode = "approve"
```

配置只补缺项，保留已有服务器和明确的权限策略，无需修改全局审批模式。信任 hooks 和批准 MCP 工具是两项设置。上述审批配置按 Codex 0.159.3 验证，依据与细则见 [本地 MCP 审批](docs/rules.md#codex-的本地-mcp-审批)。

### 手动接入 Codex MCP

不使用插件提供的 MCP 服务器时，在同一配置文件合并下面的表；前述窗口与输出预算仍放在所有表之前：

```toml
[mcp_servers.ortg]
command = "ortg"
args = ["mcp"]
env = { ORTG_AGENT = "codex" }
env_vars = ["CODEX_HOME", "ORTG_STATE_DIR"]
default_tools_approval_mode = "approve"
```

`ORTG_AGENT` 让 ORTG 按 Codex 的预算处理输出；`env_vars` 用于转交自定义 `CODEX_HOME` 和 `ORTG_STATE_DIR`。Windows 配置位置是 `%USERPROFILE%\.codex\config.toml`。

插件服务器与手动注册二选一。不要再把 hooks 抄进 `settings.json`，也不要另外用 `claude mcp add` 注册同一个 ORTG，避免钩子和同名工具重复运行。

实写证据和锁默认放在临时运行目录，重启或清理目录后可能丢失。Linux 优先使用挂载为 tmpfs 的 `/dev/shm`，否则使用系统临时目录。其他平台使用系统临时目录。若要指定位置，请为 hook 和 MCP 设置相同的 `ORTG_STATE_DIR`。该设置也会改变普通会话标记的存放位置。

### 升级

让代理升级时，把[上面的安装话术](#一句话安装)中的「安装」改成「更新」。手动升级 Windows Codex 时，在更新后的仓库重新运行安装脚本，再完全重启 Codex。其他环境先从更新后的源码重新构建二进制，再更新插件并重启会话。插件缓存是安装时的快照，不会自动跟随工作树。

Claude Code 可在提交更新后执行：

```bash
claude plugin marketplace update ortg
claude plugin update ortg@ortg
```

若更新后仍读到旧 hooks 或清单，卸载、清理本插件缓存后重装：

```bash
claude plugin uninstall ortg@ortg
rm -rf ~/.claude/plugins/cache/ortg
claude plugin install ortg@ortg
```

Codex 更新后同样需要重启会话；hooks 变化时重新确认信任。Claude Code 以 Git 提交哈希识别插件版本，Codex 的版本号由 `.codex-plugin/plugin.json` 维护。

## 初始化一个仓库

在目标仓库中打开 agent，明确告诉模型你需要哪一种纲要：

| 需求 | 可以这样说 | 模式 |
| --- | --- | --- |
| 只处理当前任务 | “为这个任务创建 ORTG 纲要，然后修复……” | `task` |
| 建立整个项目的纲要 | “全库初始化 ORTG” | `build` |

模型会以 `ortg_overview init=true` 建表，并显式设置模式。`task` 只维护任务相关纲要，未覆盖文件保留未知；`build` 按文档、核心代码、普通文件的顺序建立，并分阶段复核。详见 [初始化与任务维护](docs/rules.md#初始化与任务维护)。

首次生成纲要前会同时显示中英双语的语言问题和选项。选择保存在 `ortg.tsv` 的 JSON `language` 字段中；用户也可以随时要求“把纲要语言改成英语”。切换后新增或更新的描述使用所选语言，已有纲要默认不变。命令行帮助、状态报告、操作确认及模式/语言参数错误会立即使用新语言；固定格式标记、模型内部提示和 hook 保持原样。

命令行也可建表、设置模式和语言，例如：

```bash
ortg scan
ortg header --mode task --language en
```

根目录已有旧 `overview.txt` 时，建表会备份并尝试导入；迁移规则见 [旧格式迁移](docs/rules.md#旧格式迁移migrate-包)。已有纲要无需重新初始化，直接继续维护即可。

## 日常使用

直接向模型提出需求即可，也可以先问“纲要对齐了吗？”。模型会实时对账，读取纲要，再按需要核查源码和测试。

1. 单文件改动直接进行；多个文件先写目标纲要，再用 `ortg_review` 核对计划。
2. 每改完一个文件，用 `ortg_update` 更新它的纲要，并检查受影响的文件。
3. 按当前任务和仓库要求运行验证，报告未通过或未验证的部分。

这些步骤由模型通过工具完成。对账发现未对齐文件时，可选择立即更新、人工确认对齐或暂缓处理；人工确认只适用于已核对的内容。会话恢复时沿用已有记录，压缩或清空上下文后自动补送纲要。

常用工具：

| 工具 | 用途 |
| --- | --- |
| `ortg_overview` | 获取纲要，大仓库可按模块读取 |
| `ortg_status` | 查询最新状态；目录纲要、观察和忽略目录只列目录和数量，其余文件列路径 |
| `ortg_target` / `ortg_review` | 写改动计划并核对 |
| `ortg_update` | 提交一个或一批文件的当前纲要 |
| `ortg_header` | 设置纲要头、模式、语言与文件范围 |
| `ortg_align` | 人工核对后确认指纹，不改纲要文字 |

文件摘要的基本形式是 `文件名[标签]: Role:职责 | Uses:依赖 | API:对外契约 | Constraints:约束`。只保留其他任务需要知道的职责、跨文件依赖、对外接口和跨文件约束。只对本文件有用的实现原因和分支判断写在对应代码附近的注释里，修改文件时直接阅读。

完整参数、批量接口、规则分页及最终审查协议统一见 [策略规则表](docs/rules.md)。

ORTG 会提醒已观察到的测试失败和未完成检查；纲要对齐、命令退出成功或审查声明都不能代替实际验收。测试证据与提醒边界见 [验证规则](docs/rules.md#失败验证记录与空字段验收0535)。

## 配置文件范围

`ortg.tsv` 前面是文件纲要和计划。后段依次放目录纲要、待补纲要的裸行、仍带纲要或计划的观察记录、待清理的排除行。

纯观察指纹写入本地文件 `ortg.tsv.crc32.bin`，里面是路径、CRC32 和修改时间的 TSV 表格。新版 `ortg scan` 首次保存时会从旧主表自动搬移这些指纹，保留原观察基线及主表备份。ORTG 会在首次写入副表前添加 Git 本地排除。日常查看变动用 `ortg_status`。

通常直接告诉模型“把 testdata 放进观察档”或“忽略 node_modules”，由 `ortg_header` 修改配置。三类文件的区别：

| 类型 | 配置 | 行为 |
| --- | --- | --- |
| 认知 | 默认或 `keep_files` | 维护逐文件纲要 |
| 观察 | `observe_dirs` / `observe_files` | 只记录指纹并报告变化 |
| 排除 | `ignore_dirs` / `ignore_files` | 不进入纲要 |

也可编辑 `ortg.tsv` 纲要头下方的 JSON 对象，将所需键合并进去，保留其他配置；保存后运行 `ortg scan`。例如：

```json
{
  "observe_dirs": ["testdata"],
  "ignore_dirs": ["node_modules", "vendor"],
  "keep_files": ["vendor/critical.go"]
}
```

优先级为内置排除 → `keep_files` → 观察 → 忽略；每份名单内后匹配者优先，支持 `!` 取反。匹配细则见 [文件范围](docs/rules.md#文件范围与扫描)。

上述优先级控制扫描与维护。批量输出中，有目录纲要或命中 `observe_dirs`、`ignore_dirs` 的目录都不展开内部文件列表，`keep_files` 和文件级取反也不例外。`ortg_overview` 过滤内部文件名和逐文件纲要，强制或按模块查询同样生效；`ortg_status` 将变动、删除、计划等状态按目录和数量汇总。仅配置观察或忽略目录即可生效，无须额外写目录纲要；目录名单中的取反可以显式移除该目录的输出范围。

第三方代码等目录可用“一整个文件夹一条”的目录纲要，例如让模型“为 vendored 目录写一条用途和升级方式说明，归入使用它的模块”。提交目录纲要会自动将目录加入 `observe_dirs`，内部文件继续在本地记录指纹，但不再逐个发送文件名或纲要；已有目录纲要同样生效，无需手动补配观察范围。目录纲要覆盖内部文件，`keep_files` 不能让它们重新逐条发送。`ortg_status` 将内部变动与删除记录按最近的目录纲要汇总为目录和数量。详见 [目录纲要](docs/rules.md#目录纲要)。嵌套 Git 仓库会分别扫描后合并，规则见同一文件范围章节。

## 可选：CBM 调用图

安装 [codebase-memory-mcp](https://github.com/DeusData/codebase-memory-mcp) 并加入 agent 的 PATH 后，ORTG 自动使用调用关系提示受影响文件。只安装二进制、不额外注册它的 MCP：

```bash
curl -fsSL https://raw.githubusercontent.com/DeusData/codebase-memory-mcp/main/install.sh | bash -s -- --skip-config
command -v codebase-memory-mcp
```

重开 agent 会话后自动启动常驻进程并建图，也可在目标仓库运行 `ortg graph` 预热。未安装或调用不可用时，核心纲要功能照常工作；设 `ORTG_CBM=off` 可关闭。

CBM 升级使用 `codebase-memory-mcp update`，之后重开 agent 会话。调用图的刷新与查询机制见 [详细规则](docs/rules.md#cbm)。

## 常见问题

- **插件已装，但仓库没有动静？** 没有 `ortg.tsv` 时默认不启用；明确要求模型创建纲要，或自行运行 `ortg scan`。
- **不想在某个仓库启用？** 在仓库根或 Git 顶层创建空文件 `ortg.disable`；删除后从新会话恢复。
- **大纲要被截断？** 核对 Codex 的窗口、`tool_output_token_limit` 和宿主设置，重启后让模型按模块获取，不使用缺失的半份纲要。
- **表损坏或格式不认识？** 损坏时先保留当前文件，再核查并从 `ortg.tsv.bak` 恢复；格式较新时先升级 ORTG。旧格式迁移会保留 `ortg.tsv.old`。详见 [文件格式与备份](docs/rules.md#文件格式与备份)。
- **Windows 有什么限制？** 支持 PowerShell 与 CRLF；后台测试的 Stop 提醒依赖 `/proc`，Windows 上不提供，自定义 `CODEX_HOME` 需显式转交。目前经过交叉编译和 Linux 测试，尚未在 Windows 实机完整验证。解析细则见 [Windows 支持](docs/rules.md#windowscodex-的-powershell)。

## 更多文档

- [策略规则表](docs/rules.md)：工具协议、状态、门禁、测试证据与存储细则。
- [开发指南](AGENTS.md)：代码布局、构建测试与贡献流程。

## 作者与许可证

作者：Fei ding。

本项目以 Apache License 2.0 发布，全文见 [LICENSE](LICENSE)。可以自由使用、修改、商用和再分发；再分发或发布衍生作品时须保留 LICENSE 与 [NOTICE](NOTICE) 中的版权与作者署名（协议第 4 条）。
