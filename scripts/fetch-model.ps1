#Requires -Version 5.1
<#
.SYNOPSIS
  Baixa um modelo do whisper.cpp e confere o SHA-256.
.DESCRIPTION
  Equivalente de linha de comando ao que o app faz no primeiro uso. Serve para
  preparar uma maquina sem rede no momento do uso e para o conjunto de
  benchmark.

  O hash esperado vem de internal/adapters/models/catalog.go. Se o parametro
  -Sha256 nao for informado, o script apenas IMPRIME o hash calculado, sem
  afirmar que o arquivo esta correto.
#>
param(
  [ValidateSet('ggml-small','ggml-large-v3-turbo')][string]$Model = 'ggml-small',
  [string]$OutDir = "$env:LOCALAPPDATA\lunna-speak\models",
  [string]$Sha256 = '',
  [switch]$Help
)

if ($Help) { Get-Help $PSCommandPath -Detailed; exit 0 }
$ErrorActionPreference = 'Stop'

$url = "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/$Model.bin"
New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
$final = Join-Path $OutDir "$Model.bin"
$part  = "$final.part"

Write-Host "Baixando: $url"
Invoke-WebRequest -Uri $url -OutFile $part -UseBasicParsing

$hash = (Get-FileHash $part -Algorithm SHA256).Hash.ToLower()
Write-Host "SHA-256: $hash"

if ($Sha256) {
  if ($hash -ne $Sha256.ToLower()) {
    Remove-Item $part
    throw "SHA-256 divergente. Esperado $Sha256, obtido $hash. Arquivo descartado."
  }
  Write-Host "integridade confirmada" -ForegroundColor Green
} else {
  Write-Host "AVISO: sem -Sha256, a integridade NAO foi verificada." -ForegroundColor Yellow
}

# Renomeia so no fim: nunca deixa um .bin com nome definitivo e conteudo nao verificado.
Move-Item -Force $part $final
Write-Host "pronto: $final" -ForegroundColor Green
