#Requires -Version 5.1
<#
.SYNOPSIS
  Calcula os SHA-256 dos modelos e imprime o bloco Go para o catalogo.
.DESCRIPTION
  internal/adapters/models/catalog.go guarda os hashes esperados no CODIGO, de
  proposito: um manifesto baixado da mesma origem do arquivo nao protegeria de
  nada. Este script e o passo manual que mantem esses valores atualizados.

  Rode uma vez por release do whisper.cpp que troque os pesos, cole a saida no
  catalogo e versione a mudanca junto com a nota no CHANGELOG.
#>
param([string]$Dir = "$env:LOCALAPPDATA\lunna-speak\models", [switch]$Help)

if ($Help) { Get-Help $PSCommandPath -Detailed; exit 0 }
$ErrorActionPreference = 'Stop'

foreach ($m in @('ggml-small','ggml-large-v3-turbo')) {
  $p = Join-Path $Dir "$m.bin"
  if (-not (Test-Path $p)) {
    Write-Host "// $m : ausente em $Dir (rode scripts\fetch-model.ps1 -Model $m)" -ForegroundColor Yellow
    continue
  }
  $h = (Get-FileHash $p -Algorithm SHA256).Hash.ToLower()
  $size = (Get-Item $p).Length
  Write-Host "// $m"
  Write-Host "SHA256:    `"$h`","
  Write-Host "SizeBytes: $size,"
  Write-Host ""
}
