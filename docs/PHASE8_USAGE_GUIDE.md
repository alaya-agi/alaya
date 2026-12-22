# Phase 8 — Real-world Usage Guide（最小使用手册）

**Status:** P8.2 updated（2026-12-21）
**Companion:** [`PHASE8_OPERATIONAL_READINESS.md`](PHASE8_OPERATIONAL_READINESS.md)、[`PHASE8_VALIDATION_PLAN.md`](PHASE8_VALIDATION_PLAN.md)、[`PHASE8_EVALUATION_PROTOCOL.md`](PHASE8_EVALUATION_PROTOCOL.md)、[`PHASE8_PILOT_SETUP_VALIDATION.md`](PHASE8_PILOT_SETUP_VALIDATION.md)

本手册只覆盖 Phase 8 真实使用验证所需的最小流程：隔离初始化、Claude Code 接入、基本认知工作流、备份恢复与已知限制。它不新增功能，也不替代完整 README。

## 1. 初始化隔离环境

不要使用真实 profile；为每个实验组/任务使用独立目录：

```powershell
$base = "build/phase8/my-run"
$alayaHome = "$base/alaya-home"

go build -o build/phase8/bin/alaya.exe ./cmd/alaya
.\build\phase8\bin\alaya.exe init --home $alayaHome
.\build\phase8\bin\alaya.exe doctor --home $alayaHome
.\build\phase8\bin\alaya.exe config show --home $alayaHome
```

默认配置要点：

- `runtime.max_context_items: 20`
- `runtime.max_context_tokens: 8000`
- `capture.events: true`
- `capture.tool_details: false`
- `capture.raw_payloads: false`
- `governance.require_seed_approval: false`
- `governance.require_knowledge_review: false`

### 1.1 P8.2 实验环境脚本

正式 pilot 不再手工创建 home；使用 [`Setup-PilotRun.ps1`](../scripts/phase8/Setup-PilotRun.ps1) 为每个任务创建基准 clone，并为每个实验臂维护持久 ALAYA home：

```powershell
# C1 / B 等主臂：home 在 arms/<Arm>/alaya-home，跨任务保留
.\scripts\phase8\Setup-PilotRun.ps1 -TaskId P8-T01 -Arm C1 -PhaseRoot build\phase8\pilot

# M=20 后一次性分叉（示例：C2 从 C1、B0/D 从 B）
.\scripts\phase8\Setup-PilotRun.ps1 -TaskId P8-T21 -Arm C2 -PhaseRoot build\phase8\pilot -ForkFromC1
.\scripts\phase8\Setup-PilotRun.ps1 -TaskId P8-T21 -Arm B0 -PhaseRoot build\phase8\pilot -ForkFromB
.\scripts\phase8\Setup-PilotRun.ps1 -TaskId P8-T21 -Arm D  -PhaseRoot build\phase8\pilot -ForkFromB
```

运行任务：

```powershell
.\scripts\phase8\Run-PilotTask.ps1 -TaskId P8-T01 -Arm C1 -PhaseRoot build\phase8\pilot `
  -MaxBudgetUsd 5.00 -TimeoutMinutes 30
```

`Run-PilotTask.ps1` 在未提供 `-Prompt` / `-PromptFile` 时从冻结的 `docs/PHASE8_TASK_CATALOG.md` 生成相同任务 prompt；会加载用户 `.claude/settings.json` 的 `env` 到子进程（不写入产物），使用冻结模型 `opencode-go/deepseek-v4.1-flash`、`--output-format stream-json --verbose`、`--strict-mcp-config`、`--permission-mode dontAsk`，并把完整会话、`result.json`、diff、运行前后状态快照和实际 Context 保存到 `build/phase8/...`（gitignored）。Hooks 配置写在 run 目录的 `hooks-settings.json`，通过 `--settings` 传入，不放进任务 repo。

一键验证六个实验臂、C2 分叉和真实 Claude 探针：

```powershell
.\scripts\phase8\Invoke-PilotIsolationCheck.ps1 -BaseCommit d866222
```

## 2. 备份与恢复

```powershell
.\build\phase8\bin\alaya.exe backup create --home $alayaHome
.\build\phase8\bin\alaya.exe backup restore <backup-file> --home $restoreHome --replace
```

恢复前停止所有打开目标数据库的 ALAYA 进程。目标数据库已存在时必须显式加 `--replace`；失败时原数据库与 sidecar 文件保持不变。

## 3. Claude Code 接入

### 3.1 MCP 配置

创建 `mcp.json`（路径与 home 按实际修改）：

```json
{
  "mcpServers": {
    "alaya": {
      "type": "stdio",
      "command": "D:\\Codes\\qiulin\\alaya\\build\\phase8\\bin\\alaya.exe",
      "args": ["serve", "--home", "D:\\Codes\\qiulin\\alaya\\build\\phase8\\my-run\\alaya-home", "--provider", "claude-code"]
    }
  }
}
```

使用 `--strict-mcp-config` 可以忽略用户级其他 MCP server，只加载本次配置。
`--provider claude-code` 使 MCP 提交的事件与 Claude Code hooks 使用同一 provider/agent
身份（`agent_id: "claude-code"`），避免 agent conflict；Codex 对应使用
`--provider codex` 与 `agent_id: "codex"`。

### 3.2 Hooks 配置

手工配置时可在项目 `.claude/settings.json` 中配置最小生命周期 hooks（与 README 一致的核心事件）；P8.2 脚本改为把同样内容写到 run 目录的 `hooks-settings.json` 并通过 `--settings` 加载：

```json
{
  "hooks": {
    "SessionStart": [{"hooks": [{"type": "command", "command": "\"D:\\Codes\\qiulin\\alaya\\build\\phase8\\bin\\alaya.exe\" hook claude --home \"D:\\Codes\\qiulin\\alaya\\build\\phase8\\my-run\\alaya-home\""}]}],
    "UserPromptSubmit": [{"hooks": [{"type": "command", "command": "\"D:\\Codes\\qiulin\\alaya\\build\\phase8\\bin\\alaya.exe\" hook claude --home \"D:\\Codes\\qiulin\\alaya\\build\\phase8\\my-run\\alaya-home\""}]}],
    "PreToolUse": [{"hooks": [{"type": "command", "command": "\"D:\\Codes\\qiulin\\alaya\\build\\phase8\\bin\\alaya.exe\" hook claude --home \"D:\\Codes\\qiulin\\alaya\\build\\phase8\\my-run\\alaya-home\""}]}],
    "PostToolUse": [{"hooks": [{"type": "command", "command": "\"D:\\Codes\\qiulin\\alaya\\build\\phase8\\bin\\alaya.exe\" hook claude --home \"D:\\Codes\\qiulin\\alaya\\build\\phase8\\my-run\\alaya-home\""}]}],
    "Stop": [{"hooks": [{"type": "command", "command": "\"D:\\Codes\\qiulin\\alaya\\build\\phase8\\bin\\alaya.exe\" hook claude --home \"D:\\Codes\\qiulin\\alaya\\build\\phase8\\my-run\\alaya-home\""}]}],
    "SessionEnd": [{"hooks": [{"type": "command", "command": "\"D:\\Codes\\qiulin\\alaya\\build\\phase8\\bin\\alaya.exe\" hook claude --home \"D:\\Codes\\qiulin\\alaya\\build\\phase8\\my-run\\alaya-home\""}]}]
  }
}
```

其余事件（`PostToolUseFailure`、`SubagentStart`、`SubagentStop`、`PreCompact`、`PostCompact` 等）可按 README 的完整列表加入。Hooks 是 fail-open 的；失败不会中断 Agent。

要让 hooks 与 MCP/Skill 使用同一个 Task ID，在 hook 命令中追加
`--task-id <manifest_task_id>`，或设置环境变量 `ALAYA_TASK_ID`，或由 hook 输入提供保留字段
`alaya_task_id`。例如：

```text
alaya.exe hook claude --home <alaya-home> --task-id p81-demo
```

不传显式 Task ID 时，hooks 仍按 prompt/Stop 与会话推断任务；此时不要假设推断出的 UUID
等于 MCP 的 `task_id`。

### 3.3 Skill 安装

将 `skills/alaya/SKILL.md` 复制到项目级目录：

```powershell
New-Item -ItemType Directory -Force -Path ".claude/skills/alaya" | Out-Null
Copy-Item skills/alaya/SKILL.md .claude/skills/alaya/SKILL.md
```

Skill 明确区分五种 ID：Task ID、Session ID、Event ID、Experience ID 和 Proposal ID。hooks
不向 Agent 暴露 Event ID；提交 Experience 前必须先调用 `alaya_submit_event`，把返回的
`event.id` 显式放入 `source_event_ids`。`evidence_refs` 是自由文本证据，不会被转换为
Event ID；`alaya_submit_experience` 也不接受 `agent_id`（`agent_id` 只属于
`alaya_submit_event`）。

### 3.4 运行验证示例

```powershell
claude -p `
  --setting-sources project `
  --strict-mcp-config `
  --mcp-config build/phase8/my-run/mcp.json `
  --model opencode-go/deepseek-v4.1-flash `
  --allowedTools "Read,mcp__alaya__alaya_get_context,mcp__alaya__alaya_submit_event,mcp__alaya__alaya_submit_experience,mcp__alaya__alaya_propose_learning" `
  --permission-mode dontAsk `
  --no-session-persistence `
  "Follow the alaya skill. Use task_id 'p81-demo' and agent_id 'claude-code'. Call alaya_get_context, call alaya_submit_event to obtain an Event ID, submit an Experience with source_event_ids, then propose one Memory using the returned Experience ID and one Knowledge using the returned Memory ID. Reply with the real returned IDs and DONE."
```

注意：

- 若用户级 Claude 设置中包含认证环境（如 `ANTHROPIC_BASE_URL` / token），`--setting-sources project` 可能不会加载它们；在验证环境中需要由进程环境提供，或改用可控的隔离配置。不要把凭据写入项目文件。
- 使用项目级 `.claude/` 与临时 ALAYA home，避免污染真实 profile。
- 首次验证时确认 `claude mcp list` 或会话初始化结果显示 `alaya` 已连接、七个工具可用。
- P8.2 的 `Run-PilotTask.ps1` 已自动从用户 `.claude/settings.json` 的 `env` 块提供认证环境，并禁用 `WebFetch` / `WebSearch`。

## 4. 基本认知工作流

1. **Before task：** 调用 `alaya_get_context`，提供 `task_id` 与清晰的 `task_description`；阅读 `uncertainties`，将其视为建议而非指令。
2. **Work：** 由 hooks 自动捕获生命周期事件；Agent 专注任务本身。需要与 MCP 共享 Task ID 时，hooks 使用 `--task-id`/`ALAYA_TASK_ID`/`alaya_task_id`。
3. **Event：** 调用 `alaya_submit_event`（使用与服务器 provider 一致的 `agent_id`，例如 `claude-code`），取得并保存返回的 `event.id`（Event ID）。
4. **Experience：** 调用 `alaya_submit_experience`，显式传入 `source_event_ids: [Event ID]`；只在返回 `status: accepted`（或后续人工批准）后，把返回的 `id` 当作 Experience ID 使用。若 `status: pending`，检查 `decision_status`/`decision_reason`，不要把 pending proposal ID 当作既有实体。
5. **Propose learning（仅在证据支持时）：** 通过 `alaya_propose_learning` 提交 Memory / Knowledge / Seed / Evaluation。Memory `source_experience_ids` 使用 Experience ID；Knowledge `source_memory_ids` 使用 Memory ID；Seed 使用 Experience/Knowledge ID；Event ID 只放 `source_event_ids`，`evidence_refs` 不替代类型化 ID。accepted 的提案 ID 同时是创建的实体 ID；L3 或 deferred 保持 pending。
6. **Verify：**

```powershell
.\build\phase8\bin\alaya.exe proposal list --home $alayaHome --type experience --status accepted
.\build\phase8\bin\alaya.exe event list --home $alayaHome --limit 50
.\build\phase8\bin\alaya.exe seed list --home $alayaHome
.\build\phase8\bin\alaya.exe context build --home $alayaHome --task <task-id> --description "<描述>"
```

## 5. 任务 ID、成本与实验记录

P8-R 后推荐每条 hook 命令都带显式 `--task-id <manifest_task_id>`（或 `ALAYA_TASK_ID` /
`alaya_task_id`），使 hook 事件与 MCP 调用落在同一 task row。对历史运行或未传显式 ID 的
hook 运行，仍应在记录中保存以下映射：

- `manifest_task_id`（任务目录中的任务 ID）
- `hook_task_id`（由 hooks 自动创建的 task）
- `mcp_task_id`（MCP/Skill 使用的 `task_id`）
- `session_id`（Claude Code `result.session_id`）

使用 `--output-format json` 时，Claude Code 的最终 `result` 对象包含 `usage`（input/output/cache tokens）、`total_cost_usd` 与 `session_id`，可直接用于 Task Completion Cost 和会话关联。示例：

```powershell
$raw = claude -p --output-format json ... 2>$null
$result = $raw | ConvertFrom-Json
$result.session_id
$result.usage
$result.total_cost_usd
```

如果改用交互式会话，则需要从 transcript 解析用量，或在报告中明确使用 wall-clock / 轮次 / 工具调用作为替代成本口径。

已冻结并验证的实验臂工具隔离：A 不注册 ALAYA；B/B0/C2/D 的 MCP 工具集不含 `mcp__alaya__alaya_list_seeds`；B0 同时不含 `mcp__alaya__alaya_search_knowledge`；C1 使用完整七个工具。配置侧配合 `require_seed_approval` / `require_knowledge_review`。验证结果见 [`PHASE8_PILOT_SETUP_VALIDATION.md`](PHASE8_PILOT_SETUP_VALIDATION.md)。

Phase 8 已固定的模型为 `opencode-go/deepseek-v4.1-flash`（Claude Code 2.1.353 已用最小探针验证）；替换上面示例中的 `<working-model>` 即可。实验期间不要更换模型。

## 6. 已知限制（P8.1/P8.2）

- **Task ID 映射：** 传 `--task-id`（或 `ALAYA_TASK_ID` / `alaya_task_id`）时 hooks 与 MCP 共享同一 task row；未传时 hooks 仍会创建推断 task（UUID），与 MCP 的 `task_id` 不同。历史数据保留 `manifest_task_id` / `hook_task_id` / `mcp_task_id` / `session_id` 的映射；分析时按 `manifest_task_id` 与 `session_id` 关联。
- **Provider 对齐：** 与 Claude/Codex hooks 共用同一 agent 时，MCP 服务器必须分别使用 `--provider claude-code` / `--provider codex`，且 `alaya_submit_event` 的 `agent_id` 必须匹配；默认 provider 为 `mcp`。
- **模型固定：** 本机默认路由模型 `opencode-go/hy4` 曾被代理以 403 拒绝；P8.2 已固定并实测 `opencode-go/deepseek-v4.1-flash`（Claude Code 2.1.353 会打印 `unrecognized_model` 警告但调用成功）。
- **Seed/Knowledge 隔离：** `alaya_get_context` 总是投影 active Seeds。B/B0/C2/D 通过 `require_seed_approval: true` 保证不产生新 active Seed；B0 通过 `require_knowledge_review: true` 隐藏非 validated Knowledge。若在这些臂人工 adopt Seed，隔离会失效；runner 会检查并记录 active Seed 增加。
- **B0/D/C2 分叉混淆：** B0/D 从 B、C2 从 C1 在 M=20 时继承状态；历史 Memory/Knowledge 仍带有源臂行为影响，属于已声明限制。
- **D 注入格式：** D 的静态原则位于任务 prompt 末尾，无法与 `alaya_get_context` 的 Seed 投影保持完全相同的格式/位置，因此 D 仅作诊断参考。
- **命令注意：** `alaya config` 需要子命令 `show`；`alaya memory search` 必须提供 query、id 或 tag。
- **未验证范围：** Codex 真实认证、Linux/macOS 运行时不在 P8.1 范围内，属于 P8.5；P8.1 的真实 Claude Code 验证仅覆盖 Windows、基本 MCP/hooks/skill/Experience 工作流，不代表完整 Seed 学习闭环。

完整证据与结论见 [`PHASE8_OPERATIONAL_READINESS.md`](PHASE8_OPERATIONAL_READINESS.md)。
