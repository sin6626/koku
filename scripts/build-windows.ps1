param(
    [string]$Version = "0.3.0",
    [ValidateSet("amd64", "arm64")]
    [string]$Arch = "amd64",
    [string]$OutDir = "",
    [switch]$PackageArchive
)

$ErrorActionPreference = "Stop"

$RootDir = Split-Path -Parent $PSScriptRoot
if ([string]::IsNullOrWhiteSpace($OutDir)) {
    $OutDir = Join-Path $RootDir "dist"
}
New-Item -ItemType Directory -Force -Path $OutDir | Out-Null

$AppName = "Koku"
$ExePath = Join-Path $OutDir "$AppName.exe"
$IcoPath = Join-Path $RootDir "assets\icon\koku.ico"
$SysoPath = Join-Path $RootDir "cmd\koku\rsrc_windows_$Arch.syso"

if (-not (Test-Path $IcoPath)) {
    throw "Missing Windows icon: $IcoPath"
}

Push-Location $RootDir
try {
    Write-Host "==> Generating Windows resources (icon + DPI manifest + version) for windows/$Arch..."
    $env:CGO_ENABLED = "0"
    Remove-Item Env:GOOS -ErrorAction SilentlyContinue
    Remove-Item Env:GOARCH -ErrorAction SilentlyContinue
    & go run ./scripts/gen_winres.go -ico $IcoPath -arch $Arch -version $Version -out $SysoPath
    if ($LASTEXITCODE -ne 0) {
        throw "gen_winres.go failed with exit code $LASTEXITCODE"
    }

    Write-Host "==> Building $AppName ($Version, windows/$Arch, CGO_ENABLED=0, windowsgui)..."
    $env:CGO_ENABLED = "0"
    $env:GOOS = "windows"
    $env:GOARCH = $Arch
    & go build `
        -trimpath `
        -tags mygo_noinspector `
        -ldflags "-s -w -H=windowsgui -X github.com/egoist/mygo.production=1" `
        -o $ExePath `
        ./cmd/koku
    if ($LASTEXITCODE -ne 0) {
        throw "go build failed with exit code $LASTEXITCODE"
    }

    if ($PackageArchive) {
        $ZipPath = Join-Path $OutDir "$AppName-$Version-windows-$Arch.zip"
        if (Test-Path $ZipPath) {
            Remove-Item -Force $ZipPath
        }
        $Files = @($ExePath)
        $LicensePath = Join-Path $RootDir "LICENSE"
        if (Test-Path $LicensePath) {
            $Files += $LicensePath
        }
        Compress-Archive -Path $Files -DestinationPath $ZipPath -CompressionLevel Optimal
        Write-Host "==> Created archive: $ZipPath"
    }

    Write-Host "==> Built successfully: $ExePath"
}
finally {
    Remove-Item -Force -ErrorAction SilentlyContinue $SysoPath
    Remove-Item Env:GOOS -ErrorAction SilentlyContinue
    Remove-Item Env:GOARCH -ErrorAction SilentlyContinue
    Pop-Location
}
