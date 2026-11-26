#Requires -Version 5.1
<#
.SYNOPSIS
  Compila o lunna-speak.
.DESCRIPTION
  Tres alvos, por causa das tags de build (ver docs/DECISOES.md):

    (padrao)        nucleo headless + lunnactl, sem cgo
    -Wails          app com janela (exige WebView2 para rodar)
    -Malgo          inclui o adaptador de captura real (exige MinGW/gcc)

  O app com janela sai por `go build`, sem o CLI do Wails (ADR-013).

  A versao e o commit entram por -ldflags, nunca hardcoded no codigo.
#>
param([switch]$Wails, [switch]$Malgo, [string]$Version = '', [switch]$Help)

if ($Help) { Get-Help $PSCommandPath -Detailed; exit 0 }
$ErrorActionPreference = 'Stop'
Set-Location (Split-Path -Parent $PSScriptRoot)

if (-not $Version) {
  $Version = (git describe --tags --always --dirty 2>$null)
  if (-not $Version) { $Version = 'dev' }
}
$commit = (git rev-parse --short HEAD 2>$null)
if (-not $commit) { $commit = 'none' }

$tags = @()
# `desktop` e `production` sao exigidas pelo Wails: sem elas o executavel
# compila e, ao abrir, so mostra uma caixa de erro.
if ($Wails) { $tags += 'desktop', 'production', 'wails' }
if ($Malgo) { $tags += 'malgo'; $env:CGO_ENABLED = '1' }
$tagArg = if ($tags.Count) { @('-tags', ($tags -join ',')) } else { @() }

$ldflags = "-s -w -X main.version=$Version -X main.commit=$commit"
New-Item -ItemType Directory -Force -Path 'dist' | Out-Null

Write-Host "versao=$Version commit=$commit tags=$($tags -join ',')" -ForegroundColor Cyan

# -H windowsgui evita o console preto no app; o lunnactl mantem console.
go build @tagArg -ldflags "$ldflags -H windowsgui" -o 'dist\lunna-speak.exe' ./cmd/lunna-speak
go build @tagArg -ldflags $ldflags -o 'dist\lunnactl.exe' ./cmd/lunnactl

Write-Host 'binarios em dist\' -ForegroundColor Green
