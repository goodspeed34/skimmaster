$ErrorActionPreference = 'Stop'
Push-Location (Join-Path $PSScriptRoot '..')
try {
    go run ./scripts/release package
    if ($LASTEXITCODE -ne 0) { throw "Decoder build failed" }
} finally { Pop-Location }
