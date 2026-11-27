# Arquitetura

Ditado por voz offline para Windows 10/11. O usuário segura um atalho global,
fala, solta; o áudio é transcrito localmente pelo whisper.cpp e o texto é colado
na janela que estava em foco. Nenhum byte de áudio sai da máquina.

- **Decisões e trade-offs:** [`DECISOES.md`](DECISOES.md)
- **Configuração:** [`CONFIG.md`](CONFIG.md) · **Banco:** [`DATABASE.md`](DATABASE.md)
- **Testes:** [`TESTES.md`](TESTES.md) · **Release:** [`RELEASE.md`](RELEASE.md)
- **Benchmark:** [`BENCHMARK.md`](BENCHMARK.md) · **Riscos:** [`RISCOS.md`](RISCOS.md)

---

## 1. Visão geral

Três camadas, com dependências apontando **sempre para dentro**:

| Camada | Pacotes | Conhece | Não conhece |
|---|---|---|---|
| **Domínio** | `internal/domain`, `internal/dsp` | só a biblioteca padrão | Windows, Whisper, SQLite, Wails |
| **Aplicação** | `internal/app`, `internal/config`, `internal/events` | domínio + `internal/ports` | nenhum adaptador concreto |
| **Adaptadores** | `internal/adapters/**`, `internal/platform/**` | domínio + ports | outros adaptadores |

A montagem fica em `internal/bootstrap` — o único pacote que conhece todos os
adaptadores ao mesmo tempo — e é chamada pelos `cmd/`.

Duas regras que o CI verifica de graça:

1. **Nenhum `syscall`/`golang.org/x/sys/windows` fora de um arquivo `*_windows.go`.**
   O job `linux` compila o pacote inteiro em Linux; importar Win32 no lugar errado
   quebra ali.
2. **`go build ./...` e `go test ./...` passam em Linux.** Todo adaptador de
   plataforma tem um par `_windows.go` / `_other.go`, e o `_other.go` devolve
   `domain.ErrUnsupportedPlatform`. Isso não é concessão ao CI: é a prova de que
   as interfaces estão no lugar certo.

### Componentes

```mermaid
flowchart TB
    subgraph UI["UI (Wails · HTML/CSS/JS)"]
        W1["Janela principal<br/>histórico · config · dicionário"]
        W2["Pop-up do atalho<br/>WS_EX_NOACTIVATE · sempre no topo"]
    end

    subgraph APP["Aplicação"]
        SVC["app.Service<br/>implementa uibridge.API"]
        ORQ["app.Orchestrator<br/>máquina de estados + pipeline"]
        BUS["events.Bus<br/>EventSink com backpressure"]
        CFG["config.Store<br/>JSON + env + validação"]
    end

    subgraph PORTS["ports (interfaces)"]
        P1[AudioCapture]
        P2[Transcriber / EngineSupervisor]
        P3[HotkeyListener]
        P4[TextInjector / Clipboard]
        P5[HistoryRepository / DictionaryRepository]
        P6[ModelManager]
        P7[VoiceActivityDetector / TextPostProcessor]
    end

    subgraph ADAPT["Adaptadores"]
        A1["audio/wasapi<br/>malgo · única parte com cgo"]
        A2["whisper<br/>cliente HTTP + supervisor do processo"]
        A3["hotkey/win32<br/>RegisterHotKey + GetAsyncKeyState"]
        A4["inject/win32<br/>clipboard + SendInput(Ctrl+V)"]
        A5["storage/sqlite<br/>SQL puro + migrations"]
        A6["models<br/>download + SHA-256"]
        A7["postproc/* · vad/*"]
    end

    subgraph EXT["Fora do processo"]
        E1["whisper-server.exe<br/>processo filho · HTTP 127.0.0.1"]
        E2["Microfone (WASAPI)"]
        E3["Janela em foco<br/>terminal · IDE · navegador"]
        E4["lunna.db · config.json · modelos"]
        E5["LLM local opcional<br/>127.0.0.1 · previsto"]
    end

    W1 -->|"chamadas de método"| SVC
    W2 -->|"eventos"| BUS
    BUS -->|"EventsEmit"| W1
    BUS -->|"EventsEmit"| W2
    SVC --> ORQ
    SVC --> CFG
    ORQ --> BUS
    ORQ --> CFG

    ORQ --> P1 & P2 & P3 & P4 & P5 & P6 & P7

    P1 --- A1
    P2 --- A2
    P3 --- A3
    P4 --- A4
    P5 --- A5
    P6 --- A6
    P7 --- A7

    A1 --> E2
    A2 --> E1
    A3 --> E3
    A4 --> E3
    A5 --> E4
    A6 --> E4
    A7 --> E5
```

---

## 2. Fluxo de dados ponta a ponta

```mermaid
sequenceDiagram
    autonumber
    participant U as Usuário
    participant HK as hotkey/win32<br/>(thread travado)
    participant ORQ as Orchestrator<br/>(goroutine única)
    participant REC as goroutine de gravação
    participant CAP as audio/wasapi
    participant CYC as goroutine do ciclo
    participant WH as whisper-server
    participant INJ as inject/win32
    participant DB as SQLite
    participant UI as UI (pop-up)

    U->>HK: segura Ctrl+Alt+Space
    HK->>ORQ: HotkeyEvent{dictate, pressed}
    ORQ->>UI: state.changed → recording
    ORQ->>CAP: Start(ctx, 16 kHz mono, frames de 20 ms)
    ORQ->>REC: sobe goroutine
    loop a cada 20 ms
        CAP-->>REC: Frame{Samples, Seq}
        REC->>REC: ring buffer (teto: maxSegmentSeconds)
    end
    loop a cada ~33 ms (30 fps)
        REC->>UI: audio.levels{rms, peak, bands[24]}
    end
    U->>HK: solta a tecla
    Note over HK: RegisterHotKey não avisa o "soltar";<br/>GetAsyncKeyState a cada 15 ms detecta
    HK->>ORQ: HotkeyEvent{dictate, released}
    ORQ->>REC: stop
    REC->>CAP: Stop() e drena o canal
    REC-->>ORQ: Segment{Samples, Truncated}
    ORQ->>UI: state.changed → transcribing

    alt duração < minSegmentMs
        ORQ->>UI: session.error{audio_too_short}
        ORQ->>UI: state.changed → idle
    else
        ORQ->>CYC: sobe goroutine (ctx cancelável)
        CYC->>DB: DictionaryRepository.PromptFor(budget)
        CYC->>WH: POST /inference (WAV + language=pt + prompt)
        WH-->>CYC: {text, segments, no_speech_prob}
        CYC->>INJ: FocusInfo() → executável em foco
        Note over CYC: executável na lista promptModeApps<br/>⇒ modo prompt
        CYC->>CYC: pós-processamento em cadeia<br/>(dicionário → modo prompt → LLM local)
        CYC->>UI: transcript.final{text}
        CYC->>INJ: Inject(text)
        INJ->>INJ: Snapshot → SetText → SendInput(Ctrl+V)
        INJ->>INJ: espera restoreDelayMs → Restore
        CYC->>DB: HistoryRepository.Append
        CYC->>UI: metrics.cycle{e2eMs, rtf}
        CYC-->>ORQ: cycleResult
        ORQ->>UI: state.changed → injecting → idle
    end
```

### Formato do áudio

O pipeline tem **um único formato canônico**: `float32` mono a 16 kHz
(`domain.CanonicalFormat()`), porque é o que o whisper.cpp exige. A conversão
(downmix de canais e reamostragem de 44,1/48 kHz) é responsabilidade do
adaptador de captura, feita dentro do callback do driver. Nenhuma camada acima
precisa saber que o microfone entrega 48 kHz estéreo.

A conversão para WAV PCM 16 bits acontece só na borda HTTP
(`whisper.EncodeWAV`), porque o `whisper-server` aceita arquivo, não PCM cru.

---

## 3. Máquina de estados da sessão

Seis estados, tabela de transições única e explícita em
`internal/domain/state.go`. **Qualquer par (estado, gatilho) ausente da tabela é
erro** (`ErrInvalidTransition`), nunca um no-op silencioso — é assim que um bug
de orquestração aparece em vez de se esconder.

```mermaid
stateDiagram-v2
    [*] --> idle

    idle --> recording: pressed
    idle --> idle: reset

    recording --> transcribing: released
    recording --> awaiting: limit<br/>(só no modo alternado)
    awaiting --> transcribing: released<br/>(atalho de ditado)
    awaiting --> idle: canceled<br/>(atalho de cancelar)
    awaiting --> error: failed
    recording --> idle: canceled<br/>(Esc ou áudio curto)
    recording --> error: failed<br/>(microfone caiu)

    transcribing --> injecting: transcribed
    transcribing --> idle: canceled
    transcribing --> error: failed<br/>(motor caiu, timeout)

    injecting --> idle: injected
    injecting --> idle: canceled
    injecting --> error: failed<br/>(clipboard travado, sem foco)

    error --> idle: reset
    error --> recording: pressed<br/>(falar de novo limpa o erro)
```

| Estado | Significado | O que a UI mostra |
|---|---|---|
| `idle` | atalho armado, nada acontecendo | pop-up oculto |
| `recording` | atalho pressionado, capturando | onda de frequência + cronômetro |
| `transcribing` | áudio fechado, whisper trabalhando | indicador pulsando |
| `injecting` | clipboard + Ctrl+V + restauração | indicador verde |
| `error` | último ciclo falhou | mensagem em pt-BR + ícone pelo `code` |

Decisões embutidas:

- **`pressed` em `error` vai para `recording`.** Exigir um "OK" para voltar a
  ditar depois de uma falha transiente seria atrito puro.
- **`pressed` durante `Busy()` é ignorado**, não enfileirado: enfileirar geraria
  ditados fora de ordem colados em janelas diferentes.
- **`injecting` existe mesmo durando poucos ms.** O estado é publicado para que
  o pop-up possa piscar; sem ele o usuário não teria pista de que a colagem
  aconteceu quando o app de destino não dá retorno visual.
- **Não existe estado para "motor indisponível".** Isso é saúde do processo
  filho (`engine.status`), não fase do ciclo; misturar as duas coisas obrigaria
  a duplicar cada estado.

---

## 4. Contrato de eventos backend ⇄ UI

Fonte da verdade: [`internal/uibridge/contract.go`](../internal/uibridge/contract.go).
`ProtocolVersion` é checada no `Handshake()` antes de a UI assinar qualquer
evento; divergência mostra erro em vez de quebrar em silêncio.

### Backend → UI (eventos)

Cada evento é emitido pelo **nome** (coluna *Evento*) com o payload abaixo como
dado — é assim que o frontend assina (`on('state.changed', p => …)`), sem
envelope ao redor; os DTOs em `internal/uibridge/contract.go` são structs
planos. Internamente o barramento (`internal/events`, `ports.Event`) carimba
cada evento com `seq`/`ts` para a política de descarte e o diagnóstico, mas
esses campos ficam na camada de drenagem, não no payload que a UI recebe.

| Evento | Classe | Taxa | Payload |
|---|---|---|---|
| `state.changed` | **confiável** | por transição | `{from, to, cycleId, mode}` |
| `audio.levels` | **descartável** | ~30/s durante `recording` | `{rms, peak, bands[24], clipping, elapsedMs}` |
| `transcript.partial` | descartável | — (reservado) | `{text, partial:true, cycleId}` |
| `transcript.final` | **confiável** | 1 por ciclo | `{text, language, cycleId, historyId}` |
| `session.error` | **confiável** | em falha | `{code, message, detail, cycleId, recoverable}` |
| `engine.status` | **confiável** | em mudança | `{running, modelId, endpoint, restarts, lastError}` |
| `model.progress` | descartável | ~4/s em download | `{modelId, bytesDone, bytesTotal, verifying, done, error}` |
| `config.changed` | **confiável** | ao salvar | `{}` |
| `metrics.cycle` | **confiável** | 1 por ciclo | `{audioMs, transcribeMs, injectMs, endToEndMs, rtf, modelId, droppedFrames}` |

**Política de backpressure** (`internal/events/bus.go`), com testes em
`bus_test.go`:

1. cabe na fila (256 eventos) → enfileira;
2. cheia e o evento é **descartável** → descarta o **novo** e incrementa
   `Dropped()`;
3. cheia e o evento é **confiável** → expulsa o descartável **mais antigo** para
   abrir espaço;
4. não há descartável para expulsar → perde o confiável mais antigo e incrementa
   `CriticalLoss()`, que aparece no diagnóstico. Em operação normal fica em zero;
   se subir, a UI está travada.

`Publish` **nunca bloqueia e nunca retorna erro**. A alternativa (canal
bloqueante) colocaria uma UI congelada no caminho do thread de áudio.

### Por que ~30 fps e não um evento por frame

A captura entrega 50 frames/s (20 ms). Publicar todos custaria 66% mais
travessias da ponte JS sem ganho visual: nenhum monitor mostra 50 quadros de
onda úteis por segundo. O orquestrador agrega em um ticker de `1s/fps`
(`config.Derive().LevelInterval`), o que também **desacopla a taxa da UI do
tamanho do frame de áudio** — mudar `frameMs` não muda a animação.

Orçamento: 24 bandas `float32` + 3 escalares ≈ 120 B/quadro × 30/s ≈ **3,6 KB/s**.
Se virar gargalo, o plano B é empacotar as bandas como `uint8` em base64
(≈ 30 B/quadro).

### UI → backend (chamadas de método)

A interface `uibridge.API` é exatamente o conjunto de bindings do Wails.
Contrato: **todo método retorna em milissegundos**. Operações longas
(`DownloadModel`, `SelectModel`) retornam imediatamente e reportam por evento.

| Grupo | Métodos |
|---|---|
| Sessão | `StartDictation`, `StopDictation`, `CancelDictation`, `SetMode` |
| Configuração | `GetConfig`, `SetConfig`, `ListDevices`, `TestHotkey` |
| Modelos | `ListModels`, `DownloadModel`, `SelectModel`, `RemoveModel` |
| Histórico | `ListHistory`, `DeleteHistory`, `PasteAgain` |
| Dicionário | `ListTerms`, `UpsertTerm`, `DeleteTerm` |
| Suporte | `Handshake`, `Diagnostics` |

---

## 5. Concorrência: ciclo de vida, cancelamento e backpressure

**Invariante central:** `Orchestrator.Run` é a **única** goroutine que lê e
escreve o estado da sessão. Todo o resto fala com ela por canais. Isso elimina
lock no caminho quente e torna a máquina de estados testável passo a passo.

```mermaid
flowchart LR
    subgraph T1["thread travado (LockOSThread)"]
        HK["hotkey/win32<br/>PeekMessage + GetAsyncKeyState"]
    end
    subgraph T2["goroutine única"]
        RUN["Orchestrator.Run<br/>select sobre 5 canais"]
    end
    subgraph T3["goroutine por gravação"]
        REC["recordLoop<br/>ring buffer + ticker de níveis"]
    end
    subgraph T4["goroutine por ciclo"]
        CYC["runCycle<br/>transcrever → colar → persistir"]
    end
    subgraph T5["thread do driver de áudio"]
        CB["callback WASAPI<br/>nunca bloqueia"]
    end

    HK -->|"Events() cap 8<br/>descarta se cheio"| RUN
    RUN -->|"stop (close)"| REC
    REC -->|"recDone cap 1"| RUN
    RUN -->|"ctx cancelável"| CYC
    CYC -->|"cycleDone cap 1"| RUN
    CB -->|"frames cap 4<br/>descarta o mais antigo"| REC
    REC -->|"Publish (não bloqueia)"| BUS[events.Bus]
    CYC -->|"Publish"| BUS
    RUN -->|"Publish"| BUS
    UIAPI["app.Service (UI)"] -->|"commands cap 1<br/>por prioridade"| RUN
```

### Pontos de backpressure, e a escolha em cada um

| Fronteira | Capacidade | Sob pressão | Por quê |
|---|---|---|---|
| driver → `recordLoop` | 4 frames | descarta o **mais antigo**, conta o gap por `Seq` | o callback do driver não pode bloquear: travar ali causa estalo no áudio do sistema inteiro |
| `recordLoop` → segmento | `maxSegmentSeconds` (padrão 120 s ≈ 15 MB) | descarta o **início** e marca `Truncated` | quem fala além do limite quer o fim, não o começo; parar de gravar perderia o que acabou de dizer |
| hotkey → `Run` | 8 eventos | descarta | perder um *press* é melhor que travar o bombeamento de mensagens do Windows |
| UI/atalho → `Run` (comandos) | 1, com prioridade | `cancel` > `release` > `press` | um segundo `press` é redundante; um `cancel` tem de passar mesmo com a fila cheia |
| backend → UI | 256 eventos | ver política acima | níveis são descartáveis, estado não |
| transcrição | 1 por vez | `ErrEngineBusy` imediato | enfileirar só esconderia latência do usuário |

### Cancelamento

- `Run(ctx)` cria sub-contextos para a gravação e para o ciclo. Encerrar o `ctx`
  do processo cancela a requisição HTTP em voo, fecha o microfone e encerra as
  goroutines; nenhuma vaza.
- `Cancel()` em `recording` descarta o áudio sem chamar o motor. Em
  `transcribing` cancela o HTTP. Em `injecting` só interrompe a **restauração**
  do clipboard — a colagem já aconteceu e não há como desfazê-la.
- A gravação tem **dreno com teto de 2 s**: se o adaptador de captura não fechar
  o canal após `Stop()`, a goroutine encerra por timeout em vez de ficar presa.
- A gravação do histórico usa `context.WithoutCancel`: o texto já foi colado, e
  perder o registro por causa de um `Ctrl+C` seria perda de dado sem ganho.

### Erros

- **Sem `panic`** fora da inicialização do programa. Toda função que bloqueia
  recebe `context.Context` como primeiro parâmetro e devolve `error`.
- Adaptadores embrulham a causa concreta sobre um erro sentinela de
  `internal/domain/errors.go` com `domain.Wrap(op, hint, err)`. `hint` é texto
  curto em pt-BR, seguro para exibir.
- `app.classify` é o **único** lugar que transforma erro em texto de UI: devolve
  `(code estável, mensagem em pt-BR, recuperável)`. O frontend escolhe ícone
  pelo `code` e nunca escreve mensagem de erro própria.
- Três falhas que **não** invalidam o ditado, por decisão explícita:
  dicionário indisponível (transcreve sem `initial_prompt`), pós-processador com
  erro (usa o texto da etapa anterior) e gravação do histórico (o texto já está
  na tela). Todas vão para o log; nenhuma para o estado `error`.

---

## 6. Interfaces principais

Assinaturas completas e comentários de contrato em
[`internal/ports/`](../internal/ports/). Resumo do que cada uma esconde:

| Interface | Esconde | Erros esperados |
|---|---|---|
| `AudioCapture` | WASAPI/miniaudio, reamostragem, thread do driver | `ErrDeviceNotFound`, `ErrDeviceUnavailable`, `ErrCaptureOverrun` |
| `DeviceEnumerator` | enumeração COM de endpoints | idem |
| `Transcriber` | HTTP, multipart, WAV, formato de resposta | `ErrEngineUnavailable`, `ErrEngineBusy`, `ErrAudioTooShort`, `context.DeadlineExceeded` |
| `EngineSupervisor` | `exec.Cmd`, Job Object, porta efêmera, watchdog | `ErrEngineUnavailable`, `ErrModelMissing` |
| `HotkeyListener` | `RegisterHotKey`, fila de mensagens, polling do release | `ErrHotkeyConflict`, `ErrInvalidConfig` |
| `TextInjector` / `Clipboard` | `SendInput`, formatos do clipboard, UIPI | `ErrNoFocusTarget`, `ErrClipboardLocked` |
| `HistoryRepository` / `DictionaryRepository` | SQL, migrations, serialização | `ErrNotFound`, `ErrInvalidConfig` |
| `ModelManager` | HTTP com Range, SHA-256, `.part`, catálogo | `ErrModelUnknown`, `ErrChecksumMismatch`, `ErrDownloadForbidden` |
| `VoiceActivityDetector` / `TextPostProcessor` | VAD e LLM local | nunca fatais: devolvem a entrada inalterada |
| `EventSink` | a ponte do Wails | nenhum: `Publish` não retorna erro |
| `Clock` | `time.Now` | — (existe para congelar o tempo nos testes) |

Dois contratos que valem destacar porque são contraintuitivos:

- **`TextPostProcessor.Process` devolve `(Transcript, error)` juntos.** Em erro,
  devolve a **entrada** inalterada. O pós-processamento nunca pode piorar o
  resultado; o orquestrador segue com o que tem.
- **`ModelManager.Ensure` recusa modelo sem SHA-256 no catálogo**
  (`ErrModelUnknown`). Baixar 500 MB sem poder verificar é pior que falhar.

---

## 7. Diferenciais previstos (não implementados)

Os quatro estão **cablados na arquitetura** — interface, configuração e ponto de
chamada existem; só o corpo falta.

| Diferencial | Onde entra | Já existe |
|---|---|---|
| **Dicionário técnico** | `initial_prompt` do Whisper (`DictionaryRepository.PromptFor`) **e** substituição textual (`postproc/dictionary`) | tabela, repositórios (SQLite e memória), orçamento de caracteres determinístico, compilação de regex por tamanho decrescente, testes |
| **Filtro de silêncio (VAD)** | `ports.VoiceActivityDetector`, aplicado no `recordLoop` e em `TrimSilence` | detector por energia com histerese + testes; desligado por padrão |
| **Modo prompt** | `domain.ModePrompt`, ligado automaticamente pelo executável em foco (`output.promptModeApps`) | detecção pelo `FocusTarget`, persistência do modo no histórico, teste de integração |
| **Pós-processamento por LLM local** | `postproc/llm`, cadeia após o dicionário | validação que **recusa endpoint não-loopback**, timeout curto, `SystemPrompt`, guarda-corpo `AcceptableRewrite` contra alucinação |

O dicionário ser aplicado **duas vezes** é deliberado: o `initial_prompt` enviesa
a decodificação e acerta o termo na origem (melhor resultado, mas probabilístico
e limitado a ~224 tokens); a substituição textual é determinística e ilimitada,
mas só conserta o que já saiu errado. Guardar `text_raw` no banco permite medir
a contribuição de cada um sem regravar áudio — ver [`BENCHMARK.md`](BENCHMARK.md).

---

## 8. Estrutura do repositório

```
cmd/
  lunna-speak/      entrypoint; headless por padrão, UI com -tags wails
  lunnactl/         CLI: doctor, config, migrate, model, bench
internal/
  domain/           tipos e regras; só a stdlib
  ports/            interfaces (um arquivo por grupo)
  app/              orquestrador, pipeline, Service (uibridge.API)
  config/           esquema, padrões, validação, store atômico
  dsp/              RMS, pico, FFT, bandas logarítmicas
  events/           EventSink com backpressure
  uibridge/         contrato de eventos e DTOs
  observability/    slog + percentis de latência
  bootstrap/        montagem do grafo de dependências
  adapters/
    audio/wasapi/   malgo (-tags malgo) + conversões puras
    audio/fake/     captura sintética (testes e bench)
    whisper/        cliente HTTP, WAV, supervisor do processo filho
    hotkey/win32/   RegisterHotKey + parser de combo (testável em qualquer SO)
    hotkey/fake/
    inject/win32/   clipboard + SendInput
    inject/fake/
    storage/sqlite/ SQL puro + migrations embutidas
    storage/memory/ repositórios em memória (testes e modo efêmero)
    models/         catálogo, download, SHA-256
    postproc/       dictionary, llm
    vad/energy/
  platform/sqlitedriver/  único lugar que conhece o driver concreto
frontend/
  shared/           bridge.js (espelha uibridge), tokens de CSS
  main/             janela principal
  overlay/          pop-up do atalho
docs/               esta documentação
scripts/            PowerShell: build, package, fetch, check
installer/inno/     script do Inno Setup
```
