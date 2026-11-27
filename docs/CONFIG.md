# Configuração

Fonte da verdade: [`internal/config/config.go`](../internal/config/config.go)
(esquema), [`defaults.go`](../internal/config/defaults.go) (padrões) e
[`validate.go`](../internal/config/validate.go) (regras).

- **Arquivo:** `%LOCALAPPDATA%\lunna-speak\config.json`
- **Precedência:** `variáveis de ambiente > arquivo > padrões`
- **Escrita:** atômica (`.tmp` + `os.Rename`); queda no meio nunca deixa JSON truncado
- **Ausente:** o app sobe com os padrões e grava o arquivo no primeiro `Save`
- **Corrompido:** o app sobe com os padrões, **não apaga o arquivo**, e a UI oferece restaurar

Inspecionar a configuração efetiva:

```powershell
lunnactl config
```

```powershell
lunnactl config -defaults
```

---

## Esquema

### `hotkeys`

| Chave | Tipo | Padrão | Observações |
|---|---|---|---|
| `mode` | string | `hold` | `hold`: grava enquanto o atalho está segurado. `toggle`: um toque começa e outro transcreve; ao atingir `audio.maxSegmentSeconds` a gravação para e o app pergunta se transcreve (atalho de ditado) ou descarta (cancelar). `toggle` exige `cancel` (ADR-020) |
| `dictate` | string | `ctrl+alt+space` | atalho de ditado. Sintaxe: modificadores + tecla, minúsculas, `+`. Modificadores: `ctrl`, `alt`, `shift`, `win`. Pelo menos um é obrigatório |
| `cancel` | string | `ctrl+alt+escape` | aborta o ciclo. Vazio desabilita |
| `togglePromptMode` | string | `""` | alterna prose/prompt. Vazio desabilita |
| `releasePollMs` | int | `15` | intervalo de `GetAsyncKeyState` para detectar o "soltar" (ADR-008). Faixa 5–100 |
| `minHoldMs` | int | `250` | descarta toque acidental no atalho: segurar menos que isso cancela em silêncio, sem chamar o motor. Mede o **tempo de tecla**, diferente de `audio.minSegmentMs`, que mede a fala. Faixa 0–5000, `0` desliga |

`ctrl+alt+space` foi escolhido por não colidir com atalhos comuns de IDE/terminal
e por não ser capturado pelo shell do Windows (ao contrário de `Win+H`).

### `audio`

| Chave | Tipo | Padrão | Observações |
|---|---|---|---|
| `deviceId` | string | `""` | vazio = dispositivo padrão do Windows |
| `sampleRate` | int | `16000` | **imposto**: o whisper.cpp exige. Está aqui para diagnóstico |
| `channels` | int | `1` | **imposto**: o pipeline é mono |
| `frameMs` | int | `20` | bloco entregue ao pipeline. Faixa 10–100 |
| `maxSegmentSeconds` | int | `120` | teto de memória (≈15 MB). No modo `hold`, ao estourar, o **início** é descartado e o segmento vem `Truncated`; no modo `toggle`, a gravação para (ver `hotkeys.mode`) |
| `minSegmentMs` | int | `300` | abaixo disso o ciclo é cancelado **sem chamar o motor** |
| `gain` | float | `1.0` | multiplica as amostras, com clamp em ±1. Faixa (0, 10] |
| `vad.enabled` | bool | `false` | recorta o silêncio das pontas antes de transcrever (com `vad.trimSilence`). Vale no próximo ditado. O log registra `recortado_ms`. Desligado porque um recorte mal calibrado custa a primeira sílaba |
| `vad.thresholdDb` | float | `-45` | nível abaixo do qual o frame conta como silêncio. Faixa −120–0 |
| `vad.trimSilence` | bool | `true` | recorta silêncio das pontas antes de transcrever |
| `vad.hangoverMs` | int | `300` | mantém "fala" ativa após a energia cair, para não cortar o fim das palavras |

### `model`

| Chave | Tipo | Padrão | Observações |
|---|---|---|---|
| `active` | string | `ggml-small` | ou `ggml-large-v3-turbo` |
| `dir` | string | `""` | vazio = `<dataDir>\models` |
| `allowDownload` | bool | `true` | `false` faz `Ensure` falhar com `ErrDownloadForbidden` **sem tocar a rede** (máquina corporativa) |
| `language` | string | `pt` | ISO-639-1. Fixar evita o custo e o erro da detecção automática em áudio curto |

### `whisper`

| Chave | Tipo | Padrão | Observações |
|---|---|---|---|
| `binaryPath` | string | `""` | vazio = `<instalação>\engine\whisper-server.exe` |
| `host` | string | `127.0.0.1` | **só loopback é aceito** na validação |
| `port` | int | `0` | `0` = porta efêmera reservada no boot (ADR-002) |
| `threads` | int | `0` | `0` **deixa o motor decidir**, que hoje é `min(4, NumCPU)` — o padrão do próprio `whisper-server`. Era documentado como `NumCPU/2` e nada calculava isso: uma máquina de 12 threads rodava com 4 (ver ADR-014). Um valor `> 0` vira `--threads` e **exige reiniciar o motor** |
| `audioContext` | int | `0` | tamanho do encoder, em posições de 20 ms. `0` = **calculado pela duração** do áudio, que é a maior alavanca de latência do projeto; `1500` restaura o contexto cheio (comportamento anterior). Faixa 0–1500. Ver ADR-014 |
| `gpu` | string | `auto` | `auto`, `off`, `cuda`. Seleciona a **variante do binário** |
| `temperature` | float | `0` | 0 = determinístico (recomendado para ditado). Faixa 0–1 |
| `beamSize` | int | `0` | `0` = greedy (menor latência); `5` melhora um pouco o WER a ~2× do custo |
| `startupTimeoutMs` | int | `20000` | espera do `/health`; `large-v3-turbo` em disco frio leva ~10 s |
| `requestTimeoutMs` | int | `120000` | teto de uma transcrição |
| `maxRestarts` | int | `3` | limite do watchdog antes de desistir e avisar |
| `initialPromptBudget` | int | `700` | caracteres do dicionário no `initial_prompt`; o whisper.cpp corta em ~224 tokens |
| `extraArgs` | []string | `[]` | argumentos extras passados ao `whisper-server` **depois** dos que o supervisor monta |

#### Sobre `extraArgs`

O supervisor passa apenas as flags estáveis há várias versões do `whisper.cpp`
(`--model`, `--host`, `--port`, `--threads`, `--language`, `--beam-size` e
`--no-gpu` quando `gpu` é `off`). O conjunto completo de flags do binário varia
entre releases, e **não foi verificado contra o binário distribuído** — por
isso existe esta saída: uma flag nova, renomeada ou específica de release entra
aqui, sem precisar de um build novo do Lunna.

```json
{ "whisper": { "extraArgs": ["--print-progress", "false"] } }
```

Um elemento por token: `["--threads", "4"]`, não `["--threads 4"]`. A validação
recusa argumento vazio ou só espaços, que é quase sempre erro de digitação.
Nada mais é validado: é uma escotilha deliberada, e um argumento inválido
aparece como falha de boot com a mensagem do próprio `whisper-server` no
diagnóstico. Ver [`RISCOS.md`, R-11](RISCOS.md#r-11--mudança-no-whisper-server-contrato-e-linha-de-comando).

### `output`

| Chave | Tipo | Padrão | Observações |
|---|---|---|---|
| `method` | string | `paste` | `paste` (clipboard + Ctrl+V) ou `type` (tecla a tecla). ADR-004 |
| `restoreClipboard` | bool | `true` | devolve o conteúdo anterior |
| `restoreDelayMs` | int | `150` | espera antes de restaurar; **≥ 50 exigido** quando `restoreClipboard` está ligado. Abaixo disso, apps lentos colam o conteúdo antigo |
| `typeIntervalMs` | int | `2` | pausa entre teclas no método `type`. Faixa 0–100 |
| `mode` | string | `prose` | `prose` ou `prompt` |
| `promptModeApps` | string[] | terminais + `code.exe` | liga o modo prompt pelo executável em foco (comparação sem distinção de caixa) |
| `trailingSpace` | bool | `true` | acrescenta um espaço ao fim, útil para ditar em sequência |

### `postprocess`

| Chave | Tipo | Padrão | Observações |
|---|---|---|---|
| `dictionaryEnabled` | bool | `true` | substituição textual das variantes |
| `dictionaryInPrompt` | bool | `true` | injeta os termos no `initial_prompt` |
| `dropHallucinations` | bool | `true` | descarta o que o modelo emitiu e ninguém falou, por **duas** regras: `no_speech_prob` acima do limiar (legendas fantasma sobre silêncio) e anotação de evento sonoro — `[MÚSICA DE FUNDO]`, `(risos)`, `♪♪` — reconhecida pela estrutura, não por lista de frases. Ver ADR-012 |
| `noSpeechThreshold` | float | `0.6` | limiar usado acima. Faixa 0–1 |
| `llm.enabled` | bool | `false` | limpeza por LLM local — previsto, não implementado |
| `llm.endpoint` | string | `http://127.0.0.1:11434/v1/chat/completions` | **só loopback**; endpoint remoto é **recusado** pela validação |
| `llm.model` | string | `qwen2.5:3b-instruct` | nome no servidor local |
| `llm.timeoutMs` | int | `1500` | curto de propósito: se o LLM demorar, usa-se o texto original. Faixa 100–30000 |
| `llm.maxChars` | int | `2000` | acima disso o texto passa inalterado |

### `history`

| Chave | Tipo | Padrão | Observações |
|---|---|---|---|
| `enabled` | bool | `true` | — |
| `retentionDays` | int | `90` | `0` = guardar para sempre. Aplicado na entrada do app e a cada 6 h (`internal/app/retention.go`) |
| `storeRawText` | bool | `true` | guarda a saída crua do whisper para medir o ganho do pós-processamento sem regravar áudio |
| `storeAudio` | bool | `false` | **nunca deve ser ligado por padrão**: áudio é dado sensível. Hoje o áudio nunca é gravado, ligado ou não — ver [Ajustes que ainda não têm efeito](#ajustes-que-ainda-não-têm-efeito) |

### `ui`

| Chave | Tipo | Padrão | Observações |
|---|---|---|---|
| `startMinimized` | bool | `false` | sobe só na bandeja |
| `theme` | string | `system` | `system`, `light`, `dark` |
| `overlay.position` | string | `bottom-center` | `bottom-center`, `top-center`, `near-cursor` |
| `overlay.opacity` | float | `0.95` | faixa 0.2–1 |
| `overlay.showWaveform` | bool | `true` | onda de frequência |
| `overlay.showText` | bool | `true` | texto transcrito no pop-up |
| `overlay.hideDelayMs` | int | `900` | quanto o pop-up fica visível após a colagem |
| `overlay.fps` | int | `30` | **também define a taxa de `audio.levels`**. Faixa 10–120 |

### `log` e `paths`

| Chave | Tipo | Padrão | Observações |
|---|---|---|---|
| `log.level` | string | `info` | `debug`, `info`, `warn`, `error` |
| `log.file` | string | `""` | vazio = `<dataDir>\logs\lunna-speak.log` |
| `log.maxSizeMb` | int | `10` | rotação simples (renomeia para `.1`). Faixa 1–1024 |
| `log.json` | bool | `false` | `slog.JSONHandler` |
| `paths.dataDir` | string | `""` | vazio = `%LOCALAPPDATA%\lunna-speak` |
| `paths.databaseUrl` | string | `""` | vazio = `<dataDir>\lunna.db` |

**Privacidade do log:** o texto ditado **não** é registrado em nível `info` —
apenas um prefixo truncado em `debug`. Log de ditado é dado sensível.

---

## Ajustes que ainda não têm efeito

Esta seção existe porque um ajuste que o usuário pode mudar e que não faz nada
é pior que um ajuste inexistente: ele promete um comportamento e entrega
silêncio.

A lista saiu de uma varredura de todos os campos do esquema contra o uso em
produção. Ela é mantida aqui **de propósito**, em vez de os campos serem
removidos: eles fazem parte do desenho e têm implementação prevista; o que
faltava era a honestidade sobre o estado.

| Campo | Situação |
|---|---|
| `history.storeAudio` | o áudio **nunca** é gravado em disco, ligado ou não. O efeito prático casa com o padrão (`false`), então ligá-lo não cria risco — apenas não faz nada |
| `paths.dataDir` | morto de verdade: o diretório de dados vem de `%LOCALAPPDATA%` ou da flag `-data-dir`, e o campo é escrito por `ApplyEnv` sem nunca ser lido — `LUNNA_PATHS_DATA_DIR` também não faz nada |
| `whisper.gpu`, parcialmente | só `off` vira flag (`--no-gpu`). `auto` e `cuda` produzem hoje a **mesma** linha de comando, porque a aceleração é decidida pelo pacote baixado; o valor existe para a UI saber qual pacote buscar, e esse fluxo de download sob demanda ainda não existe |

Não estão nesta lista, e foram verificados: todos os `*Ms`/`*Seconds` e
`ui.overlay.fps`, que são consumidos através de `Config.Derive()` — procurar
pelo nome do campo no código não os encontra, e foi assim que duas varreduras
anteriores os acusaram de mortos por engano.

**`paths.databaseUrl` estava nesta lista por engano**, pelo mesmo motivo: ele é
lido por `config.DatabasePath`, com três chamadores (`bootstrap`, `doctor`,
`migrate`). Terceira vez que procurar pelo nome do campo acusa um ajuste vivo —
o jeito que funciona é procurar o *helper* que resolve o valor.

Saíram desta lista: `whisper.binaryPath` (o padrão
`<instalação>\engine\whisper-server.exe` passou a ser derivado por
`config.EnginePath` — antes era só um comentário; ver ADR-011),
`hotkeys.minHoldMs`, `history.retentionDays`
(`internal/app/retention.go`),
`ui.theme` / `ui.overlay.showWaveform` / `ui.overlay.showText` (aplicados nas
duas janelas, e desde o ADR-016 o `ui.theme` manda também na **barra de título
nativa** — em Windows 11; ver R-18) e `post.dropHallucinations` / `post.noSpeechThreshold`
(`internal/adapters/postproc/hallucination`).

## Variáveis de ambiente

Prefixo `LUNNA_`, nomes **explicitamente** mapeados em `config.ApplyEnv`. Uma
variável fora da lista é ignorada, em vez de alterar algo inesperado. Valor
inválido também é ignorado (e, se o resultado ficar inválido, a validação
reporta o campo).

```
LUNNA_HOTKEYS_DICTATE        LUNNA_WHISPER_BINARY_PATH
LUNNA_HOTKEYS_CANCEL         LUNNA_WHISPER_PORT
LUNNA_AUDIO_DEVICE_ID        LUNNA_WHISPER_THREADS
LUNNA_MODEL_ACTIVE           LUNNA_WHISPER_GPU
LUNNA_MODEL_DIR              LUNNA_OUTPUT_METHOD
LUNNA_MODEL_LANGUAGE         LUNNA_OUTPUT_MODE
LUNNA_MODEL_ALLOW_DOWNLOAD   LUNNA_HISTORY_ENABLED
LUNNA_LOG_LEVEL              LUNNA_PATHS_DATA_DIR
LUNNA_LOG_JSON               LUNNA_PATHS_DATABASE_URL
```

## Validação

`Config.Validate()` devolve um `*config.ValidationError` que embrulha
`domain.ErrInvalidConfig` e **agrega todos os problemas de uma vez**, cada um
com o caminho do campo:

```
configuracao invalida: audio.sampleRate: o whisper.cpp exige 16000 Hz;
output.method: esperado um de paste, type; ui.overlay.fps: esperado 10..120
```

Três regras existem para sustentar promessas do produto, e por isso **recusam**
em vez de avisar:

1. `whisper.host` e `postprocess.llm.endpoint` só aceitam loopback — "100% local".
2. `audio.sampleRate` / `channels` só aceitam o formato canônico — o pipeline inteiro assume isso.
3. `output.restoreDelayMs ≥ 50` quando `restoreClipboard` está ligado — abaixo disso a restauração corre o `Ctrl+V`.

## Exemplo mínimo

Só o que difere dos padrões precisa estar no arquivo; chaves ausentes mantêm o
valor de fábrica, o que torna o arquivo compatível para frente.

```json
{
  "version": 1,
  "hotkeys": { "dictate": "ctrl+shift+space" },
  "model":   { "active": "ggml-large-v3-turbo" },
  "whisper": { "gpu": "cuda", "threads": 8 },
  "output":  { "trailingSpace": false },
  "ui":      { "overlay": { "position": "near-cursor", "fps": 60 } }
}
```
