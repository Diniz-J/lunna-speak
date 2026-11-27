# Decisões de arquitetura (ADRs)

Formato curto: **contexto · decisão · alternativas · trade-offs**. Cada ADR tem
um gatilho de revisão — a condição que faria valer a pena reabrir a discussão.

| # | Decisão | Status |
|---|---|---|
| [001](#adr-001--wails-para-a-ui-e-janela-win32-própria-para-o-pop-up) | Wails + janela Win32 própria para o pop-up | aceita |
| [002](#adr-002--whisper-server-como-processo-filho-via-http-em-vez-de-cgo) | whisper-server sidecar via HTTP, não cgo | aceita |
| [003](#adr-003--malgo-para-captura-de-áudio-o-único-cgo-do-projeto) | malgo para captura de áudio | aceita |
| [004](#adr-004--clipboard--ctrlv-em-vez-de-digitar-tecla-a-tecla) | Clipboard + Ctrl+V, não digitação | aceita |
| [005](#adr-005--sqlite-sem-cgo-sql-puro-e-migrations-versionadas) | SQLite sem cgo, SQL puro, migrations | aceita |
| [006](#adr-006--modelo-small-por-padrão-gpu-pela-variante-do-binário) | small por padrão; GPU pela variante do binário | aceita |
| [007](#adr-007--configuração-em-json-com-overrides-de-ambiente) | Config em JSON + `LUNNA_*` | aceita |
| [008](#adr-008--push-to-talk-por-polling-e-não-por-hook-de-teclado) | Release do push-to-talk por polling | aceita |
| [009](#adr-009--build-tags-em-vez-de-mocks-para-o-código-de-plataforma) | Build tags para código de plataforma | aceita |
| [010](#adr-010--identidade-visual-própria-em-tokens-css-sem-framework-nem-fonte-embutida) | Identidade visual própria, em tokens CSS | aceita |
| [011](#adr-011--o-motor-fixo-na-v192-achatado-em-engine-ao-lado-do-executável) | Motor fixo na v1.9.2, achatado em `engine\` | aceita |
| [012](#adr-012--anotação-de-evento-sonoro-sai-pela-estrutura-e-o---suppress-nst-fica-de-fora) | Anotação de evento sonoro sai pela estrutura | aceita |
| [013](#adr-013--app-com-janela-por-go-build-e-a-raiz-dos-assets-montada-em-frontend) | App com janela por `go build`; raiz dos assets em `frontend` | aceita |
| [014](#adr-014--o-encoder-vai-do-tamanho-do-áudio-e-threads-é-do-processo) | Encoder do tamanho do áudio; `threads` é do processo | aceita |
| [015](#adr-015--ícone-manifest-e-metadados-num-syso-commitado) | Ícone, manifest e metadados num `.syso` commitado | aceita |
| [016](#adr-016--a-barra-de-título-segue-uitheme-com-a-paleta-conferida-contra-o-css) | Barra de título segue `ui.theme` | aceita |

---

## ADR-001 — Wails para a UI, e janela Win32 própria para o pop-up

**Contexto.** Duas janelas com requisitos opostos: uma janela de aplicativo
comum (histórico, configurações, dicionário) e um pop-up flutuante sem borda,
sempre no topo, que **não pode roubar o foco** — se roubar, o `Ctrl+V` vai para
o próprio app em vez de para o editor do usuário.

**Decisão.** Wails v2 para a janela principal (frontend HTML/CSS/JS puro, sem
build step, embutido por `embed.FS`) e uma **janela Win32 criada à mão** para o
pop-up, hospedando um segundo controle WebView2.

Estilos obrigatórios do pop-up, com o motivo de cada um:

| Estilo | Para quê |
|---|---|
| `WS_EX_NOACTIVATE` | não ativa a janela ao aparecer — requisito duro |
| `WS_EX_TOPMOST` | fica sobre a janela de destino |
| `WS_EX_TOOLWINDOW` | fora do Alt+Tab e da barra de tarefas |
| `WS_EX_LAYERED` | opacidade, e leva o clique do `WS_EX_TRANSPARENT` até a janela de outro processo |
| `WS_EX_TRANSPARENT` | o clique atravessa o pop-up (acrescentado pela medição do R-01) |
| `WS_EX_NOREDIRECTIONBITMAP` | a janela não tem superfície própria, e a margem em volta do cartão fica transparente |
| `WS_POPUP` | sem borda e sem barra de título |

O documento do pop-up (`frontend/overlay/`) **não pode conter nada focável**
(`input`, `button`, `a`, `[tabindex]`): mesmo com `WS_EX_NOACTIVATE`, o WebView2
tenta tomar o foco se houver alvo.

**Alternativas.**

| Opção | Por que não |
|---|---|
| Fyne / Gio (Go puro) | sem WebView: desenhar a UI de configurações a mão custa muito tempo em um projeto cujo diferencial é backend; Fyne não expõe estilos estendidos do Win32 |
| Electron / Tauri | troca a linguagem do backend; Electron adiciona ~150 MB ao instalador |
| `walk` (binding Win32) | ótimo para a janela nativa, mas a UI de histórico/dicionário vira muito código imperativo |
| Só bandeja do sistema, sem janelas | não atende ao requisito do pop-up com onda de frequência |
| Duas janelas do próprio Wails | o Wails v2 gerencia **uma** janela principal; a segunda precisaria dos estilos estendidos de qualquer jeito |

**Trade-offs.** O pop-up custa um segundo WebView2 (~40 MB de RAM) e código
Win32 que o Wails não cobre. Em troca, as duas janelas compartilham linguagem,
tokens de CSS e a ponte de eventos. Plano B registrado: desenhar o pop-up com
GDI/Direct2D em Go, o que elimina o WebView extra ao custo de escrever a onda de
frequência a mão.

**Consequência estrutural.** O Wails usa cgo (WebView2 no Windows, WebKitGTK no
Linux). Para que `go build ./...`, `go vet ./...` e o CI não dependam de um
toolchain C, a ponte com o Wails fica atrás da tag `wails`
(`cmd/lunna-speak/main_wails.go`) e o entrypoint padrão roda o núcleo headless.
Isso também dá um modo de depuração sem UI, útil de verdade.

**Revisar se.** O Wails v3 estabilizar o suporte a múltiplas janelas com estilos
estendidos — aí o pop-up deixa de precisar de código Win32 próprio.

---

**Custo de toolchain, medido ao integrar (não estava previsto).** O Wails
v2.17 declara `go 1.26.0` no próprio `go.mod`. Integrá-lo obrigou a subir o
módulo de Go 1.24 para 1.26 e o `staticcheck` de 2025.1.1 para 2026.2.2 — a
versão anterior se recusa a analisar módulos que exigem um Go mais novo que
aquele com que ela foi construída.

A alternativa era fixar o Wails em v2.12, a última série que declara `go 1.22`.
Foi descartada: começar uma integração nova já cinco versões atrás, só para
evitar um bump de toolchain, cria dívida no primeiro dia. O repositório inteiro
foi reverificado sob Go 1.26 e `staticcheck` 2026.2.2 sem nenhum achado novo,
o que tornou o bump barato.

**A premissa foi VERIFICADA em 25/11/2026** (antes era suposição declarada).
O experimento de `prototypes/popup-sem-foco/` rodou num Windows 11 com sessão
gráfica: a janela `WS_POPUP` +
`WS_EX_NOACTIVATE｜TOPMOST｜TOOLWINDOW｜LAYERED` não rouba o foco, e o
`SendInput(Ctrl+V)` entrega o texto no destino com o pop-up visível —
confirmado a olho, com o marcador aparecendo na janela correta. Os números
estão em [`RISCOS.md`, R-01](RISCOS.md#r-01--o-pop-up-não-conseguir-ficar-sem-foco-com-o-webview2).

**Restrição que a medição acrescentou ao desenho:** o pop-up é **não
interativo**. Conteúdo focável dentro dele é ativado pelo clique apesar do
`MA_NOACTIVATE` — medido comparando a mesma janela com e sem um controle
`EDIT`. Portanto: nada focável no documento do overlay, e `WS_EX_TRANSPARENT`
no estilo, para o clique atravessar para a janela de baixo.

### Medido em 25/11/2026: o pop-up era um bloco branco

**Contexto.** No primeiro uso real o pop-up apareceu como um retângulo branco e
estático. A página carregava; o controle do WebView2, criado dentro de uma
janela oculta, é que continuava **invisível** quando ela aparecia.

Variantes comparadas na mesma máquina, com a janela de produção. "Clique
atravessa" quer dizer que `WindowFromPoint` no centro do pop-up devolveu a
janela de baixo; não é um clique real.

| Variante | Desenha | Fundo transparente | Clique atravessa |
|---|---|---|---|
| como estava | não | não | sim |
| `Hide`/`Show` ao fim da navegação | sim | não | sim |
| o anterior + fundo do controle transparente | sim | não (aparece o pincel branco) | sim |
| `NOREDIRECTIONBITMAP` **no lugar** de `LAYERED` | sim | sim | **não** |
| **os dois estilos juntos** | sim | sim | sim |

**Decisão.** Esconder e mostrar o controle uma vez, ao fim da primeira
navegação; definir o fundo do controle com alfa zero; e acrescentar
`WS_EX_NOREDIRECTIONBITMAP` mantendo `WS_EX_LAYERED`.

**Alternativas.**

| Opção | Por que não |
|---|---|
| Trocar `LAYERED` por `NOREDIRECTIONBITMAP`, como o Wails faz na janela translúcida dele | a janela do Wails é clicável; no pop-up a troca fez o clique voltar a cair nele |
| Chamar `Show` logo depois do `Navigate` | o contorno do Wails é ao **fim** da navegação, e foi esse o ponto medido; antes dele não testamos |
| Desenhar sem WebView2 (GDI/Direct2D), como a referência de produto faz em Java2D | descartaria o documento do overlay e os testes dele para resolver algo que três ajustes resolveram |

**Trade-offs.** Opacidade e transparência dependem de uma combinação de estilos
que a documentação do WebView2 não promete: uma atualização do runtime pode
mudar o resultado. A transparência **não tem teste automatizado** — o teste
confere os estilos registrados e o controle visível, e o resto foi verificado
olhando. Tema claro e segundo monitor não foram verificados.

## ADR-002 — whisper-server como processo filho via HTTP, em vez de cgo

**Contexto.** O whisper.cpp é uma biblioteca C++. As formas de usá-la em Go são
bindings cgo, ou executar o binário pré-compilado e falar com ele.

**Decisão.** Executar o `whisper-server.exe` oficial como **processo filho** e
falar HTTP em `127.0.0.1` com porta efêmera.

Detalhes que não são negociáveis na implementação
(`internal/adapters/whisper/supervisor.go`):

- **Porta efêmera.** A configuração pede `port: 0`; o supervisor reserva uma
  porta livre antes de subir o processo e a passa por argumento. Elimina o
  clássico "porta 8080 ocupada" na máquina do usuário.
- **Job Object com `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`.** Sem isso, um crash do
  app deixa um `whisper-server` órfão consumindo 1–3 GB e segurando o modelo.
- **`CREATE_NO_WINDOW`**, senão um console preto pisca a cada boot.
- **Watchdog com backoff e teto (`maxRestarts`, padrão 3).** Reiniciar para
  sempre esconderia um modelo corrompido.
- **Trocar de modelo reinicia o processo.** O `whisper-server` carrega um modelo
  por instância; manter duas instâncias vivas custaria GB de RAM.

**Alternativas.**

| Opção | Por que não |
|---|---|
| Bindings cgo (`go-whisper`) | cgo no módulo principal contamina todo o build: cross-compile, CI e `go vet` passam a exigir toolchain C; e um segfault na inferência derruba o app inteiro |
| Compilar o whisper.cpp no build do app | horas de CI, e o usuário perde a opção de trocar para a variante CUDA/Vulkan sem recompilar |
| gRPC ou pipe nomeado em vez de HTTP | o binário oficial expõe HTTP; qualquer outra coisa exigiria manter um fork |

**Trade-offs.** Custos: ~1 ms de serialização HTTP por ditado (irrelevante
diante de centenas de ms de inferência), o WAV materializado em memória (120 s
de áudio ≈ 3,8 MB) e a complexidade de supervisionar um processo. Ganhos: zero
cgo no módulo principal, isolamento de crash, e trocar de aceleração é trocar de
executável.

**Revisar se.** Aparecer um binding cgo maduro **e** o projeto já tiver um
pipeline de build com toolchain C por outro motivo.

---

## ADR-003 — malgo para captura de áudio: o único cgo do projeto

**Contexto.** Capturar microfone exige callbacks em tempo real do driver. Em
Windows isso significa WASAPI via COM.

**Decisão.** `github.com/gen2brain/malgo` (binding de miniaudio), atrás de
`ports.AudioCapture` e da tag de build `malgo`.

**Alternativas.**

| Opção | Por que não |
|---|---|
| WASAPI direto com `golang.org/x/sys/windows` | possível (COM + `IAudioClient`), e eliminaria o cgo; mas é o código de maior risco do projeto — buffer em tempo real, `CoInitialize` por thread, formatos mistos — por ganho pequeno |
| `gordonklaus/portaudio` | exige PortAudio instalado na máquina do usuário: inviável para instalador de clique único |
| `ebitengine/oto` | foca em *playback*, não em captura |
| Chamar `ffmpeg.exe` como processo filho | mais um binário de 80 MB no instalador, e latência de start a cada ditado |

**Consequência que não era óbvia ao decidir, e que virou um ganho:** o
miniaudio traz um **backend nulo**, que simula um dispositivo e entrega
silêncio. Isso tornou o adaptador testável *de verdade* sem hardware — o CI
executa a captura inteira num runner Linux sem placa de som, com `-race` para
validar as regras de `unsafe.Pointer` na reinterpretação do buffer vindo do C.
Uma implementação WASAPI própria não teria esse caminho de teste, o que reforça
a decisão por um motivo que não estava na análise original.

**Trade-offs.** O cgo fica **contido em um pacote**: o build de release passa
`-tags malgo` com MinGW presente, e o build padrão (CI, `go vet`,
desenvolvimento em Linux) usa o stub ou o fake. As partes puras —
`DownmixToMono`, `ResampleLinear` — ficam fora da tag e têm testes que rodam em
qualquer plataforma.

**Decisão embutida: reamostragem por interpolação linear**, não filtro polifase.
O whisper trabalha em 16 kHz e a fala tem pouca energia acima de 8 kHz; o
aliasing introduzido é inaudível para o modelo, e um FIR custaria CPU dentro do
callback de áudio. Se o benchmark mostrar perda de WER atribuível a isso, a troca
fica isolada em `ResampleLinear`.

**Revisar se.** O benchmark apontar WER pior em microfones de 48 kHz, ou se o
malgo virar um problema de distribuição (antivírus, tamanho).

---

## ADR-004 — Clipboard + Ctrl+V, em vez de digitar tecla a tecla

**Contexto.** O texto tem de chegar em qualquer app: terminal, IDE, navegador,
Office. As duas opções são colar via clipboard ou sintetizar as teclas.

**Decisão.** Clipboard + `SendInput(Ctrl+V)` + **restauração do conteúdo
anterior**. A digitação tecla a tecla (`KEYEVENTF_UNICODE`) existe como método
alternativo, configurável.

Sequência obrigatória, verificada em teste contra o fake
(`TestOrdemDoClipboardEhSnapshotSetPasteRestore`):

```
FocusInfo → Snapshot → SetText → SendInput(Ctrl+V) → espera restoreDelayMs → Restore
```

**Alternativas.**

| Opção | Por que não |
|---|---|
| Digitar tecla a tecla por padrão | ~1–2 ms/caractere: um parágrafo de 400 caracteres leva ~0,8 s, visível; terminais e IDEs reagem a cada tecla (autocomplete, auto-indent) e corrompem o texto; qualquer tecla do usuário no meio se intercala |
| Automação UI (UIAutomation / `WM_SETTEXT`) | funciona em controles Win32 clássicos e falha em Electron, navegadores e terminais modernos — exatamente o público-alvo |
| Colar e **não** restaurar o clipboard | sequestra o clipboard do usuário; inaceitável em uso diário |

**Trade-offs e mitigações.**

| Risco | Mitigação |
|---|---|
| clipboard é recurso global com lock | retry com backoff até ~200 ms, depois `ErrClipboardLocked` |
| `Ctrl+V` é assíncrono: o app lê o clipboard **depois** da tecla | espera `restoreDelayMs` (padrão 150 ms) antes de restaurar; a validação exige ≥ 50 ms |
| conteúdo rico (imagem, HTML) pode não ser restaurável por inteiro | `Snapshot.Lossy = true` e a UI avisa **uma vez** |
| apps que ignoram `Ctrl+V` | método `type` configurável |
| UIPI: `SendInput` é descartado em silêncio quando o alvo é elevado | `FocusInfo` detecta `Elevated` **antes** de colar e explica, em vez de o app parecer quebrado |
| gerenciadores de clipboard registram o ditado | documentado em [`RISCOS.md`](RISCOS.md); `output.method = type` evita |

**Revisar se.** Surgir relato recorrente de app que perde texto longo na
colagem — aí vale uma heurística por executável.

---

## ADR-005 — SQLite sem cgo, SQL puro e migrations versionadas

**Contexto.** Histórico e dicionário precisam de persistência local com busca e
retenção.

**Decisão.** SQLite via `modernc.org/sqlite` (SQLite transpilado para Go puro),
acessado por `database/sql` com **SQL escrito a mão** e migrations embutidas por
`embed.FS`.

O driver é importado em **um único lugar**
(`internal/platform/sqlitedriver`); os repositórios recebem um `*sql.DB` e nada
mais.

**Alternativas.**

| Opção | Por que não |
|---|---|
| `mattn/go-sqlite3` | exige cgo — justamente o que os ADRs 002 e 003 evitam no módulo principal |
| GORM / ent / sqlc | ORM esconde o SQL que é o ponto do exercício; `sqlc` seria defensável, mas adiciona geração de código para 2 tabelas e ~12 queries |
| JSON no disco | sem busca, sem transação, e reescrever o arquivo inteiro a cada ditado corrompe em queda de energia |
| BoltDB / Badger | sem consulta por texto; histórico pede `LIKE` e ordenação |

**Trade-offs.** O `modernc.org/sqlite` é mais lento que o C em carga pesada e
pesa ~15 MB no binário. Para a carga real deste app — uma inserção por ditado,
uma listagem por abertura de tela — isso é irrelevante, e o build cruzado sem
cgo vale muito mais.

**Decisões dentro do esquema** (detalhes em [`DATABASE.md`](DATABASE.md)):

- cada migration roda em **uma transação** junto com o registro em
  `schema_migrations`: ou vale inteira, ou não vale;
- **banco mais novo que o binário é recusado** com erro claro (usuário instalou
  versão antiga por cima), em vez de corromper dados;
- `journal_mode = WAL` + `synchronous = NORMAL`: a UI lê o histórico sem
  bloquear a escrita do ciclo, e não há `fsync` por inserção no caminho quente;
- pool de **uma** conexão: SQLite escreve melhor com um escritor, e um pool
  maior só geraria `SQLITE_BUSY`;
- `variants` como JSON em `TEXT`, não tabela filha: o dicionário é lido inteiro
  em memória a cada ciclo, então um `JOIN` por ditado não compraria nada;
- busca com `LIKE ... ESCAPE '\'` e curingas escapados — um `%` digitado pelo
  usuário é literal (testado).

**Revisar se.** O histórico passar de ~10⁵ linhas e a busca ficar lenta: aí entra
FTS5, que o `modernc` suporta.

---

## ADR-006 — Modelo `small` por padrão; GPU pela variante do binário

**Contexto.** Qualidade, latência e memória são um triângulo. O vocabulário alvo
é pt-BR técnico (dev/infra), onde o modelo erra mais.

**Decisão.** `ggml-small` (466 MB) como padrão, `ggml-large-v3-turbo` (1,5 GB)
opcional. Download no primeiro uso, com **SHA-256 verificado** contra um catálogo
que vive no **código**.

Por que o catálogo no código, e não em um JSON remoto: o hash só protege o
usuário se o valor esperado vier de fonte auditável. Um manifesto baixado da
mesma origem do arquivo não protege de nada. Enquanto um hash estiver vazio no
catálogo, `Ensure` **recusa** o download (`ErrModelUnknown`) — baixar 500 MB sem
poder verificar é pior que falhar.

Download retomável (HTTP Range) gravando em `<nome>.part`, renomeado para o nome
final **só depois** da verificação: nunca existe arquivo com nome definitivo e
conteúdo não verificado.

**GPU.** O `whisper-server` não tem flag de vendor: a aceleração é definida pelo
**pacote**. Então a configuração `whisper.gpu` seleciona qual binário usar, e o
instalador embarca a variante CPU (funciona em qualquer máquina); a de GPU é
baixada sob demanda pela UI.

> **Correção (ADR-011).** Esta decisão dizia que os pacotes eram `cpu`, `cublas`
> e `vulkan`. **Não existe pacote Vulkan.** O `release.yml` do whisper.cpp
> empacota para Windows apenas CPU, BLAS e cuBLAS — nenhuma release publica
> Vulkan. O valor `vulkan` foi removido de `whisper.gpu`, do select da tela de
> configurações e do script de download, porque era uma escolha que o usuário
> selecionava e o projeto não tinha como cumprir.

**Alternativas.**

| Opção | Por que não |
|---|---|
| `tiny`/`base` por padrão | WER inaceitável em pt-BR técnico — confunde termos como `kubectl`, `gRPC`, `Terraform` |
| `large-v3` (não turbo) por padrão | 3 GB e ~3× mais lento que o turbo com ganho pequeno em ditado curto |
| Embarcar o modelo no instalador | instalador de 500 MB a 1,5 GB; e o download já verifica integridade |
| Escolher o modelo automaticamente pelo hardware | heurística opaca; o benchmark expõe os números e o usuário escolhe |

**Trade-offs.** Primeira execução exige rede e alguns minutos de download — o
pior momento de UX do app, mitigado por barra de progresso, retomada e um
caminho offline (`scripts/fetch-model.ps1`). O `small` erra mais que o turbo; o
dicionário no `initial_prompt` existe justamente para fechar parte dessa lacuna,
e o [benchmark](BENCHMARK.md) mede quanto.

**Revisar se.** Os números do benchmark mostrarem o turbo dentro do orçamento de
latência na máquina mediana do público-alvo.

---

## ADR-007 — Configuração em JSON, com overrides de ambiente

**Contexto.** Precisa de arquivo editável a mão, override por ambiente (CI,
teste, máquina corporativa) e validação com mensagem útil.

**Decisão.** JSON (`%LOCALAPPDATA%\lunna-speak\config.json`), **só biblioteca
padrão**, com precedência `ambiente > arquivo > padrões` e escrita atômica
(`.tmp` + `os.Rename`).

**Alternativas.**

| Opção | Por que não |
|---|---|
| TOML | mais agradável de editar, mas Go não traz parser na stdlib: uma dependência inteira por conforto marginal, em um app cuja UI edita a config |
| YAML | idem, com superfície de ambiguidade maior |
| Registro do Windows | não versionável, não copiável, não diffável |
| Só UI, sem arquivo | impede automação e suporte ("me manda seu config.json") |

**Trade-offs.** JSON não aceita comentário — compensado por `CONFIG.md`
documentando cada chave e pela validação, que nomeia o campo errado. A lista de
variáveis `LUNNA_*` é **explícita** no código: uma variável com nome errado é
ignorada em vez de alterar algo inesperado.

**Decisões embutidas:**

- **arquivo corrompido não é sobrescrito.** O erro é reportado, o app sobe com
  os padrões e a UI oferece "restaurar padrões". Apagar a config do usuário em
  silêncio é perda de dado.
- **`Validate()` agrega todos os problemas** em um `*ValidationError`. Reportar
  um por vez obrigaria a salvar várias vezes para descobrir todos.
- **`postprocess.llm.endpoint` só aceita loopback.** Apontar para a internet é
  **recusado**, não avisado: é o que sustenta a promessa de "100% local".
- **`whisper.host` só aceita loopback**, pelo mesmo motivo.
- **`audio.sampleRate` e `channels` são validados contra o formato canônico**:
  aparecem na config para diagnóstico, não para ajuste.

---

## ADR-008 — Push-to-talk por polling, e não por hook de teclado

**Contexto.** `RegisterHotKey` entrega `WM_HOTKEY` no *press*. **Não existe
mensagem de release.** Push-to-talk precisa saber quando a tecla sobe.

**Decisão.** Receber o press por `WM_HOTKEY` e, a partir daí, consultar
`GetAsyncKeyState` a cada `releasePollMs` (padrão 15 ms) até o bit cair.

**Alternativas.**

| Opção | Por que não |
|---|---|
| `SetWindowsHookEx(WH_KEYBOARD_LL)` | dá o release exato, mas coloca o processo no caminho de **toda** tecla do sistema: um travamento nosso trava o teclado inteiro, e antivírus/EDR sinalizam a técnica (é a mesma de keyloggers) |
| Raw Input (`WM_INPUT`) | registra o dispositivo inteiro: recebemos todas as teclas, com os mesmos problemas de privacidade e de desempenho |
| Toggle (aperta para iniciar, aperta para parar) | muda o produto: o requisito é segurar e falar |

**Trade-offs.** Custo: ~15 ms de latência na detecção do release, que entram no
orçamento de latência documentado em [`BENCHMARK.md`](BENCHMARK.md), e ~0,1% de
um core durante a gravação. Ganho: o processo **nunca** vê teclas que não sejam
o próprio atalho — o que, em um app que grava áudio, é exatamente a propriedade
que se quer poder afirmar.

`MOD_NOREPEAT` é sempre aplicado: sem ele, a repetição de tecla dispararia um
`WM_HOTKEY` por repetição e vários ciclos (testado).

**Revisar se.** 15 ms virar uma fração relevante da latência total — hoje é
~1–2% dela.

---

## ADR-009 — Build tags em vez de mocks para o código de plataforma

**Contexto.** O app é só-Windows, mas o desenvolvimento e o CI rodam também em
Linux. Código Win32 não compila fora do Windows.

**Decisão.** Cada adaptador de plataforma tem um par de arquivos:

```
listener_windows.go   //go:build windows   → implementação real
listener_other.go     //go:build !windows  → devolve ErrUnsupportedPlatform
```

E as partes **puras** ficam **fora** das tags, com teste em qualquer plataforma:
o parser de combo de atalho (`ParseCombo`), o downmix e a reamostragem
(`DownmixToMono`, `ResampleLinear`), o encoder WAV, a montagem de argumentos do
`whisper-server`, o `initial_prompt` do dicionário.

**Alternativas.**

| Opção | Por que não |
|---|---|
| Tudo em um arquivo com `if runtime.GOOS == "windows"` | não compila: os símbolos Win32 não existem fora do Windows |
| CI só no Windows | perde o sinal que impede Win32 de vazar para as camadas de cima — e todo desenvolvimento em container Linux ficaria sem `go test` |
| Mocks gerados (`mockgen`) | geração de código para interfaces que mudam durante o projeto; os fakes escritos a mão ainda servem de documentação executável do contrato (o fake de clipboard registra a ordem das chamadas) |

**Trade-offs.** Dobra o número de arquivos dos adaptadores de plataforma e
exige disciplina: o stub precisa implementar a mesma interface (garantido por
`var _ ports.X = (*T)(nil)` nos dois arquivos). Em troca, `go build ./...`,
`go vet ./...` e `go test ./...` rodam em Linux, e o ciclo completo de ditado
tem teste de integração com fakes — sem Windows, sem whisper-server, sem SQLite.

## ADR-010 — Identidade visual própria, em tokens CSS, sem framework nem fonte embutida

**Contexto.** A interface funcionava e era feia: abas genéricas, um azul de
template, tipografia do sistema sem escolha nenhuma e linhas de largura cheia
desperdiçando uma janela de 980 px. Isso não é só gosto. O app aparece para o
usuário em dois lugares muito diferentes — a janela de configuração, aberta de
vez em quando, e o pop-up, que surge por cima do trabalho dele várias vezes por
dia — e os dois precisam ser reconhecíveis como a mesma coisa num relance.

**Decisão.** Um sistema de design mínimo, em três partes:

1. **`frontend/shared/base.css` é a única fonte de cor, forma e tipografia.**
   Tudo em custom properties no `:root`, com o tema claro redefinido sob
   `prefers-color-scheme` e sob um `data-theme` explícito. Nenhum arquivo
   abaixo dele escreve um literal de cor — trocar a paleta inteira é uma edição
   só. O `overlay.js` lê `--accent` e `--danger` com `getComputedStyle` para
   pintar o canvas da onda, em vez de repetir o hexadecimal.
2. **Ícones em SVG inline** (`frontend/shared/icons.js`), criados com
   `createElementNS`.
3. **A fonte é a do sistema:** `Segoe UI Variable` primeiro.

A direção visual é lunar, pelo nome do produto: fundo de noite, acento de luar
frio, e as cores de estado (ok, atenção, erro) quentes de propósito, para serem
as únicas coisas que chamam atenção.

**Alternativas.**

| Opção | Por que não |
|---|---|
| Tailwind, Bootstrap ou outro framework CSS | exigiria build step, que o ADR-001 descartou; e o peso do framework é o oposto do que um app offline de 2 telas precisa |
| Embutir uma fonte (Inter, Nunito) no binário | +300 KB para fugir de uma fonte que o Windows 11 já tem e que faz o app parecer nativo. O app é só-Windows (ADR-001): não há plataforma onde a fonte do sistema falte |
| Fonte de ícones ou arquivos `.svg` soltos | mais um arquivo para faltar no `embed`, mais um pedido ao servidor de assets do pop-up, e `<img src>` não herda `currentColor` — que é o que faz o ícone acender junto com a aba ativa |
| `innerHTML` para injetar o SVG | a regra do frontend é que nada entra no DOM por string. Abrir a exceção para o que é nosso abre o caminho para passar dado do backend por ali depois; `createElementNS` custa três linhas e fecha a porta |
| Só tema escuro | o WebView2 nem sempre herda a preferência do sistema, e um pop-up claro sobre um editor claro é o caso comum de quem trabalha de dia |

**Trade-offs.** Um sistema próprio significa que ninguém mais o conhece: não há
documentação externa nem exemplos prontos, e cada componente novo é trabalho
manual. É o preço de não ter build step. Em troca, o CSS inteiro das duas
janelas cabe em ~700 linhas legíveis, não há dependência de runtime, e o
`shared/base.css` serve de documentação da paleta para quem chegar depois.

Vale registrar o que esta decisão **não** cobre: aparência não tem teste
automatizado. Os testes de UI cobrem comportamento, e um teste de pixel
quebraria a cada ajuste de CSS sem apontar defeito real. O que existe no lugar
é `scripts/screenshot-ui.mjs`, que gera as imagens das telas para revisão
humana e para o README.

### Nota: a primeira versão era decalque, e o que mudou

A primeira tentativa desta identidade copiou a tela de um app de referência
(`Arara-voice`) perto demais. Não era só semelhança de estilo — eram a mesma
estrutura, a mesma anatomia de cartão, os mesmos títulos de seção e **frases
inteiras**: a assinatura da barra lateral, a saudação por hora do dia, o
subtítulo de uma linha, `Pronto para ditar`, o rótulo `ATALHO` e o cabeçalho
`Configuração` acima de uma grade 2×2 de cartões.

Vale ficar registrado porque o erro tem um nome: eu olhei a tela pronta deles
e reproduzi, em vez de perguntar o que o **lunna-speak** é e deixar o desenho
sair daí.

O que o lunna-speak é, e que o desenho agora reflete: **a interface do app é o
atalho**, não a janela. Você segura, fala, solta; a janela existe para conferir
o que saiu. Daí:

| Era (emprestado) | É (nosso) |
|---|---|
| saudação por hora do dia como título | `Segure, fale, solte.` — o produto em três palavras |
| arte à esquerda, texto à direita, atalho num rótulo pequeno | composição centrada, **o atalho em teclas grandes no meio da tela** |
| grade de cartões com caixa de ícone e pílula à direita | trilho de estado na borda, rótulo pequeno em cima, valor grande embaixo |
| `Configuração`, com Modelo/Microfone/Aceleração/Histórico | `Prontidão`, com Modelo/Microfone/**Motor**/Histórico — o motor é o `whisper-server` como processo filho (ADR-002), que é arquitetura nossa |
| mascote dentro de uma caixa quadrada, no pop-up | a lua solta, sobre um campo de estrelas em CSS |
| tagline citando a do outro app | `nada sai desta máquina` — a promessa do produto |

### Nota: a fase da lua foi prototipada e descartada

A Lua chegou a ser desenhada por uma função `fase(f)`, que aceitava qualquer
fração de iluminação de 0 a 1: dois arcos, o limbo e o terminador — este uma
semi-elipse de raio horizontal `R·|1−2f|`, com o sentido do arco invertendo em
`f = 0,5`. A ideia era usá-la como indicador: nova para ocioso, crescendo
durante a fala, cheia ao colar.

Um protótipo foi montado, renderizado lado a lado com a pílula atual, e
descartado. Três motivos, todos só visíveis ao **ver**:

1. **na cheia a Lua vira um círculo liso.** A marca desaparece no exato momento
   do sucesso, que é quando ela mais deveria aparecer;
2. **na nova vira um disco escuro**, que lê como "desligado", não como "pronto";
3. **as estrelas teriam de sair** — nas fases baixas elas cairiam sobre o lado
   escuro. E são as estrelas que fazem aquilo ser uma lua, e não uma fatia.

Além disso, trocaria uma palavra que se lê (`ouvindo`) por um símbolo que o
usuário precisa aprender e que um leitor de tela não anuncia. O estado continua
na pílula, que diz a cor **e** a palavra.

A marca voltou a ser o crescente por recorte — um círculo menos um círculo
deslocado. A forma é diferente da fase real: mais encorpada, e lê melhor em
16px, que é o tamanho em que a marca mais aparece.

**A função foi removida junto.** Ela só existia para servir ao indicador, e
manter código que nada usa "para o caso de um dia" é como se acumula peso morto
num repositório — ainda mais num que se propõe a documentar decisões. A
geometria fica registrada aqui, e o protótipo fica no histórico do Git, que é
onde protótipo descartado mora.

### Correção — a barra de rolagem fina pedia o contrário do que estava escrito

A regra era uma linha, e parecia resolvida:

```css
* { scrollbar-width: thin; scrollbar-color: var(--border-strong) transparent; }
```

Ela faz a barra ficar fina, e no Windows o Chromium desenha **botões de seta**
nas pontas dessa barra fina. A correção óbvia seria acrescentar
`::-webkit-scrollbar-button { display: none }` — e não funciona: quando
`scrollbar-width` ou `scrollbar-color` estão definidos, o Chromium **ignora
todos os pseudo-elementos `::-webkit-scrollbar`**. Os dois mecanismos são
mutuamente exclusivos.

Ou seja, a linha que existia para deixar a barra discreta era exatamente o que
impedia tirar as setas dela. Ela saiu, e o controle passou todo para os
pseudo-elementos. Não há ramo para Firefox porque não há Firefox: o app é só
WebView2 ([ADR-001](#adr-001--wails-para-a-ui-e-janela-win32-própria-para-o-pop-up)).

**O que se perde, e é deliberado.** A barra customizada do Chromium não é
sobreposta: ela não se auto-oculta como a Fluent do Windows 11 e reserva os
10 px no layout. A troca é uma barra fina sempre visível e previsível, sem
setas, em lugar de uma que aparece e desaparece com setas que ninguém usa.

**O teste afirma o CSS, não o pixel**, e isso também é medido, não suposto: num
Chromium headless as barras são sobrepostas e reservam 0 px de layout — com
`thin`, com os pseudo-elementos e sem nada. Certo e errado dão o mesmo número,
então um teste de geometria não reprovaria nada. O que quebra em silêncio é
alguém reintroduzir `scrollbar-width`, desligando o bloco inteiro sem erro
nenhum, e é isso que os dois testes em `scripts/test-ui.mjs` pegam.

---

## ADR-011 — O motor fixo na v1.9.2, achatado em `engine\`, ao lado do executável

**Contexto.** Nada disto era teoria: o script de download estava quebrado, e o
app não subiria o motor nem com o binário em disco.

Três defeitos independentes, todos encontrados conferindo a fonte primária (o
repositório e o artefato de release do whisper.cpp, não a memória):

1. **A versão fixada, `v1.7.4`, não publica binário de Windows.** E não bastava
   subir o número.
2. **O nome do pacote de GPU era montado por concatenação** — `whisper-cublas-bin-x64.zip`,
   que nunca existiu.
3. **`whisper.binaryPath` vazio não resolvia nada.** O comentário prometia
   `<instalação>\engine`, `CONFIG.md` repetia a promessa, e ninguém derivava:
   o bootstrap passava o campo cru, e o supervisor recusava com *"caminho do
   whisper-server não configurado"*. Quem instalasse e não editasse o JSON à
   mão não ditava. É o mesmo padrão dos ajustes mortos da varredura do #21 —
   contrato cumprido nas pontas, morto no meio —, aqui no caminho crítico.

### Por que a v1.9.2, e por que ela não "envelhece" para v1.9.3

Até a v1.9.2, empurrar uma tag `v*` disparava o `release.yml`, que compilava e
anexava os pacotes. Depois disso o projeto **separou as duas coisas**:

| workflow | dispara em | anexa binário |
|---|---|---|
| `make-release.yml` | tag `v*` | **não** — só cria o release e a descrição |
| `release.yml` | `b*` (dev releases) | sim |

O cabeçalho do `release.yml` novo diz textualmente: *"Pushing a v\* tag does not
trigger this workflow"*. Então a v1.9.2 é a **última `vX.Y.Z` com binário de
Windows**, e as v1.9.3–v1.9.6 têm release sem anexo.

A consequência prática: *"atualizar para a versão mais recente"* produz um 404,
não uma atualização. Por isso a tabela de assets do script é **indexada por
versão** e recusa versão que ninguém conferiu — em vez de montar a URL por
fórmula e descobrir o erro em tempo de download.

### Por que achatar o `Release\` do pacote

O `.zip` é um `Compress-Archive` do diretório de build, então tudo vem dentro de
`Release\`. Manter esse nível **quebraria o motor**, e não por estética: os
binários são compilados com `BUILD_SHARED_LIBS` e `GGML_BACKEND_DL`, e o ggml
escolhe a variante de CPU em tempo de execução enumerando `ggml-cpu-*.dll` **no
diretório do executável** (`ggml_backend_load_best`, em `ggml-backend-reg.cpp`:
os caminhos de busca são o diretório do executável e o corrente). Exe em
`engine\` e DLLs em `engine\Release\` dá um processo que sobe e não acha backend.

E só o necessário: o pacote da v1.9.2 traz **19,9 MiB em 37 arquivos**, dos
quais o servidor usa **9,8 MiB em 13**. O resto é ferramenta de exemplo
(`whisper-talk-llama.exe`, `SDL2.dll`, `wchess`, `parakeet`) e binário de teste
— que iriam parar dentro do instalador entregue ao usuário final.

### Por que o padrão é relativo ao executável, e não ao diretório de dados

| | onde | por quê |
|---|---|---|
| banco, modelos | `%LOCALAPPDATA%` | são do usuário, crescem, sobrevivem à reinstalação |
| **motor** | ao lado do `.exe` | é parte do programa, tem versão casada com o código, é substituído junto |

É por isso que `EnginePath` não recebe `dataDir` como `DatabasePath` e
`ModelsDir` recebem.

E relativo ao **executável**, não ao diretório corrente: o mesmo `.exe` aberto
do atalho do menu iniciar, do autostart no login ou de um duplo clique no
explorador tem *cwd* diferentes, e o motor não pode se mover por isso.
`go build` no repositório deixa o exe na raiz, onde `engine\` também fica, então
o desenvolvimento normal continua funcionando; `go run` compila para um
diretório temporário e aí é preciso `LUNNA_WHISPER_BINARY_PATH`.

**Alternativas.**

| Opção | Por que não |
|---|---|
| Usar uma tag `b*`, que tem binário recente | são *dev releases* pelo nome que o próprio projeto dá; e exige novo hash a cada troca. Possível, mas é outra decisão |
| Procurar o motor no `PATH` | o motor é versionado com o app; pegar um `whisper-server` qualquer da máquina troca um erro claro por uma incompatibilidade silenciosa de flags (R-11) |
| Cair para o diretório corrente quando o do executável não tem o motor | **esta foi revertida — ver a correção abaixo** |
| Versionar o binário no repositório | dezenas de MB, licença própria, cadência de release independente |
| Montar o nome do asset por fórmula e tentar | é o que havia; o erro aparecia só no download, com 404 e sem dizer o porquê |

**Trade-offs.** O pin precisa de revisão manual: quando o projeto voltar a
publicar binário numa `v*`, ou quando a decisão de usar `b*` for tomada, é
preciso registrar o novo hash. Ficou escrito no `-Help` do script em vez de só
num TODO, porque é a pergunta que quem for atualizar vai fazer.

### O que o hash garante aqui, e o que não garante

O `v1.9.2/whisper-bin-x64.zip` entrou no `KnownHashes` com **uma medição**: o
pacote foi baixado e hasheado durante a revisão desta mudança. Diferente dos
modelos em `catalog.go`, não houve segunda fonte independente — a API de
releases do GitHub expõe um campo `digest` por asset, e conferir por ele
fecharia o cruzamento.

O que o hash garante é o que o projeto precisa: **um download futuro que não
corresponda ao revisado aqui é recusado**, e o executável que entra no
instalador não é um que ninguém olhou.

> **Segunda medição, obtida.** O pacote foi baixado numa máquina Windows e o
> `49dcc16d…674a` bateu. São duas medições por caminhos independentes (rede e
> máquina diferentes), que é o mesmo grau de confiança do `ggml-small`.

### Correção: o diretório corrente passou a ser consultado

Esta decisão rejeitava cair para o diretório corrente, com o argumento de que
*"o padrão passaria a depender de como o app foi aberto"*. O argumento está
certo sobre o risco e **errado sobre o saldo**, e isso só apareceu ao rodar:

```
whisper-server  ERRO  C:\...\Temp\go-build3070943302\b001\exe\engine\whisper-server.exe ausente
```

`go run` compila para um diretório temporário, então `os.Executable` aponta
para lá. O efeito é que **o comando que a própria documentação manda rodar** —
`go run ./cmd/lunnactl doctor` — procurava o motor dentro do `go-build` e
falhava. Um padrão cuja única virtude é ser determinístico, e que não funciona
no caminho mais usado, não está pagando o próprio preço.

A regra agora tem três degraus, e o risco rejeitado continua endereçado:

1. **o diretório do executável ganha sempre**;
2. o diretório corrente entra **só se** o primeiro não tem o motor;
3. não achando em nenhum, devolve o caminho do **primeiro**, para o erro
   nomear onde o motor deveria estar.

O degrau 2 é inalcançável numa instalação com o motor no lugar — que é o caso
de produção. Ele só entra quando a instalação está sem motor, e aí usar um
`engine\` do diretório corrente é melhor que não ditar, desde que fique
visível. Fica: o caminho é absoluto, o `doctor` o imprime e o log do boot
registra `motor=`. Quem vir um caminho de repositório num app instalado sabe na
hora o que aconteceu.

A alternativa era deixar o padrão quebrado em desenvolvimento e exigir
`LUNNA_WHISPER_BINARY_PATH` — uma variável de ambiente para contornar um
padrão que existe justamente para não precisar de configuração.

---

## ADR-012 — Anotação de evento sonoro sai pela estrutura, e o `--suppress-nst` fica de fora

**Contexto.** Primeira execução do ciclo completo numa máquina Windows, com o
tom sintético de `-fake-audio` no lugar do microfone. O ditado terminou:

```
msg="ditado concluido" texto="[MÚSICA DE FUNDO] " audio_ms=2000 e2e_ms=15566
```

O texto foi **colado**. E o filtro de alucinação ([#23](https://github.com/Diniz-J/lunna-speak/pull/23))
estava ligado por padrão, com o limiar de fábrica.

### A regra existente estava correta, e o caso não era dela

Isso importa para não "consertar" o que funciona. `post.noSpeechThreshold` usa
`no_speech_prob`, que é a probabilidade do token de *"não houve fala"*. Numa
legenda fantasma sobre silêncio ela é alta, e a regra pega.

Numa anotação de evento sonoro ela é **baixa — e deve ser**. O modelo não ficou
inseguro sobre haver fala: ele identificou música com confiança e a anotou no
formato que usa para isso. Subir o limiar para pegar esse caso cortaria fala
legítima, e seria tratar confiança como se fosse erro.

São dois fenômenos distintos, e precisavam de duas regras.

### Por que isto **não** é a lista de frases proibidas que o ADR-006 recusou

A recusa de antes era sobre adivinhar **conteúdo**: manter uma lista de frases
que o modelo costuma inventar é uma corrida infinita contra o corpus de treino,
e perde em qualquer língua que ninguém previu.

Esta regra não olha conteúdo. Olha **estrutura**: o whisper delimita evento
sonoro entre colchetes ou parênteses, e símbolo musical é símbolo musical em
qualquer língua. `[MÚSICA DE FUNDO]`, `[BLANK_AUDIO]`, `(risos)` e `♪♪` caem
pela forma, sem que ninguém precise prever o texto.

A disciplina que mantém isso honesto: **só cai o que é anotação por inteiro.**
`vamos (eu acho) subir o cluster` fica, porque há fala fora do grupo; e
`subir o cluster (eu acho)` também fica, porque a anotação tem de **começar** a
frase. Dois grupos com fala no meio — `[a] e [b]` — não são anotação.

### Por que o `--suppress-nst` do motor fica de fora, existindo para exatamente isto

O `whisper-server` tem a flag, e também aceita `suppress_nst` por requisição.
Seria uma linha. **E destruiria o propósito do produto.**

A implementação põe em `-INFINITY` o logit de cada token desta lista
(`src/whisper.cpp`, `non_speech_tokens`):

```
" # ( ) * + / : ; < = > @ [ \ ] ^ _ ` { | } ~ ♪ ♫ ♬ ...
```

Num ditado de prosa, aceitável. Aqui o alvo declarado é **pt-BR técnico** — o
`initial_prompt` do dicionário existe para acertar `kubectl`, `gRPC`,
`Terraform`. Com esses tokens suprimidos, ninguém ditaria:

| ditado | o que se perde |
|---|---|
| `kubectl apply -f deploy.yaml` | `/`, e `-` no começo de palavra |
| `@decorator`, `#define` | `@`, `#` |
| `user_id`, `C++`, `x = 1` | `_`, `+`, `=` |
| `https://exemplo.com/api` | `:`, `/` |
| `<div>`, `a | b` | `<`, `>`, `|` |

A flag resolveria o sintoma cortando justamente o que o app existe para
transcrever. Foi **verificada no código do whisper.cpp v1.9.2**, não suposta.

**Alternativas.**

| Opção | Por que não |
|---|---|
| `--suppress-nst` / `suppress_nst` no motor | suprime a pontuação técnica — a tabela acima |
| Subir o `noSpeechThreshold` | o `no_speech_prob` da anotação é **baixo**; subir o limiar corta fala, não anotação |
| Lista de frases (`"[MÚSICA DE FUNDO]"`, `"[BLANK_AUDIO]"`, …) | é o conteúdo-adivinhado que o ADR-006 recusou, e quebra em qualquer idioma não previsto |
| Deixar passar, já que só aparece com áudio sem fala | foi colado no editor de alguém. É o R-09 na forma mais visível |
| Regex sobre o texto inteiro | descartaria `o pod (o que subiu) caiu`; a regra precisa ser por **frase** e por posição |

**Trade-offs.** Quem ditar *"abre colchete nome fecha colchete"* perde a frase:
chega como `[nome]` e é indistinguível de anotação. É raro, e a alternativa é
colar `[MÚSICA DE FUNDO]` dentro do código de alguém. Quem precisar do contrário
desliga `post.dropHallucinations` — e aí perde as duas regras, porque elas
respondem à mesma pergunta.

**O que a mutação pegou, e vale registrar.** Duas mutações sobreviveram à
primeira versão da suíte: remover a exigência de que a anotação **comece** a
frase, e mandar o limiar zero pelo caminho "sem frases". Em ambos os casos os
testes existentes passavam por acidente — todos os exemplos de ditado técnico
tinham texto *depois* do grupo, e o teste de limiar zero usava a anotação
sozinha, onde os dois caminhos dão o mesmo resultado. Ver
[TESTES.md](TESTES.md).

---

## ADR-013 — App com janela por `go build`, e a raiz dos assets montada em `frontend`

**Contexto.** A primeira tentativa de abrir o app com janela numa máquina
Windows encontrou cinco defeitos em sequência, cada um escondido pelo anterior.
O CI estava verde em todos: ele compilava o app com janela e nunca o abria, e os
testes de interface servem `frontend/` direto do disco, não o que o binário
embute.

| Sintoma | Causa |
|---|---|
| caixa *"Wails applications will not build without the correct build tags"* | o build passava só `-tags wails` |
| `index.html not found` | o Wails usa como raiz a pasta onde acha um `index.html` e escolheu `main/`; o middleware então pedia `main/main/index.html` |
| CSS e ponte da janela respondendo 404 | `shared/` ficava fora dessa raiz |
| ícones ausentes | `shared/icons.js` não estava no `go:embed` |
| `CoInitialize has not been called`, e o pop-up preso | o COM vale por thread, e a do pop-up nunca o inicializava |
| processo encerrado com `0x8007139F` | as duas janelas usavam a mesma pasta do WebView2 com opções diferentes |

**Decisão.**

1. O app com janela é compilado por `go build -tags desktop,production,wails`,
   no `build.ps1` e no CI. O CI reprova o binário que contiver a mensagem do
   stub do Wails.
2. `frontend.JanelaPrincipal()` entrega à janela principal um `fs.FS` com
   `main/` na raiz e `shared/` no mesmo lugar. Um teste segue cada `href`, `src`
   e `import` das duas páginas sobre a árvore **embutida**, sem a tag `wails`.
3. A thread do pop-up chama `CoInitializeEx` em apartamento de thread única.
4. O pop-up guarda os dados do WebView2 em `webview2-popup`, separado de
   `webview2`.

**Alternativas.**

| Opção | Por que não |
|---|---|
| CLI do Wails (`wails build`) | exige `wails.json` e a estrutura de projeto dele, que o repositório não tem, e mais uma ferramenta com versão para fixar |
| Manter o middleware e corrigir só o caminho | o Wails já trocou a raiz antes de o middleware rodar; `shared/` continuaria inacessível |
| Mover o HTML da janela para a raiz de `frontend/` | mistura os arquivos de uma janela com a pasta que as duas dividem, e obriga a mexer no arcabouço dos testes de interface |
| Passar ao pop-up os mesmos argumentos que o Wails usa | acopla o pop-up a um detalhe interno do Wails: uma atualização que mude os argumentos volta a derrubar o app |

**Trade-offs.**

- Sem o CLI, o executável sai **sem manifesto, ícone e metadados de versão**, que
  [RELEASE.md](RELEASE.md) conta como mitigação do SmartScreen. Precisa ser
  resolvido antes de publicar um release.
- Duas pastas do WebView2 significam dois grupos de processos do navegador. O
  consumo extra de memória não foi medido.
- A verificação do CI pega a falta de `production`. Faltar só `desktop` passa:
  nenhuma restrição de build do Wails v2.17.1 usa essa tag, que fica por ser a
  que a documentação dele manda passar.
- A pasta separada **não tem teste automatizado**: a recusa só aparece com as
  duas janelas abertas no mesmo processo, e foi verificada abrindo o app.

**Ainda aberto.** O `go-webview2` encerra o processo em quase todo erro do
controle, e quando o ambiente não sobe o `Embed` espera para sempre. O pop-up,
portanto, **não é** opcional como o código pretende: uma falha dele pode travar a
goroutine ou derrubar o app. O `release.yml` continua publicando o app sem
janela e sem captura.

**Revisar se.** O Wails atualizar a forma de escolher a raiz dos assets, ou o
projeto passar a usar o CLI para empacotar.
---

## ADR-014 — O encoder vai do tamanho do áudio, e `threads` é do processo

**Contexto.** Primeira medição de latência com voz real, i5-1235U, `ggml-small`,
CPU: **2,7 a 4,5 s de áudio levando 13,9 a 16,2 s**. A meta do
[BENCHMARK.md](BENCHMARK.md) é p95 abaixo de 4 s. Nessa distância, o app não tem
razão de existir — é mais rápido digitar.

A investigação achou **dois ajustes que não faziam nada** e **uma alavanca que
não existia no código**.

### `whisper.threads` estava morto nos dois caminhos

Isto é a quinta ocorrência do padrão que as varreduras anteriores vinham
eliminando — e a primeira dupla:

| caminho | o que acontecia |
|---|---|
| `supervisor.go` | passa `--threads` só quando `> 0`; o padrão é `0`, então **nada era passado** |
| `client.go` (`buildForm`) | mandava um campo `threads` no multipart — que **não está** na lista de campos que o `whisper-server` aceita, e era descartado em silêncio |

E `config.go` prometia `NumCPU/2`. O resultado real: o motor subia com o padrão
dele, `min(4, NumCPU)` = **4 threads numa máquina de 12**. Medido: 4 threads dão
15,3–16,2 s onde 12 dão 12,3–12,8 s.

**Havia teste afirmando o campo morto**, e ele passava: o servidor de teste lê
qualquer campo que chegue, então o teste verificava o nosso lado de um contrato
que o outro lado não honra. Esse é o modo de falha que um servidor falso
permissivo cria, e vale lembrar dele.

**A correção não inventa um padrão novo**, de propósito. Os números desta
máquina não apontam um vencedor óbvio — 12 é o melhor, 10 é o **pior** (16,4–20,3
s), e `NumCPU/2` = 6 é medíocre (14,8–15,1). O 10 ser pior que o 8 **e** que o 12
é a assinatura de um CPU híbrido: o i5-1235U tem 2 núcleos de desempenho e 8 de
eficiência, e a contagem de threads não diz em quais eles caem. Além disso as
medições foram com o motor sozinho, sem captura concorrente.

Então: `0` passou a significar, e a dizer, **"deixa o motor decidir"**; quem
quiser 12 põe 12 na configuração e agora funciona. O padrão certo fica para
depois de medir sob carga real.

> O Arara-voice usa `NumCPU − 2`, com o raciocínio explícito de *"sobram 2 para o
> microfone e o resto do sistema"*, medido em Ryzen 5 5500 e Apple Silicon —
> ambos homogêneos. Nesta máquina essa fórmula daria exatamente 10, o pior valor
> medido. É um bom argumento com um resultado ruim aqui, e por isso não foi
> copiado.

### O encoder processava 30 s para transcrever 3 s

Esta é a alavanca, e ela simplesmente não existia no código: **nunca enviávamos
`audio_ctx`**.

O encoder do whisper processa sempre uma janela de 30 s. O tensor de entrada do
mel é dimensionado `2*n_ctx` (`whisper.cpp`, `whisper_build_graph_conv`), e
`n_ctx` vale 1500 por padrão. Um ditado de 3 s paga pelos outros 27 s de
silêncio — na convolução **e** em cada camada de auto-atenção.

E o custo é praticamente **linear** nesse número. Medido nesta máquina, 4,3 s de
fala, 4 threads:

| `audio_ctx` | fração de 1500 | tempo | fração do cheio |
|---|---|---|---|
| 1500 (cheio) | 1,000 | 15,75 s | 1,000 |
| 768 | 0,512 | 8,15 s | **0,517** |
| 512 | 0,341 | 5,20 s | **0,330** |

Três pontos, três coincidências.

**Uma posição = 320 amostras = 20 ms**, de `WHISPER_CHUNK_SIZE` (30 s) dividido
por `n_audio_ctx` (1500), a 16 kHz. Então a fórmula é a duração em posições mais
uma folga:

```go
min(len(samples)/320 + 64, 1500)
```

**A margem é aditiva, não proporcional.** As 64 posições são 1,28 s de folga
fixa, que serve igualmente bem para um ditado de 2 s e para um de 20 s. Uma
margem percentual daria folga de menos justamente no curto, que é onde uma cauda
cortada apareceria primeiro.

**O risco, e por que a folga existe:** o whisper.cpp valida **só o limite de
cima**. Não há aviso para valor pequeno demais — áudio além do que `2*n_ctx`
cobre não está na saída do encoder, e a cauda do ditado pode sumir **em
silêncio**. O campo interno chama-se `exp_n_audio_ctx`, "exp" de experimental.

**Alternativas.**

| Opção | Por que não |
|---|---|
| Fixar `audio_ctx` num valor pequeno (512, por exemplo) | 512 cobre 10,24 s; um ditado mais longo perde a cauda sem erro. E para um ditado de 4 s ainda é 2,5× mais contexto que o necessário |
| Margem proporcional (duração × 1,3) | folga de menos no curto, de sobra no longo |
| Arredondar para múltiplo de 4, como o Arara | lá é exigência da **GPU**: o Metal aborta com `GGML_ASSERT(nb01 % 8 == 0)`. Em CPU não existe, e eles anotam que poucas posições a mais já mudam o texto de um trecho. Volta a importar se este projeto usar GPU |
| Baixar o modelo em vez de encurtar o contexto | troca qualidade por velocidade; isto não troca nada observável (ver abaixo) |
| Não mexer e aceitar 15 s | é o estado que motivou este ADR |

**Trade-offs.** `audio_ctx` **muda o texto** — é parâmetro de inferência, não de
desempenho puro. A qualidade com contexto proporcional não foi medida *neste
projeto*; a saída é `whisper.audioContext = 1500`, que restaura o comportamento
antigo sem recompilar.

> **Evidência de terceiros, e ela é boa.** O Arara-voice usa exatamente esta
> fórmula em produção (`WhisperTranscriber.audioCtx`), e lá está medida: 9,5 s de
> fala, contexto cheio 16,5 s contra 5,0 s com contexto proporcional, **mesmo
> texto**. Não é medição nossa, mas é de quem rodou com usuários.

### O que isto não resolve

Extrapolando a linearidade, um ditado de 4 s com `audio_ctx` de 200 cairia para
~2,1 s a 4 threads. Mas a extrapolação vem de pontos entre 512 e 1500, e existe
um piso que não encurta: a ida e volta HTTP, o cálculo do mel e os passos do
decodificador, que dependem do número de tokens gerados.

E a latência que o usuário **sente** continua sendo a espera inteira, porque o
ditado só é transcrito depois que a tecla é solta. Cortar nas pausas e
transcrever durante a fala é a camada seguinte, e é a que o Arara usa para pôr
a fala na tela ~2 s depois de dita (contra ~8,5 s sem isso). Fica para outra
decisão.

---

## ADR-015 — Ícone, manifest e metadados num `.syso` commitado

**Contexto.** O executável não tinha **nada** de recurso do Windows: sem ícone
(a janela e a barra de tarefas mostravam o genérico), sem metadados de versão
(a aba Detalhes das Propriedades vinha vazia) e — o que importa de verdade —
**sem manifest**.

A falta do manifest é consequência direta do [ADR-013](#adr-013--app-com-janela-por-go-build-e-a-raiz-dos-assets-montada-em-frontend).
Trocar o `wails build` por `go build` manteve o que aquela decisão prometia: o
app compila sem o CLI do Wails. O que passou despercebido é que o `wails build`
também **injetava um manifest**, e o Wails depende dele: não há chamada a
`SetProcessDpiAwareness` em lugar nenhum do framework — a consciência de DPI
vem do manifest ou não vem. Sem ele o processo é DPI-unaware, e o Windows
estica o bitmap da janela em qualquer tela acima de 100% de escala.

É o mesmo padrão que este documento já registra em outros cinco lugares:
**contrato cumprido nas pontas, morto no meio**. O build funcionava; o que o
build deixava de fazer, ninguém tinha escrito.

**Decisão.** Um `.syso` com os três recursos, gerado pelo
[goversioninfo](https://github.com/josephspurrier/goversioninfo) v1.7.0 e
**commitado** em `cmd/lunna-speak/resource_windows_amd64.syso`.

### O ícone sai da marca, não de uma cópia dela

`scripts/make-icon.mjs` abre o Chromium que os testes de interface já exigem,
**importa `marca()` de `frontend/shared/icons.js`** e fotografa o resultado em
nove tamanhos. A cor vem do token `--accent` de `shared/base.css`.

Um `.ico` desenhado à parte seria uma segunda cópia da geometria, e as duas
sairiam de sincronia no primeiro ajuste — com o agravante de que ninguém
percebe: o ícone do executável é a última coisa que alguém olha. Assim ele não
*pode* divergir da marca, porque ele **é** a marca.

### O id do recurso: 32512, e isso não é detalhe

O `winc` do Wails faz duas coisas com ícone, e só uma funciona aqui:

| chamada | id | resultado |
|---|---|---|
| `NewIconFromResource(hInst, AppIconID)` em `window.go` | **3** | falha — não há `RT_GROUP_ICON` com esse nome |
| `LoadIconWithResourceID(hInst, IDI_APPLICATION)` em `RegisterClass` | **32512** | é o ícone da classe da janela: barra de título, Alt+Tab, barra de tarefas |

O comentário do `winc` diz que "a ferramenta de recursos atribui ao app.ico o
id 3", o que vale para o `rsrc` invocado do jeito que ele descreve — **não**
para o goversioninfo, cuja sequência dá id 1 ao manifest, 2 ao primeiro grupo
de ícones e 3 em diante aos ícones individuais. O grupo nunca cai no 3.

Por isso o `versioninfo.json` usa **`ApplicationIconPath`** e não `IconPath`:
só o grupo 32512 é escrito, que é o único que alguém lê. De quebra, o recurso
caiu de 41 KB para 22 KB, porque `IconPath` + `ApplicationIconPath` gravariam
as nove imagens **duas vezes**.

Isto foi conferido lendo a árvore de recursos do `.exe` compilado, não pelo
que a documentação promete.

### Por que o `.syso` é commitado

É um binário no repositório, e isso tem custo. A alternativa — gerar no
`build.ps1` — deixaria `go build ./cmd/lunna-speak` produzindo um executável
sem ícone e **sem consciência de DPI**, quebrando na prática o que o ADR-013
promete: que o app com janela sai de um `go build` puro.

A versão nos metadados é o preço: o arquivo commitado diz `0.0.0.0`. O
`build.ps1` regenera com a versão real **somente quando `-Version` vem
explícito**, que é o caminho do release. Sem essa condição toda compilação do
dia a dia deixaria o arquivo modificado na árvore de trabalho.

Falhar ao regenerar **não** derruba o build: sem rede o `go run` não baixa a
ferramenta, e um executável com metadados `0.0.0.0` é melhor que nenhum
executável. Sai um aviso dizendo o que ficou para trás.

### O que o manifest tem, e o que ficou de fora

| | |
|---|---|
| `dpiAwareness permonitorv2,permonitor` + `dpiAware true/pm` | o motivo de tudo isto |
| Common-Controls 6.0 | o Wails chama `InitCommonControlsEx`; sem a dependência vêm os controles da versão 5 |
| `requestedExecutionLevel asInvoker` | sem elevação |

Dois ficaram **deliberadamente de fora**:

- **`<compatibility>` com os GUIDs de `supportedOS`.** Não compraria nada: o
  Wails descobre a versão do Windows **lendo o registro**
  (`internal/system/operatingsystem/version_windows.go`), não `GetVersionEx`.
  Seria mais uma lista de GUIDs para envelhecer.
- **`activeCodePage=UTF-8`.** Mudaria a página de código ANSI do processo
  inteiro, inclusive para o cgo do miniaudio, e não há como verificar esse
  efeito fora do Windows. Mudança de comportamento não entra às cegas.

- **`uiAccess="true"`** seria a saída para o R-02 (a colagem não alcança
  janelas elevadas) e exige binário assinado em diretório seguro. Sem
  certificado, o Windows recusa iniciar o processo.

### A consequência que o manifest trouxe: o pop-up encolhia

Tornar o processo DPI-aware não é só ganhar nitidez — é **assumir** a conta que
o Windows fazia sozinho.

| | antes (DPI-unaware) | depois (per-monitor v2) |
|---|---|---|
| janela principal | 980×640 lógicos, esticados pelo SO · borrada | o Wails chama `SetSize` → `scaleWithWindowDPI` · nítida |
| pop-up | 440×132 lógicos, esticados pelo SO · borrado, **tamanho certo** | 440×132 **físicos** · nítido, **um terço menor a 150%** |

A janela principal estava coberta: o `winc` já escalava, e com o processo
DPI-unaware `GetWindowDPI` devolvia 96, então aquela conta era um no-op que
passou a valer sozinha. O pop-up é janela Win32 nossa (ADR-001) e não tinha
conta nenhuma.

Por isso `escalarPorDpi` entrou junto, e o tamanho é recalculado **a cada
exibição**, não fixado na criação: o `j.tamanho` passou a ser lógico, e o
físico sai do DPI do monitor sob o cursor — que é outro quando a pessoa muda
de tela (R-17). O `GetDpiForMonitor` sai do **mesmo `HMONITOR`** que a área
útil, e não de uma segunda chamada, porque o cursor pode andar no meio.

O WebView2 não precisa de ajuda por dentro: ele detecta a escala do monitor e
aplica em `RasterizationScale`, então o documento continua medindo 440×132 em
pixels de CSS. O que ele **não** faz é reposicionar o controle quando a janela
hospedeira muda de tamanho — daí `mostrar` devolver se o tamanho mudou, para
quem chama pedir `Resize()`.

### O que isto não cobre

- **ARM64.** O sufixo `_windows_amd64` é o que mantém o `.syso` fora do build
  de Linux; um Windows ARM64 compilaria sem recurso nenhum. Não é alvo hoje.
- **`lunnactl.exe`** continua sem ícone: é um programa de console, e DPI e
  ícone de janela não se aplicam.
- **O `SetupIconFile` do Inno Setup não foi verificado.** O `.ico` guarda as
  imagens em PNG (é o que todo gerador faz, e sem isso uma entrada de 256px
  sozinha passaria de 250 KB), e não consegui confirmar na documentação nem no
  código do Inno que o compilador aceita entradas PNG-comprimidas. A
  documentação dele *recomenda* incluir 256×256, o que só é praticável com
  PNG — mas isso é inferência, não verificação. Se o ISCC recusar, o passo
  "Empacotar instalador" falha de forma barulhenta, no release, e a saída é
  apagar a linha `SetupIconFile`.

### Correção: o manifest entrou como XML inválido

Três comentários do manifest tinham `--`, que o XML proíbe dentro de
comentário. O build não avisa, e o Windows recusa iniciar o processo
("configuração lado a lado incorreta", evento `SideBySide` no log do sistema):
o executável saído deste ADR **não abria**. O CI compila o `.exe` e não o
executa. `assets/windows/manifest_test.go` agora reprova XML inválido e `.syso`
defasado em relação ao fonte.

Com a tag `malgo`, o linker do MinGW junta o manifest padrão dele ao nosso e
avisa `.rsrc merge failure: multiple non-default manifests`. O app abre mesmo
assim, e o processo em execução se declarou ciente de DPI por monitor. O aviso
fica sem tratamento.


---

## ADR-016 — A barra de título segue `ui.theme`, com a paleta conferida contra o CSS

**Contexto.** A janela do Wails estava com `Theme` em `SystemDefault`, que é o
valor zero. Então a barra de título nativa seguia o Windows enquanto o
**conteúdo** seguia `ui.theme`: com o sistema no claro e `ui.theme = "dark"`, a
janela abria com barra clara e corpo escuro.

**Decisão.** `internal/adapters/wintheme` traduz `ui.theme` para o `Theme` e o
`CustomTheme` do Wails, que aplica as cores por `DwmSetWindowAttribute`
(`DWMWA_CAPTION_COLOR`, `DWMWA_TEXT_COLOR`, `DWMWA_BORDER_COLOR`). Não há Win32
escrito à mão aqui — o framework já faz a chamada.

| | barra | texto | borda |
|---|---|---|---|
| ativa | `--bg` | `--fg` | `--border-strong` |
| inativa | `--bg` | `--fg-subtle` | `--border` |

**A cor da barra não muda com o foco**; quem muda é o texto, como o próprio
Windows faz. Uma barra que troca de cor ao perder o foco chama mais atenção que
a janela que acabou de ganhá-lo. A borda é o sinal de foco que sobra.

### Os doze campos, e por que nenhum pode ficar em branco

O `ThemeSettings` tem doze campos: claro/escuro × ativo/inativo × barra/texto/
borda. O Wails escolhe o par a cada mudança de foco — inclusive quando `Modo`
devolve `SystemDefault`, caso em que só o registro do Windows decide.

Deixar um campo em branco **não** significa "padrão": zero é **preto**. O valor
do DWM para "deixe como estava" é `0xFFFFFFFF`. Seis campos `Inactive` zerados
dariam uma barra preta toda vez que a janela perdesse o foco — e só aí, que é
justamente quando ninguém está olhando para ela. Um teste reprova se algum
campo for zero.

### O pacote não tem build tag, e isso é de propósito

`wails/v2/pkg/options/windows` é só declaração de tipos: sem restrição de
plataforma e sem cgo (conferido compilando em Linux). Atrás da tag `wails` o
código ficaria onde o CI só faz build cruzado e **não roda teste**. Fora dela,
os testes rodam no job de sempre.

### A duplicação da paleta é segurada por teste

As cores são literais em Go, e `base.css` diz que ele é a única fonte da
paleta — logo isto é uma segunda fonte. É o tipo de divergência que ninguém
percebe, porque a barra de título é nativa: não aparece em teste de interface
nem em captura de tela.

O que torna a duplicação segura é o teste, que **lê `base.css` do embed** (o
arquivo que vai no binário) e confere cada campo contra o token
correspondente. Mudar a paleta no CSS sem mudar no Go reprova. O teste também
exige que cada seletor apareça **uma** vez: se um dia houver dois blocos
`:root`, ele para em vez de dar um veredito sobre o bloco errado.

### Onde isto não vai funcionar: Windows 10

O Wails libera as cores customizadas a partir do build **17763** (Windows 10
1809), e isso está errado: `DWMWA_CAPTION_COLOR` só existe no **Windows 11**
(build 22000). Em Windows 10 o `DwmSetWindowAttribute` falha, e o Wails
**descarta o erro** (`if ret != 0 { _ = err }`): a barra continua a do sistema,
sem nenhum aviso.

Não há contorno barato. Pintar a barra em Windows 10 exigiria janela sem
moldura com barra desenhada em HTML, e junto vêm arrastar, maximizar, menu de
sistema, snap layouts e o botão de fechar — tudo reimplementado. Fica
registrado em `docs/RISCOS.md`, R-18, e não é motivo para desfazer a mudança:
em Windows 11 ela funciona, e em Windows 10 nada piora.

**Gatilho de revisão:** o Wails corrigir o limite de versão, ou o app passar a
ter barra de título própria por outro motivo.

---

## ADR-017 — Instância única por mutex nomeado, antes do `bootstrap`

**Contexto.** Nada impedia abrir o app duas vezes, e fechar a janela só a
esconde (`HideWindowOnClose`). Reabrir era o caminho natural para ter a janela
de volta, e cada reabertura criava um processo com o próprio `whisper-server`.
Foram encontradas **cinco** instâncias numa máquina de 12 GB, somando 5,6 GB de
memória confirmada só nos motores. O efeito disso na latência não foi
demonstrado: num teste curto, cinco motores carregados não mudaram a mediana e
atrasaram apenas o primeiro pedido, em cerca de 0,6 s.

**Decisão.** `internal/adapters/instancia` toma um mutex nomeado
(`Local\lunna-speak`) no `main`, **antes** do `bootstrap`. A segunda abertura
sinaliza um evento nomeado, cede o direito de primeiro plano
(`AllowSetForegroundWindow`) e sai com sucesso. A primeira, no build com
janela, responde com `WindowShow`; no headless, o sinal é ignorado.

**Alternativas rejeitadas.**

- `SingleInstanceLock` do Wails: só age dentro do `wails.Run`, depois que o
  `bootstrap` já iniciou o motor, então a segunda abertura começaria a carregar
  o modelo antes de sair. Ele também encerra com `os.Exit`, sem rodar os
  `defer`, e não cobre o headless.
- Mutex sem aviso: a segunda abertura sairia calada, e quem escondeu a janela
  no X ficaria sem como trazê-la de volta.
- Arquivo de trava: sobra no disco depois de uma queda e exige decidir se o
  dono ainda vive. O mutex o Windows libera sozinho.

**Trade-offs.**

- Win32 escrito à mão para algo que o framework oferece em parte.
- A trava vale por sessão de usuário e ignora `--data-dir`: duas cópias com
  dados diferentes não rodam juntas.
- Uma instância travada impede abrir outra até ser encerrada no Gerenciador de
  Tarefas.
- O ciclo "esconder, reabrir, minimizar" foi conferido no executável com um
  script descartável; o teste automatizado cobre a trava e o aviso, não a
  ligação com a janela.

---

## ADR-018 — Ícone na bandeja em Win32 próprio

**Contexto.** Fechar a janela só a esconde (`HideWindowOnClose`), porque o
ditado vive no atalho global. Não havia ícone na bandeja nem item "Sair": não
encontramos na interface um caminho para encerrar o app além do Gerenciador de
Tarefas. `ui.startMinimized` falava em subir "apenas na bandeja", que não
existia.

**Decisão.** `internal/adapters/tray` cria uma janela Win32 oculta, em thread
própria, e registra o ícone com `Shell_NotifyIconW`. O clique esquerdo e o item
"Abrir" mostram a janela principal; "Sair" chama `runtime.Quit`. O ícone é
reposto quando o Explorer reinicia (`TaskbarCreated`). O processo espera a
remoção do ícone, por até 2 s, antes de sair. Falha na bandeja não derruba o
ditado.

**Alternativas rejeitadas.**

- Biblioteca de systray: traz dependência e um segundo laço de janela, com
  ciclo de vida próprio, ao lado do do Wails.
- Botão "Sair" dentro da janela: exige reabrir a janela para encerrar, e não
  mostra que o app está rodando.
- Fazer o X encerrar o app: um clique lido como "minimizar" desligaria o
  ditado.

**Trade-offs.**

- Mais Win32 escrito à mão para manter.
- Os testes cobrem as mensagens, o menu e a chamada ao shell. O desenho do
  menu na tela e a ligação com a janela do Wails são conferidos à mão.

---

## ADR-019 — Capturar o atalho com os atalhos globais suspensos

**Contexto.** O atalho era digitado como texto (`ctrl+alt+space`). Capturar a
combinação apertada exige que as teclas cheguem à janela, mas um atalho
registrado com `RegisterHotKey` é consumido pelo Windows: apertar o atual
iniciaria um ditado.

**Decisão.** A tela chama `PauseHotkeys` ao começar a captura e
`ResumeHotkeys` ao terminar, por combinação, Esc, perda de foco ou 10 s. O
serviço religa sozinho após 15 s. A combinação capturada é salva na hora. A
tecla é identificada por `keyCode`, que no WebView2 é o virtual-key do Windows.

**Alternativas rejeitadas.**

- Capturar no backend com um gancho de teclado de baixo nível: leria todas as
  teclas do sistema, o tipo de comportamento que antivírus sinaliza (R-04).
- Capturar sem suspender: o atalho atual não poderia ser escolhido de novo e
  dispararia o ditado durante a captura.
- Suspender sem prazo: uma falha da tela deixaria o app sem atalho.

**Trade-offs.**

- Durante a captura não há como ditar.
- Combinações reservadas pelo Windows ou tomadas por outro programa podem não
  chegar à janela.
- Continua obrigatório ao menos um modificador.

---

## ADR-020 — Modo alternado como opção, com pergunta no limite

**Contexto.** O ADR-008 descartou o acionamento por alternância porque o
requisito era segurar e falar. Em ditados longos, segurar a combinação cansa.

**Decisão.** `hotkeys.mode` escolhe entre `hold` (padrão) e `toggle`. No
alternado, um toque começa e outro transcreve. Ao atingir
`audio.maxSegmentSeconds`, a gravação para, o microfone é solto e o estado
`awaiting` guarda o áudio até o usuário responder: o atalho de ditado
transcreve, o de cancelar descarta. A pergunta aparece no pop-up.

**Alternativas rejeitadas.**

- Descartar no limite: perde a fala de quem estava ditando de propósito.
- Transcrever e colar no limite: pode colar conversa do ambiente na janela em
  foco de quem esqueceu o microfone ligado.
- Botões no pop-up: ele não aceita clique, porque tiraria o foco da janela de
  destino (R-01).
- Janela de diálogo: rouba o foco e perde o destino da colagem.

**Trade-offs.**

- Sem resposta, o app fica aguardando, com o áudio em memória, até o usuário
  responder ou encerrar.
- O modo alternado exige o atalho de cancelar.
- Sem pop-up (WebView2 ausente), a pergunta só aparece como "aguardando" na
  janela principal.
- O release do ADR-008 continua sendo detectado, e é ignorado neste modo.

