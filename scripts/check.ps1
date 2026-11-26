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
  # NAO usa o staticcheck do PATH, de proposito.
  #
  # A versao anterior deste passo so instalava a versao do CI quando nao havia
  # staticcheck nenhum no PATH. Quem tinha um instalado antes rodava o antigo
  # -- e um staticcheck compilado com um Go mais velho que o go.mod nao analisa
  # o modulo, reclama "package requires newer Go version" em TODO pacote e
  # reprova o check inteiro. "Presente" nao e a pergunta certa; a versao e.
  #
  # `go run pkg@versao` fixa a versao e compila com a toolchain local, que e o
  # que resolve. A primeira execucao demora; depois fica em cache.
  #
  # A versao tem de ser a mesma de .github/workflows/ci.yml.
  go run honnef.co/go/tools/cmd/staticcheck@2026.2.2 ./...
}
Step 'go build (windows)'  { go build ./... }
Step 'go build (linux)'    { $env:GOOS='linux'; $env:CGO_ENABLED='0'; go build ./...; Remove-Item Env:GOOS; Remove-Item Env:CGO_ENABLED }
Step 'go test'             { go test ./... }
if ($Race) { Step 'go test -race' { go test -race ./... } }

Write-Host 'tudo verde' -ForegroundColor Green
