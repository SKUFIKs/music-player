<#
.SYNOPSIS
    Applies GitHub repository settings for releases, environments and security.

.DESCRIPTION
    Requires an authenticated `gh` CLI or GH_TOKEN with admin access to the repository.
    The script is idempotent:
      - restricts creation, deletion and update of v* tags;
      - keeps default GITHUB_TOKEN permissions read-only;
      - creates `debug` and `release` environments;
      - binds `release` to v* tags and `debug` to prerelease tags;
      - adds @SKUFIKs as a required reviewer for the `release` environment;
      - enables Dependabot alerts and automated security fixes;
      - attempts to enable secret scanning and push protection.
#>
[CmdletBinding()]
param(
    [string]$Repo = 'SKUFIKs/music-player',
    [long]$ReleaseReviewerId = 227003015
)

$ErrorActionPreference = 'Stop'

if (-not (Get-Command gh -ErrorAction SilentlyContinue)) {
    throw 'GitHub CLI (gh) is not installed or not on PATH.'
}

$admin = gh api "repos/$Repo" --jq '.permissions.admin' 2>$null
if ($admin -ne 'true') {
    throw "Admin access is required for $Repo."
}

function Invoke-GhJson {
    param(
        [Parameter(Mandatory = $true)][string]$Method,
        [Parameter(Mandatory = $true)][string]$Path,
        [Parameter(Mandatory = $true)][object]$Body
    )
    $json = $Body | ConvertTo-Json -Depth 20 -Compress
    $json | gh api --method $Method $Path --input - 2>&1 | Out-Host
    if ($LASTEXITCODE -ne 0) {
        throw "gh api failed: $Method $Path"
    }
}

function Get-GhJson {
    param([Parameter(Mandatory = $true)][string]$Path)
    $raw = gh api $Path 2>$null
    if ($LASTEXITCODE -ne 0 -or [string]::IsNullOrWhiteSpace($raw)) {
        return $null
    }
    return $raw | ConvertFrom-Json
}

Write-Host "Configuring $Repo..." -ForegroundColor Cyan

# 1. Released tags are immutable except for the release maintainer.
$rulesets = @(Get-GhJson -Path "repos/$Repo/rulesets")
$tagRuleset = $rulesets |
    Where-Object { $_.target -eq 'tag' -and $_.name -eq 'release-tags' } |
    Select-Object -First 1
$tagRulesetBody = @{
    name        = 'release-tags'
    target      = 'tag'
    enforcement = 'active'
    conditions  = @{
        ref_name = @{
            include = @('refs/tags/v*')
            exclude = @()
        }
    }
    bypass_actors = @(
        @{
            actor_id    = $ReleaseReviewerId
            actor_type  = 'User'
            bypass_mode = 'always'
        }
    )
    rules = @(
        @{ type = 'creation' },
        @{ type = 'deletion' },
        @{ type = 'update' }
    )
}
try {
    if ($tagRuleset) {
        Invoke-GhJson -Method 'PUT' -Path "repos/$Repo/rulesets/$($tagRuleset.id)" -Body $tagRulesetBody
    } else {
        Invoke-GhJson -Method 'POST' -Path "repos/$Repo/rulesets" -Body $tagRulesetBody
    }
} catch {
    Write-Warning 'Release tag ruleset was not configured (private repositories on GitHub Free need GitHub Pro or public visibility).'
}

# 2. Least-privilege default workflow token.
Invoke-GhJson -Method 'PUT' -Path "repos/$Repo/actions/permissions/workflow" -Body @{
    default_workflow_permissions     = 'read'
    can_approve_pull_request_reviews = $false
}

# 3. Environments: debug (prereleases) and release (production signing).
$environmentPolicy = @{
    protected_branches     = $false
    custom_branch_policies = $true
}
try {
    Invoke-GhJson -Method 'PUT' -Path "repos/$Repo/environments/debug" -Body @{
        deployment_branch_policy = $environmentPolicy
    }
    Invoke-GhJson -Method 'PUT' -Path "repos/$Repo/environments/release" -Body @{
        reviewers = @(
            @{
                type = 'User'
                id   = $ReleaseReviewerId
            }
        )
        deployment_branch_policy = $environmentPolicy
    }
} catch {
    Write-Warning 'Environments with deployment branch policies require GitHub Pro or public visibility. Secrets can still use repository scope.'
}

function Ensure-TagPolicy {
    param(
        [Parameter(Mandatory = $true)][string]$Environment,
        [Parameter(Mandatory = $true)][string]$Pattern
    )
    $policies = Get-GhJson -Path "repos/$Repo/environments/$Environment/deployment-branch-policies"
    $exists = $false
    if ($policies -and $policies.branch_policies) {
        $exists = @($policies.branch_policies | Where-Object {
            $_.name -eq $Pattern -and $_.type -eq 'tag'
        }).Count -gt 0
    }
    if ($exists) {
        Write-Host "Tag policy already exists: $Environment -> $Pattern"
        return
    }
    Invoke-GhJson -Method 'POST' -Path "repos/$Repo/environments/$Environment/deployment-branch-policies" -Body @{
        name = $Pattern
        type = 'tag'
    }
}

try {
    Ensure-TagPolicy -Environment 'release' -Pattern 'v*'
    Ensure-TagPolicy -Environment 'debug' -Pattern 'v*-*'
} catch {
    Write-Warning 'Environment tag deployment policies were not configured automatically.'
}

# 4. Dependency security.
try {
    gh api --method PUT "repos/$Repo/vulnerability-alerts" 2>&1 | Out-Null
    gh api --method PUT "repos/$Repo/automated-security-fixes" 2>&1 | Out-Null
} catch {
    Write-Warning "Could not enable Dependabot settings automatically: $($_.Exception.Message)"
}

# 5. Secret scanning is available automatically only on supported repositories.
try {
    Invoke-GhJson -Method 'PATCH' -Path "repos/$Repo" -Body @{
        security_and_analysis = @{
            secret_scanning                = @{ status = 'enabled' }
            secret_scanning_push_protection = @{ status = 'enabled' }
        }
    }
} catch {
    Write-Warning 'Secret scanning/push protection was not enabled automatically; check repository security settings.'
}

Write-Host ''
Write-Host 'GitHub settings applied.' -ForegroundColor Green
Write-Host 'Release signing secrets belong to the release environment:'
Write-Host '  ANDROID_KEYSTORE_BASE64, ANDROID_KEYSTORE_PASSWORD, ANDROID_KEY_ALIAS, ANDROID_KEY_PASSWORD'
Write-Host 'Optional certificate pin: ANDROID_SIGNING_CERT_SHA256 (uppercase colon-separated SHA-256).'
