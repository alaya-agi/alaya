[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)]
    [string]$TaskId,

    [Parameter(Mandatory = $true)]
    [ValidateSet('A', 'B0', 'B', 'C1', 'C2', 'D')]
    [string]$Arm,

    [string]$PromptFile = '',
    [string]$Prompt = '',
    [string]$RepoRoot = '',
    [Alias('Root')]
    [string]$PhaseRoot = '',
    [double]$MaxBudgetUsd = 5.0,
    [int]$TimeoutMinutes = 30,
    [string]$ClaudeExe = '',
    [string]$ClaudeSettingsPath = ''
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

function Resolve-FullPath {
    param([string]$Path)
    return (Resolve-Path -LiteralPath $Path).Path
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

function Get-JsonArray {
    param([string]$Path)
    if (-not (Test-Path -LiteralPath $Path)) {
        return @()
    }
    $raw = [System.IO.File]::ReadAllText($Path).Trim()
    if (-not $raw) {
        return @()
    }
    $data = $raw | ConvertFrom-Json -Depth 100
    return @($data)
}

function Invoke-AlayaJson {
    param(
        [string]$AlayaExe,
        [string[]]$AlayaArgs
    )
    $output = @(& $AlayaExe @AlayaArgs 2>$null)
    if ($LASTEXITCODE -ne 0) {
        throw "ALAYA command failed: $($AlayaArgs -join ' ')"
    }
    $text = ($output -join "`n").Trim()
    if (-not $text) {
        $text = '[]'
    }
    return [ordered]@{
        raw  = $text
        data = ($text | ConvertFrom-Json -Depth 100)
    }
}

function Export-AlayaState {
    param(
        [string]$AlayaExe,
        [string]$AlayaHome,
        [string]$OutDir
    )
    New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
    $commands = [ordered]@{
        events      = @('event', 'list', '--home', $AlayaHome, '--limit', '5000', '--json')
        tasks       = @('task', 'list', '--home', $AlayaHome, '--limit', '5000', '--json')
        proposals   = @('proposal', 'list', '--home', $AlayaHome, '--limit', '5000', '--json')
        seeds       = @('seed', 'list', '--home', $AlayaHome, '--limit', '5000', '--json')
        activations = @('activation', 'list', '--home', $AlayaHome, '--limit', '5000', '--json')
        evaluations = @('evaluation', 'list', '--home', $AlayaHome, '--limit', '5000', '--json')
    }
    $counts = [ordered]@{}
    foreach ($name in $commands.Keys) {
        $result = Invoke-AlayaJson -AlayaExe $AlayaExe -AlayaArgs $commands[$name]
        Write-Utf8File -Path (Join-Path $OutDir "$name.json") -Content ($result.raw + "`n")
        $counts[$name] = @($result.data).Count
    }
    return $counts
}

function Get-BackupFileFromOutput {
    param(
        [string[]]$Output,
        [string]$BackupsDir,
        [string[]]$ExistingFiles
    )
    $match = [regex]::Match(($Output -join "`n"), '(?m)^\s*file:\s+(.+?)\s*$')
    if ($match.Success) {
        $candidate = $match.Groups[1].Value.Trim()
        if (Test-Path -LiteralPath $candidate) {
            return (Resolve-FullPath $candidate)
        }
    }
    $newFiles = @(Get-ChildItem -LiteralPath $BackupsDir -Filter '*.db' -File -ErrorAction SilentlyContinue |
        Where-Object { $ExistingFiles -notcontains $_.FullName } |
        Sort-Object LastWriteTimeUtc -Descending)
    if ($newFiles.Count -eq 1) {
        return $newFiles[0].FullName
    }
    throw 'Unable to identify the backup file created by alaya backup create'
}

function New-AlayaSnapshot {
    param(
        [string]$AlayaExe,
        [string]$AlayaHome,
        [string]$Destination
    )
    $backupsDir = Join-Path $AlayaHome 'backups'
    New-Item -ItemType Directory -Force -Path $backupsDir | Out-Null
    $existing = @(Get-ChildItem -LiteralPath $backupsDir -Filter '*.db' -File -ErrorAction SilentlyContinue |
        ForEach-Object { $_.FullName })
    $output = @(& $AlayaExe backup create --home $AlayaHome 2>$null)
    if ($LASTEXITCODE -ne 0) {
        throw 'alaya backup create failed'
    }
    $backupFile = Get-BackupFileFromOutput -Output $output -BackupsDir $backupsDir -ExistingFiles $existing
    $parent = Split-Path -Path $Destination -Parent
    if ($parent) {
        New-Item -ItemType Directory -Force -Path $parent | Out-Null
    }
    Copy-Item -LiteralPath $backupFile -Destination $Destination -Force
    return [ordered]@{
        path       = $Destination
        sha256     = (Get-FileHash -LiteralPath $Destination -Algorithm SHA256).Hash
        created_at = (Get-Date).ToString('o')
    }
}

function Get-EffectiveConfigFlag {
    param(
        [string]$ConfigOutput,
        [string]$Key
    )
    $match = [regex]::Match($ConfigOutput, '(?m)^\s*' + [regex]::Escape($Key) + ':\s*(true|false)\s*(?:#.*)?$')
    if (-not $match.Success) {
        throw "Effective config is missing '$Key'"
    }
    return $match.Groups[1].Value -eq 'true'
}

function Get-SeedStatusCount {
    param(
        [string]$JsonPath,
        [string]$Status
    )
    $items = @(Get-JsonArray -Path $JsonPath)
    $count = 0
    foreach ($item in $items) {
        if ((Get-Prop $item 'status') -eq $Status) {
            $count++
        }
    }
    return $count
}

function Get-CatalogTaskPrompt {
    param(
        [string]$CatalogPath,
        [string]$TaskId
    )
    if (-not (Test-Path -LiteralPath $CatalogPath)) {
        return $null
    }
    foreach ($line in [System.IO.File]::ReadAllLines($CatalogPath)) {
        $trimmed = $line.Trim()
        if (-not $trimmed.StartsWith('|') -or -not $trimmed.EndsWith('|')) {
            continue
        }
        $columns = @($trimmed.Trim('|').Split('|') | ForEach-Object { $_.Trim() })
        if ($columns.Count -lt 6 -or $columns[0] -ne $TaskId) {
            continue
        }
        return @"
Task type: $($columns[1])
Area: $($columns[2])

Requirement:
$($columns[3])

Acceptance criteria:
$($columns[4])

Difficulty: $($columns[5])
"@
    }
    return $null
}

if ($MaxBudgetUsd -le 0) {
    throw '-MaxBudgetUsd must be greater than zero'
}
if ($TimeoutMinutes -le 0) {
    throw '-TimeoutMinutes must be greater than zero'
}
if (-not [string]::IsNullOrWhiteSpace($PromptFile) -and -not [string]::IsNullOrWhiteSpace($Prompt)) {
    throw 'Provide at most one of -PromptFile or -Prompt'
}

if (-not $RepoRoot) {
    $RepoRoot = Resolve-FullPath (Join-Path $PSScriptRoot '..\..')
}
else {
    $RepoRoot = Resolve-FullPath $RepoRoot
}

if (-not $PhaseRoot) {
    $PhaseRoot = Join-Path $RepoRoot 'build\phase8'
}
elseif (-not [System.IO.Path]::IsPathRooted($PhaseRoot)) {
    $PhaseRoot = Join-Path $RepoRoot $PhaseRoot
}
$PhaseRoot = Resolve-FullPath $PhaseRoot

$runDir = Join-Path $PhaseRoot (Join-Path 'runs' (Join-Path $TaskId $Arm))
$runRecordPath = Join-Path $runDir 'run.json'
if (-not (Test-Path -LiteralPath $runRecordPath)) {
    throw "Run is not provisioned: $runRecordPath"
}

$runInfo = [System.IO.File]::ReadAllText($runRecordPath) | ConvertFrom-Json -Depth 100
if ((Get-Prop $runInfo 'task_id') -ne $TaskId -or (Get-Prop $runInfo 'arm') -ne $Arm) {
    throw "run.json does not match requested task/arm: $runRecordPath"
}
if (Test-Path -LiteralPath (Join-Path $runDir 'result.json')) {
    throw "Run already has result.json: $runDir"
}

$repoDir = Get-Prop $runInfo 'repo_dir'
$baseCommit = Get-Prop $runInfo 'base_commit'
$alayaExe = Get-Prop $runInfo 'alaya_exe'
$alayaHome = Get-Prop $runInfo 'alaya_home'
$mcpConfig = Get-Prop $runInfo 'mcp_config'
$hooksSettings = Get-Prop $runInfo 'hooks_settings'
$usesAlaya = $Arm -ne 'A'

$promptSource = $null
if ($PromptFile) {
    if (-not [System.IO.Path]::IsPathRooted($PromptFile)) {
        $PromptFile = Join-Path $RepoRoot $PromptFile
    }
    $PromptFile = Resolve-FullPath $PromptFile
    $taskPrompt = [System.IO.File]::ReadAllText($PromptFile)
    $promptSource = $PromptFile
}
elseif ($Prompt) {
    $taskPrompt = $Prompt
    $promptSource = 'inline'
}
else {
    $catalogPath = Join-Path $RepoRoot 'docs\PHASE8_TASK_CATALOG.md'
    $taskPrompt = Get-CatalogTaskPrompt -CatalogPath $catalogPath -TaskId $TaskId
    if (-not $taskPrompt) {
        throw "Provide -Prompt or -PromptFile, or use a task id present in $catalogPath"
    }
    $promptSource = $catalogPath
}
if ([string]::IsNullOrWhiteSpace($taskPrompt)) {
    throw 'Task prompt is empty'
}

$combinedPrompt = "Experiment task ID: $TaskId`n`n" +
    "Work directly in the current repository. Do not create git commits. Complete the task, verify it with relevant tests, and provide a concise summary of changes and test results. If cognitive tools are available, use task_id `"$TaskId`" and follow the installed skill guidance.`n`n" +
    "## Task`n" +
    $taskPrompt.Trim() + "`n"

if ($Arm -eq 'D') {
    $staticPrinciplesPath = Get-Prop $runInfo 'static_principles'
    if (-not $staticPrinciplesPath -or -not (Test-Path -LiteralPath $staticPrinciplesPath)) {
        throw "D arm is missing its frozen static principles file: $staticPrinciplesPath"
    }
    $staticPrinciples = [System.IO.File]::ReadAllText($staticPrinciplesPath)
    $combinedPrompt += "`n## Static Engineering Principles (control guidance)`n`n" + $staticPrinciples.Trim() + "`n"
}

if ($combinedPrompt.Length -gt 26000) {
    throw "Combined prompt is too long for the Windows command line: $($combinedPrompt.Length) characters"
}

$promptPath = Join-Path $runDir 'prompt.md'
Write-Utf8File -Path $promptPath -Content $combinedPrompt
$promptHash = (Get-FileHash -LiteralPath $promptPath -Algorithm SHA256).Hash

$head = (& git -C $repoDir rev-parse HEAD 2>$null).Trim()
if ($LASTEXITCODE -ne 0 -or $head -ne $baseCommit) {
    throw "Repository HEAD $head does not match base commit $baseCommit"
}
$initialStatus = @(& git -C $repoDir status --porcelain)
if (($initialStatus -join '').Trim()) {
    throw "Repository is not clean before the run: $($initialStatus -join '; ')"
}

$expectedSeedApproval = $null
$expectedKnowledgeReview = $null
if ($usesAlaya) {
    if (-not (Test-Path -LiteralPath $alayaHome)) {
        throw "ALAYA home is missing: $alayaHome"
    }
    if (-not (Test-Path -LiteralPath $mcpConfig)) {
        throw "MCP config is missing: $mcpConfig"
    }
    if (-not (Test-Path -LiteralPath $hooksSettings)) {
        throw "Hook settings are missing: $hooksSettings"
    }
    $configOutput = (@(& $alayaExe config show --home $alayaHome 2>$null) -join "`n")
    if ($LASTEXITCODE -ne 0) {
        throw 'alaya config show failed'
    }
    $expectedSeedApproval = [bool](Get-Prop (Get-Prop $runInfo 'config_flags') 'require_seed_approval')
    $expectedKnowledgeReview = [bool](Get-Prop (Get-Prop $runInfo 'config_flags') 'require_knowledge_review')
    $actualSeedApproval = Get-EffectiveConfigFlag -ConfigOutput $configOutput -Key 'require_seed_approval'
    $actualKnowledgeReview = Get-EffectiveConfigFlag -ConfigOutput $configOutput -Key 'require_knowledge_review'
    if ($actualSeedApproval -ne $expectedSeedApproval) {
        throw "require_seed_approval mismatch: effective=$actualSeedApproval expected=$expectedSeedApproval"
    }
    if ($actualKnowledgeReview -ne $expectedKnowledgeReview) {
        throw "require_knowledge_review mismatch: effective=$actualKnowledgeReview expected=$expectedKnowledgeReview"
    }
}

if (-not $ClaudeExe) {
    $ClaudeExe = (Get-Command claude -ErrorAction Stop).Source
}
elseif (-not [System.IO.Path]::IsPathRooted($ClaudeExe)) {
    $ClaudeExe = (Get-Command $ClaudeExe -ErrorAction Stop).Source
}
$ClaudeExe = Resolve-FullPath $ClaudeExe

if (-not $ClaudeSettingsPath) {
    $ClaudeSettingsPath = Join-Path $HOME '.claude\settings.json'
}
$authEnv = [ordered]@{}
$authEnvSource = $null
if (Test-Path -LiteralPath $ClaudeSettingsPath) {
    $authEnvSource = Resolve-FullPath $ClaudeSettingsPath
    $userSettings = [System.IO.File]::ReadAllText($authEnvSource) | ConvertFrom-Json -Depth 100
    $envObject = Get-Prop $userSettings 'env'
    if ($envObject) {
        foreach ($property in $envObject.PSObject.Properties) {
            $authEnv[$property.Name] = [string]$property.Value
        }
    }
}

$artifactsDir = Join-Path $runDir 'artifacts'
$stateDir = Join-Path $runDir 'state'
New-Item -ItemType Directory -Force -Path $artifactsDir, $stateDir | Out-Null

$preCounts = $null
$preSnapshot = $null
if ($usesAlaya) {
    $preCounts = Export-AlayaState -AlayaExe $alayaExe -AlayaHome $alayaHome -OutDir (Join-Path $stateDir 'pre')
    $preSnapshot = New-AlayaSnapshot -AlayaExe $alayaExe -AlayaHome $alayaHome -Destination (Join-Path $stateDir 'pre-backup.db')
}

$allowedTools = @()
foreach ($tool in @((Get-Prop $runInfo 'allowed_tools'))) {
    if ($null -ne $tool -and [string]$tool) {
        $allowedTools += [string]$tool
    }
}
$disallowedTools = New-Object System.Collections.Generic.List[string]
foreach ($tool in @((Get-Prop $runInfo 'disallowed_tools'))) {
    if ($tool -and -not $disallowedTools.Contains([string]$tool)) {
        $disallowedTools.Add([string]$tool)
    }
}
foreach ($tool in @('WebFetch', 'WebSearch')) {
    if (-not $disallowedTools.Contains($tool)) {
        $disallowedTools.Add($tool)
    }
}

$cliArgs = New-Object System.Collections.Generic.List[string]
$cliArgs.Add('-p')
$cliArgs.Add('--setting-sources')
$cliArgs.Add('project')
$cliArgs.Add('--strict-mcp-config')
if ($usesAlaya) {
    $cliArgs.Add('--mcp-config')
    $cliArgs.Add($mcpConfig)
    $cliArgs.Add('--settings')
    $cliArgs.Add($hooksSettings)
}
$cliArgs.Add('--model')
$cliArgs.Add([string](Get-Prop $runInfo 'model'))
$cliArgs.Add('--allowedTools')
$cliArgs.Add(($allowedTools -join ','))
$cliArgs.Add('--disallowedTools')
$cliArgs.Add(($disallowedTools.ToArray() -join ','))
$cliArgs.Add('--permission-mode')
$cliArgs.Add('dontAsk')
$cliArgs.Add('--no-session-persistence')
$cliArgs.Add('--output-format')
$cliArgs.Add('stream-json')
$cliArgs.Add('--verbose')
$cliArgs.Add('--max-budget-usd')
$cliArgs.Add($MaxBudgetUsd.ToString('0.00', [System.Globalization.CultureInfo]::InvariantCulture))
$cliArgs.Add($combinedPrompt)

$commandRecord = [ordered]@{
    executable      = $ClaudeExe
    args_without_prompt = $cliArgs.GetRange(0, $cliArgs.Count - 1)
    prompt_file     = $promptPath
    working_dir     = $repoDir
    auth_env_source = $authEnvSource
    auth_env_keys   = @($authEnv.Keys)
}
$commandRecord | ConvertTo-Json -Depth 8 | Set-Content -LiteralPath (Join-Path $artifactsDir 'command.json') -Encoding UTF8

$psi = [System.Diagnostics.ProcessStartInfo]::new()
$psi.FileName = $ClaudeExe
foreach ($argument in $cliArgs) {
    $psi.ArgumentList.Add($argument)
}
$psi.WorkingDirectory = $repoDir
$psi.UseShellExecute = $false
$psi.RedirectStandardOutput = $true
$psi.RedirectStandardError = $true
$psi.CreateNoWindow = $true
$psi.StandardOutputEncoding = [System.Text.Encoding]::UTF8
$psi.StandardErrorEncoding = [System.Text.Encoding]::UTF8
[void]$psi.Environment.Remove('ALAYA_HOME')
[void]$psi.Environment.Remove('ALAYA_CONFIG')
foreach ($key in $authEnv.Keys) {
    $psi.Environment[$key] = $authEnv[$key]
}

$startedAt = Get-Date
$stopwatch = [System.Diagnostics.Stopwatch]::StartNew()
$process = [System.Diagnostics.Process]::new()
$process.StartInfo = $psi

$timedOut = $false
$exitCode = $null
$stdout = ''
$stderr = ''
$processError = $null

try {
    [void]$process.Start()
    $stdoutTask = $process.StandardOutput.ReadToEndAsync()
    $stderrTask = $process.StandardError.ReadToEndAsync()
    $timeoutMs = $TimeoutMinutes * 60 * 1000
    $exited = $process.WaitForExit($timeoutMs)
    if (-not $exited) {
        $timedOut = $true
        try { $process.Kill($true) } catch { }
        [void]$process.WaitForExit(10000)
    }
    $stdout = $stdoutTask.GetAwaiter().GetResult()
    $stderr = $stderrTask.GetAwaiter().GetResult()
    $exitCode = if ($timedOut) { -1 } else { $process.ExitCode }
}
catch {
    $processError = $_.Exception.Message
}
finally {
    $stopwatch.Stop()
    if ($process) {
        $process.Dispose()
    }
}
$endedAt = Get-Date

Write-Utf8File -Path (Join-Path $runDir 'logs\claude-stream.jsonl') -Content $stdout
Write-Utf8File -Path (Join-Path $runDir 'logs\claude-stderr.log') -Content $stderr

$messages = @()
$parseErrors = @()
foreach ($line in ($stdout -split "`r?`n")) {
    $trimmed = $line.Trim()
    if (-not $trimmed.StartsWith('{')) {
        continue
    }
    try {
        $messages += ($trimmed | ConvertFrom-Json -Depth 100 -ErrorAction Stop)
    }
    catch {
        $parseErrors += $_.Exception.Message
    }
}

$initMessage = @($messages | Where-Object { (Get-Prop $_ 'type') -eq 'system' -and (Get-Prop $_ 'subtype') -eq 'init' } | Select-Object -Last 1)
if ($initMessage.Count -gt 0) {
    $initData = $initMessage[0]
    $initSummary = [ordered]@{
        tools         = @((Get-Prop $initData 'tools') | ForEach-Object { [string]$_ })
        mcp_servers   = Get-Prop $initData 'mcp_servers'
        slash_commands = @((Get-Prop $initData 'slash_commands') | ForEach-Object { [string]$_ })
        model         = Get-Prop $initData 'model'
        cwd           = Get-Prop $initData 'cwd'
        permission_mode = Get-Prop $initData 'permissionMode'
    }
    $initSummary | ConvertTo-Json -Depth 12 | Set-Content -LiteralPath (Join-Path $artifactsDir 'claude-init.json') -Encoding UTF8
}
else {
    $initSummary = $null
}

$resultMessage = @($messages | Where-Object { (Get-Prop $_ 'type') -eq 'result' } | Select-Object -Last 1)
$resultData = $null
if ($resultMessage.Count -gt 0) {
    $resultData = $resultMessage[0]
    $resultData | ConvertTo-Json -Depth 100 | Set-Content -LiteralPath (Join-Path $artifactsDir 'claude-result.json') -Encoding UTF8
}

$toolUseMap = @{}
$toolCalls = @()
$alayaToolEvents = @()
foreach ($message in $messages) {
    $messageType = Get-Prop $message 'type'
    if ($messageType -eq 'assistant') {
        $content = Get-Prop (Get-Prop $message 'message') 'content'
        foreach ($block in @($content)) {
            if ((Get-Prop $block 'type') -ne 'tool_use') {
                continue
            }
            $toolId = [string](Get-Prop $block 'id')
            $toolName = [string](Get-Prop $block 'name')
            $toolInput = Get-Prop $block 'input'
            $toolUseMap[$toolId] = $toolName
            $toolCalls += [ordered]@{
                id    = $toolId
                name  = $toolName
                input = $toolInput
            }
            if ($toolName.StartsWith('mcp__alaya__')) {
                $alayaToolEvents += [ordered]@{
                    kind  = 'call'
                    id    = $toolId
                    name  = $toolName
                    input = $toolInput
                }
            }
        }
    }
    elseif ($messageType -eq 'user') {
        $content = Get-Prop (Get-Prop $message 'message') 'content'
        foreach ($block in @($content)) {
            if ((Get-Prop $block 'type') -ne 'tool_result') {
                continue
            }
            $toolId = [string](Get-Prop $block 'tool_use_id')
            $toolName = if ($toolUseMap.ContainsKey($toolId)) { $toolUseMap[$toolId] } else { '' }
            if ($toolName.StartsWith('mcp__alaya__')) {
                $alayaToolEvents += [ordered]@{
                    kind        = 'result'
                    tool_use_id = $toolId
                    name        = $toolName
                    is_error    = [bool](Get-Prop $block 'is_error')
                    content     = Get-Prop $block 'content'
                }
            }
        }
    }
}

Write-Utf8File -Path (Join-Path $artifactsDir 'tool-calls.json') -Content (($toolCalls | ConvertTo-Json -Depth 100) + "`n")
Write-Utf8File -Path (Join-Path $artifactsDir 'alaya-tool-events.json') -Content (($alayaToolEvents | ConvertTo-Json -Depth 100) + "`n")

$contextSnapshots = @($alayaToolEvents | Where-Object {
        $_.kind -eq 'result' -and $_.name -eq 'mcp__alaya__alaya_get_context' -and -not $_.is_error
    })
Write-Utf8File -Path (Join-Path $artifactsDir 'alaya-context-snapshots.json') -Content (($contextSnapshots | ConvertTo-Json -Depth 100) + "`n")

$toolCounts = @{}
foreach ($call in $toolCalls) {
    if ($toolCounts.ContainsKey($call.name)) {
        $toolCounts[$call.name]++
    }
    else {
        $toolCounts[$call.name] = 1
    }
}

$sessionId = if ($resultData) { [string](Get-Prop $resultData 'session_id') } else { $null }
$resultCommit = (& git -C $repoDir rev-parse HEAD 2>$null).Trim()
$finalStatusLines = @(& git -C $repoDir status --porcelain 2>$null)
$finalStatus = ($finalStatusLines -join "`n")
Write-Utf8File -Path (Join-Path $artifactsDir 'git-status.txt') -Content ($finalStatus + "`n")
$diffStat = (@(& git -C $repoDir diff --stat $baseCommit -- 2>$null) -join "`n")
Write-Utf8File -Path (Join-Path $artifactsDir 'diff-stat.txt') -Content ($diffStat + "`n")
$diffText = (@(& git -C $repoDir diff --binary $baseCommit -- 2>$null) -join "`n")
Write-Utf8File -Path (Join-Path $artifactsDir 'changes.patch') -Content ($diffText + "`n")
$untracked = @(& git -C $repoDir ls-files --others --exclude-standard 2>$null)
Write-Utf8File -Path (Join-Path $artifactsDir 'untracked.txt') -Content (($untracked -join "`n") + "`n")

$postCounts = $null
$postSnapshot = $null
$postStateError = $null
if ($usesAlaya) {
    try {
        $postCounts = Export-AlayaState -AlayaExe $alayaExe -AlayaHome $alayaHome -OutDir (Join-Path $stateDir 'post')
        $postSnapshot = New-AlayaSnapshot -AlayaExe $alayaExe -AlayaHome $alayaHome -Destination (Join-Path $stateDir 'post-backup.db')
    }
    catch {
        $postStateError = $_.Exception.Message
    }
}

$postTasks = @()
$hookTaskIds = @()
$mcpTaskObserved = $false
$seedActiveBefore = $null
$seedActiveAfter = $null
if ($usesAlaya) {
    $postTasks = @(Get-JsonArray -Path (Join-Path $stateDir 'post\tasks.json'))
    if ($sessionId) {
        $hookTaskIds = @($postTasks |
            Where-Object {
                (Get-Prop $_ 'session_id') -eq $sessionId -and
                (Get-Prop $_ 'id') -ne $TaskId
            } |
            ForEach-Object { [string](Get-Prop $_ 'id') })
    }
    $mcpTaskObserved = @($postTasks | Where-Object { (Get-Prop $_ 'id') -eq $TaskId }).Count -gt 0
    $seedActiveBefore = Get-SeedStatusCount -JsonPath (Join-Path $stateDir 'pre\seeds.json') -Status 'active'
    $seedActiveAfter = Get-SeedStatusCount -JsonPath (Join-Path $stateDir 'post\seeds.json') -Status 'active'
}

$isolationViolations = @()
$initTools = if ($initSummary) { @($initSummary.tools) } else { @() }
$forbiddenTools = @()
if ($Arm -in @('B', 'B0', 'C2', 'D')) {
    $forbiddenTools += 'mcp__alaya__alaya_list_seeds'
}
if ($Arm -eq 'B0') {
    $forbiddenTools += 'mcp__alaya__alaya_search_knowledge'
}
$forbiddenToolsExposed = @($forbiddenTools | Where-Object { $initTools -contains $_ })
if ($forbiddenToolsExposed.Count -gt 0) {
    $isolationViolations += "forbidden MCP tools exposed: $($forbiddenToolsExposed -join ', ')"
}
if ($Arm -eq 'A' -and @($initTools | Where-Object { $_.StartsWith('mcp__alaya__') }).Count -gt 0) {
    $isolationViolations += 'ALAYA MCP tools exposed in baseline arm A'
}
if ($usesAlaya) {
    if ($Arm -in @('B', 'B0', 'D') -and $seedActiveAfter -gt 0) {
        $isolationViolations += "active Seeds present in arm $Arm ($seedActiveAfter)"
    }
    if ($Arm -eq 'C2' -and $seedActiveAfter -gt $seedActiveBefore) {
        $isolationViolations += "active Seed count increased in C2 ($seedActiveBefore -> $seedActiveAfter)"
    }
}

$resultSummary = [ordered]@{
    manifest_task_id        = $TaskId
    hook_task_id            = if ($hookTaskIds.Count -gt 0) { $hookTaskIds[-1] } else { $null }
    hook_task_ids           = $hookTaskIds
    mcp_task_id             = $TaskId
    mcp_task_observed       = $mcpTaskObserved
    session_id              = $sessionId
    arm                     = $Arm
    model                   = Get-Prop $runInfo 'model'
    claude_version          = Get-Prop $runInfo 'claude_version'
    skill_sha256            = Get-Prop $runInfo 'skill_sha256'
    base_commit             = $baseCommit
    result_commit           = $resultCommit
    repo_dir                = $repoDir
    alaya_home              = $alayaHome
    prompt_file             = $promptPath
    prompt_source           = $promptSource
    prompt_sha256           = $promptHash
    static_principles_injected = ($Arm -eq 'D')
    static_principles_sha256 = Get-Prop $runInfo 'static_principles_sha256'
    started_at              = $startedAt.ToString('o')
    ended_at                = $endedAt.ToString('o')
    wall_clock_seconds      = [math]::Round($stopwatch.Elapsed.TotalSeconds, 3)
    exit_code               = $exitCode
    timed_out               = $timedOut
    process_error           = $processError
    parse_errors            = $parseErrors
    total_cost_usd          = if ($resultData) { Get-Prop $resultData 'total_cost_usd' } else { $null }
    usage                   = if ($resultData) { Get-Prop $resultData 'usage' } else { $null }
    num_turns               = if ($resultData) { Get-Prop $resultData 'num_turns' } else { $null }
    is_error                = if ($resultData) { Get-Prop $resultData 'is_error' } else { $null }
    subtype                 = if ($resultData) { Get-Prop $resultData 'subtype' } else { $null }
    result_text             = if ($resultData) { Get-Prop $resultData 'result' } else { $null }
    permission_denials      = if ($resultData) { Get-Prop $resultData 'permission_denials' } else { $null }
    max_budget_usd          = $MaxBudgetUsd
    timeout_minutes         = $TimeoutMinutes
    init                    = $initSummary
    tool_call_counts        = $toolCounts
    alaya_tool_event_count  = $alayaToolEvents.Count
    context_snapshot_count  = $contextSnapshots.Count
    pre_state               = $preCounts
    post_state              = $postCounts
    pre_state_snapshot      = $preSnapshot
    post_state_snapshot     = $postSnapshot
    post_state_error        = $postStateError
    isolation               = [ordered]@{
        allowed_tools           = $allowedTools
        disallowed_tools        = $disallowedTools.ToArray()
        forbidden_tools         = $forbiddenTools
        forbidden_tools_exposed = $forbiddenToolsExposed
        seed_active_before      = $seedActiveBefore
        seed_active_after       = $seedActiveAfter
        violations              = $isolationViolations
    }
    git                     = [ordered]@{
        base_commit    = $baseCommit
        result_commit  = $resultCommit
        dirty          = [bool](($finalStatus -join '').Trim())
        changed_files  = @($diffStat -split "`n" | Where-Object { $_ -match '\|' })
        untracked_files = @($untracked | Where-Object { $_ })
    }
    artifacts               = [ordered]@{
        command                 = Join-Path $artifactsDir 'command.json'
        stream                  = Join-Path $runDir 'logs\claude-stream.jsonl'
        stderr                  = Join-Path $runDir 'logs\claude-stderr.log'
        claude_result           = Join-Path $artifactsDir 'claude-result.json'
        claude_init             = Join-Path $artifactsDir 'claude-init.json'
        tool_calls              = Join-Path $artifactsDir 'tool-calls.json'
        alaya_tool_events       = Join-Path $artifactsDir 'alaya-tool-events.json'
        alaya_context_snapshots = Join-Path $artifactsDir 'alaya-context-snapshots.json'
        changes_patch           = Join-Path $artifactsDir 'changes.patch'
        diff_stat               = Join-Path $artifactsDir 'diff-stat.txt'
        git_status              = Join-Path $artifactsDir 'git-status.txt'
        untracked               = Join-Path $artifactsDir 'untracked.txt'
        pre_state               = Join-Path $stateDir 'pre'
        post_state              = Join-Path $stateDir 'post'
    }
}

$resultSummary | ConvertTo-Json -Depth 100 | Set-Content -LiteralPath (Join-Path $runDir 'result.json') -Encoding UTF8

Write-Output "Completed $TaskId / $Arm"
if ($sessionId) { Write-Output "  session: $sessionId" }
if ($resultData) {
    Write-Output "  result:  is_error=$(Get-Prop $resultData 'is_error') turns=$(Get-Prop $resultData 'num_turns') cost=$(Get-Prop $resultData 'total_cost_usd')"
}
Write-Output "  record:  $(Join-Path $runDir 'result.json')"

if ($processError) {
    throw "Claude process failed to start/complete: $processError"
}
