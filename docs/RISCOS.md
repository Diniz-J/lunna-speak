# Riscos técnicos e questões abertas

Ordenado por **impacto × probabilidade**. Cada risco traz a mitigação que já
está na arquitetura e o sinal que indicaria que ele se materializou.

## Riscos altos

### R-01 — O pop-up não conseguir ficar sem foco com o WebView2

**Impacto: crítico.** Se o pop-up roubar o foco, o `Ctrl+V` vai para o próprio
app em vez de para o editor do usuário — a função principal para de funcionar.

`WS_EX_NOACTIVATE` impede a **janela** de ativar, mas o WebView2 é um processo
separado que pode tentar tomar o foco por conta própria, especialmente se o
documento tiver qualquer elemento focável.

**Mitigação:** o documento do pop-up (`frontend/overlay/`) não contém nada
focável — sem `input`, `button`, `a`, `[tabindex]`. Está escrito em comentário no
próprio HTML, porque é o tipo de regra que alguém quebra sem perceber ao
adicionar um botão de fechar.

**Plano B registrado:** desenhar o pop-up com GDI/Direct2D em Go, sem WebView
(ADR-001). Elimina o risco e ~40 MB de RAM, ao custo de escrever a onda de
frequência a mão.

#### MEDIDO em 25/11/2026, Windows 11, sessão gráfica real

O experimento de [`prototypes/popup-sem-foco/`](../prototypes/popup-sem-foco/)
foi executado. Duas rodadas, e elas não dizem a mesma coisa — a diferença entre
elas é o resultado.

**Rodada 1, com um controle `EDIT` dentro do pop-up e colagem ponta a ponta:**

| Estágio | Foreground | Janela nossa ativa | `WM_ACTIVATE` | Veredito |
|---|---|---|---|---|
| 1 — pop-up nu | intacto | 0 | 0 | passou |
| 2 — com `EDIT` dentro | intacto | 0 | 0 | passou |
| 3 — **depois do `Ctrl+V`** | intacto | 0 | 0 | **passou** |
| 4 — depois de cliques no pop-up | mudou | `0x202b8` | 1 | **falhou** |

E, confirmado a olho: o marcador `[lunna-proto-1795613525]` **apareceu na janela
de destino** (o prompt do PowerShell). Nenhuma medição programática cobre isso,
e é o sinal que importa.

**Rodada 2, idêntica mas SEM o `EDIT` (`-stage2=false`), com 3 cliques no
pop-up:** todos os estágios passaram. Os 3 cliques foram recusados com
`MA_NOACTIVATE`, `WM_ACTIVATE` ficou em 0 e o foreground não se moveu.

#### O que isso estabelece, e o que impõe

**A premissa do ADR-001 se sustenta.** Com `WS_POPUP` +
`WS_EX_NOACTIVATE｜TOPMOST｜TOOLWINDOW｜LAYERED`, o pop-up aparece sobre a janela
do usuário sem roubar o foco, e o `SendInput(Ctrl+V)` entrega o texto no destino
certo com o pop-up visível. O plano B (GDI/Direct2D) **não** é necessário por
este motivo.

**Mas apareceu uma restrição nova, que não estava no desenho:** clicar em
conteúdo **focável** dentro do pop-up o ativa, apesar do `MA_NOACTIVATE`. A
comparação entre as duas rodadas isola a causa: a mesma janela, com os mesmos
estilos e o mesmo `MA_NOACTIVATE`, passa sem o `EDIT` e falha com ele.

O mecanismo provável — e isto é **hipótese, não medição** — é que
`MA_NOACTIVATE` barra a ativação pelo *mouse*, enquanto o controle filho chama
`SetFocus` em si mesmo ao ser clicado, e `SetFocus` num filho ativa a janela de
topo por outro caminho.

**Consequência de projeto, agora obrigatória:** o pop-up é **não interativo**.
Nada focável dentro dele, e `WS_EX_TRANSPARENT` no estilo para o clique
atravessar para a janela de baixo — assim a situação do estágio 4 deixa de ser
alcançável pelo usuário.

**O estágio 3 — o WebView2 dentro do pop-up — continua em aberto**, e agora se
sabe exatamente o que testar nele: se o HWND do WebView2, ao ser clicado,
ativa o pai como o `EDIT` ativou. `WS_EX_TRANSPARENT` no pai não
necessariamente protege um filho, porque o teste de acerto do filho é próprio.
Estágios 1, 2 e 3 verdes continuam sendo condição necessária, não suficiente.

> **25/11/2026 — o primeiro teste real não valeu.** O pop-up apareceu como um
> bloco branco, e clicar nele não tirou o foco do Bloco de Notas. O controle do
> WebView2 estava invisível, então o clique nunca teve como alcançá-lo: **isso
> não responde o estágio 3.**
>
> Corrigido o desenho (ADR-001), duas medições indiretas favorecem a premissa:
> mostrar o pop-up não mudou a janela em foco, e `WindowFromPoint` no centro
> dele devolve a janela de baixo. **Falta o clique real** com o pop-up
> desenhado, que é o que fecha o estágio.

### R-02 — UIPI: nada funciona contra janelas elevadas

**Impacto: alto.** Um processo não elevado não recebe atalhos globais nem
consegue `SendInput` quando a janela em foco pertence a um processo elevado.
Terminal como administrador, Gerenciador de Tarefas, instaladores: o app
simplesmente não funciona ali.

**Isso não é contornável** sem rodar o app elevado — o que exigiria UAC a cada
boot e daria ao app privilégio que ele não precisa para 99% do uso.

**Mitigação:** `FocusInfo` detecta `Elevated` **antes** de tentar colar e devolve
erro com explicação ("a janela em foco roda como administrador"). A diferença
entre "o app está quebrado" e "existe uma limitação do Windows, e aqui está
qual" é toda na mensagem.

A detecção é uma **comparação**, não um "é administrador?": lê o RID de
integridade do token do processo em foco e compara com o nosso. Isso importa
porque o UIPI bloqueia apenas na direção de baixo para cima — se o usuário
rodar o Lunna elevado, colar em outro processo elevado funciona, e o app não
deve recusar. Quando o token do alvo nega acesso, a resposta é "elevado": um
processo de integridade igual ou menor deixaria o token ser aberto, então a
própria negativa é o sinal. Testado no CI contra o próprio processo, nos dois
sentidos (`TestNivelDeIntegridadeDoProprioProcesso`,
`TestNaoSomosElevadosEmRelacaoANosMesmos`).

### R-03 — Latência acima do tolerável na máquina mediana

**Impacto: alto.** Se o ditado não for mais rápido que digitar, o app não tem
razão de existir. O `small` em CPU pode passar de 4 s de p95 em notebooks de
4 núcleos.

> **Primeira medição, e por que ela NÃO conta.** O primeiro ciclo real
> registrou `rtf=7.70` — 15,5 s para transcrever 2 s de áudio, mais de 7× o
> tempo real, muito acima do tolerável.
>
> **A entrada era um tom senoidal de 220 Hz**, não fala, e isso provavelmente
> infla o número por um mecanismo conhecido: quando a decodificação falha os
> portões de qualidade, o whisper **repete** com temperatura crescente —
> `0,0 → 0,2 → … → 1,0`, até **seis passagens** (`src/whisper.cpp`, a escada
> construída a partir de `temperature_inc`). Um tom puro falha esses portões.
> Seis passagens sobre um `rtf` de ~1,3 dariam ~7,7, que é o que apareceu; a
> aritmética fecha, mas isso é hipótese consistente, não medição isolada.
>
> O que fica registrado: **o número existe e não serve para decidir nada sobre
> latência de fala.** Mexer em `threads`, `beamSize` ou modelo com base nele
> seria otimizar contra um caso patológico. A medição que vale é com voz, e é
> a próxima.

> **Medição com voz real, e é ruim.** i5-1235U, `ggml-small`, CPU: **2,7 a
> 4,5 s de áudio levaram 13,9 a 16,2 s**, com um caso de 26,7 s. A meta é p95
> abaixo de 4 s.
>
> A investigação achou dois ajustes mortos e uma alavanca ausente — ver
> [ADR-014](DECISOES.md#adr-014--o-encoder-vai-do-tamanho-do-áudio-e-threads-é-do-processo).
> Em resumo: `whisper.threads` não chegava ao motor por nenhum dos dois
> caminhos (o motor rodava com 4 de 12 threads), e `audio_ctx` nunca era
> enviado, então o encoder processava uma janela de 30 s para transcrever 3 s.
> Medido nesta máquina, o tempo é praticamente **linear** no `audio_ctx`:
>
> | `audio_ctx` | tempo | fração do cheio |
> |---|---|---|
> | 1500 | 15,75 s | 1,000 |
> | 768 | 8,15 s | 0,517 |
> | 512 | 5,20 s | 0,330 |
>
> O caso de 26,7 s provavelmente é **cascata de fallback de temperatura** (o
> whisper repete a decodificação de 0,0 a 1,0, até seis passagens, quando os
> portões de qualidade falham). Hipótese, não medição.
>
> **O que ainda não foi medido:** a latência depois da correção, a qualidade com
> contexto proporcional, e o valor certo de `threads` sob carga real — num CPU
> híbrido a contagem de threads não diz em quais núcleos elas caem, e 10 threads
> mediu **pior** que 8 e que 12.

**Mitigação:** instrumentação desde o início (`domain.Metrics`,
`metrics.cycle`, `latency_ms` no banco) e o [plano de benchmark](BENCHMARK.md)
com metas numéricas e critério de aceitação explícito. Ajustes disponíveis sem
mudar arquitetura: `threads`, `beamSize = 0` (greedy), VAD recortando silêncio
das pontas, e a variante CUDA/Vulkan do binário.

**Sinal:** `metrics.cycle` com p95 acima de 4 s na configuração padrão.

### R-04 — Antivírus e EDR sinalizarem o app

**Impacto: alto** (bloqueia a instalação, e o usuário não investiga).
O conjunto "captura áudio + registra atalho global + injeta teclas + processo
filho + binário não assinado" é exatamente a assinatura comportamental de um
keylogger.

**Mitigações já tomadas:** polling de `GetAsyncKeyState` em vez de
`WH_KEYBOARD_LL` (ADR-008) — o app nunca vê teclas que não sejam o próprio
atalho, e é a diferença técnica real entre ele e um keylogger; metadados
preenchidos no executável; hashes publicados; código aberto.

**O que ainda falta:** assinatura de código. Ver
[RELEASE](RELEASE.md#3-smartscreen-o-problema-e-o-que-dá-para-fazer) — decidido
não assinar, com mitigação documentada, enquanto for portfólio.

## Riscos médios

### R-05 — Processo filho órfão

Um crash do app deixa um `whisper-server` consumindo 1–3 GB e segurando o
modelo. **Mitigação:** Job Object com `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`
(ADR-002); item D3 do checklist manual verifica no Gerenciador de Tarefas.

### R-06 — Restauração do clipboard perder conteúdo rico

Imagem ou HTML no clipboard antes do ditado pode não voltar por inteiro.
**Mitigação:** `Snapshot.Lossy` e aviso **uma vez** na UI (não a cada ditado).
Gerenciadores de clipboard (Ditto, `Win+V`) também registram o texto ditado —
comportamento conhecido, documentado, evitável com `output.method = type`.

### R-07 — `restoreDelayMs` errado para apps lentos

`Ctrl+V` é assíncrono: se a restauração acontecer antes de o app ler o
clipboard, ele cola o conteúdo **antigo**. 150 ms cobre o caso comum; um
Electron sob carga pode demorar mais. **Mitigação:** configurável, com piso de
50 ms na validação. Se virar relato recorrente, o próximo passo é observar
`WM_CLIPBOARDUPDATE`/`WM_RENDERFORMAT` para saber quando o destino leu, em vez
de adivinhar o tempo.

### R-08 — Conflito de atalho global

Outro programa já tem `Ctrl+Alt+Space`, e `RegisterHotKey` falha.
**Mitigação:** `ErrHotkeyConflict` traduzido, `TestHotkey` na UI para validar
antes de salvar, e o app sobe mesmo sem atalho (ditado pela janela principal
continua funcionando).

> **Materializado na primeira execução real**, na máquina de desenvolvimento,
> com o padrão de fábrica:
>
> ```
> level=ERROR msg="atalho nao registrado" acao=dictate combo=ctrl+alt+space
>   erro="o atalho ctrl+alt+space ja esta em uso por outro programa"
> level=WARN  msg="nenhum atalho ativo"
> level=INFO  msg="lunna-speak em execucao (headless); Ctrl+C para sair"
> ```
>
> A mitigação funcionou exatamente como desenhada: erro traduzido (não um
> código do Win32), degradação para "nenhum atalho ativo" em vez de queda, e o
> app seguiu de pé.
>
> O que o episódio mostra é **sobre o padrão, não sobre o código**: se
> `Ctrl+Alt+Space` está ocupado na primeira máquina em que o app rodou, a
> probabilidade deste risco é bem maior que "outro programa pode ter". Trocar
> o padrão de fábrica é uma decisão em aberto — qualquer combinação pode
> colidir, e a resposta boa talvez não seja outro padrão, mas a UI já
> *oferecer* uma alternativa livre quando o registro falha, em vez de só
> relatar. Fica registrado aqui porque é dado de campo, e não hipótese.

### R-09 — Qualidade em pt-BR técnico abaixo do útil

> **Materializado na primeira execução do ciclo completo**, e na forma mais
> visível que o risco tem: o app colou no editor um texto que ninguém falou.
>
> ```
> msg="ditado concluido" texto="[MÚSICA DE FUNDO] " audio_ms=2000
> ```
>
> O filtro de alucinação estava ligado e **correto** — o caso não era dele. A
> regra do `no_speech_prob` pega frase inventada sobre silêncio; uma anotação
> de evento sonoro tem `no_speech_prob` baixo, porque o modelo está confiante.
> Precisou de uma segunda regra, estrutural. Ver
> [ADR-012](DECISOES.md#adr-012--anotação-de-evento-sonoro-sai-pela-estrutura-e-o---suppress-nst-fica-de-fora),
> que também explica por que a flag `--suppress-nst` do motor, feita para isto,
> não serve aqui.
>
> O episódio diz algo sobre o risco em si: a entrada era um tom sintético, não
> fala. Com voz de verdade o modo de falha será outro, e ainda não foi medido.

O whisper erra `kubectl`, `gRPC`, `systemd`. **Mitigação:** dicionário em duas
frentes (`initial_prompt` + substituição textual) e `wer_terms` como métrica de
primeira classe no benchmark. **Risco do risco:** o `initial_prompt` enviesar o
modelo e piorar o português corrente — e é por isso que o conjunto de avaliação
tem 10 itens de controle **sem** termo técnico.

### R-10 — Memória do `large-v3-turbo`

1,5 GB de modelo + overhead do runtime passa de 3 GB de RSS. Em máquina de 8 GB
com IDE e navegador abertos, o sistema começa a paginar e a latência explode.
**Mitigação:** `small` como padrão; `MinRAMBytes` no catálogo para avisar antes
de baixar; o benchmark mede o custo real.

### R-11 — Mudança no `whisper-server` (contrato **e** linha de comando)

O projeto é ativo, e duas superfícies externas podem mudar entre releases: os
nomes dos campos do `/inference` e **o conjunto de flags da linha de comando**.

A segunda é a que mais dói, porque falha no boot: uma flag renomeada faz o
processo sair com erro de uso, e o usuário vê "o motor não subiu". Ela também é
a que **não foi possível verificar** ao escrever o supervisor — não há
`whisper-server.exe` neste ambiente, e inventar flags a partir de memória é
pior que assumir o risco em aberto. Por isso `buildArgs` passa apenas as flags
estáveis há várias versões do `whisper.cpp` (`--model`, `--host`, `--port`,
`--threads`, `--language`, `--beam-size`, `--no-gpu`), e nada além disso.

**Mitigação:**

- **`whisper.extra_args` na config** é a saída sem recompilar: qualquer flag
  nova, renomeada ou específica de release entra por ali, e o usuário (ou o
  próximo release do Lunna) não precisa de um build novo para contornar.
- Versão fixada em `fetch-whisper-server.ps1` — a atualização é uma decisão,
  não um acidente. E, desde a v1.9.2, é uma decisão **inevitável**: o
  whisper.cpp parou de anexar binário às tags `vX.Y.Z` (passaram a sair em
  tags `b*`), então não existe "atualizar para a última versão" — ver ADR-011.
  O script indexa os nomes de asset **por versão**, porque eles já mudaram de
  forma não derivável entre releases.
- `/health` checado no boot, e o `stderr` do processo guardado num *ring
  buffer* que vai para o `Hint` do erro: se a flag foi rejeitada, a mensagem do
  próprio binário aparece no diagnóstico em vez de "falhou".
- `parseResponse` isolado e testado contra JSON fixo — uma mudança de contrato
  no `/inference` quebra um teste, não a transcrição do usuário.
- **Conferido contra a v1.9.2** (a versão fixada, ver ADR-011): as sete flags
  que o supervisor monta — `--model`, `--host`, `--port`, `--threads`,
  `--beam-size`, `--language`, `--no-gpu` — todas existem no
  `examples/server/server.cpp` dessa release, e o `verbose_json` emite
  `no_speech_prob`. Isso vale para a versão fixada, e é o motivo de ela ser
  fixada: a conferência tem um alvo.
- **E conferido em execução, não só no código.** `lunnactl doctor` numa máquina
  Windows real subiu o processo com essa linha de comando, carregou o
  `ggml-small` e recebeu resposta no `/health`:

  ```
  motor de transcricao  OK  subiu em http://127.0.0.1:54240 (pid 13176), /health respondeu
  ```

  É o que fecha a parte deste risco que a leitura do código não fecha: uma flag
  pode existir no `--help` e ser rejeitada em combinação. O que ainda não foi
  exercitado é o `/inference` com áudio de verdade — o `doctor` para no
  `/health`.
- Uma recusa `4xx` do `/inference` (o sintoma típico de um **campo do
  formulário** renomeado) carrega a mensagem do próprio binário para o `Hint`
  do erro, com teste que falha se essa pista for perdida. Sem isso, o usuário
  veria apenas "o motor recusou o pedido".
- **Primeira tarefa ao integrar o binário real:** rodar
  `whisper-server --help` e conferir essas sete flags, uma por uma, antes de
  medir qualquer latência.

## Riscos baixos

| # | Risco | Mitigação |
|---|---|---|
| R-12 | WebView2 ausente em Windows 10 antigo | instalador avisa antes de instalar (item E3) |
| R-13 | Reamostragem linear degradar o WER em microfones de 48 kHz | isolada em `ResampleLinear`; o benchmark mede; troca por FIR é local |
| R-14 | `modernc.org/sqlite` ser lento com histórico grande | 1 inserção por ditado; FTS5 é o próximo passo (ADR-005) |
| R-15 | Perda de eventos de UI sob carga | política de backpressure testada; `CriticalLoss()` exposto no diagnóstico |
| R-16 | Múltiplas instâncias do app concorrendo pelo atalho | **pendente:** falta mutex nomeado no boot (ver Q-05) |
| R-17 | Monitores com DPI diferente desalinharem o pop-up | **mitigado:** desde o manifest (ADR-015) o tamanho é recalculado a cada exibição, pelo DPI do monitor sob o cursor |
| R-18 | Barra de título colorida não funcionar em Windows 10 | `DWMWA_CAPTION_COLOR` só existe no Windows 11; o Wails libera a partir do build 17763 e **engole o erro** — a barra fica a do sistema, sem aviso (ADR-016) |

---

## Questões abertas

### Q-01 — "Colar de novo" vai colar na própria janela do app

Ao clicar em "colar de novo" no histórico, a janela em foco é a do lunna-speak.
`PasteAgain` precisa ocultar/minimizar a janela principal e esperar antes do
`SendInput`, ou o texto vai para a própria UI. Quanto esperar, e se dá para
guardar a janela anteriormente em foco (`GetWindow(GW_HWNDNEXT)` ou um hook de
`WinEventProc`), é decisão de implementação ainda não tomada. Está anotado no
código, em `app.Service.PasteAgain`.

### Q-02 — Streaming de transcrição parcial

O contrato `transcript.partial` existe e a UI já sabe desenhar texto
provisório, mas o `whisper-server` no modo usado não faz streaming. Dá para
simular com janelas deslizantes (transcrever os últimos N segundos a cada M),
ao custo de inferência repetida — em CPU isso pode dobrar o consumo. **Decisão
adiada** até os números de latência do benchmark; se o p50 ficar abaixo de 1,5 s,
texto parcial deixa de ter valor.

### Q-03 — Vale um VAD por modelo (Silero) em vez de energia?

O VAD por energia basta para recortar silêncio das pontas em ambiente calmo. Em
ambiente ruidoso (ventilador, rua), o limiar fixo erra. Um modelo resolveria, ao
custo de mais um runtime (ONNX) e mais um download de peso — dobrando a
superfície de instalação. **Critério de decisão:** se os itens de ruído do
conjunto de benchmark mostrarem perda significativa com `trimSilence` ligado.

### Q-04 — Qual LLM local para o pós-processamento?

O guarda-corpo (`AcceptableRewrite`) e o `SystemPrompt` estão prontos, mas falta
escolher o modelo e medir se ele **de fato** melhora o texto. Candidatos:
Qwen2.5 3B Instruct, Llama 3.2 3B. Questão real: um modelo de 3B ocupa ~2 GB de
RAM junto com o whisper, e o ganho sobre "remover hesitações com regex" pode não
justificar. **Precisa de medição antes de implementar.**

### Q-05 — Instância única

Duas instâncias competiriam pelo atalho (a segunda falha com
`ErrHotkeyConflict` causado pela primeira, o que é confuso) e abririam dois
`whisper-server`. O padrão é um mutex nomeado (`CreateMutexW` com nome global) no
boot, trazendo a janela existente para frente. Não implementado; é trabalho
pequeno e bem delimitado.

### Q-06 — Assinatura de código

Decidido não assinar enquanto for portfólio
([RELEASE](RELEASE.md#3-smartscreen-o-problema-e-o-que-dá-para-fazer)). Se mudar,
o caminho mais provável é Azure Trusted Signing (~US$ 10/mês), que exige
identidade verificada. Reabrir quando houver usuários de fato.

### Q-07 — Modo prompt: o que exatamente ele faz com o texto?

Está decidido **quando** ele liga (executável em foco na lista
`promptModeApps`) e **onde** ele age (`postproc`, com acesso ao `FocusTarget`).
Falta decidir as regras: remover ponto final é claramente certo; remover
maiúscula inicial é discutível; converter "barra" em `/` e "menos menos" em `--`
é tentador e arriscado (quebra ditado de texto comum em um terminal).
**Proposta:** começar só com "sem pontuação final, sem maiúscula inicial" e
medir no benchmark antes de adicionar substituições de símbolo.

### Q-08 — Dois formatos de áudio para o histórico de depuração?

`history.storeAudio` existe e é `false` por padrão, por privacidade. Para
depurar "por que errou essa palavra", guardar o WAV seria útil. Faltam duas
decisões: retenção separada (dias, não 90) e aviso explícito na UI de que áudio
está sendo guardado. Enquanto isso, `text_raw` cobre a maior parte das dúvidas
sem guardar voz.
