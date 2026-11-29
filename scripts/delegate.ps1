param(
    [ValidateSet("implement", "consult")]
    [string]$Mode = "implement",
    [string]$TaskFile = "docs/handoff/task.md"
)

$ErrorActionPreference = "Stop"
$ResultFile = "docs/handoff/result.md"
$LogFile = "docs/handoff/.codex_last.log"

if (-not (Test-Path $TaskFile)) {
    Write-Error "[ERROR] Task file not found: $TaskFile"
    exit 1
}

Remove-Item -Path $ResultFile, $LogFile -Force -ErrorAction SilentlyContinue
Write-Output "[INFO] Running Codex in [$Mode] mode: $TaskFile"

if ($Mode -eq "consult") {
    $Prompt = "Read $TaskFile and provide a critical, concise analysis. STRICT RULE: Do NOT modify any project files. Output your concise findings directly as your final message."
    $ErrorActionPreference = "Continue"
    $Prompt | & codex exec -s read-only -o $ResultFile - *> $LogFile
} else {
    $Prompt = "Read $TaskFile and execute the task strictly following all scope and constraints. Write your concise summary to $ResultFile."
    $ErrorActionPreference = "Continue"
    $Prompt | & codex exec -s workspace-write - *> $LogFile
}
if ($LASTEXITCODE -eq 0) {
    $Status = "SUCCESS"
} else {
    $Status = "FAILED"
}

Write-Output "========================================="
Write-Output "DELEGATION STATUS: $Status ($Mode)"
Write-Output "========================================="

if ($Mode -eq "implement") {
    Write-Output ""
    Write-Output "[Changed Files (git diff --stat)]"
    git diff --stat
}

Write-Output ""
Write-Output "[Worker Output ($ResultFile)]"
if (Test-Path $ResultFile) {
    Get-Content $ResultFile -Raw
} else {
    Write-Output "(No result.md generated. Last 20 lines of log:)"
    if (Test-Path $LogFile) {
        Get-Content $LogFile -Tail 20
    }
}
