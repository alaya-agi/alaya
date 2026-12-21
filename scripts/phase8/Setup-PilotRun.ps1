[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)]
    [string]$TaskId,

    [Parameter(Mandatory = $true)]
    [ValidateSet('A', 'B0', 'B', 'C1', 'C2', 'D')]
    [string]$Arm,

    [string]$RepoRoot = '',
    [string]$BaseCommit = 'd866222',
    [string]$Model = 'opencode-go/deepseek-v4.1-flash',
    [Alias('OutRoot')]
    [string]$PhaseRoot = '',
    [string]$AlayaExe = '',
    [string]$StaticPrinciplesFile = '',
    [switch]$ForkFromC1,
    [switch]$ForkFromB
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

function Resolve-FullPath {
    param([string]$Path)
    return (Resolve-Path -LiteralPath $Path).Path
}

function Set-ConfigFlag {
    param(
        [string]$ConfigPath,
        [string]$Key,
        [bool]$Value
    )

    $text = [System.IO.File]::ReadAllText($ConfigPath)
    $pattern = '(?m)^(\s*' + [regex]::Escape($Key) + ':\s*)(true|false)(\s*(?:#.*)?)$'
    $found = [regex]::Matches($text, $pattern)
    if ($found.Count -ne 1) {
        throw "Expected exactly one '$Key' entry in $ConfigPath, found $($found.Count)"
    }

    $replacement = if ($Value) { 'true' } else { 'false' }
    $updated = [regex]::Replace($text, $pattern, ('${1}' + $replacement + '${3}'))
    [System.IO.File]::WriteAllText($ConfigPath, $updated, [System.Text.UTF8Encoding]::new($false))
}

function Assert-ConfigFlag {
    param(
        [string]$ConfigPath,
        [string]$Key,
        [bool]$Value
    )

    $text = [System.IO.File]::ReadAllText($ConfigPath)
    $pattern = '(?m)^\s*' + [regex]::Escape($Key) + ':\s*(true|false)\s*(?:#.*)?$'
    $match = [regex]::Match($text, $pattern)
    if (-not $match.Success) {
        throw "Config flag '$Key' not found in $ConfigPath"
    }
    $expected = if ($Value) { 'true' } else { 'false' }
    if ($match.Groups[1].Value -ne $expected) {
        throw "Config flag '$Key' is '$($match.Groups[1].Value)', expected '$expected' in $ConfigPath"
    }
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
if (-not (Test-Path -LiteralPath $PhaseRoot)) {
    New-Item -ItemType Directory -Force -Path $PhaseRoot | Out-Null
}
$PhaseRoot = Resolve-FullPath $PhaseRoot

if (-not $AlayaExe) {
    $AlayaExe = Join-Path $RepoRoot 'build\phase8\bin\alaya.exe'
}
elseif (-not [System.IO.Path]::IsPathRooted($AlayaExe)) {
    $AlayaExe = Join-Path $RepoRoot $AlayaExe
}
if (-not (Test-Path -LiteralPath $AlayaExe)) {
    New-Item -ItemType Directory -Force -Path (Split-Path $AlayaExe -Parent) | Out-Null
    Push-Location $RepoRoot
    try {
        go build -o $AlayaExe ./cmd/alaya
        if ($LASTEXITCODE -ne 0) { throw 'go build failed' }
    }
    finally {
        Pop-Location
    }
}
$AlayaExe = Resolve-FullPath $AlayaExe

$baseCommitFull = (& git -C $RepoRoot rev-parse "$BaseCommit^{commit}" 2>$null).Trim()
if ($LASTEXITCODE -ne 0 -or -not $baseCommitFull) {
    throw "Cannot resolve base commit '$BaseCommit' in $RepoRoot"
}

$armDir = Join-Path $PhaseRoot (Join-Path 'arms' $Arm)
$alayaHome = Join-Path $armDir 'alaya-home'
$usesAlaya = $Arm -ne 'A'

if ($ForkFromC1 -and $ForkFromB) {
    throw 'Use only one of -ForkFromC1 or -ForkFromB'
}
if ($ForkFromC1 -and $Arm -ne 'C2') {
    throw '-ForkFromC1 is only valid for arm C2'
}
if ($ForkFromB -and $Arm -notin @('B0', 'D')) {
    throw '-ForkFromB is only valid for arms B0 and D'
}
if ($Arm -eq 'C2') {
    $c2HomeExists = Test-Path -LiteralPath (Join-Path $alayaHome 'alaya.db')
    if ($ForkFromC1) {
        if ($c2HomeExists -or (Test-Path -LiteralPath $alayaHome)) {
            throw "C2 home already exists; the C2 fork must be created once from C1: $alayaHome"
        }
        $c1Home = Join-Path (Join-Path $PhaseRoot 'arms\C1') 'alaya-home'
        if (-not (Test-Path -LiteralPath (Join-Path $c1Home 'alaya.db'))) {
            throw "Cannot fork C2: C1 home is missing or uninitialized: $c1Home"
        }
    }
    elseif (-not $c2HomeExists) {
        throw "C2 home is not initialized; create the one-time fork from C1 with -Arm C2 -ForkFromC1 after M=20: $alayaHome"
    }
}
if ($ForkFromB) {
    if ((Test-Path -LiteralPath (Join-Path $alayaHome 'alaya.db')) -or (Test-Path -LiteralPath $alayaHome)) {
        throw "$Arm home already exists; the $Arm fork must be created once from B: $alayaHome"
    }
    $bSourceHome = Join-Path (Join-Path $PhaseRoot 'arms\B') 'alaya-home'
    if (-not (Test-Path -LiteralPath (Join-Path $bSourceHome 'alaya.db'))) {
        throw "Cannot fork ${Arm}: B home is missing or uninitialized: $bSourceHome"
    }
}

$runDir = Join-Path $PhaseRoot (Join-Path 'runs' (Join-Path $TaskId $Arm))
if (Test-Path -LiteralPath $runDir) {
    throw "Run directory already exists: $runDir"
}

$repoDir = Join-Path $runDir 'repo'
$logsDir = Join-Path $runDir 'logs'
New-Item -ItemType Directory -Force -Path $runDir, $logsDir, $armDir | Out-Null

$baseTools = @(
    'Read', 'Edit', 'Write', 'Glob', 'Grep', 'Bash', 'PowerShell', 'Skill', 'ToolSearch'
)
$alayaToolsAll = @(
    'mcp__alaya__alaya_get_context',
    'mcp__alaya__alaya_submit_event',
    'mcp__alaya__alaya_submit_experience',
    'mcp__alaya__alaya_search_memory',
    'mcp__alaya__alaya_search_knowledge',
    'mcp__alaya__alaya_list_seeds',
    'mcp__alaya__alaya_propose_learning'
)
$alayaToolsB = @(
    'mcp__alaya__alaya_get_context',
    'mcp__alaya__alaya_submit_event',
    'mcp__alaya__alaya_submit_experience',
    'mcp__alaya__alaya_search_memory',
    'mcp__alaya__alaya_search_knowledge',
    'mcp__alaya__alaya_propose_learning'
)
$alayaToolsB0 = @(
    'mcp__alaya__alaya_get_context',
    'mcp__alaya__alaya_submit_event',
    'mcp__alaya__alaya_submit_experience',
    'mcp__alaya__alaya_search_memory',
    'mcp__alaya__alaya_propose_learning'
)

$allowedTools = @($baseTools)
$disallowedTools = @()
if ($Arm -eq 'C1') {
    $allowedTools += $alayaToolsAll
}
elseif ($Arm -in @('B', 'C2', 'D')) {
    $allowedTools += $alayaToolsB
    $disallowedTools += 'mcp__alaya__alaya_list_seeds'
}
elseif ($Arm -eq 'B0') {
    $allowedTools += $alayaToolsB0
    $disallowedTools += @(
        'mcp__alaya__alaya_list_seeds',
        'mcp__alaya__alaya_search_knowledge'
    )
}

$requiresSeedApproval = $Arm -in @('B0', 'B', 'C2', 'D')
$requiresKnowledgeReview = $Arm -eq 'B0'

Push-Location $RepoRoot
try {
    & git clone --no-hardlinks --quiet $RepoRoot $repoDir
    if ($LASTEXITCODE -ne 0) { throw 'git clone failed' }
    & git -C $repoDir checkout --quiet --detach $baseCommitFull
    if ($LASTEXITCODE -ne 0) { throw "git checkout $baseCommitFull failed" }

    # Keep only history reachable from the frozen base and remove the path back
    # to the live working repository so later commits cannot leak into a run.
    & git -C $repoDir remote remove origin
    if ($LASTEXITCODE -ne 0) { throw 'git remote remove origin failed' }
    $refs = @(& git -C $repoDir for-each-ref --format='%(refname)' refs/heads refs/remotes refs/tags)
    foreach ($ref in $refs) {
        if (-not $ref) { continue }
        & git -C $repoDir update-ref -d $ref
        if ($LASTEXITCODE -ne 0) { throw "git update-ref -d $ref failed" }
    }
    & git -C $repoDir reflog expire --expire=now --all
    & git -C $repoDir gc --prune=now --quiet

    $actualBase = (& git -C $repoDir rev-parse HEAD).Trim()
    if ($actualBase -ne $baseCommitFull) {
        throw "base commit mismatch: $actualBase != $baseCommitFull"
    }
    $remainingRefs = @(& git -C $repoDir for-each-ref --format='%(refname)' refs/heads refs/remotes refs/tags)
    if ($remainingRefs.Count -ne 0) {
        throw "unexpected refs remain in isolated clone: $($remainingRefs -join ', ')"
    }
    $status = (& git -C $repoDir status --porcelain)
    if ($status) {
        throw "isolated clone is not clean: $status"
    }
}
finally {
    Pop-Location
}

$excludePath = Join-Path $repoDir '.git\info\exclude'
New-Item -ItemType Directory -Force -Path (Split-Path $excludePath -Parent) | Out-Null
if (-not (Test-Path -LiteralPath $excludePath)) {
    Add-Content -LiteralPath $excludePath -Value '.claude/'
}
elseif (-not (Select-String -LiteralPath $excludePath -SimpleMatch '.claude/' -Quiet)) {
    Add-Content -LiteralPath $excludePath -Value '.claude/'
}

$mcpPath = $null
$hooksSettingsPath = $null
$skillPath = $null
$staticPrinciplesPath = $null
$staticPrinciplesHash = $null
$forkRecord = $null
$alayaHomeCreated = $false

if ($usesAlaya) {
    $homeExists = Test-Path -LiteralPath (Join-Path $alayaHome 'alaya.db')

    $shouldFork = ($Arm -eq 'C2' -and $ForkFromC1) -or ($Arm -in @('B0', 'D') -and $ForkFromB)
    if ($shouldFork) {
        $sourceArm = if ($Arm -eq 'C2') { 'C1' } else { 'B' }
        $sourceHome = Join-Path (Join-Path $PhaseRoot (Join-Path 'arms' $sourceArm)) 'alaya-home'
        $backupsDir = Join-Path $sourceHome 'backups'
        New-Item -ItemType Directory -Force -Path $backupsDir | Out-Null
        $existingBackups = @(Get-ChildItem -LiteralPath $backupsDir -Filter '*.db' -File -ErrorAction SilentlyContinue |
            ForEach-Object { $_.FullName })
        $backupOutput = @(& $AlayaExe backup create --home $sourceHome 2>$null)
        if ($LASTEXITCODE -ne 0) { throw "alaya backup create failed while forking $Arm from $sourceArm" }
        $backupFile = Get-BackupFileFromOutput -Output $backupOutput -BackupsDir $backupsDir -ExistingFiles $existingBackups

        & $AlayaExe init --home $alayaHome | Out-Null
        if ($LASTEXITCODE -ne 0) { throw "alaya init failed while forking $Arm from $sourceArm" }
        & $AlayaExe backup restore $backupFile --home $alayaHome --replace | Out-Null
        if ($LASTEXITCODE -ne 0) { throw "alaya backup restore failed while forking $Arm from $sourceArm" }
        $alayaHomeCreated = $true

        $forkCopy = Join-Path $armDir 'fork-source.db'
        Copy-Item -LiteralPath $backupFile -Destination $forkCopy -Force
        $sourceHash = (Get-FileHash -LiteralPath $forkCopy -Algorithm SHA256).Hash
        $forkRecord = [ordered]@{
            arm             = $Arm
            forked_from     = $sourceArm
            forked_at       = (Get-Date).ToString('o')
            source_home     = $sourceHome
            source_backup   = $backupFile
            saved_backup    = $forkCopy
            snapshot_sha256 = $sourceHash
        }
        $forkRecord | ConvertTo-Json -Depth 5 | Set-Content -LiteralPath (Join-Path $armDir 'fork.json') -Encoding UTF8
    }
    elseif (-not $homeExists) {
        & $AlayaExe init --home $alayaHome | Out-Null
        if ($LASTEXITCODE -ne 0) { throw 'alaya init failed' }
        $alayaHomeCreated = $true
    }

    $configPath = Join-Path $alayaHome 'config.yaml'
    if (-not (Test-Path -LiteralPath $configPath)) {
        throw "Missing ALAYA config: $configPath"
    }
    Set-ConfigFlag -ConfigPath $configPath -Key 'require_seed_approval' -Value $requiresSeedApproval
    Set-ConfigFlag -ConfigPath $configPath -Key 'require_knowledge_review' -Value $requiresKnowledgeReview
    Assert-ConfigFlag -ConfigPath $configPath -Key 'require_seed_approval' -Value $requiresSeedApproval
    Assert-ConfigFlag -ConfigPath $configPath -Key 'require_knowledge_review' -Value $requiresKnowledgeReview

    $mcpPath = Join-Path $runDir 'mcp.json'
    $mcp = @{
        mcpServers = @{
            alaya = @{
                type    = 'stdio'
                command = $AlayaExe
                args    = @('serve', '--home', $alayaHome)
            }
        }
    }
    $mcp | ConvertTo-Json -Depth 8 | Set-Content -LiteralPath $mcpPath -Encoding UTF8

    $skillDir = Join-Path $repoDir '.claude\skills\alaya'
    New-Item -ItemType Directory -Force -Path $skillDir | Out-Null
    $skillPath = Join-Path $skillDir 'SKILL.md'
    Copy-Item -LiteralPath (Join-Path $RepoRoot 'skills\alaya\SKILL.md') -Destination $skillPath -Force

    $hookCmd = '"' + $AlayaExe + '" hook claude --home "' + $alayaHome + '"'
    $events = @(
        'SessionStart', 'UserPromptSubmit', 'PreToolUse', 'PostToolUse',
        'PostToolUseFailure', 'Stop', 'SessionEnd'
    )
    $hooks = @{}
    foreach ($hookEvent in $events) {
        $hooks[$hookEvent] = @(@{ hooks = @(@{ type = 'command'; command = $hookCmd }) })
    }
    $settings = @{ hooks = $hooks }
    $hooksSettingsPath = Join-Path $runDir 'hooks-settings.json'
    $settings | ConvertTo-Json -Depth 10 | Set-Content -LiteralPath $hooksSettingsPath -Encoding UTF8

    if ($Arm -eq 'D') {
        if (-not $StaticPrinciplesFile) {
            $StaticPrinciplesFile = Join-Path $RepoRoot 'scripts\phase8\static-principles.md'
        }
        elseif (-not [System.IO.Path]::IsPathRooted($StaticPrinciplesFile)) {
            $StaticPrinciplesFile = Join-Path $RepoRoot $StaticPrinciplesFile
        }
        if (-not (Test-Path -LiteralPath $StaticPrinciplesFile)) {
            throw "D arm requires a static principles file; not found: $StaticPrinciplesFile"
        }
        $StaticPrinciplesFile = Resolve-FullPath $StaticPrinciplesFile
        $staticPrinciplesPath = Join-Path $runDir 'static-principles.md'
        Copy-Item -LiteralPath $StaticPrinciplesFile -Destination $staticPrinciplesPath -Force
        $staticPrinciplesHash = (Get-FileHash -LiteralPath $staticPrinciplesPath -Algorithm SHA256).Hash
    }
    elseif ($StaticPrinciplesFile) {
        throw '-StaticPrinciplesFile is only valid for arm D'
    }
}

$claudeVersion = (& claude --version 2>&1 | Select-Object -First 1).ToString()
$skillHash = if ($skillPath) { (Get-FileHash -LiteralPath $skillPath -Algorithm SHA256).Hash } else { $null }
$now = (Get-Date).ToString('o')
$record = [ordered]@{
    task_id                  = $TaskId
    manifest_task_id         = $TaskId
    arm                      = $Arm
    phase_root               = $PhaseRoot
    run_dir                  = $runDir
    repo_dir                 = $repoDir
    base_commit              = $baseCommitFull
    base_commit_requested    = $BaseCommit
    model                    = $Model
    claude_version           = $claudeVersion
    alaya_exe                = $AlayaExe
    alaya_home               = $(if ($usesAlaya) { $alayaHome } else { $null })
    alaya_home_created       = $alayaHomeCreated
    arm_state_dir            = $(if ($usesAlaya) { $armDir } else { $null })
    fork                     = $forkRecord
    mcp_config               = $mcpPath
    hooks_settings           = $hooksSettingsPath
    skill_path               = $skillPath
    skill_sha256             = $skillHash
    allowed_tools            = $allowedTools
    disallowed_tools         = $disallowedTools
    config_flags             = $(if ($usesAlaya) {
            [ordered]@{
                require_seed_approval    = $requiresSeedApproval
                require_knowledge_review = $requiresKnowledgeReview
            }
        }
        else { $null })
    static_principles        = $staticPrinciplesPath
    static_principles_sha256 = $staticPrinciplesHash
    created_at               = $now
}
$record | ConvertTo-Json -Depth 8 | Set-Content -LiteralPath (Join-Path $runDir 'run.json') -Encoding UTF8

if ($usesAlaya) {
    $armRecordPath = Join-Path $armDir 'arm.json'
    $forkedFrom = $null
    $existingForkRecord = Join-Path $armDir 'fork.json'
    if (Test-Path -LiteralPath $existingForkRecord) {
        $forkedFrom = (Get-Content -LiteralPath $existingForkRecord -Raw | ConvertFrom-Json).forked_from
    }
    $armRecord = [ordered]@{
        arm                      = $Arm
        phase_root               = $PhaseRoot
        alaya_home               = $alayaHome
        require_seed_approval    = $requiresSeedApproval
        require_knowledge_review = $requiresKnowledgeReview
        created_at               = $now
        last_prepared_at         = $now
        forked_from              = $forkedFrom
    }
    $armRecord | ConvertTo-Json -Depth 5 | Set-Content -LiteralPath $armRecordPath -Encoding UTF8
}

Write-Output "Provisioned $TaskId / $Arm"
Write-Output "  run:   $runDir"
Write-Output "  repo:  $repoDir"
if ($usesAlaya) {
    Write-Output "  home:  $alayaHome"
    Write-Output "  mcp:   $mcpPath"
    if ($forkRecord) {
        Write-Output "  fork:  $($forkRecord.forked_from) -> $Arm (snapshot $($forkRecord.snapshot_sha256))"
    }
}
