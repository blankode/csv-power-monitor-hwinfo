$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot
python make_icon.py
if ($LASTEXITCODE -ne 0) { throw 'Icon generation failed' }
go test ./...
if ($LASTEXITCODE -ne 0) { throw 'Tests failed' }
$env:GOOS = 'windows'
$env:GOARCH = 'amd64'
go build -trimpath -ldflags '-s -w -H windowsgui' -o PowerMonitor.exe .
if ($LASTEXITCODE -ne 0) { throw 'Build failed' }
Get-FileHash .\PowerMonitor.exe -Algorithm SHA256
