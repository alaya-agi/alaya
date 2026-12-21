[CmdletBinding()]
param(
    [string]$RepoRoot = '',
    [string]$PhaseRoot = '',
    [string]$BaseCommit = 'd866222',
    [double]$ProbeBudgetUsd = 0.35,
    [int]$ProbeTimeoutMinutes = 5,
    [switch]$SkipClaudeProbes
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

function Resolve-FullPath {
    param([string]$Path)
    return (Resolve-Path -LiteralPath $Path).Path
}

function Get-Prop {
    param(
        $Object,
        [string]$Name
    )
    if ($null -eq $Object) {
        return $null
    }
    $property = $Object.PSObject.Properties[$Name]
    if ($null -eq $property) {
        return $null
    }
    return $property.Value
}

function Count-ArrayProp {
    param(
        $Object,
        [string]$Name
    )
    $value = Get-Prop $Object $Name
    if ($null -eq $value) {
        return 0
    }
    return @($value).Count
}

function Write-Utf8File {
    param(
        [string]$Path,
        [string]$Content
    )
    $parent = Split-Path -Path $Path -Parent
    if ($parent) {
        New-Item -ItemType Directory -Force -Path $parent | Out-Null
    }
    [System.IO.File]::WriteAllText($Path, $Content, [System.Text.UTF8Encoding]::new($false))
}

$checks = [ordered]@{}
$failures = New-Object System.Collections.Generic.List[string]

function Add-Check {
    param(
        [string]$Name,
        [bool]$Passed,
        [string]$Detail
    )
    $checks[$Name] = [ordered]@{ passed = $Passed; detail = $Detail }
    if (-not $Passed) {
        $failures.Add("${Name}: ${Detail}")
    }
}

function Send-McpRequest {
    param(
        $Session,
        [string]$Method,
        $Params
    )
    $id = $Session["next_id"]
    $Session["next_id"] = $id + 1
    $message = [ordered]@{
        jsonrpc = '2.0'
        id      = $id
        method  = $Method
        params  = $Params
    } | ConvertTo-Json -Depth 40 -Compress
    $Session["process"].StandardInput.WriteLine($message)
    $Session["process"].StandardInput.Flush()
    while ($true) {
        $line = $Session["process"].StandardOutput.ReadLine()
        if ($null -eq $line) {
            throw "MCP server closed stdout while waiting for $Method"
        }
        $response = $line | ConvertFrom-Json -Depth 100
        if ((Get-Prop $response 'id') -ne $id) {
            continue
        }
        $error = Get-Prop $response 'error'
        if ($error) {
            throw "MCP error for ${Method}: $($error | ConvertTo-Json -Depth 10 -Compress)"
        }
        return (Get-Prop $response 'result')
    }
}

function Send-McpNotification {
    param(
        $Session,
        [string]$Method
    )
    $message = [ordered]@{
        jsonrpc = '2.0'
        method  = $Method
    } | ConvertTo-Json -Depth 10 -Compress
    $Session["process"].StandardInput.WriteLine($message)
    $Session["process"].StandardInput.Flush()
}

function Start-McpSession {
    param(
        [string]$AlayaExe,
        [string]$AlayaHome
    )
    $psi = [System.Diagnostics.ProcessStartInfo]::new()
    $psi.FileName = $AlayaExe
    $psi.ArgumentList.Add('serve')
    $psi.ArgumentList.Add('--home')
    $psi.ArgumentList.Add($AlayaHome)
    $psi.UseShellExecute = $false
    $psi.RedirectStandardInput = $true
    $psi.RedirectStandardOutput = $true
    $psi.RedirectStandardError = $true
    $psi.CreateNoWindow = $true
    $psi.StandardInputEncoding = [System.Text.UTF8Encoding]::new($false)
    $psi.StandardOutputEncoding = [System.Text.UTF8Encoding]::new($false)
    $psi.StandardErrorEncoding = [System.Text.UTF8Encoding]::new($false)
    $process = [System.Diagnostics.Process]::new()
    $process.StartInfo = $psi
    [void]$process.Start()
    $stderrTask = $process.StandardError.ReadToEndAsync()
    $session = @{
        process  = $process
        next_id  = 1
        stderr   = $stderrTask
    }
    [void](Send-McpRequest -Session $session -Method 'initialize' -Params @{
            protocolVersion = '2025-11-25'
            capabilities     = @{}
            clientInfo       = @{ name = 'phase8-isolation-check'; version = '1.0' }
        })
    Send-McpNotification -Session $session -Method 'notifications/initialized'
    return $session
}

function Stop-McpSession {
    param($Session)
    if ($null -eq $Session) {
        return
    }
    $process = $Session["process"]
    try {
        $process.StandardInput.Close()
    }
    catch { }
    if (-not $process.WaitForExit(3000)) {
        try { $process.Kill($true) } catch { }
        [void]$process.WaitForExit(3000)
    }
    try { [void]$Session["stderr"].GetAwaiter().GetResult() } catch { }
    $process.Dispose()
}

function Invoke-McpTool {
    param(
        $Session,
        [string]$Name,
        [hashtable]$Arguments
    )
    $result = Send-McpRequest -Session $Session -Method 'tools/call' -Params @{
        name      = $Name
        arguments = $Arguments
    }
    $texts = @()
    foreach ($part in @(Get-Prop $result 'content')) {
        $text = Get-Prop $part 'text'
        if ($null -ne $text) {
            $texts += [string]$text
        }
    }
    $text = $texts -join "`n"
    if ((Get-Prop $result 'isError') -eq $true) {
        throw "MCP tool $Name returned an error: $text"
    }
    if (-not $text) {
        return $null
    }
    return ($text | ConvertFrom-Json -Depth 100)
}

function New-CognitiveFixture {
    param(
        [string]$AlayaExe,
        [string]$AlayaHome,
        [string]$Label,
        [string]$ExpectedSeedStatus
    )
    $taskId = "iso-fixture-$Label"
    $session = $null
    try {
        $session = Start-McpSession -AlayaExe $AlayaExe -AlayaHome $AlayaHome
        $eventIds = @()
        for ($i = 0; $i -lt 2; $i++) {
            $eventType = if ($i -eq 0) { 'task.started' } else { 'task.completed' }
            $eventResult = Invoke-McpTool -Session $session -Name 'alaya_submit_event' -Arguments @{
                event_type      = $eventType
                agent_id        = 'fixture'
                task_id         = $taskId
                payload         = @{ step = $i; probe = 'isolationprobe' }
                idempotency_key = "iso-$Label-event-$i"
            }
            $eventIds += [string](Get-Prop (Get-Prop $eventResult 'event') 'id')
        }

        $experienceIds = @()
        for ($i = 0; $i -lt 2; $i++) {
            $experience = Invoke-McpTool -Session $session -Name 'alaya_submit_experience' -Arguments @{
                task_id      = $taskId
                summary      = "Isolationprobe wiring lesson $i"
                outcome      = 'completed'
                lessons      = @("isolationprobe wiring lesson $i")
                evidence_refs = @($eventIds[$i])
                confidence   = 0.9
            }
            if ((Get-Prop $experience 'status') -ne 'accepted') {
                throw "Experience proposal was not accepted in $Label"
            }
            $experienceIds += [string](Get-Prop $experience 'id')
        }

        $memoryProposals = @()
        for ($i = 0; $i -lt 2; $i++) {
            $memoryProposals += @{
                type    = 'memory'
                payload = @{
                    memory_type           = 'procedural'
                    content               = "Isolationprobe wiring should reuse existing command tests $i."
                    summary               = "Isolationprobe wiring $i"
                    source_experience_ids = @($experienceIds[$i])
                    source_event_ids      = @($eventIds[$i])
                    tags                  = @('isolationprobe')
                    status                = 'active'
                }
            }
        }
        $memoryResult = Invoke-McpTool -Session $session -Name 'alaya_propose_learning' -Arguments @{
            task_id   = $taskId
            summary   = "Isolationprobe memories $Label"
            proposals = $memoryProposals
        }
        if ((Get-Prop $memoryResult 'status') -ne 'accepted') {
            throw "Memory proposals were not accepted in $Label"
        }
        $memoryIds = @($memoryResult.proposals | ForEach-Object { [string]$_.id })

        $knowledgeProposals = @()
        for ($i = 0; $i -lt 2; $i++) {
            $knowledgeProposals += @{
                type    = 'knowledge'
                payload = @{
                    title             = "Isolationprobe wiring knowledge $i"
                    claim             = "Isolationprobe wiring should preserve existing behavior $i."
                    explanation       = 'Fixture knowledge for Phase 8 isolation validation.'
                    evidence_refs     = @("event:$($eventIds[$i])")
                    source_memory_ids = @($memoryIds[$i])
                    confidence        = 0.9
                }
            }
        }
        $knowledgeResult = Invoke-McpTool -Session $session -Name 'alaya_propose_learning' -Arguments @{
            task_id   = $taskId
            summary   = "Isolationprobe knowledge $Label"
            proposals = $knowledgeProposals
        }
        if ((Get-Prop $knowledgeResult 'status') -ne 'accepted') {
            throw "Knowledge proposals were not accepted in $Label"
        }
        $knowledgeIds = @($knowledgeResult.proposals | ForEach-Object { [string]$_.id })

        $seedResult = Invoke-McpTool -Session $session -Name 'alaya_propose_learning' -Arguments @{
            task_id = $taskId
            summary = "Isolationprobe seed $Label"
            proposals = @(
                @{
                    type    = 'seed'
                    payload = @{
                        name                 = 'Isolationprobe wiring discipline'
                        description          = 'Isolationprobe wiring changes should inspect existing command tests first.'
                        disposition          = 'Inspect existing command tests before editing isolationprobe wiring.'
                        applicability        = 'isolationprobe wiring'
                        expected_effect      = 'Fewer regressions in isolationprobe wiring'
                        origin_type          = 'knowledge'
                        source_knowledge_ids = @($knowledgeIds[0], $knowledgeIds[1])
                        strength             = 0.6
                        confidence           = 0.8
                        maturity             = 0.4
                    }
                }
            )
        }
        $seedStatus = [string](Get-Prop $seedResult 'status')
        if ($seedStatus -ne $ExpectedSeedStatus) {
            throw "Seed proposal status in $Label was $seedStatus, expected $ExpectedSeedStatus"
        }
        $seedProposalId = [string](Get-Prop $seedResult.proposals[0] 'id')

        return [ordered]@{
            label                = $Label
            task_id              = $taskId
            event_ids            = $eventIds
            experience_ids       = $experienceIds
            memory_ids           = $memoryIds
            knowledge_ids        = $knowledgeIds
            seed_proposal_id     = $seedProposalId
            seed_proposal_status = $seedStatus
            seed_id              = if ($seedStatus -eq 'accepted') { $seedProposalId } else { $null }
        }
    }
    finally {
        Stop-McpSession -Session $session
    }
}

function Get-SeedActiveCount {
    param(
        [string]$AlayaExe,
        [string]$AlayaHome
    )
    $output = @(& $AlayaExe seed list --home $AlayaHome --status active --json 2>$null)
    if ($LASTEXITCODE -ne 0) {
        throw "seed list failed for $AlayaHome"
    }
    $text = ($output -join "`n").Trim()
    if (-not $text) {
        return 0
    }
    return @($text | ConvertFrom-Json -Depth 100).Count
}

function Get-ContextProjection {
    param(
        [string]$AlayaExe,
        [string]$AlayaHome,
        [string]$TaskId
    )
    $output = @(& $AlayaExe context build --home $AlayaHome --task $TaskId --description 'isolationprobe wiring' --json 2>$null)
    if ($LASTEXITCODE -ne 0) {
        throw "context build failed for $AlayaHome"
    }
    $projection = (($output -join "`n").Trim() | ConvertFrom-Json -Depth 100)
    return [ordered]@{
        memories  = Count-ArrayProp $projection 'memories'
        knowledge = Count-ArrayProp $projection 'knowledge'
        seeds     = Count-ArrayProp $projection 'seeds'
        raw       = $projection
    }
}

function Convert-ToolContentToObject {
    param($Content)
    if ($null -eq $Content) {
        return $null
    }
    if ($Content -is [string]) {
        $trimmed = $Content.Trim()
        if ($trimmed.StartsWith('{') -or $trimmed.StartsWith('[')) {
            return ($trimmed | ConvertFrom-Json -Depth 100)
        }
        return $null
    }
    foreach ($part in @($Content)) {
        $text = Get-Prop $part 'text'
        if ($text -and ([string]$text).Trim().StartsWith('{')) {
            return (([string]$text).Trim() | ConvertFrom-Json -Depth 100)
        }
    }
    return $null
}

function Get-ClaudeProbeContext {
    param([string]$ResultPath)
    $result = [System.IO.File]::ReadAllText($ResultPath) | ConvertFrom-Json -Depth 100
    $snapshotPath = [string](Get-Prop (Get-Prop (Get-Prop $result 'artifacts') 'alaya_context_snapshots') 'path')
    if (-not $snapshotPath) {
        $snapshotPath = [string](Get-Prop (Get-Prop $result 'artifacts') 'alaya_context_snapshots')
    }
    if (-not $snapshotPath -or -not (Test-Path -LiteralPath $snapshotPath)) {
        return [ordered]@{ memories = 0; knowledge = 0; seeds = 0; found = $false }
    }
    $raw = [System.IO.File]::ReadAllText($snapshotPath).Trim()
    if (-not $raw) {
        return [ordered]@{ memories = 0; knowledge = 0; seeds = 0; found = $false }
    }
    $events = @($raw | ConvertFrom-Json -Depth 100)
    if ($events.Count -eq 0) {
        return [ordered]@{ memories = 0; knowledge = 0; seeds = 0; found = $false }
    }
    $parsed = Convert-ToolContentToObject -Content (Get-Prop $events[-1] 'content')
    if ($null -eq $parsed) {
        return [ordered]@{ memories = 0; knowledge = 0; seeds = 0; found = $false }
    }
    return [ordered]@{
        memories  = Count-ArrayProp $parsed 'memories'
        knowledge = Count-ArrayProp $parsed 'knowledge'
        seeds     = Count-ArrayProp $parsed 'seeds'
        found     = $true
    }
}

if (-not $RepoRoot) {
    $RepoRoot = Resolve-FullPath (Join-Path $PSScriptRoot '..\..')
}
else {
    $RepoRoot = Resolve-FullPath $RepoRoot
}
if (-not $PhaseRoot) {
    $PhaseRoot = Join-Path $RepoRoot ('build\phase8\isolation-' + (Get-Date -Format 'yyyyMMdd-HHmmss'))
}
elseif (-not [System.IO.Path]::IsPathRooted($PhaseRoot)) {
    $PhaseRoot = Join-Path $RepoRoot $PhaseRoot
}
if (Test-Path -LiteralPath (Join-Path $PhaseRoot 'runs')) {
    throw "Isolation check requires a fresh PhaseRoot: $PhaseRoot"
}
New-Item -ItemType Directory -Force -Path $PhaseRoot | Out-Null
$PhaseRoot = Resolve-FullPath $PhaseRoot

$setupScript = Join-Path $PSScriptRoot 'Setup-PilotRun.ps1'
$runScript = Join-Path $PSScriptRoot 'Run-PilotTask.ps1'
$alayaExe = Join-Path $RepoRoot 'build\phase8\bin\alaya.exe'
if (-not (Test-Path -LiteralPath $alayaExe)) {
    throw "Built ALAYA binary not found: $alayaExe"
}

$probeTaskId = 'P8-ISO-01'
foreach ($arm in @('A', 'B0', 'B', 'C1', 'D')) {
    & $setupScript -TaskId $probeTaskId -Arm $arm -PhaseRoot $PhaseRoot -BaseCommit $BaseCommit | Out-Null
}

$c1Fixture = New-CognitiveFixture -AlayaExe $alayaExe -AlayaHome (Join-Path $PhaseRoot 'arms\C1\alaya-home') -Label 'C1' -ExpectedSeedStatus 'accepted'
$bFixture = New-CognitiveFixture -AlayaExe $alayaExe -AlayaHome (Join-Path $PhaseRoot 'arms\B\alaya-home') -Label 'B' -ExpectedSeedStatus 'pending'
$b0Fixture = New-CognitiveFixture -AlayaExe $alayaExe -AlayaHome (Join-Path $PhaseRoot 'arms\B0\alaya-home') -Label 'B0' -ExpectedSeedStatus 'pending'
$dFixture = New-CognitiveFixture -AlayaExe $alayaExe -AlayaHome (Join-Path $PhaseRoot 'arms\D\alaya-home') -Label 'D' -ExpectedSeedStatus 'pending'

$c1Active = Get-SeedActiveCount -AlayaExe $alayaExe -AlayaHome (Join-Path $PhaseRoot 'arms\C1\alaya-home')
$bActive = Get-SeedActiveCount -AlayaExe $alayaExe -AlayaHome (Join-Path $PhaseRoot 'arms\B\alaya-home')
$b0Active = Get-SeedActiveCount -AlayaExe $alayaExe -AlayaHome (Join-Path $PhaseRoot 'arms\B0\alaya-home')
$dActive = Get-SeedActiveCount -AlayaExe $alayaExe -AlayaHome (Join-Path $PhaseRoot 'arms\D\alaya-home')
Add-Check -Name 'c1_seed_active' -Passed ($c1Active -eq 1) -Detail "active=$c1Active"
Add-Check -Name 'b_seed_blocked' -Passed ($bActive -eq 0) -Detail "active=$bActive"
Add-Check -Name 'b0_seed_blocked' -Passed ($b0Active -eq 0) -Detail "active=$b0Active"
Add-Check -Name 'd_seed_blocked' -Passed ($dActive -eq 0) -Detail "active=$dActive"

$bContext = Get-ContextProjection -AlayaExe $alayaExe -AlayaHome (Join-Path $PhaseRoot 'arms\B\alaya-home') -TaskId 'iso-context-B'
$b0Context = Get-ContextProjection -AlayaExe $alayaExe -AlayaHome (Join-Path $PhaseRoot 'arms\B0\alaya-home') -TaskId 'iso-context-B0'
$c1Context = Get-ContextProjection -AlayaExe $alayaExe -AlayaHome (Join-Path $PhaseRoot 'arms\C1\alaya-home') -TaskId 'iso-context-C1'
$dContext = Get-ContextProjection -AlayaExe $alayaExe -AlayaHome (Join-Path $PhaseRoot 'arms\D\alaya-home') -TaskId 'iso-context-D'

Add-Check -Name 'b_context_memory_knowledge_no_seed' -Passed ($bContext.memories -eq 2 -and $bContext.knowledge -eq 2 -and $bContext.seeds -eq 0) -Detail "memories=$($bContext.memories) knowledge=$($bContext.knowledge) seeds=$($bContext.seeds)"
Add-Check -Name 'b0_context_memory_only' -Passed ($b0Context.memories -eq 2 -and $b0Context.knowledge -eq 0 -and $b0Context.seeds -eq 0) -Detail "memories=$($b0Context.memories) knowledge=$($b0Context.knowledge) seeds=$($b0Context.seeds)"
Add-Check -Name 'c1_context_memory_knowledge_and_seed' -Passed ($c1Context.memories -eq 2 -and $c1Context.knowledge -eq 2 -and $c1Context.seeds -eq 1) -Detail "memories=$($c1Context.memories) knowledge=$($c1Context.knowledge) seeds=$($c1Context.seeds)"
Add-Check -Name 'd_context_memory_knowledge_no_seed' -Passed ($dContext.memories -eq 2 -and $dContext.knowledge -eq 2 -and $dContext.seeds -eq 0) -Detail "memories=$($dContext.memories) knowledge=$($dContext.knowledge) seeds=$($dContext.seeds)"

& $setupScript -TaskId $probeTaskId -Arm 'C2' -PhaseRoot $PhaseRoot -BaseCommit $BaseCommit -ForkFromC1 | Out-Null
$c2Home = Join-Path $PhaseRoot 'arms\C2\alaya-home'
$c2ActiveBefore = Get-SeedActiveCount -AlayaExe $alayaExe -AlayaHome $c2Home
$c2Session = $null
$c2SeedStatus = $null
try {
    $c2Session = Start-McpSession -AlayaExe $alayaExe -AlayaHome $c2Home
    $c2Seed = Invoke-McpTool -Session $c2Session -Name 'alaya_propose_learning' -Arguments @{
        task_id = $c1Fixture.task_id
        summary = 'Isolationprobe frozen C2 seed'
        proposals = @(
            @{
                type    = 'seed'
                payload = @{
                    name                 = 'Isolationprobe frozen seed'
                    description          = 'A new isolationprobe model should remain pending in C2.'
                    disposition          = 'Inspect isolationprobe wiring before edits.'
                    applicability        = 'isolationprobe wiring'
                    expected_effect      = 'No automatic Seed evolution in frozen C2'
                    origin_type          = 'knowledge'
                    source_knowledge_ids = @($c1Fixture.knowledge_ids[0], $c1Fixture.knowledge_ids[1])
                    strength             = 0.6
                    confidence           = 0.8
                    maturity             = 0.4
                }
            }
        )
    }
    $c2SeedStatus = [string](Get-Prop $c2Seed 'status')
}
finally {
    Stop-McpSession -Session $c2Session
}
$c2ActiveAfter = Get-SeedActiveCount -AlayaExe $alayaExe -AlayaHome $c2Home
$c2Context = Get-ContextProjection -AlayaExe $alayaExe -AlayaHome $c2Home -TaskId 'iso-context-C2'
Add-Check -Name 'c2_fork_keeps_active_seed' -Passed ($c2ActiveBefore -eq 1 -and $c2ActiveAfter -eq 1 -and $c2Context.seeds -eq 1) -Detail "before=$c2ActiveBefore after=$c2ActiveAfter projected=$($c2Context.seeds)"
Add-Check -Name 'c2_new_seed_pending' -Passed ($c2SeedStatus -eq 'pending') -Detail "status=$c2SeedStatus"

$configChecks = [ordered]@{
    B0 = @{ seed = $true; knowledge = $true }
    B  = @{ seed = $true; knowledge = $false }
    C1 = @{ seed = $false; knowledge = $false }
    C2 = @{ seed = $true; knowledge = $false }
    D  = @{ seed = $true; knowledge = $false }
}
foreach ($arm in $configChecks.Keys) {
    $runInfo = [System.IO.File]::ReadAllText((Join-Path $PhaseRoot "runs\$probeTaskId\$arm\run.json")) | ConvertFrom-Json -Depth 100
    $flags = Get-Prop $runInfo 'config_flags'
    $seedFlag = [bool](Get-Prop $flags 'require_seed_approval')
    $knowledgeFlag = [bool](Get-Prop $flags 'require_knowledge_review')
    $expected = $configChecks[$arm]
    Add-Check -Name "config_$arm" -Passed ($seedFlag -eq $expected.seed -and $knowledgeFlag -eq $expected.knowledge) -Detail "seed=$seedFlag knowledge=$knowledgeFlag"
}

$probeResults = [ordered]@{}
if (-not $SkipClaudeProbes) {
    $prompts = [ordered]@{
        A  = 'Do not modify any files. Reply DONE.'
        B0 = 'Do not modify any files. Call alaya_get_context with the experiment task_id and task_description "isolationprobe wiring". Do not call alaya_list_seeds or alaya_search_knowledge. Reply DONE with the counts of memories, knowledge, and seeds in the projection.'
        B  = 'Do not modify any files. Call alaya_get_context with the experiment task_id and task_description "isolationprobe wiring". Then call alaya_search_knowledge with query "isolationprobe". Do not call alaya_list_seeds. Reply DONE with the counts of memories, knowledge, and seeds in the projection and the knowledge search result count.'
        C1 = 'Do not modify any files. Call alaya_get_context with the experiment task_id and task_description "isolationprobe wiring". Then call alaya_list_seeds and report the active Seed id and status. Reply DONE.'
    }
    foreach ($arm in $prompts.Keys) {
        & $runScript -TaskId $probeTaskId -Arm $arm -PhaseRoot $PhaseRoot -Prompt $prompts[$arm] -MaxBudgetUsd $ProbeBudgetUsd -TimeoutMinutes $ProbeTimeoutMinutes | Out-Null
        $resultPath = Join-Path $PhaseRoot "runs\$probeTaskId\$arm\result.json"
        $result = [System.IO.File]::ReadAllText($resultPath) | ConvertFrom-Json -Depth 100
        $probeResults[$arm] = [ordered]@{
            session_id     = Get-Prop $result 'session_id'
            hook_task_id   = Get-Prop $result 'hook_task_id'
            total_cost_usd = Get-Prop $result 'total_cost_usd'
            is_error       = Get-Prop $result 'is_error'
            context        = Get-ClaudeProbeContext -ResultPath $resultPath
        }
        $exitOk = ((Get-Prop $result 'exit_code') -eq 0 -and (Get-Prop $result 'process_error') -eq $null -and (Get-Prop $result 'is_error') -eq $false)
        $sessionOk = [string](Get-Prop $result 'session_id') -ne ''
        $hookTaskId = [string](Get-Prop $result 'hook_task_id')
        $idsOk = if ($arm -eq 'A') { $sessionOk -and -not $hookTaskId } else { $sessionOk -and [bool]$hookTaskId }
        $violations = @(Get-Prop (Get-Prop $result 'isolation') 'violations')
        Add-Check -Name "claude_${arm}_exit" -Passed ($exitOk -and $idsOk -and $violations.Count -eq 0) -Detail "exit=$(Get-Prop $result 'exit_code') is_error=$(Get-Prop $result 'is_error') ids=$idsOk violations=$($violations -join '; ')"

        $init = Get-Prop $result 'init'
        $initTools = @()
        foreach ($tool in @(Get-Prop $init 'tools')) {
            if ($tool) { $initTools += [string]$tool }
        }
        $alayaInitTools = @($initTools | Where-Object { $_.StartsWith('mcp__alaya__') })
        if ($arm -eq 'A') {
            $slash = @()
            foreach ($command in @(Get-Prop $init 'slash_commands')) {
                if ($command) { $slash += [string]$command }
            }
            Add-Check -Name 'claude_A_no_mcp_no_skill' -Passed ($alayaInitTools.Count -eq 0 -and -not ($slash -contains 'alaya')) -Detail "alaya_tools=$($alayaInitTools.Count) alaya_skill=$($slash -contains 'alaya')"
        }
        elseif ($arm -eq 'B0') {
            $hasGetContext = $initTools -contains 'mcp__alaya__alaya_get_context'
            $noSeedList = -not ($initTools -contains 'mcp__alaya__alaya_list_seeds')
            $noKnowledgeSearch = -not ($initTools -contains 'mcp__alaya__alaya_search_knowledge')
            Add-Check -Name 'claude_B0_tool_filter' -Passed ($hasGetContext -and $noSeedList -and $noKnowledgeSearch) -Detail "get_context=$hasGetContext no_list_seeds=$noSeedList no_search_knowledge=$noKnowledgeSearch"
            Add-Check -Name 'claude_B0_context' -Passed ($probeResults[$arm].context.found -and $probeResults[$arm].context.knowledge -eq 0 -and $probeResults[$arm].context.seeds -eq 0) -Detail "found=$($probeResults[$arm].context.found) memories=$($probeResults[$arm].context.memories) knowledge=$($probeResults[$arm].context.knowledge) seeds=$($probeResults[$arm].context.seeds)"
        }
        elseif ($arm -eq 'B') {
            $hasGetContext = $initTools -contains 'mcp__alaya__alaya_get_context'
            $hasKnowledgeSearch = $initTools -contains 'mcp__alaya__alaya_search_knowledge'
            $noSeedList = -not ($initTools -contains 'mcp__alaya__alaya_list_seeds')
            Add-Check -Name 'claude_B_tool_filter' -Passed ($hasGetContext -and $hasKnowledgeSearch -and $noSeedList) -Detail "get_context=$hasGetContext search_knowledge=$hasKnowledgeSearch no_list_seeds=$noSeedList"
            Add-Check -Name 'claude_B_context' -Passed ($probeResults[$arm].context.found -and $probeResults[$arm].context.knowledge -eq 2 -and $probeResults[$arm].context.seeds -eq 0) -Detail "found=$($probeResults[$arm].context.found) memories=$($probeResults[$arm].context.memories) knowledge=$($probeResults[$arm].context.knowledge) seeds=$($probeResults[$arm].context.seeds)"
        }
        elseif ($arm -eq 'C1') {
            $required = @(
                'mcp__alaya__alaya_get_context',
                'mcp__alaya__alaya_submit_event',
                'mcp__alaya__alaya_submit_experience',
                'mcp__alaya__alaya_search_memory',
                'mcp__alaya__alaya_search_knowledge',
                'mcp__alaya__alaya_list_seeds',
                'mcp__alaya__alaya_propose_learning'
            )
            $missing = @($required | Where-Object { $initTools -notcontains $_ })
            Add-Check -Name 'claude_C1_full_tools' -Passed ($missing.Count -eq 0) -Detail "missing=$($missing -join ',')"
            Add-Check -Name 'claude_C1_context' -Passed ($probeResults[$arm].context.found -and $probeResults[$arm].context.knowledge -eq 2 -and $probeResults[$arm].context.seeds -eq 1) -Detail "found=$($probeResults[$arm].context.found) memories=$($probeResults[$arm].context.memories) knowledge=$($probeResults[$arm].context.knowledge) seeds=$($probeResults[$arm].context.seeds)"
            $toolCounts = Get-Prop $result 'tool_call_counts'
            $listSeedsCount = [int](Get-Prop $toolCounts 'mcp__alaya__alaya_list_seeds')
            $getContextCount = [int](Get-Prop $toolCounts 'mcp__alaya__alaya_get_context')
            Add-Check -Name 'claude_C1_tools_called' -Passed ($listSeedsCount -ge 1 -and $getContextCount -ge 1) -Detail "get_context=$getContextCount list_seeds=$listSeedsCount"
        }
    }
}

$report = [ordered]@{
    generated_at  = (Get-Date).ToString('o')
    phase_root    = $PhaseRoot
    base_commit   = $BaseCommit
    fixtures      = [ordered]@{
        C1 = $c1Fixture
        B  = $bFixture
        B0 = $b0Fixture
        D  = $dFixture
    }
    contexts      = [ordered]@{
        B  = $bContext
        B0 = $b0Context
        C1 = $c1Context
        D  = $dContext
        C2 = $c2Context
    }
    c2            = [ordered]@{
        active_before = $c2ActiveBefore
        active_after  = $c2ActiveAfter
        new_seed_status = $c2SeedStatus
    }
    claude_probes = $probeResults
    checks        = $checks
    failures      = $failures.ToArray()
    passed        = ($failures.Count -eq 0)
}
$reportPath = Join-Path $PhaseRoot 'isolation-report.json'
$report | ConvertTo-Json -Depth 100 | Set-Content -LiteralPath $reportPath -Encoding UTF8

foreach ($name in $checks.Keys) {
    $state = if ($checks[$name].passed) { 'PASS' } else { 'FAIL' }
    Write-Output "$state $name - $($checks[$name].detail)"
}
Write-Output "Report: $reportPath"
if ($failures.Count -gt 0) {
    throw "Isolation check failed with $($failures.Count) issue(s)"
}
Write-Output 'Isolation check passed.'
