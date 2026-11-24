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

  INTEGRIDADE: o pacote e um EXECUTAVEL que acaba embarcado no instalador
  distribuido ao usuario final. Por isso o script so extrai um pacote cujo
  SHA-256 foi verificado — mesma postura que catalog.go adota para os modelos.
  O hash esperado e resolvido nesta ordem:
    1. parametro -Sha256;
    2. tabela KnownHashes abaixo (versionada no repo);
    3. nenhum: o script RECUSA a extracao, a menos que -AllowUnverified seja
       passado explicitamente (apenas uso local de desenvolvimento, NUNCA no
       pipeline de release).
.PARAMETER Variant
  cpu | cublas | vulkan
.PARAMETER Version
  Tag da release do whisper.cpp (ex.: v1.7.4).
.PARAMETER Sha256
  SHA-256 esperado do .zip baixado. Tem prioridade sobre KnownHashes.
.PARAMETER AllowUnverified
  Extrai mesmo sem hash conhecido. Apenas desenvolvimento; nunca no release.
#>
param(
  [ValidateSet('cpu','cublas','vulkan')][string]$Variant = 'cpu',
  [string]$Version = 'v1.7.4',
  [string]$OutDir = 'engine',
  [string]$Sha256 = '',
  [switch]$AllowUnverified,
  [switch]$Help
)

if ($Help) { Get-Help $PSCommandPath -Detailed; exit 0 }
$ErrorActionPreference = 'Stop'
Set-Location (Split-Path -Parent $PSScriptRoot)

$asset = "whisper-bin-x64.zip"
if ($Variant -ne 'cpu') { $asset = "whisper-$Variant-bin-x64.zip" }
$url = "https://github.com/ggerganov/whisper.cpp/releases/download/$Version/$asset"

# SHA-256 conhecidos dos pacotes, por "<Version>/<asset>". Preencher ao fixar
# uma versao (TODO(release)): enquanto vazio, e sem -Sha256, o script recusa a
# extracao — do mesmo modo que catalog.go recusa um modelo sem hash.
$KnownHashes = @{
  # 'v1.7.4/whisper-bin-x64.zip' = '<sha256>'
}

$expected = $Sha256
if (-not $expected) { $expected = [string]$KnownHashes["$Version/$asset"] }

Write-Host "Baixando: $url"

New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
$zip = Join-Path $env:TEMP $asset
Invoke-WebRequest -Uri $url -OutFile $zip -UseBasicParsing

$hash = (Get-FileHash $zip -Algorithm SHA256).Hash.ToLower()
Write-Host "SHA-256 do pacote: $hash"

if ($expected) {
  if ($hash -ne $expected.ToLower()) {
    Remove-Item $zip
    throw "SHA-256 divergente. Esperado $expected, obtido $hash. Pacote descartado."
  }
  Write-Host "integridade confirmada" -ForegroundColor Green
} elseif ($AllowUnverified) {
  Write-Host "AVISO: extraindo pacote NAO verificado (-AllowUnverified). Nao use no release." -ForegroundColor Yellow
} else {
  Remove-Item $zip
  throw "Sem hash conhecido para $Version/$asset. Informe -Sha256 <hash> (e registre na tabela KnownHashes), ou use -AllowUnverified apenas em desenvolvimento. Pacote descartado."
}

Expand-Archive -Path $zip -DestinationPath $OutDir -Force
Remove-Item $zip

$exe = Get-ChildItem -Path $OutDir -Recurse -Filter 'whisper-server.exe' | Select-Object -First 1
if (-not $exe) { throw "whisper-server.exe nao encontrado no pacote" }
Write-Host "pronto: $($exe.FullName)" -ForegroundColor Green
Write-Host "Configure whisper.binaryPath com esse caminho (ou deixe vazio para o padrao)."
