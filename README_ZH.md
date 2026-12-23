# ALAYA

**AI Agent 的认知层。**

[![CI](https://github.com/alaya-agi/alaya/actions/workflows/ci.yml/badge.svg)](https://github.com/alaya-agi/alaya/actions/workflows/ci.yml)
[![Go](https://img.shields.io/badge/Go-1.26%2B-00ADD8?logo=go&logoColor=white)](https://go.dev)
[![SQLite](https://img.shields.io/badge/SQLite-embedded-003B57?logo=sqlite&logoColor=white)](https://www.sqlite.org)

[English](README.md) | 简体中文

---

ALAYA 是一套本地优先（local-first）的认知架构，帮助 AI Agent 积累经验、
组织知识、形成受治理的认知倾向（**Seed**），并在会话与任务之间携带有用的
上下文。

ALAYA 不替代你的 Agent。它观察生命周期事件，将其沉淀为受治理的认知状态，
并在新任务开始时把与任务相关的上下文投影回 Agent —— 让上一个会话学到的
经验可以在下一个任务里浮现。

## 工作原理

```mermaid
flowchart LR
    A["AI Agent<br/>Claude Code · Codex · MCP 客户端"] -->|生命周期事件| B["事件摄取<br/>幂等 · 关联"]
    B --> C["经验（Experience）"]
    C --> D["记忆 · 知识 · Seed · 评估"]
    D --> E["任务上下文投影"]
    E -->|可复用上下文| A
    D -.->|"运行时治理（L0–L3）+ 审计"| D
```

| 概念 | 作用 |
|---|---|
| **生命周期事件** | 对 Agent 行为（提示、工具调用、会话开始、任务结束等）的不可变观察记录，幂等存储 |
| **经验（Experience）** | 对已完成任务的、有证据支撑的总结，必须引用其来源事件 |
| **记忆 / 知识** | 从经验中提炼出的可复用、可检索认知状态；知识需经过运行时验证 |
| **Seed** | 受治理的认知倾向（偏好、策略、注意事项），只有处于 active 且适用时才会投影进上下文 |
| **评估（Evaluation）** | 不可变、有证据支撑的行为记录；结论永远不声称因果关系 |

每一个认知变更都会被运行时治理（L0–L3）分级，据此自动应用或留待人工
审核，并完整记录状态迁移与审计日志。

## 特性

- **本地优先** —— 单个 Go 二进制 + 内嵌 SQLite；无需 CGO、无需部署服务，
  所有数据都留在本机。
- **Agent 事件捕获** —— 面向 Claude Code 与 Codex 的生命周期 Hook，
  fail-open 行为、采集策略开关，以及持久化前的凭据脱敏。
- **MCP 服务器** —— `alaya serve` 通过 stdio 暴露七个工具，与 CLI 共用
  同一套应用服务。
- **受治理的认知** —— L0–L3 策略分级、提案审核、Seed 的采纳/拒绝/退役，
  以及完整的状态迁移 + 审计历史。
- **检索与投影** —— 记忆/知识排序检索（FTS5，含中文二元组匹配）、上下文
  预算控制，以及 Seed 激活记录。
- **学习闭环** —— 评估记录与 Seed 治理把任务 A 到任务 B 的闭环连接起来，
  且从不声称存在因果贡献。
- **安全保障** —— 经过校验的 SQLite 快照（`VACUUM INTO`）与原子、独占式
  安装的恢复流程。
- **可脚本化** —— 结果输出到 stdout，结构化日志追加写入
  `<数据目录>/logs/alaya.log`，所有查询命令支持 `--json`。

## 状态

阶段 1–7 已完成 —— 项目基础、生命周期事件协议、认知状态、认知运行时、
MCP 服务器、Agent 集成与认知学习闭环 —— 以及 L0–L3 治理模型修订。
阶段 8 真实世界验证已完成恢复周期（P8-R），阶段 9 纵向观察正在进行中。

| 领域 | 验证状态 |
|---|---|
| Claude Code | 已在 Windows 上与 Claude Code 2.1.346 完成端到端验证（MCP 工具、Hook、Skill、Seed 采纳、任务 B 上下文激活、fail-open 行为） |
| Codex | Codex 0.179.0-alpha.5.1：MCP 注册/发现已验证；真实任务执行与 Hook 捕获仍待信任审核 |
| 平台 | 运行时测试在 Windows 上执行；CI 交叉编译 windows/amd64、darwin/arm64、linux/amd64 与 linux/arm64 |

各阶段设计、治理报告与验证证据见[文档](#文档)。

## 环境要求

- **Go 1.26 或更高版本**（默认 `GOTOOLCHAIN=auto` 时，Go 命令会自动下载
  对应工具链）。
- 无需 C 编译器、无需 CGO —— ALAYA 在 Windows、macOS 和 Linux 上都是
  单个可执行文件。

## 安装

从源码安装：

```bash
git clone https://github.com/alaya-agi/alaya.git
cd alaya
go install ./cmd/alaya
```

或带版本信息本地构建：

```bash
go build -trimpath \
  -ldflags "-X github.com/alaya-agi/alaya/internal/buildinfo.Version=0.1.0" \
  -o bin/alaya ./cmd/alaya
```

请确保 `$(go env GOPATH)/bin` 在 `PATH` 中（Windows 上是
`%USERPROFILE%\go\bin`）。

## 快速开始

```bash
alaya init        # 数据目录、config.yaml、SQLite 数据库与迁移
alaya status      # 运行时、配置与数据库状态
alaya doctor      # 环境、文件、SQLite 与迁移健康检查

# 查看被观察的世界
alaya agent list
alaya session list
alaya task list
alaya event list

# 审核受治理的认知
alaya proposal list
alaya seed list
alaya evaluation list

# 检索与上下文投影
alaya memory search --query "parser"
alaya knowledge search --query "parser"
alaya context build --description "修复 parser 缺陷"

# 保障数据安全
alaya backup create
```

命令结果写入 **stdout**（便于管道处理），结构化日志追加写入
`<数据目录>/logs/alaya.log`。stderr 仅用于命令错误与 Hook fail-open 诊断。

## 命令

### 生命周期

| 命令 | 用途 |
|---|---|
| `alaya init` | 创建数据目录、`config.yaml`、SQLite 数据库并执行迁移；可重复执行且并发安全 |
| `alaya status` | 显示配置来源、数据库状态、SQLite 设置与架构版本 |
| `alaya doctor` | 运行配置、运行时、数据目录、数据库、完整性与迁移检查 |
| `alaya config show` | 打印带来源注释的生效配置 |
| `alaya agent list` / `session list` / `task list` / `event list` | 查看 Agent、会话、关联任务与生命周期事件（支持 `--json`） |

### 认知

| 命令 | 用途 |
|---|---|
| `alaya proposal list` | 列出认知状态提案（按时间倒序） |
| `alaya proposal approve <id>` | 人工审核：在一个事务中应用待处理的 L3/延迟提案 |
| `alaya proposal reject <id>` | 人工审核：拒绝待处理提案，不创建任何实体 |
| `alaya seed list` / `seed inspect <id>` | 列出 Seed，查看溯源、状态迁移与审计历史 |
| `alaya seed adopt <id>` | 显式人工采纳：`candidate -> validated -> active` |
| `alaya seed reject <id>` | 拒绝候选 Seed（`candidate -> deprecated`） |
| `alaya seed retire <id>` | 将 Seed 退役至终态 `retired` |
| `alaya evaluation list` / `evaluation inspect <id>` | 查看不可变、有证据支撑的评估记录 |

### 检索与上下文

| 命令 | 用途 |
|---|---|
| `alaya memory search` | 带溯源的排序记忆检索（默认状态 `active`） |
| `alaya knowledge search` | 排序知识检索（默认状态 `supported`/`validated`） |
| `alaya context build` | 构建上下文投影，并记录适用的 active Seed 激活 |
| `alaya activation list` | 列出已记录的 Seed 激活（独立于 Seed 状态） |

### 集成与运维

| 命令 | 用途 |
|---|---|
| `alaya serve [--provider PROVIDER]` | 通过 stdio 运行 MCP 服务器（默认 provider 为 `mcp`） |
| `alaya hook claude` / `hook codex` | 从 stdin 摄取 Claude Code / Codex 的 Hook 载荷（fail-open） |
| `alaya install <codex\|claude>` | 为某个 Agent 全局安装 MCP 注册、Hook 与 Agent Skill |
| `alaya backup create` | 向 `<数据目录>/backups/` 写入经过校验的快照 |
| `alaya backup restore <file>` | 校验、暂存并原子安装备份（见[备份与恢复](#备份与恢复)） |

全局标志（位于子命令之前）：`alaya --home <dir>` 覆盖数据目录，
`alaya --config <file>` 覆盖配置文件，同时支持 `ALAYA_HOME` 与
`ALAYA_CONFIG` 环境变量。

## MCP 服务器

`alaya serve` 使用官方 Go SDK，通过 stdin/stdout 运行 ALAYA 的 MCP 服务器。
在任何 MCP 客户端中注册：

```json
{
  "mcpServers": {
    "alaya": {
      "command": "alaya",
      "args": ["serve", "--provider", "claude-code"]
    }
  }
}
```

当 MCP 与某 provider 的 Hook 搭配使用时，请传 `--provider claude-code` 或
`--provider codex`，让两条路径共享同一 Agent 身份；默认值为 `mcp`。

| 工具 | 用途 |
|---|---|
| `alaya_get_context` | 构建任务上下文投影（记忆、知识、适用的 active Seed、不确定性），并记录 Seed 激活 |
| `alaya_submit_event` | 通过幂等摄取服务提交生命周期事件 |
| `alaya_submit_experience` | 提交引用真实事件 ID 的经验提案 |
| `alaya_search_memory` | 带溯源的排序记忆检索 |
| `alaya_search_knowledge` | 带溯源的排序知识检索 |
| `alaya_list_seeds` | 按 query/status/limit 过滤列出 Seed |
| `alaya_propose_learning` | 在一个事务中按运行时策略提交记忆/知识/Seed/评估提案 |

说明：

- 协议消息只走 stdout；结构化日志写入 `<数据目录>/logs/alaya.log`。
- 任何 MCP 工具都不能批准、拒绝、采纳或退役提案或 Seed，也不提供原始
  数据库访问工具。显式人工审核保留在 CLI 中（`alaya proposal
  approve/reject`、`alaya seed adopt/reject/retire`）。
- L0–L2 提案可能被运行时策略自动应用；L3 或延迟提案保持 `pending` 等待
  人工审核，响应会报告 `accepted`、`pending` 或 `mixed`。
- 任务 ID 是关联标识符：新任务调用 `alaya_get_context` 时不传 `task_id`，
  保存返回的 UUID，并在整个任务中复用。事件、经验、记忆、知识与提案的
  ID 各不相同 —— 不要互相替代。

## Agent 集成

ALAYA 通过三种互补机制与 Claude Code 和 Codex 集成：**MCP**
（`alaya serve`）、**生命周期 Hook**（自动事件捕获）以及可移植的
**Agent Skill**（`skills/alaya/SKILL.md`）。

### 一键安装

在 `alaya init` 之后：

```bash
alaya install codex
alaya install claude
```

安装器使用当前 ALAYA 可执行文件的绝对路径，并且是合并（而非替换）你已有
的 Agent 配置。对 Codex，它会合并 `~/.codex/config.toml` 与
`~/.codex/hooks.json`，把内嵌 Skill 复制到 `~/.codex/skills/alaya`，并向
`~/.codex/AGENTS.md` 添加受管理的认知闭环块。对 Claude，它会合并
`~/.claude.json` 与 `~/.claude/settings.json`，把 Skill 复制到
`~/.claude/skills/alaya`，并向 `~/.claude/CLAUDE.md` 添加受管理块。

可用选项：`--agent-home <parent-home>`、`--command <alaya-path>`、
`--dry-run` 与 `--force`。Codex 仍需在 `/hooks` 中审核并信任非托管 Hook。

### 手动注册

Claude Code：

```bash
claude mcp add --transport stdio alaya -- alaya serve --provider claude-code
mkdir -p ~/.claude/skills && cp -r skills/alaya ~/.claude/skills/
```

Codex（`~/.codex/config.toml`）：

```toml
[mcp_servers.alaya]
command = "alaya"
args = ["serve", "--provider", "codex"]
```

两个 Agent 的完整 Hook JSON 由 `alaya install` 写入；手动等价配置与事件
映射表见 [`docs/PHASE6_DESIGN.md`](docs/PHASE6_DESIGN.md)。

### Hook 与隐私

- `alaya hook claude` / `alaya hook codex` 从 stdin 读取一个 JSON 载荷，
  并通过与 MCP、CLI 相同的幂等摄取服务将其作为被观察事件存入。
- 传 `--task-id <id>`（或设置 `ALAYA_TASK_ID`，或在输入中包含保留字段
  `alaya_task_id`），即可让 Hook 事件与 MCP 工具使用同一任务 ID。
- Hook 默认 **fail-open**：错误写入 stderr、退出码为 0，因此 Hook 永远
  不会干扰 Agent。测试时可使用 `--strict`。
- `capture.events: false` 禁用 Hook 摄取；`capture.tool_details: false`
  （默认）省略工具输入/响应/错误细节；`capture.raw_payloads: false`
  （默认）丢弃脱敏后的原始事件。
- 敏感键名与常见令牌格式会在**持久化之前**被脱敏；该机制是启发式的，
  并非完整的 PII 检测 —— 若需更严格的隐私控制，请禁用事件捕获或工具
  细节。

## 治理与学习闭环

运行时策略（`governance-revision-v1`）对每个认知变更分级：

| 等级 | 含义 | 典型示例 |
|---|---|---|
| **L0** | 自动 | 经验、评估、普通记忆 |
| **L1** | 验证 | 知识（运行时最多自动验证到 `supported`，需人工才能到 `validated`） |
| **L2** | 受监督的自动演化 | 具备数据库验证溯源的本地低风险 Seed |
| **L3** | 显式人工授权 | 高影响 Seed、受保护策略载荷、未知类型 |

每一个决策 —— 包括延迟、拒绝与退役 —— 都记录在认知状态迁移与审计日志中。
保留的治理元数据只能由运行时写入，调用方无法伪造。

### Seed 生命周期

```text
提案 ──▶ candidate ──▶ validated ──▶ active     （采纳）
            │
            └────────▶ deprecated                （拒绝）
任何非 retired ───────▶ retired                  （终态）
```

只有 `active` 的 Seed 会被投影与激活。采纳不会改变强度、置信度或成熟度；
激活是情境性证据，永远不是因果贡献的证明。

### 学习闭环

任务 A 事件 → 经验提案 → 评估记录 → 记忆/知识/Seed 提案 → 候选 Seed
（L2 自动采纳或 L3 人工采纳）→ 任务 B 上下文投影与 Seed 激活 → 新的
经验与带对照证据的 `seed_contribution` 评估。

评估结论刻意保持保守：`causal_status: not_established` 恒成立，基于对照的
结论必须有真实对照。评估永远不会修改 Seed 的分数、状态或激活记录。

## 备份与恢复

- `alaya backup create` 使用 SQLite 的 `VACUUM INTO`，即使数据库处于打开
  状态也能生成一致的单文件快照，随后以只读方式校验（完整性、外键、迁移
  状态）。
- `alaya backup restore <file>` 只读校验备份，对暂存副本应用待执行迁移，
  校验暂存副本，原子安装，并再次校验恢复后的数据库。安装前的任何失败都
  不会影响现有数据库。
- 不带 `--replace` 时，安装是独占式原子硬链接：并发恢复中恰好一个成功；
  不支持硬链接的文件系统会显式失败，而不是退回到有竞态的 rename。带
  `--replace` 时，文件被原子重命名，并清理陈旧的 WAL/SHM/journal 附属
  文件。
- **恢复是运维操作**：执行前请停止所有打开了目标数据库的 ALAYA 进程。
- 备份是本地文件，没有自动保留、轮转或时间点 WAL 归档。

## 配置

`config.yaml` 的默认位置：

- **Windows：** `%AppData%\alaya\config.yaml`
- **macOS / Linux：** `~/.alaya/config.yaml`

生成的默认配置：

```yaml
version: 1
data:
  directory: ~/.alaya          # Windows 上为绝对路径
storage:
  driver: sqlite
  path: alaya.db               # 相对于数据目录
  busy_timeout: 5000           # 毫秒
runtime:
  max_context_items: 20        # 投影条目总数上限；0 = 不额外限制
  max_context_tokens: 8000     # 投影文本预算；0 = 4000 回退值
capture:
  events: true
  tool_details: false
  raw_payloads: false
  retention_days: 0            # 清理 N 天前的 raw_event；0 = 关闭
governance:
  require_seed_approval: false       # true = 强制所有 Seed 走 L3 审核
  require_knowledge_review: false    # true = 默认知识检索只用 validated
logging:
  level: info                  # debug | info | warn | error
  format: text                 # text | json
```

解析优先级：

- **数据目录：** `--home` > `ALAYA_HOME` > `data.directory` > 系统默认。
- **配置文件：** `--config` > `ALAYA_CONFIG` > `<数据目录>/config.yaml`。
- **其余配置：** 配置文件 > 内置默认值。
- 未知键、不支持的版本、非法值以及多 YAML 文档都会以明确错误被拒绝。
  `alaya init` 永远不会覆盖已有配置文件，即使多个 `init` 并发执行。

数据目录布局：

```text
<数据目录>/
├── config.yaml
├── alaya.db          （打开时附带 SQLite -wal / -shm 文件）
├── backups/          alaya-<timestamp>-<id>.db 快照
├── logs/             alaya.log（结构化日志，仅追加）
└── skills/
```

## 开发

```bash
go fmt ./...
go vet ./...
go test ./...
go build ./...
```

CI 在每次 push 与 pull request 时运行：`gofmt -l .` 检查、
`go vet ./...`、`go test ./... -count=1`、`go test -race ./... -count=1`、
`go build ./...`，以及对 windows/amd64、darwin/arm64、linux/amd64 和
linux/arm64 的无 CGO 交叉编译。

测试不会触碰你的真实配置：CLI 测试注入临时 home/config 目录，SQLite 测试
在临时目录中针对真实数据库文件运行（无 mock），覆盖迁移升级、并发摄取、
治理分级、MCP 行为、Hook 规范化与备份/恢复竞态。最终交付证据与验收矩阵
见 [`docs/FINAL_ACCEPTANCE_REPORT.md`](docs/FINAL_ACCEPTANCE_REPORT.md)。

## 项目结构

```text
cmd/alaya/                  CLI 入口
internal/app/               组合根与运行时生命周期
internal/cli/               Cobra 命令
internal/config/            配置模式、优先级与校验
internal/domain/            纯领域模型（生命周期、认知、评估、治理）
internal/application/       生命周期、认知与备份服务及端口
internal/integration/       MCP 服务器、Claude/Codex Hook 适配器、共享 Hook 辅助
internal/storage/sqlite/    SQLite 存储、迁移、健康检查、备份引擎
internal/privacy/           凭据检测与脱敏
migrations/                 内嵌的版本化 SQL 迁移（0001–0005）
skills/alaya/               可移植 Agent Skill 与人格
docs/                       规格说明、阶段设计、报告
```

## 文档

**规格与决策**

- [`docs/mvp-design.md`](docs/mvp-design.md) —— 完整的产品与技术规格
- [`docs/IMPLEMENTATION_PLAN.md`](docs/IMPLEMENTATION_PLAN.md) —— 包边界、存储与 MCP 策略、里程碑、测试
- [`docs/TECHNICAL_DECISIONS.md`](docs/TECHNICAL_DECISIONS.md) —— 经过验证的依赖、配置、存储与备份决策
- [`docs/design/seed_dynamics.md`](docs/design/seed_dynamics.md) —— Seed 动力学理论与验证接口

**阶段设计**

- [`docs/PHASE3_DESIGN.md`](docs/PHASE3_DESIGN.md) —— 认知状态、溯源、提案、治理
- [`docs/PHASE4_DESIGN.md`](docs/PHASE4_DESIGN.md) —— 检索、上下文投影、Seed 激活
- [`docs/PHASE5_DESIGN.md`](docs/PHASE5_DESIGN.md) —— MCP 服务器工具契约与测试矩阵
- [`docs/PHASE6_DESIGN.md`](docs/PHASE6_DESIGN.md) —— Claude Code / Codex 适配器、脱敏、Skill 与安装
- [`docs/PHASE7_DESIGN.md`](docs/PHASE7_DESIGN.md) —— 评估记录、Seed 采纳、学习闭环验收

**治理与交付证据**

- [`docs/GOVERNANCE_REVISION_REPORT.md`](docs/GOVERNANCE_REVISION_REPORT.md) —— L0–L3 治理模型修订
- [`docs/GOVERNANCE_IMPLEMENTATION_AUDIT.md`](docs/GOVERNANCE_IMPLEMENTATION_AUDIT.md) —— 治理实现审计
- [`docs/FINAL_ACCEPTANCE_REPORT.md`](docs/FINAL_ACCEPTANCE_REPORT.md) —— 最终交付证据与验收矩阵

**阶段 8 / 阶段 9 验证**

- [`docs/PHASE8_VALIDATION_PLAN.md`](docs/PHASE8_VALIDATION_PLAN.md) —— 真实世界认知验证协议
- [`docs/PHASE8_EVALUATION_PROTOCOL.md`](docs/PHASE8_EVALUATION_PROTOCOL.md) —— 冻结的运行矩阵、评分与错误分类
- [`docs/PHASE8_TASK_CATALOG.md`](docs/PHASE8_TASK_CATALOG.md) —— 冻结的任务目录
- [`docs/PHASE8_USAGE_GUIDE.md`](docs/PHASE8_USAGE_GUIDE.md) —— 精简的阶段 8 使用指南
- [`docs/PHASE8_OPERATIONAL_READINESS.md`](docs/PHASE8_OPERATIONAL_READINESS.md) —— P8.1 就绪探针结果
- [`docs/PHASE8_PILOT_SETUP_VALIDATION.md`](docs/PHASE8_PILOT_SETUP_VALIDATION.md) —— 六臂环境验证
- [`docs/P8_RECOVERY_REPORT.md`](docs/P8_RECOVERY_REPORT.md) —— 阶段 8 恢复报告
- [`docs/PHASE9_PLAN.md`](docs/PHASE9_PLAN.md) —— 阶段 9 纵向验证计划
- [`docs/PHASE9_OBSERVATIONS.md`](docs/PHASE9_OBSERVATIONS.md) —— 阶段 9 观察记录
