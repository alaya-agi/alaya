# Phase 8 — Real-world Usage Guide（最小使用手册）

**Status:** P8.1 deliverable（2026-12-21）
**Companion:** [`PHASE8_OPERATIONAL_READINESS.md`](PHASE8_OPERATIONAL_READINESS.md)、[`PHASE8_VALIDATION_PLAN.md`](PHASE8_VALIDATION_PLAN.md)

本手册只覆盖 Phase 8 真实使用验证所需的最小流程：隔离初始化、Claude Code 接入、基本认知工作流、备份恢复与已知限制。它不新增功能，也不替代完整 README。

## 1. 初始化隔离环境

不要使用真实 profile；为每个实验组/任务使用独立目录：

```powershell
$base = "build/phase8/my-run"
$home = "$base/alaya-home"

go build -o build/phase8/bin/alaya.exe ./cmd/alaya
.\build\phase8\bin\alaya.exe init --home $home
.\build\phase8\bin\alaya.exe doctor --home $home
.\build\phase8\bin\alaya.exe config show --home $home
```

默认配置要点：

- `runtime.max_context_items: 20`
- `runtime.max_context_tokens: 8000`
- `capture.events: true`
- `capture.tool_details: false`
- `capture.raw_payloads: false`
- `governance.require_seed_approval: false`
- `governance.require_knowledge_review: false`

## 2. 备份与恢复

```powershell
.\build\phase8\bin\alaya.exe backup create --home $home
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
      "args": ["serve", "--home", "D:\\Codes\\qiulin\\alaya\\build\\phase8\\my-run\\alaya-home"]
    }
  }
}
```

使用 `--strict-mcp-config` 可以忽略用户级其他 MCP server，只加载本次配置。

### 3.2 Hooks 配置

在项目 `.claude/settings.json` 中配置最小生命周期 hooks（与 README 一致的核心事件）：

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

### 3.3 Skill 安装

将 `skills/alaya/SKILL.md` 复制到项目级目录：

```powershell
New-Item -ItemType Directory -Force -Path ".claude/skills/alaya" | Out-Null
Copy-Item skills/alaya/SKILL.md .claude/skills/alaya/SKILL.md
```

Skill 说明中已包含事件 ID 的回退方式：hooks 不向 Agent 暴露事件 ID；如果 `alaya_submit_experience` 需要事件 ID，先调用 `alaya_submit_event` 获取返回的 ID，再提交 Experience。

### 3.4 运行验证示例

```powershell
claude -p `
  --setting-sources project `
  --strict-mcp-config `
  --mcp-config build/phase8/my-run/mcp.json `
  --model <working-model> `
  --allowedTools "Read,mcp__alaya__alaya_get_context,mcp__alaya__alaya_submit_event,mcp__alaya__alaya_submit_experience" `
  --permission-mode dontAsk `
  --no-session-persistence `
  "Follow the alaya skill. Use task_id 'p81-demo'. Call alaya_get_context, submit a concise Experience for the task, and reply DONE."
```

注意：

- 若用户级 Claude 设置中包含认证环境（如 `ANTHROPIC_BASE_URL` / token），`--setting-sources project` 可能不会加载它们；在验证环境中需要由进程环境提供，或改用可控的隔离配置。不要把凭据写入项目文件。
- 使用项目级 `.claude/` 与临时 ALAYA home，避免污染真实 profile。
- 首次验证时确认 `claude mcp list` 或会话初始化结果显示 `alaya` 已连接、七个工具可用。

## 4. 基本认知工作流

1. **Before task：** 调用 `alaya_get_context`，提供 `task_id` 与清晰的 `task_description`；阅读 `uncertainties`，将其视为建议而非指令。
2. **Work：** 由 hooks 自动捕获生命周期事件；Agent 专注任务本身。
3. **After task：** 需要事件 ID 但当前不可见时，先调用 `alaya_submit_event`（例如 `event_type: task.completed`）取得事件 ID；再调用 `alaya_submit_experience` 提交简明、事实性的 Experience。
4. **Propose learning（仅在证据支持时）：** 通过 `alaya_propose_learning` 提交 Memory / Knowledge / Seed / Evaluation；注意 L0–L3 治理可能自动应用或保持 pending。
5. **Verify：**

```powershell
.\build\phase8\bin\alaya.exe proposal list --home $home --type experience --status accepted
.\build\phase8\bin\alaya.exe event list --home $home --limit 50
.\build\phase8\bin\alaya.exe seed list --home $home
.\build\phase8\bin\alaya.exe context build --home $home --task <task-id> --description "<描述>"
```

## 5. 任务 ID、成本与实验记录

P8.1 探针确认：hook 自动推断的 task 与 MCP 显式传入的 `task_id` 可能不是同一个 task row。每次运行记录必须同时保存：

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

计划中的实验臂工具隔离（P8.2 需验证）：A 不注册 ALAYA；B/B0/C2 禁用 `mcp__alaya__alaya_list_seeds`；B0 同时禁用 `mcp__alaya__alaya_search_knowledge`；C1 使用完整工具。配置侧配合 `require_seed_approval` / `require_knowledge_review`，不得只依赖提示词约束。

## 6. 已知限制（P8.1 发现）

- **Task ID 映射：** hooks 推断的 task（例如 `Untitled task` / 生成的 UUID）与 MCP 显式传入的 `task_id` 不是同一个 task row；P8.2 必须定义 manifest task ID 与 hook task 的映射方式。
- **模型固定：** 本机默认路由模型 `opencode-go/hy4` 在本地代理返回 403；P8.1 探针改用 `zhipu/glm-5.4`。P8.2 必须固定一个可用模型并记录精确标识。
- **Seed/Knowledge 隔离：** `alaya_get_context` 总是投影 active Seeds；`alaya_list_seeds` 会返回 candidate/pending Seeds。实验中的 B/B0/C2 需要冻结配置与工具限制（或显式开关），这属于 P8.2 前置决策。
- **命令注意：** `alaya config` 需要子命令 `show`；`alaya memory search` 必须提供 query、id 或 tag。
- **未验证范围：** Codex 真实认证、Linux/macOS 运行时不在 P8.1 范围内，属于 P8.5；P8.1 的真实 Claude Code 验证仅覆盖 Windows、基本 MCP/hooks/skill/Experience 工作流，不代表完整 Seed 学习闭环。

完整证据与结论见 [`PHASE8_OPERATIONAL_READINESS.md`](PHASE8_OPERATIONAL_READINESS.md)。
