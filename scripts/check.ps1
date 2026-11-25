#Requires -Version 5.1
<#
.SYNOPSIS
  Roda localmente as mesmas verificacoes do CI.
.DESCRIPTION
  Ordem deliberada: do mais rapido para o mais lento, para falhar cedo.
  gofmt -> vet -> build (nativo e cruzado) -> testes -> testes com -race.
#>
param([switch]$Race, [switch]$Help)

if ($Help) { Get-Help $PSCommandPath -Detailed; exit 0 }
$ErrorActionPreference = 'Stop'
Set-Location (Split-Path -Parent $PSScriptRoot)

function Step($nome, $bloco) {
  Write-Host "==> $nome" -ForegroundColor Cyan
  & $bloco
  if ($LASTEXITCODE -ne 0) { throw "$nome falhou (exit $LASTEXITCODE)" }
}

Step 'gofmt' {
  $saida = & gofmt -l .
  if ($saida) { Write-Host $saida -ForegroundColor Red; $global:LASTEXITCODE = 1 } else { $global:LASTEXITCODE = 0 }
}
Step 'go vet'              { go vet ./... }
Step 'staticcheck' {
  if (-not (Get-Command staticcheck -ErrorAction SilentlyContinue)) {
    Write-Host 'staticcheck ausente; instalando a versao usada pelo CI' -ForegroundColor Yellow
    go install honnef.co/go/tools/cmd/staticcheck@2026.2.2
    if ($LASTEXITCODE -ne 0) { return }
  }
  staticcheck ./...
}
Step 'go build (windows)'  { go build ./... }
Step 'go build (linux)'    { $env:GOOS='linux'; $env:CGO_ENABLED='0'; go build ./...; Remove-Item Env:GOOS; Remove-Item Env:CGO_ENABLED }
Step 'go test'             { go test ./... }
if ($Race) { Step 'go test -race' { go test -race ./... } }

Write-Host 'tudo verde' -ForegroundColor Green
