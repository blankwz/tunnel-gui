param(
    [switch]$RebuildFrontend,
    [switch]$UseWailsCli
)

$ErrorActionPreference = "Stop"

Write-Host "==> Running Go unit tests..." -ForegroundColor Cyan
go test -v ./internal/...

if ($RebuildFrontend -or -not (Test-Path "frontend\dist\index.html")) {
    Write-Host "==> Building frontend..." -ForegroundColor Cyan
    Push-Location frontend
    npm install
    npm run build
    Pop-Location
}

New-Item -ItemType Directory -Force -Path "build\bin" | Out-Null

if ($UseWailsCli) {
    Write-Host "==> Building via wails CLI..." -ForegroundColor Cyan
    wails build -clean -skipbindings -platform windows/amd64 -ldflags "-s -w"
} else {
    Write-Host "==> Building single-file Windows GUI via go build (with embedded icon .syso)..." -ForegroundColor Cyan
    go mod tidy
    $env:GOOS = "windows"
    $env:GOARCH = "amd64"
    $env:CGO_ENABLED = "0"
    go build -tags "desktop,production" -ldflags "-w -s -H windowsgui" -o "build\bin\sb-tunnel-gui.exe" .
}

$outExe = Join-Path $PSScriptRoot "..\build\bin\sb-tunnel-gui.exe"
if (Test-Path $outExe) {
    $sizeMB = [math]::Round((Get-Item $outExe).Length / 1MB, 2)
    Write-Host "==> Build succeeded: $outExe ($sizeMB MB)" -ForegroundColor Green
}
