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
    cublas  NVIDIA (CUDA) - exige driver compativel

  Nao ha variante Vulkan: o whisper.cpp nao publica pacote Vulkan para
  Windows em release nenhuma (ver "POR QUE A VERSAO E FIXA" abaixo).

  O instalador embarca a variante cpu; a UI oferece baixar a de GPU depois
  (ver docs/RELEASE.md).

  POR QUE A VERSAO E FIXA, E POR QUE NAO BASTA SUBIR O NUMERO.

  Ate a v1.9.2, empurrar uma tag `v*` disparava o workflow `release.yml`, que
  compilava e anexava os pacotes Windows. Depois disso o projeto separou as
  duas coisas:

    - `make-release.yml` cria as releases `v*` e NAO anexa binario nenhum;
    - `release.yml` passou a construir "dev releases" em tags `b*`, e o
      proprio cabecalho dele diz: "Pushing a v* tag does not trigger this
      workflow".

  Por isso a v1.9.2 e a ULTIMA `vX.Y.Z` com binario de Windows, e as v1.9.3+
  tem release sem anexo. Subir o default para a "versao mais recente" produz
  um 404, nao uma atualizacao. Trocar para uma tag `b*` e possivel, mas e
  outra decisao (sao builds de desenvolvimento), e exige novo hash.

  INTEGRIDADE: o pacote e um EXECUTAVEL que acaba embarcado no instalador
  distribuido ao usuario final. Por isso o script so extrai um pacote cujo
  SHA-256 foi verificado - mesma postura que catalog.go adota para os modelos.
  O hash esperado e resolvido nesta ordem:
    1. parametro -Sha256;
    2. tabela KnownHashes abaixo (versionada no repo);
    3. nenhum: o script RECUSA a extracao, a menos que -AllowUnverified seja
       passado explicitamente (apenas uso local de desenvolvimento, NUNCA no
       pipeline de release).
.PARAMETER Variant
  cpu | cublas
.PARAMETER Version
  Tag da release do whisper.cpp. Apenas versoes com asset conhecido (ver
  $Assets) sao aceitas.
.PARAMETER Sha256
  SHA-256 esperado do .zip baixado. Tem prioridade sobre KnownHashes.
.PARAMETER AllowUnverified
  Extrai mesmo sem hash conhecido. Apenas desenvolvimento; nunca no release.
.PARAMETER KeepAll
  Extrai o pacote inteiro em vez de so o que o servidor precisa. Util para
  diagnostico (whisper-cli.exe, whisper-bench.exe); nao use no instalador.
#>
param(
  [ValidateSet('cpu','cublas')][string]$Variant = 'cpu',
  [string]$Version = 'v1.9.2',
  [string]$OutDir = 'engine',
  [string]$Sha256 = '',
  [switch]$AllowUnverified,
  [switch]$KeepAll,
  [switch]$Help
)

if ($Help) { Get-Help $PSCommandPath -Detailed; exit 0 }
$ErrorActionPreference = 'Stop'
Set-Location (Split-Path -Parent $PSScriptRoot)

# ASSET POR VARIANTE, POR VERSAO - e uma tabela, nao uma formula.
#
# Os nomes mudaram entre releases, e nao de forma derivavel: na v1.9.2 o
# pacote CUDA carrega a versao do toolkit no nome (sao duas, 12.4.0 e 11.8.0),
# e nas builds mais novas o esquema virou `whisper-bin-win-cuda-<toolkit>-x64`.
# Montar o nome por concatenacao e o que fazia a versao antiga deste script
# pedir `whisper-cublas-bin-x64.zip`, que nunca existiu.
#
# Uma versao fora desta tabela e recusada de proposito: significa que ninguem
# conferiu quais assets ela publica.
$Assets = @{
  'v1.9.2' = @{
    cpu    = 'whisper-bin-x64.zip'
    cublas = 'whisper-cublas-12.4.0-bin-x64.zip'
  }
}

# SHA-256 conhecidos dos pacotes, por "<Version>/<asset>".
#
# v1.9.2/whisper-bin-x64.zip tem UMA MEDICAO: o pacote foi baixado e hasheado
# durante a revisao desta mudanca. Diferente dos modelos em catalog.go, nao ha
# segunda fonte independente aqui - a API de releases do GitHub expoe um campo
# `digest` por asset, e conferir por ele fecharia o cruzamento. O hash cumpre
# o papel que precisa cumprir: um download futuro que divirja do revisado e
# recusado.
#
# O pacote cublas nao foi baixado (nenhuma maquina do projeto tem CUDA para
# exercita-lo), logo nao tem hash: pedir a variante cublas exige -Sha256.
$KnownHashes = @{
  'v1.9.2/whisper-bin-x64.zip' = '49dcc16de826f20bd53d44f947a1ae49dfa81f86cad67a64d80820cb192d674a'
}

if (-not $Assets.ContainsKey($Version)) {
  $conhecidas = ($Assets.Keys | Sort-Object) -join ', '
  throw "Versao $Version nao esta na tabela de assets. Conhecidas: $conhecidas. Veja 'POR QUE A VERSAO E FIXA' em -Help antes de adicionar outra."
}
$asset = [string]$Assets[$Version][$Variant]
if (-not $asset) {
  throw "A versao $Version nao publica pacote para a variante '$Variant'."
}

$url = "https://github.com/ggml-org/whisper.cpp/releases/download/$Version/$asset"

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

# O LAYOUT TEM DE SER ACHATADO, e isso nao e cosmetico.
#
# O zip e um `Compress-Archive` do diretorio de build, entao tudo vem dentro
# de uma pasta `Release\`. E os binarios sao compilados com BUILD_SHARED_LIBS
# e GGML_BACKEND_DL: o ggml escolhe a variante de CPU em tempo de execucao
# enumerando `ggml-cpu-*.dll` NO DIRETORIO DO EXECUTAVEL (ggml-backend-reg.cpp,
# ggml_backend_load_best: as buscas sao o diretorio do executavel e o diretorio
# corrente). Deixar o exe em engine\ e as DLLs em engine\Release\ daria um
# processo que sobe e nao acha backend de CPU.
$temp = Join-Path $env:TEMP ("whisper-extract-" + [guid]::NewGuid().ToString('N'))
Expand-Archive -Path $zip -DestinationPath $temp -Force
Remove-Item $zip

$exe = Get-ChildItem -Path $temp -Recurse -Filter 'whisper-server.exe' | Select-Object -First 1
if (-not $exe) {
  Remove-Item $temp -Recurse -Force
  throw "whisper-server.exe nao encontrado no pacote"
}
$origem = $exe.Directory

# O NECESSARIO, e nada mais: o pacote da v1.9.2 traz 19,9 MiB em 37 arquivos,
# dos quais o servidor usa 9,8 MiB em 13. O resto e ferramenta de exemplo
# (whisper-talk-llama.exe, SDL2.dll, wchess, parakeet) e binario de teste, que
# iriam parar dentro do instalador entregue ao usuario final.
$manter = @('whisper-server.exe','whisper.dll','ggml.dll','ggml-base.dll')
$copiados = 0
Get-ChildItem -Path $origem.FullName -File | ForEach-Object {
  if ($KeepAll -or $manter -contains $_.Name -or $_.Name -like 'ggml-cpu-*.dll') {
    Copy-Item $_.FullName -Destination $OutDir -Force
    $copiados++
  }
}
Remove-Item $temp -Recurse -Force

# Sobra da versao antiga deste script, que extraia o zip inteiro e deixava tudo
# sob engine\Release\. Nao se apaga nada automaticamente -- o usuario pode ter
# apontado whisper.binaryPath para la --, mas ficar calado deixaria duas copias
# do motor em disco e nenhuma pista de qual esta em uso.
$velho = Join-Path $OutDir 'Release'
if (Test-Path $velho) {
  Write-Host "AVISO: $velho e do layout antigo (motor dentro de Release\). O app usa $OutDir\whisper-server.exe; pode apagar aquela pasta." -ForegroundColor Yellow
}

$destino = Join-Path (Get-Location).Path (Join-Path $OutDir 'whisper-server.exe')
if (-not (Test-Path $destino)) { throw "whisper-server.exe nao chegou a $OutDir" }
Write-Host "pronto: $destino ($copiados arquivos)" -ForegroundColor Green
Write-Host ""
Write-Host "O app encontra este binario sozinho quando ele fica em engine\ ao lado"
Write-Host "do executavel. Se o seu exe esta em outro lugar (go run, por exemplo):"
Write-Host "  `$env:LUNNA_WHISPER_BINARY_PATH = '$destino'" -ForegroundColor Cyan
