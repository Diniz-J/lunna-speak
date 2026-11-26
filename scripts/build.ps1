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
$sysoVersionado = $PSBoundParameters.ContainsKey('Version') -and $Version

$tags = @()
# `desktop` e `production` sao exigidas pelo Wails: sem elas o executavel
# compila e, ao abrir, so mostra uma caixa de erro.
if ($Wails) { $tags += 'desktop', 'production', 'wails' }
if ($Malgo) { $tags += 'malgo'; $env:CGO_ENABLED = '1' }
$tagArg = if ($tags.Count) { @('-tags', ($tags -join ',')) } else { @() }

$ldflags = "-s -w -X main.version=$Version -X main.commit=$commit"
New-Item -ItemType Directory -Force -Path 'dist' | Out-Null

Write-Host "versao=$Version commit=$commit tags=$($tags -join ',')" -ForegroundColor Cyan

# Recurso do Windows (icone, manifest e metadados) embutido no executavel.
#
# O .syso em cmd\lunna-speak esta COMMITADO, com a versao 0.0.0.0, para que um
# `go build` puro ja saia com icone e com o manifest de DPI (ADR-015). Ele so e
# regerado quando -Version veio explicito -- isto e, no caminho de release --,
# para gravar a versao de verdade nos metadados. Sem essa condicao, toda
# compilacao do dia a dia deixaria o arquivo modificado na arvore de trabalho.
if ($sysoVersionado) {
  # So a parte numerica: `git describe` devolve coisas como
  # "v0.2.1-3-gabc1234-dirty", e os campos do VERSIONINFO sao inteiros.
  $n = [regex]::Match($Version, '^v?(\d+)\.(\d+)\.(\d+)')
  if ($n.Success) {
    $quatro = "$($n.Groups[1].Value).$($n.Groups[2].Value).$($n.Groups[3].Value).0"

    # -propagate-ver-strings faz o caminho das strings para os NUMEROS do
    # FixedFileInfo, e nao o contrario. Entao a versao se escreve UMA vez, em
    # -file-version/-product-version, e os campos binarios saem dali. Usar os
    # -ver-major/-minor/-patch em vez disto deixaria o FixedFileInfo certo e o
    # StringFileInfo em 0.0.0.0 -- e e o StringFileInfo que a aba Detalhes do
    # Windows mostra. (A ferramenta avisa da divergencia; o aviso foi visto.)
    #
    # A versao longa do `git describe` nao entra aqui: ela ja vai por -ldflags
    # e aparece no `lunnactl --version` e na janela. Os campos do VERSIONINFO
    # so aceitam x.y.z.w.
    #
    # Argumentos em array, e nao continuacao por crase: um espaco depois da
    # crase quebra a linha em silencio, e isto so roda no release.
    $argsVi = @(
      'run', 'github.com/josephspurrier/goversioninfo/cmd/goversioninfo@v1.7.0',
      '-64', '-file-version', $quatro, '-product-version', $quatro,
      '-propagate-ver-strings',
      '-o', 'cmd\lunna-speak\resource_windows_amd64.syso',
      'assets\windows\versioninfo.json'
    )
    # Falhar aqui NAO derruba o build: sem rede o `go run` nao baixa a
    # ferramenta, e um executavel com metadados 0.0.0.0 e melhor que nenhum
    # executavel. O aviso diz o que ficou para tras.
    try {
      go @argsVi
      if ($LASTEXITCODE -ne 0) { throw "goversioninfo saiu com $LASTEXITCODE" }
      Write-Host "metadados do .exe gravados em $quatro" -ForegroundColor Cyan
    } catch {
      Write-Warning "nao foi possivel regerar o recurso do Windows ($_); seguindo com o .syso commitado (0.0.0.0)"
    }
  } else {
    Write-Warning "versao '$Version' nao tem forma X.Y.Z; mantendo os metadados do .syso commitado"
  }
}

# -H windowsgui evita o console preto no app; o lunnactl mantem console.
# $ErrorActionPreference nao para o script quando um executavel falha: sem esta
# checagem o release seguiria empacotando um binario velho ou ausente.
go build @tagArg -ldflags "$ldflags -H windowsgui" -o 'dist\lunna-speak.exe' ./cmd/lunna-speak
if ($LASTEXITCODE -ne 0) { throw "a compilacao do lunna-speak falhou ($LASTEXITCODE)" }
go build @tagArg -ldflags $ldflags -o 'dist\lunnactl.exe' ./cmd/lunnactl
if ($LASTEXITCODE -ne 0) { throw "a compilacao do lunnactl falhou ($LASTEXITCODE)" }

Write-Host 'binarios em dist\' -ForegroundColor Green
