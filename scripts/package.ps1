#Requires -Version 5.1
<#
.SYNOPSIS
  Gera o instalador com o Inno Setup.
.DESCRIPTION
  Pressupoe que scripts\build.ps1 ja rodou e que o Inno Setup 6 esta instalado
  (ISCC.exe no PATH ou em Program Files).

  O instalador NAO embarca modelo: 500 MB a 1,5 GB em um .exe de instalacao
  seria hostil, e o download no primeiro uso ja verifica SHA-256. Ver
  docs/RELEASE.md.
#>
param([string]$Version = '', [switch]$Help)

if ($Help) { Get-Help $PSCommandPath -Detailed; exit 0 }
$ErrorActionPreference = 'Stop'
Set-Location (Split-Path -Parent $PSScriptRoot)

if (-not $Version) {
  $Version = (git describe --tags --always 2>$null) -replace '^v',''
  if (-not $Version) { $Version = '0.0.0' }
}

$iscc = Get-Command ISCC.exe -ErrorAction SilentlyContinue
if (-not $iscc) {
  $candidato = "${env:ProgramFiles(x86)}\Inno Setup 6\ISCC.exe"
  if (Test-Path $candidato) { $iscc = $candidato } else { throw 'ISCC.exe (Inno Setup 6) nao encontrado' }
}

& $iscc "/DMyAppVersion=$Version" 'installer\inno\lunna-speak.iss'
if ($LASTEXITCODE -ne 0) { throw "o Inno Setup falhou ($LASTEXITCODE)" }
Write-Host 'instalador em dist\installer\' -ForegroundColor Green
