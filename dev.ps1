param(
    [Parameter(Position = 0)]
    [ValidateSet('run', 'up', 'down', 'api', 'web', 'test', 'check')]
    [string]$Task = 'run'
)

$ErrorActionPreference = 'Stop'

# Ensure PATH picks up fresh installs (Go, Node, Docker) even in older terminals
$machinePath = [Environment]::GetEnvironmentVariable('Path', 'Machine')
$userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
if ($machinePath -or $userPath) {
    $env:Path = "$machinePath;$userPath"
}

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
    'run' {
        $procs = @()
        try {
            docker compose up -d --wait
            if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

            if (-not (Test-Path 'web\node_modules')) {
                Push-Location web
                try { npm.cmd install } finally { Pop-Location }
            }

            Write-Host ''
            Write-Host 'Starting API (http://localhost:8080) and UI (http://localhost:5173)...'
            Write-Host 'Press Ctrl+C to stop API and UI (use .\dev.cmd down to stop Docker).'
            Write-Host ''

            $apiProc = Start-Process -FilePath 'go' -ArgumentList 'run', './cmd/api' -NoNewWindow -PassThru
            $procs += $apiProc

            $webProc = Start-Process -FilePath 'npm.cmd' -ArgumentList 'run', 'dev' -WorkingDirectory 'web' -NoNewWindow -PassThru
            $procs += $webProc

            while (-not $apiProc.HasExited -and -not $webProc.HasExited) {
                Start-Sleep -Milliseconds 300
            }
        } finally {
            foreach ($p in $procs) {
                if ($p -and -not $p.HasExited) {
                    & taskkill /PID $p.Id /T /F *> $null
                }
            }
        }
    }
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
