# lunna-speak

Ditado por voz offline em português do Brasil para Windows 10/11: você segura um
atalho global, fala, solta — e o texto é colado onde o cursor estiver. Terminal,
IDE, navegador, qualquer app. **Nenhum byte de áudio sai da máquina.**

> **Status:** arquitetura definida e esqueleto compilável. Os adaptadores de
> plataforma (captura de áudio, Win32, supervisor do whisper-server) estão com o
> contrato pronto e o corpo pendente — veja [o que já funciona](#o-que-já-funciona).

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
go build -tags wails ./cmd/lunna-speak  # app com janela (exige WebView2)
```

```bash
go build -tags malgo ./...              # inclui a captura real (exige MinGW)
```

## Diagnóstico

```powershell
lunnactl doctor
```

```powershell
lunnactl config
```

```powershell
lunnactl model list
```

## O que já funciona

Implementado e coberto por testes que rodam em qualquer plataforma:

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
- gerenciador de modelos: catálogo auditável e verificação de SHA-256;
- parser dos atalhos, encoder WAV, downmix e reamostragem — tudo puro e testado.

Pendente (contrato e TODO no lugar): corpo dos adaptadores Win32, captura via
malgo, supervisor do `whisper-server`, cliente HTTP de inferência, ponte do
Wails e as duas janelas.

## Privacidade

- O áudio **nunca** é enviado para a internet e, por padrão, **nunca** é gravado
  em disco (`history.storeAudio = false`).
- `whisper.host` e `postprocess.llm.endpoint` só aceitam loopback — a validação
  **recusa** endereço remoto, não apenas avisa.
- O texto ditado não é registrado em log no nível `info`.
- As únicas requisições de rede são o download de modelo (verificado por
  SHA-256) e a checagem opcional de atualização, desligada por padrão.

## Licença

MIT. Veja [LICENSE](LICENSE).
