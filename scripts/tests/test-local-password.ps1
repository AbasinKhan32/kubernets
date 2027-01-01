<#
.SYNOPSIS
    CI test: parse-validate the Windows PowerShell scripts with a
    real PowerShell parser and test New-LocalPassword from dev.ps1.

.DESCRIPTION
    1. Parses scripts/dev.ps1 and scripts/stop.ps1 with
       [System.Management.Automation.Language.Parser]::ParseFile and
       fails on any parse error. (Static review is NOT a substitute:
       this runs an actual PowerShell runtime in CI.)
    2. Extracts the New-LocalPassword function definition from
       dev.ps1 via the AST (so the exact shipped implementation is
       tested, not a copy), then generates many passwords and
       verifies: requested length (default 24), allowed character
       set [0-9A-Za-z] only, and sample diversity (guards against a
       broken/non-random generator without being flaky).

    Compatible with Windows PowerShell 5.1 and PowerShell 7.x.
    No credentials, no network, no Docker: validation only.

.EXAMPLE
    pwsh -NoProfile -File scripts/tests/test-local-password.ps1
#>
$ErrorActionPreference = 'Stop'

$testsDir = $PSScriptRoot
if ([string]::IsNullOrEmpty($testsDir)) { $testsDir = Split-Path -Parent $MyInvocation.MyCommand.Path }
$repoRoot = Split-Path -Parent (Split-Path -Parent $testsDir)
$devPath = Join-Path $repoRoot 'scripts\dev.ps1'
$stopPath = Join-Path $repoRoot 'scripts\stop.ps1'

function Fail([string]$Message) {
    Write-Host "::error::$Message"
    throw $Message
}

# --- 1. Parse validation (actual PowerShell parser, both scripts) ----------
foreach ($path in @($devPath, $stopPath)) {
    if (!(Test-Path -LiteralPath $path)) { Fail "Missing script: $path" }
    $tokens = $null
    $errors = $null
    [void][System.Management.Automation.Language.Parser]::ParseFile($path, [ref]$tokens, [ref]$errors)
    if ($errors -and $errors.Count -gt 0) {
        foreach ($err in $errors) {
            Write-Host ("::error::{0}:{1}: {2}" -f $path, $err.Extent.StartLineNumber, $err.Message)
        }
        Fail "PowerShell parse failed for $path ($($errors.Count) error(s))"
    }
    Write-Host "PASS parse: $path"
}

# --- 2. Extract New-LocalPassword from dev.ps1 via AST -----------------------
$tokens = $null
$errors = $null
$ast = [System.Management.Automation.Language.Parser]::ParseFile($devPath, [ref]$tokens, [ref]$errors)
$funcAsts = @($ast.FindAll({
    param($node)
    $node -is [System.Management.Automation.Language.FunctionDefinitionAst] -and $node.Name -eq 'New-LocalPassword'
}, $true))
if ($funcAsts.Count -ne 1) {
    Fail "Expected exactly one New-LocalPassword definition in dev.ps1, found $($funcAsts.Count)"
}
. ([scriptblock]::Create($funcAsts[0].Extent.Text))
if (!(Get-Command New-LocalPassword -ErrorAction SilentlyContinue)) {
    Fail 'New-LocalPassword was not defined after extracting it from dev.ps1'
}
Write-Host 'PASS extracted New-LocalPassword from dev.ps1 AST'

# --- 3. Behaviour: length, allowed characters, diversity ---------------------
$allowedPattern = '^[0-9A-Za-z]+$'

function Assert-Password([string]$Pw, [int]$ExpectedLength, [string]$Context) {
    if ($Pw.Length -ne $ExpectedLength) {
        Fail "$Context : expected length $ExpectedLength, got $($Pw.Length) ('$Pw')"
    }
    if ($Pw -notmatch $allowedPattern) {
        Fail "$Context : characters outside [0-9A-Za-z] in '$Pw'"
    }
}

# Default length (24) across many samples + diversity.
$samples = @()
for ($i = 0; $i -lt 100; $i++) {
    $pw = New-LocalPassword
    Assert-Password -Pw $pw -ExpectedLength 24 -Context "default sample #$i"
    $samples += $pw
}
$unique = @($samples | Select-Object -Unique)
if ($unique.Count -lt 90) {
    Fail "Diversity check: only $($unique.Count) unique values in 100 default-length samples (generator may be broken/non-random)"
}
Write-Host "PASS default length 24: 100 samples, $($unique.Count) unique, chars [0-9A-Za-z]"

# Explicit lengths, including edges.
foreach ($len in @(1, 2, 8, 24, 64, 128)) {
    for ($i = 0; $i -lt 25; $i++) {
        $pw = New-LocalPassword -Length $len
        Assert-Password -Pw $pw -ExpectedLength $len -Context "length $len sample #$i"
    }
    Write-Host "PASS length $len : 25 samples"
}

Write-Host 'All PowerShell validation tests passed (parse dev.ps1 + stop.ps1; New-LocalPassword length/charset/diversity).'
exit 0
