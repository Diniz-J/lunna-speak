# lunna-speak

Ditado por voz offline em português do Brasil para Windows 10/11: você segura um
atalho global, fala, solta — e o texto é colado onde o cursor estiver. Terminal,
IDE, navegador, qualquer app. **Nenhum byte de áudio sai da máquina.**

> **Status:** **V1.0 funcional, validada com voz real** numa máquina Windows.
> Todos os adaptadores de plataforma estão implementados e o CI roda build, vet,
> lint e testes no Windows, no Linux, com cgo e num Chromium.
>
> **O ciclo completo roda numa máquina Windows de verdade**, com voz real:
> atalho → captura → VAD → `whisper-server` → pós-processamento → colagem. O
> motor sobe, carrega o `ggml-small` e transcreve.
>
> **Limitação conhecida:** o `ggml-large-v3-turbo` não entrega bom funcionamento
> — pelo menos não na máquina onde foi validado. O caminho testado e recomendado
> é o `ggml-small`. Veja [o que já funciona](#o-que-já-funciona) e
> [o que falta](#o-que-falta).

<p align="center">
  <img src="docs/telas/01-inicio.png" alt="Janela principal do lunna-speak" width="820">
</p>

<p align="center">
  <img src="docs/telas/09-popup-ouvindo.png" alt="Pop-up do atalho enquanto grava" width="440">
</p>

<p align="center">
  <em>O pop-up aparece por cima de qualquer janela <strong>sem roubar o foco</strong> — é o que
  permite ao <code>Ctrl+V</code> entregar o texto no app certo. Ver
  <a href="docs/RISCOS.md">R-01</a>.</em>
</p>

As imagens acima saem do app de verdade, pelo mesmo backend falso que os testes
de interface usam (`node scripts/screenshot-ui.mjs`). As outras telas estão em
[`docs/telas/`](docs/telas).

## Como funciona

1. **Atalho** — `Ctrl+Alt+Space` (configurável) inicia a gravação enquanto você
   o mantém pressionado.
2. **Fala** — o áudio vai para o whisper.cpp rodando como processo filho em
   `127.0.0.1`. Não há nuvem, nem telemetria, nem chamada de rede fora do
   download inicial do modelo.
3. **Texto** — ao soltar, o texto é colado na janela em foco via clipboard +
   `Ctrl+V`, **com o conteúdo anterior do clipboard restaurado**.

## Stack

| Camada | Escolha | Decisão |
|---|---|---|
| Linguagem | Go | — |
| UI | Wails v2 + janela Win32 própria para o pop-up | [ADR-001](docs/DECISOES.md#adr-001--wails-para-a-ui-e-janela-win32-própria-para-o-pop-up) |
| Transcrição | `whisper-server` como processo filho, via HTTP local | [ADR-002](docs/DECISOES.md#adr-002--whisper-server-como-processo-filho-via-http-em-vez-de-cgo) |
| Áudio | malgo/miniaudio — o único cgo do projeto | [ADR-003](docs/DECISOES.md#adr-003--malgo-para-captura-de-áudio-o-único-cgo-do-projeto) |
| Entrega do texto | clipboard + `SendInput(Ctrl+V)` + restauração | [ADR-004](docs/DECISOES.md#adr-004--clipboard--ctrlv-em-vez-de-digitar-tecla-a-tecla) |
| Persistência | SQLite sem cgo, SQL puro, migrations versionadas | [ADR-005](docs/DECISOES.md#adr-005--sqlite-sem-cgo-sql-puro-e-migrations-versionadas) |
| Atalho global | `RegisterHotKey` + `GetAsyncKeyState` para o release | [ADR-008](docs/DECISOES.md#adr-008--push-to-talk-por-polling-e-não-por-hook-de-teclado) |
| Interface | HTML/CSS/JS puros, tokens CSS próprios, sem build step | [ADR-010](docs/DECISOES.md#adr-010--identidade-visual-própria-em-tokens-css-sem-framework-nem-fonte-embutida) |

Dependências do módulo: `golang.org/x/sys` e `modernc.org/sqlite`. Nada mais.

## Documentação

Comece por [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) (camadas, diagramas,
máquina de estados, contrato de eventos, concorrência) e
[`docs/DECISOES.md`](docs/DECISOES.md) (10 ADRs com alternativas e trade-offs).
O índice completo está em [`docs/README.md`](docs/README.md).

## Compilar

```bash
go build ./...
```

```bash
go test ./...
```

Os dois passam **em Linux e em Windows**: todo código de plataforma fica atrás
de build tags, com stubs que devolvem `ErrUnsupportedPlatform`
([ADR-009](docs/DECISOES.md#adr-009--build-tags-em-vez-de-mocks-para-o-código-de-plataforma)).
Isso é o que mantém as interfaces honestas — e o que permite testar o ciclo
completo de ditado com fakes, sem Windows.

No Windows, para rodar tudo o que o CI roda:

```powershell
.\scripts\check.ps1 -Race
```

Alvos de build:

```bash
go build ./cmd/lunna-speak              # núcleo headless, sem cgo
```

```bash
go build -tags desktop,production,wails ./cmd/lunna-speak  # app com janela (exige WebView2)
```

As três tags andam juntas: sem `desktop,production` o executável compila, mas só
mostra uma caixa de erro
([ADR-013](docs/DECISOES.md#adr-013--app-com-janela-por-go-build-e-a-raiz-dos-assets-montada-em-frontend)).

```bash
go build -tags malgo ./...              # inclui a captura real (exige compilador C)
```

### Sempre o pacote, nunca o arquivo

```bash
go run ./cmd/lunna-speak      # certo
```

```bash
go run ./cmd/lunna-speak/main.go   # ERRADO: undefined: runApp
```

O `main.go` chama `runApp`, que vem de `headless.go` **ou** de `main_wails.go`,
cada um atrás de uma build tag. Nomear um arquivo tira os outros do build, e o
erro que sai (`undefined: runApp`, ou `function main is undeclared`) não diz
isso. O mesmo vale para `go run ./...`, que recusa por haver vários `main`.

### O motor (`whisper-server`)

```powershell
.\scripts\fetch-whisper-server.ps1
```

Baixa a versão fixada, confere o SHA-256 e deixa o binário em `engine\`. O app
procura ali — ao lado do executável e, se não achar, no diretório corrente
([ADR-011](docs/DECISOES.md#adr-011--o-motor-fixo-na-v192-achatado-em-engine-ao-lado-do-executável)).
Em outro lugar, aponte `LUNNA_WHISPER_BINARY_PATH`.

### A captura real de áudio

`-tags malgo` precisa de um **compilador C** no PATH (MinGW-w64 serve). Sem
ele, o Go desliga o cgo em silêncio e o `malgo` compila vazio — o erro que
aparece é uma lista de símbolos inexistentes, que não menciona cgo:

```
undefined: malgo.AllocatedContext
undefined: malgo.InitContext
```

Confira com `go env CGO_ENABLED`: `0` é a causa. Sem as tags, o build e os
testes passam usando o stub de plataforma, que é o que o CI faz em Linux.

## Diagnóstico

Rodando do repositório (sem instalar):

```powershell
go run .\cmd\lunnactl doctor
```

```powershell
go run .\cmd\lunnactl config
```

```powershell
go run .\cmd\lunnactl model list
```

Instalado, ou depois de `go install ./cmd/lunnactl`, o comando é só
`lunnactl doctor`.

O `doctor` **sobe o `whisper-server` de verdade**, espera o `/health` e
derruba: é a única resposta honesta para "funciona nesta máquina?".

## O que já funciona

**Núcleo**, testado em qualquer plataforma:

- máquina de estados da sessão, com tabela de transições explícita;
- orquestração do ciclo completo (captura → transcrição → pós-processamento →
  colagem → persistência), com cancelamento e backpressure definidos, testada
  ponta a ponta com fakes;
- `EventSink` com política de descarte (níveis de áudio são descartáveis, estado
  não);
- DSP da onda de frequência: RMS, pico, clipping, FFT e 24 bandas logarítmicas;
- configuração: esquema, padrões, validação agregada, store atômico, overrides
  por `LUNNA_*`;
- SQLite: migrations transacionais e idempotentes, repositórios de histórico e
  dicionário com SQL parametrizado;
- dicionário de termos técnicos em duas camadas: viés na decodificação
  (`initial_prompt`) e substituição textual determinística depois.

**Adaptadores de plataforma**, todos implementados:

- atalho global push-to-talk (`RegisterHotKey` + `GetAsyncKeyState` para o
  release), com a fila de mensagens no thread que a criou;
- captura de áudio via malgo/miniaudio, negociando formato nativo do
  dispositivo e reamostrando para 16 kHz mono;
- colagem por clipboard + `SendInput(Ctrl+V)`, com restauração do conteúdo
  anterior e verificação do nível de integridade do processo em foco;
- supervisor do `whisper-server` como processo filho, com espera por saúde,
  reinício limitado e morte garantida do filho;
- cliente HTTP de transcrição, com o mapa de erros do motor traduzido;
- gerenciador de modelos: catálogo auditável, download retomável e verificação
  de SHA-256.

**Interface**, duas janelas:

- janela principal (Wails) com início, histórico, dicionário, modelos,
  configurações e diagnóstico;
- pop-up do atalho em janela Win32 própria, que aparece sobre qualquer
  aplicativo **sem roubar o foco** — medido, não suposto (R-01).

Fechar a janela principal só a esconde. O ícone na área de notificação a reabre
e é por onde se encerra o app ("Sair").

**CI**: seis jobs — build/vet/lint/testes no Windows, o mesmo no Linux com
`GOOS=windows`, áudio com cgo no backend nulo do miniaudio, a interface num
Chromium real, o build cruzado da janela, e `go mod tidy`.

## O que falta

| Item | Situação |
|---|---|
| Cruzar o hash do `ggml-large-v3-turbo` | está preenchido com o digest que o Hugging Face publica, mas ninguém baixou o arquivo para conferir por um segundo caminho — ver `catalog.go` |
| Filtro de alucinação | **implementado** (`post.dropHallucinations`, ligado por padrão): descarta frases com `no_speech_prob` acima do limiar — os créditos de legenda que o whisper inventa sobre silêncio |
| Detecção de silêncio (VAD) | implementada e desligada por padrão (`audio.vad.enabled`): no push-to-talk o ditado funciona sem ela, e um recorte mal calibrado custa a primeira sílaba |
| Limpeza por LLM local | contrato pronto, corpo pendente. Desligada por padrão |
| `lunnactl doctor`: teste de microfone | **implementado**: enumera pelo mesmo adaptador que o app usa, e diz se o `deviceId` configurado desapareceu. Num build sem `-tags malgo` responde `PENDENTE` dizendo que é o build, não o microfone |
| `lunnactl bench` | desenho registrado, não implementado |
| Validação em uso real | feita com voz real; falta ampliar cobertura (DPI misto, mais vozes) e o estágio 3 do R-01 |
| Modelo `ggml-large-v3-turbo` | não entrega bom funcionamento na máquina validada; o `ggml-small` é o caminho recomendado |
| Captura de áudio numa máquina de desenvolvimento | `-tags malgo` exige compilador C; sem ele o ditado por voz não roda, embora o resto do ciclo rode com `-fake-audio` |

## Privacidade

- O áudio **nunca** é enviado para a internet e, por padrão, **nunca** é gravado
  em disco (`history.storeAudio = false`).
- `whisper.host` e `postprocess.llm.endpoint` só aceitam loopback — a validação
  **recusa** endereço remoto, não apenas avisa.
- O texto ditado não é registrado em log no nível `info`.
- As únicas requisições de rede são o download de modelo (verificado por
  SHA-256) e a checagem opcional de atualização, desligada por padrão.

### Dados que ficam na máquina

Não há conta, login, nuvem nem telemetria: tudo o que o app guarda fica num
banco **SQLite local**, só seu.

- **Histórico de transcrições** (`history.enabled`, ligado por padrão): guarda o
  texto ditado (`history.storeRawText = true`), **nunca o áudio**
  (`history.storeAudio = false`).
- **Retenção**: por padrão o histórico é expurgado após **90 dias**
  (`history.retentionDays`); `0` guarda para sempre.
- **Dicionário de termos** mora no mesmo banco local.
- Nada é transmitido, agregado ou compartilhado — apagar o banco apaga o
  histórico, e o controle é inteiramente seu.

## Licença

MIT. Veja [LICENSE](LICENSE).
