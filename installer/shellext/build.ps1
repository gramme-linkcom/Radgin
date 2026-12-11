# Builds the Windows 11 right-click menu parts into installer\payload\menu:
#   RadginMenu.dll   the IExplorerCommand handler (menu.cpp)
#   RadginMenu.msix  the signed sparse package that registers it
#   Radgin.cer       the public certificate the installer trusts
#
# Signing needs the private key, given as a base64 .pfx in the environment:
#   RADGIN_SIGN_PFX       (GitHub Actions: from the repository secret)
#   RADGIN_SIGN_PASSWORD  its password
# Without it the folder is left with only a note, and the installer falls
# back to the classic menu (under "Show more options").
param([Parameter(Mandatory)] [string] $Version)
$ErrorActionPreference = 'Stop'
$here = $PSScriptRoot
$out = Join-Path $here '..\payload\menu'
Remove-Item -Recurse -Force $out -ErrorAction SilentlyContinue
New-Item -ItemType Directory -Force $out | Out-Null
Set-Content -Path (Join-Path $out 'README.txt') -Value 'Built by installer\shellext\build.ps1.' -Encoding ascii

if (-not $env:RADGIN_SIGN_PFX) {
    Write-Host 'menu: no signing key (RADGIN_SIGN_PFX), skipped'
    exit 0
}

# the tools of the newest Windows SDK
$kits = 'C:\Program Files (x86)\Windows Kits\10\bin'
$sdk = Get-ChildItem $kits -Directory | Where-Object { Test-Path (Join-Path $_.FullName 'x64\makeappx.exe') } |
    Sort-Object { [version]$_.Name } | Select-Object -Last 1
if (-not $sdk) { throw 'Windows SDK (makeappx.exe) not found' }
$makeappx = Join-Path $sdk.FullName 'x64\makeappx.exe'
$signtool = Join-Path $sdk.FullName 'x64\signtool.exe'

$tmp = Join-Path ([IO.Path]::GetTempPath()) ("radgin-menu-" + [guid]::NewGuid())
New-Item -ItemType Directory $tmp | Out-Null
try {
    # the DLL
    & g++ -O2 -shared -static -s -o (Join-Path $out 'RadginMenu.dll') (Join-Path $here 'menu.cpp') (Join-Path $here 'menu.def') -lshlwapi -lole32 -luuid -lshell32
    if ($LASTEXITCODE) { throw 'g++ failed' }

    # the package: manifest + logo only (the DLL stays outside it)
    $pkg = Join-Path $tmp 'pkg'
    New-Item -ItemType Directory $pkg | Out-Null
    $v = ($Version -replace '[^0-9.]', '')
    while (($v -split '\.').Count -lt 4) { $v += '.0' }
    (Get-Content (Join-Path $here 'AppxManifest.xml') -Raw).Replace('VERSION', $v) |
        Set-Content (Join-Path $pkg 'AppxManifest.xml') -Encoding utf8
    Copy-Item (Join-Path $here '..\..\app\logo128.png') (Join-Path $pkg 'logo.png')
    $msix = Join-Path $out 'RadginMenu.msix'
    & $makeappx pack /o /nv /d $pkg /p $msix | Out-Null
    if ($LASTEXITCODE) { throw 'makeappx failed' }

    # sign, and export the public half for the installer
    $pfx = Join-Path $tmp 'sign.pfx'
    [IO.File]::WriteAllBytes($pfx, [Convert]::FromBase64String($env:RADGIN_SIGN_PFX))
    & $signtool sign /q /fd SHA256 /f $pfx /p "$env:RADGIN_SIGN_PASSWORD" $msix
    if ($LASTEXITCODE) { throw 'signtool failed' }
    $cert = New-Object Security.Cryptography.X509Certificates.X509Certificate2($pfx, "$env:RADGIN_SIGN_PASSWORD")
    if ($cert.Subject -ne 'CN=Radgin') { throw "certificate subject must be CN=Radgin, not $($cert.Subject)" }
    [IO.File]::WriteAllBytes((Join-Path $out 'Radgin.cer'), $cert.Export('Cert'))
    Write-Host "menu: signed RadginMenu.msix ($v)"
} finally {
    Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
}
