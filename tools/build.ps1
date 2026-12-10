$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$stage = Join-Path ([System.IO.Path]::GetTempPath()) ('PowerMonitor-build-' + [guid]::NewGuid())
Push-Location $root
try {
    Push-Location .\app
    try { python ..\tools\make_icon.py; if ($LASTEXITCODE -ne 0) { throw 'Icon generation failed' } } finally { Pop-Location }
    dotnet publish .\sensor-helper\SensorHelper.csproj -c Release -r win-x64 --self-contained true -o $stage
    if ($LASTEXITCODE -ne 0) { throw 'Integrated sensor helper build failed' }
    Copy-Item .\sensor-helper\THIRD-PARTY-NOTICES.txt $stage
    Invoke-WebRequest -UseBasicParsing -Uri 'https://raw.githubusercontent.com/LibreHardwareMonitor/LibreHardwareMonitor/v0.9.6/LICENSE' -OutFile (Join-Path $stage 'LibreHardwareMonitor-LICENSE.txt')
    Invoke-WebRequest -UseBasicParsing -Uri 'https://raw.githubusercontent.com/LibreHardwareMonitor/LibreHardwareMonitor/v0.9.6/THIRD-PARTY-NOTICES.txt' -OutFile (Join-Path $stage 'LibreHardwareMonitor-THIRD-PARTY-NOTICES.txt')
    Compress-Archive -Path (Join-Path $stage '*') -DestinationPath .\app\payload\sensor-helper.zip -Force
    go test ./...
    if ($LASTEXITCODE -ne 0) { throw 'Tests failed' }
    New-Item -ItemType Directory -Force .\dist | Out-Null
    $env:GOOS = 'windows'; $env:GOARCH = 'amd64'
    go build -trimpath -ldflags '-s -w -H windowsgui' -o .\dist\PowerMonitor.exe ./app
    if ($LASTEXITCODE -ne 0) { throw 'Build failed' }
    Get-FileHash .\dist\PowerMonitor.exe -Algorithm SHA256
} finally {
    if (Test-Path $stage) { Remove-Item -Recurse -Force $stage }
    Pop-Location
}
