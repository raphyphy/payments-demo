param(
    [Parameter(Position = 0)]
    [ValidateSet('up', 'down', 'api', 'web', 'test', 'check')]
    [string]$Task = 'api'
)

$ErrorActionPreference = 'Stop'

# Load .env if present (copy from .env.example on first run if missing)
if (-not (Test-Path '.env') -and (Test-Path '.env.example')) {
    Copy-Item '.env.example' '.env'
    Write-Host 'Created .env from .env.example (local dev defaults).'
}
if (Test-Path '.env') {
    Get-Content '.env' | ForEach-Object {
        $line = $_.Trim()
        if ($line -and -not $line.StartsWith('#')) {
            $parts = $line -split '=', 2
            if ($parts.Length -eq 2) {
                [Environment]::SetEnvironmentVariable($parts[0].Trim(), $parts[1].Trim(), 'Process')
            }
        }
    }
}

switch ($Task) {
    'up'    { docker compose up -d --wait }
    'down'  { docker compose down }
    'api'   { go run ./cmd/api }
    'web'   { Set-Location web; npm.cmd run dev }
    'test'  {
        go test -race ./...
        if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
        Push-Location web
        try { npm.cmd test } finally { Pop-Location }
    }
    'check' {
        go vet ./...
        if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
        go test -race ./...
        if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
        Push-Location web
        try {
            npm.cmd test
            if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
            npm.cmd run build
        } finally { Pop-Location }
    }
}
