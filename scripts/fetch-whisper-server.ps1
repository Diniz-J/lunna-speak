#Requires -Version 5.1
<#
.SYNOPSIS
  Baixa o whisper-server.exe pre-compilado para engine\.
.DESCRIPTION
  O projeto NAO versiona o binario do whisper.cpp (dezenas de MB, licenca
  propria, cadencia de release independente). Este script busca a release
  oficial e extrai apenas o necessario.

  A variante define a aceleracao, porque nao existe flag de GPU no binario:
    cpu     funciona em qualquer maquina
    cublas  NVIDIA (CUDA) — exige driver compativel
    vulkan  AMD/Intel/NVIDIA via Vulkan

  O instalador embarca a variante cpu; a UI oferece baixar a de GPU depois
  (ver docs/RELEASE.md).
.PARAMETER Variant
  cpu | cublas | vulkan
.PARAMETER Version
  Tag da release do whisper.cpp (ex.: v1.7.4).
#>
param(
  [ValidateSet('cpu','cublas','vulkan')][string]$Variant = 'cpu',
  [string]$Version = 'v1.7.4',
  [string]$OutDir = 'engine',
  [switch]$Help
)

if ($Help) { Get-Help $PSCommandPath -Detailed; exit 0 }
$ErrorActionPreference = 'Stop'
Set-Location (Split-Path -Parent $PSScriptRoot)

$asset = "whisper-bin-x64.zip"
if ($Variant -ne 'cpu') { $asset = "whisper-$Variant-bin-x64.zip" }
$url = "https://github.com/ggerganov/whisper.cpp/releases/download/$Version/$asset"

Write-Host "Baixando: $url"
Write-Host "ATENCAO: confira a URL acima antes de continuar." -ForegroundColor Yellow

New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
$zip = Join-Path $env:TEMP $asset
Invoke-WebRequest -Uri $url -OutFile $zip -UseBasicParsing

# TODO(release): registrar e conferir o SHA-256 do asset, como e feito com os
# modelos. Enquanto nao houver, o script imprime o hash para registro manual.
Write-Host ("SHA-256 do pacote: " + (Get-FileHash $zip -Algorithm SHA256).Hash)

Expand-Archive -Path $zip -DestinationPath $OutDir -Force
Remove-Item $zip

$exe = Get-ChildItem -Path $OutDir -Recurse -Filter 'whisper-server.exe' | Select-Object -First 1
if (-not $exe) { throw "whisper-server.exe nao encontrado no pacote" }
Write-Host "pronto: $($exe.FullName)" -ForegroundColor Green
Write-Host "Configure whisper.binaryPath com esse caminho (ou deixe vazio para o padrao)."
