# Estratégia de testes

Princípio: **o que dá para testar sem Windows, testa-se sem Windows.** O
ports/adapters existe para isso. O que sobra é uma lista curta e explícita de
verificações manuais — e ela está aqui, não na cabeça de ninguém.

```powershell
.\scripts\check.ps1          # gofmt, vet, build nativo e cruzado, testes
.\scripts\check.ps1 -Race    # inclui go test -race
```

---

## 1. O que é coberto por teste automatizado

### Testes de unidade sobre código puro

| Pacote | Cobre | Por que importa |
|---|---|---|
| `domain` | tabela de transições, `Busy()`, cadeia de erros com `Hint` | a máquina de estados é o coração; transição inválida tem de ser **erro**, não no-op |
| `dsp` | RMS, pico, clipping, escala em dB, FFT, bandas logarítmicas | o teste alimenta uma senoide de 1 kHz e verifica que o pico cai no terço médio das 24 bandas; silêncio dá bandas zeradas |
| `config` | padrões válidos, agregação de problemas, parser de combo, round-trip do store, arquivo corrompido | validação é a primeira linha de defesa contra "o app não liga" |
| `events` | política de backpressure, `Seq` monotônico, concorrência, `Notify` não bloqueante | 30 eventos/s é onde um bug de fila aparece |
| `hotkey/win32` | `ParseCombo` e `Describe` | o parser é puro: roda em Linux e cobre o que o usuário digita errado |
| `audio/wasapi` | `DownmixToMono`, `ResampleLinear` | conversões puras, fora da tag `malgo`; o adaptador completo tem testes próprios sob a tag — ver abaixo |
| `whisper` | `EncodeWAV` (cabeçalho, clamp), `parseResponse`, e o cliente HTTP contra `httptest` | o formato do WAV e o JSON do servidor são contratos externos |
| `app` (`Service`) | `GetConfig`/`SetConfig` com patch parcial, `TestHotkey`, `SelectModel` | é a superfície que a UI inteira consome |
| `models` | catálogo, `Verify` com hash certo/errado, `States`, recusa de modelo sem hash, e o **download com retomada** contra `httptest` | integridade de 500 MB não se confere "no olho" |
| `storage/memory` + `storage/sqlite` | round-trip, busca com curingas escapados, ordem/paginação, retenção, `Upsert` sem distinção de caixa, determinismo do `initial_prompt` | os **dois** repositórios precisam produzir o mesmo `initial_prompt` |
| `postproc/dictionary` | ordem das variantes por tamanho, fronteira de palavra, caixa, **a substituição em si**, quais termos foram contados, ocorrências vizinhas e o teto contra laço infinito | se a ordem inverter, `cube` come o início de `cube cuttle`. E ver abaixo o teste que importa mais |
| `postproc/hallucination` | descarte por `no_speech_prob`, remontagem do texto, limiar inclusivo, limiar zero desligando, documento sem segmentos | é o R-09 na forma mais visível: alimentado com silêncio, o whisper devolve os créditos de legenda do corpus de treino |
| `postproc/llm` | `AcceptableRewrite` | guarda-corpo contra alucinação do LLM |
| `vad/energy` | detecção, histerese, reset, e o **recorte**: pontas cortadas, pausa do meio preservada, margem, segmento vazio, sem cópia, `StartedAt` acompanhando o corte | uma pausa no meio é informação que o whisper usa para pontuar; costurar os pedaços entregaria ao motor um áudio que ninguém falou |
| `observability` | percentis, janela deslizante | o benchmark depende desses números |

#### O dicionário: a falha de contabilidade não pode custar a correção

> `o contador de uso falhar não perde a substituição`

O orquestrador **descarta** o texto devolvido quando o pós-processador erra
(`app/cycle.go`: o `continue` mantém o texto anterior). O processador de
dicionário também incrementa um contador de uso, que alimenta a prioridade do
`initial_prompt`. Se esse `UPDATE` falhasse e o erro subisse, o usuário
receberia `cube cuttle` no editor por causa de um problema de contabilidade.

O incremento é best-effort e a falha fica registrada no processador sem virar
erro de `Process`. Os três caminhos — substituição, contagem e falha do
contador — têm teste, e os testes foram **verificados por mutação**: devolver o
erro do contador, limitar a uma passada e contar todos os termos em vez dos
usados fazem cada um deles reprovar.

Duas armadilhas que viraram teste:

- **ocorrências vizinhas.** A fronteira de palavra consome o separador, então
  `cube cuttle cube cuttle` compartilha o espaço do meio e a segunda ocorrência
  não casaria numa passada só;
- **laço infinito.** Um termo cuja grafia correta contém a própria variante
  (`go` → `go lang`) faria a repetição girar para sempre. Há um teto de
  passadas, e o teste roda com `time.After` para falhar em vez de travar a
  suíte.

#### A invalidação do cache, do lado do serviço

> `salvar termo invalida o cache do dicionário`

O processador cacheia os termos por 30 s para não consultar o banco a cada
ditado — o caminho quente. O código dizia em comentário que "a UI invalida o
cache ao salvar um termo", e **ninguém invalidava**: um termo recém-cadastrado
só passaria a valer depois do TTL, e o usuário veria a própria correção ser
ignorada no ditado seguinte. `Service.UpsertTerm` e `DeleteTerm` agora avisam,
e há teste para os dois.

#### O recorte de silêncio, e a ordem que importa

> `o silêncio das pontas não chega ao motor` · `toque acidental não chega ao motor`

No push-to-talk o usuário aperta, pensa, fala, para de falar e só então solta.
As duas pontas costumam ter centenas de milissegundos de nada, e a inferência
do whisper cresce com a duração: o que for cortado sai direto da latência que
ele sente (R-03).

**A ordem é o ponto.** O piso de duração (`audio.minSegmentMs`) já existia em
`onRecordingFinished` e decide se vale acordar o motor. Recortar **depois**
dele deixaria passar um segmento de 2 s que é silêncio de 1,9 s. Recortando
**antes**, o piso passa a medir *fala* — que é o que ele sempre quis medir.

Um toque acidental é **cancelado**, não falhado: o app não errou nada, ele
concluiu corretamente que não havia o que transcrever. Um erro vermelho a cada
roçar no atalho seria ruído. Isso não foi escolha nova — é o que o piso de
duração já fazia, e o recorte passou a alimentá-lo.

Os dois testes foram verificados por mutação: desligar o recorte faz o motor
ser chamado com o silêncio inteiro, e os dois reprovam.

**Uma armadilha do fake de áudio**, que só apareceu no Windows sob `-race`: ele
tem um buffer **pré-fabricado**, e o `Stop` descarta o que ainda não enviou. Um
microfone de verdade não tem áudio futuro para perder — "parar" significa que
não existe som depois daquele ponto — e o `recordLoop` de produção drena o
canal corretamente. Mas num teste que sintetiza 1,3 s e solta o atalho em
seguida, os últimos quadros somem conforme a velocidade da máquina.

O sintoma foi exato: **40 ms a menos, dois quadros, o tamanho do buffer do
canal.** O fake ganhou `Drained()`, e o teste espera por ele antes de soltar o
atalho. A alternativa — afrouxar a asserção de 500 ms para 450 — teria feito o
teste passar sem testar o que ele diz testar.

#### O toque acidental no atalho

> `toque acidental no atalho não vai ao motor` · `toque acidental não reclama`

`hotkeys.minHoldMs` mede o **tempo de tecla**, não a duração do áudio. São
coisas diferentes, e só a primeira distingue *"não quis"* de *"quis e falou
pouco"*:

| | mede | resposta |
|---|---|---|
| `hotkeys.minHoldMs` | tecla pressionada | cancela **em silêncio** |
| `audio.minSegmentMs` | fala, depois do recorte | avisa "fala curta demais" |

O silêncio é deliberado: no primeiro caso o usuário não quis nada, e um aviso
vermelho a cada roçar no atalho seria ruído. Isso ficou mais visível depois das
microinterações — antes desta mudança, roçar o atalho fazia o pop-up **entrar
com a animação elástica e sair com mensagem de erro**.

A implementação reusa `cancelCycle()`, que já descartava o áudio em silêncio
quando o cancelamento chega durante a gravação. Nenhum caminho novo.

**Dois achados da suíte:**

- **11 testes quebraram de uma vez** ao ligar o piso, e estavam certos em
  quebrar: eles fazem press→release instantâneo, que é um toque acidental pela
  régua. O arcabouço passou a desligar o piso por padrão (como já fazia com o
  de áudio), e o fake de atalho ganhou `EmitEm` para carimbar os instantes — um
  press e um release a 900 ms de distância são dois carimbos, não 900 ms de
  espera por caso de teste;
- **duração negativa**, encontrada por mutação. A guarda de `minimo <= 0` não
  era exercitada por teste nenhum; investigar o porquê revelou que um release
  carimbado **antes** do press (ajuste de relógio, par fora de ordem) dá
  duração negativa, que é menor que qualquer mínimo — e o ditado sumiria em
  silêncio. É o pior modo de falha possível, porque não deixa mensagem.

#### O filtro de alucinação

> `descarta a frase inventada sobre silêncio` · `descarta só a parte inventada`

Alimentado com silêncio, o whisper **não devolve vazio**: devolve a frase mais
provável do corpus de treino naquela língua. Em pt-BR isso sai como
`Legendas pela comunidade Amara.org`, `Obrigado por assistir`, `Inscreva-se no
canal` — os créditos de legenda de vídeo que dominam os dados. O usuário roçou
o atalho e recebeu no editor uma frase que ninguém falou.

`post.dropHallucinations` vinha **ligado por padrão** e não fazia nada; o
`no_speech_prob` já era parseado pelo cliente e guardado em
`domain.Phrase`, só faltava alguém aplicar o limiar.

Quatro decisões, todas com teste e verificadas por mutação:

- **o texto é remontado, não cortado.** O `Text` vinha do campo `text` do
  motor — a transcrição inteira numa string só. Mantê-lo depois de descartar
  uma frase entregaria ao usuário justamente o texto julgado invenção;
- **sem segmentos, o documento passa intacto.** Se o motor respondeu em `json`
  simples, ou a versão do `whisper-server` não emite `no_speech_prob`, não há o
  que julgar. Adivinhar pela aparência da frase seria a lista de frases
  proibidas que o desenho recusou — uma corrida infinita contra o corpus;

  > **Verificado na fonte, não mais em aberto.** Ficou pendente aqui se o
  > `whisper-server` realmente preenche o campo. Preenche: no código da v1.9.2
  > (`examples/server/server.cpp`), o ramo `verbose_json` emite
  > `segment["no_speech_prob"] = whisper_full_get_segment_no_speech_prob(...)`,
  > e o valor é real — vem da probabilidade do token de "sem fala" calculada na
  > decodificação (`src/whisper.cpp`), guardada por segmento. O cliente já pede
  > `response_format=verbose_json`, que é o único formato que traz o campo.
  >
  > Há um `// TODO ... no_speech_prob are not implemented yet` **uma linha
  > acima** da linha que o emite: o comentário é velho e se refere ao
  > `compression_ratio`, que de fato segue comentado. Vale registrar porque é
  > exatamente o tipo de comentário que faria alguém concluir o contrário
  > lendo rápido.
  >
  > A guarda continua certa de todo modo: ela protege do formato `json`
  > simples e de uma versão futura que mude o contrato (R-11), não de uma
  > suposição sobre a v1.9.2;
- **limiar zero desliga**, em vez de significar "o mais agressivo possível":
  com zero toda frase teria `prob >= limiar` e o filtro apagaria a transcrição
  inteira. É a mesma leitura que `retentionDays` faz do zero;
- **descartar tudo não é erro.** Foi silêncio, e o orquestrador já responde
  "nada foi reconhecido no áudio" para texto vazio. Devolver erro faria o
  contrato do pós-processamento descartar o resultado e **colar a invenção**.

#### A segunda regra, e o caso real que a exigiu

Na primeira execução do ciclo completo, com `-fake-audio`, o ditado colou:

```
msg="ditado concluido" texto="[MÚSICA DE FUNDO] " audio_ms=2000
```

A regra do limiar estava ligada e **correta**. O caso não era dela: o modelo
não ficou inseguro sobre haver fala, ele identificou música com confiança e
anotou. O `no_speech_prob` fica **baixo** — e por isso os testes abaixo usam
probabilidade de fala legítima, não alta.

A segunda regra olha **estrutura**, não conteúdo: anotação delimitada por
colchetes ou parênteses, ou só símbolo musical. Ver
[ADR-012](DECISOES.md#adr-012--anotação-de-evento-sonoro-sai-pela-estrutura-e-o---suppress-nst-fica-de-fora),
que registra por que a flag `--suppress-nst` do motor não serve aqui.

| Teste | O que prova |
|---|---|
| `descarta a anotação de música que foi colada` | o caso exato do log, com o espaço à direita que ele tinha |
| `descarta anotações em qualquer delimitador` | `[…]`, `(…)` e `♪♪` |
| `não toca em ditado técnico` | `kubectl apply -f`, `@decorator`, `user_id`, `C++`, `x = 1`, URL |
| `fala terminada em parêntese não é anotação` | `subir o cluster (eu acho)` **fica** |
| `dois grupos com fala no meio não são anotação` | `[a] e [b]` fica |
| `anotação sem segmentos também é descartada` | a regra age sobre `Text` quando o motor responde em `json` simples |
| `sem segmentos a fala de verdade fica intacta` | o par: sem ele, apagar tudo passaria no teste de cima |
| `limiar zero não desliga a regra estrutural` | zero significa "sem regra de probabilidade" |
| `limiar zero ainda descarta anotação no meio da fala` | e a regra estrutural age **por frase**, não sobre o texto inteiro |

O terceiro é o que protege o propósito do app: se a regra comesse pontuação,
faria o que o `--suppress-nst` faria — destruir o que o produto existe para
transcrever.

> **Duas mutações sobreviveram à primeira versão desta suíte**, e as duas
> apontavam lacunas reais:
>
> - **remover a exigência de que a anotação comece a frase** não quebrava nada.
>   Todos os exemplos de ditado técnico tinham texto *depois* do grupo, e a
>   guarda dos "dois grupos" os salvava por acidente. Faltava o caso
>   `subir o cluster (eu acho)` — fala terminando em parêntese;
> - **mandar o limiar zero pelo caminho "sem frases"** também passava, porque o
>   teste de limiar zero usava a anotação **sozinha** — e ali os dois caminhos
>   dão o mesmo resultado. Com fala junto eles divergem: o caminho errado olha
>   o texto completo, que não começa com delimitador, e deixa a anotação passar.
>
> As duas lacunas têm a mesma forma: o teste cobria o caso em que o certo e o
> errado coincidem. É o que a mutação encontra e a leitura não.

O filtro é o **primeiro** da cadeia: não faz sentido aplicar o dicionário, nem
gastar uma ida ao LLM local, sobre uma frase que vai ser descartada.

> **O motor tem um limiar próprio, e ele não cobre este caso.** Verificado no
> código da v1.9.2: o `whisper.cpp` descarta um segmento internamente só quando
> `no_speech_prob > no_speech_thold` **e** `avg_logprobs < logprob_thold` — as
> duas condições, não uma (`src/whisper.cpp`, `is_no_speech`).
>
> A alucinação clássica falha a segunda. O modelo está **confiante** na frase
> que inventou — são os créditos de legenda mais prováveis do corpus —, então
> `avg_logprobs` fica alto, `is_no_speech` dá falso, e o segmento **sai na
> resposta** com `no_speech_prob` alto.
>
> É exatamente o caso que o nosso filtro pega, usando `no_speech_prob`
> sozinho. Então o filtro não é uma segunda linha do que o motor já faz: é a
> única linha que trata o caso comum. Subir o `--no-speech-thold` do servidor
> (a flag existe) não resolveria, porque a condição que falha é a outra — e
> exigiria reiniciar o processo para mudar.

#### A retenção do histórico

> `retenção apaga só o que passou do prazo` · `histórico desligado não apaga o que já existe`

`history.retentionDays` aparece na tela de configurações rotulado *"Retenção
(dias, 0 = para sempre)"*, e a tela inicial chega a anunciar *"guardado por N
dias"*. Os repositórios implementavam `PurgeOlderThan`, a porta documentava que
ele *"implementa a retenção configurada"* — e **ninguém chamava**. O usuário
pedia 30 dias e o banco guardava para sempre.

Para um app cujo texto de privacidade promete que o histórico fica só na
máquina, prometer também um prazo e não cumprir é pior que não oferecer o
ajuste.

Três decisões, todas com teste e verificadas por mutação:

- **varre na entrada**, antes do primeiro tique: quem abriu o app depois de um
  mês fechado tem um mês de histórico vencido;
- **varre de novo a cada 6 h**: o app sobe no login e fica semanas aberto; só
  no boot deixaria a retenção sem efeito em quem nunca reinicia;
- **histórico desligado não apaga o que já existe.** Desligar a gravação de
  *novos* ditados não é pedir para apagar os antigos — decidir isso por conta
  seria apagar o que o usuário não mandou apagar.

E uma falha de banco não vira erro de `Run` nem para o laço: o banco pode estar
travado agora e livre no próximo tique.

### Testes de integração do ciclo completo, com fakes

`internal/app/orchestrator_test.go` monta o **pipeline inteiro** — captura →
transcrição → pós-processamento → colagem → persistência → eventos — usando
apenas fakes. Roda em Linux, em segundos, sem Windows, sem `whisper-server` e
sem arquivo de banco:

| Teste | O que prova |
|---|---|
| `TestCicloCompletoColaOTexto` | o caminho feliz chega ao injetor com o texto correto |
| `TestOrdemDoClipboardEhSnapshotSetPasteRestore` | a sequência obrigatória do ADR-004, e que o conteúdo anterior volta |
| `TestDicionarioVaiNoInitialPrompt` | o `initial_prompt` é montado e `language=pt` é enviado |
| `TestFalaCurtaNaoChamaOMotor` | `minSegmentMs` barra toque acidental **antes** de gastar 300 ms de inferência |
| `TestFalhaDoMotorLevaAoEstadoDeErro` | `code = engine_unavailable`, nada é colado, e falar de novo limpa o erro |
| `TestCancelDuranteGravacaoDescartaOAudio` | cancelar não chama o motor |
| `TestPressRepetidoDuranteCicloEhIgnorado` | o segundo *press* não gera um segundo ditado |
| `TestFalhaAoGravarHistoricoNaoImpedeAColagem` | persistência não é caminho crítico |
| `TestFalhaNaColagemRegistraHistoricoComInjectedFalse` | o texto não se perde quando o clipboard trava |
| `TestModoPromptLigaPeloAppEmFoco` | `WindowsTerminal.exe` em foco ⇒ modo prompt |
| `TestNiveisDeAudioSaoPublicados` | 24 bandas chegam à UI |
| `TestTransicoesSaoPublicadasNaOrdem` | `recording → transcribing → injecting → idle` |

### O build com janela, compilado de forma cruzada para Windows

`main_wails.go` é o único arquivo que importa o Wails, e o Wails usa cgo. Seria
natural assumir que ele só se compila num Windows com WebView2 — e **não é o
caso**: um cross-compiler MinGW em Linux produz o `.exe` completo, com a pilha
Wails, o WebView2 e o frontend embutido.

O job `wails` do CI faz exatamente isso, com `-H windowsgui` como o
`scripts/build.ps1` usa no release, e confere que o resultado é mesmo um
executável de GUI do Windows:

```bash
sudo apt-get install -y gcc-mingw-w64-x86-64-win32
GOOS=windows GOARCH=amd64 CGO_ENABLED=1 CC=x86_64-w64-mingw32-gcc \
  go build -tags desktop,production,wails -ldflags "-s -w -H windowsgui" ./cmd/lunna-speak
```

O job também procura no binário a mensagem do stub do Wails: sem
`desktop,production` o build passa e o app só mostra uma caixa de erro. Foi
assim que ele ficou verde enquanto produzia um executável que não abria
([ADR-013](DECISOES.md#adr-013--app-com-janela-por-go-build-e-a-raiz-dos-assets-montada-em-frontend)).

Sem esse job, `main_wails.go` só seria compilado por quem rodasse o build de
release num Windows — ou seja, apodreceria em silêncio: uma assinatura trocada
do Wails, um import errado ou um padrão de `embed` quebrado passariam por todos
os outros jobs.

**O que ele não prova:** que a janela abre. Isso exige WebView2 e sessão
gráfica, e continua no checklist manual.

#### O caminho do motor, e uma escolha que não dava para cumprir

`whisper.binaryPath` vazio era documentado como `<instalação>\engine` — em
`config.go`, em `CONFIG.md` — e **ninguém derivava**. O bootstrap passava o
campo cru ao supervisor, que recusava com *"caminho do whisper-server não
configurado"*. Quem instalasse o app e não editasse o JSON à mão não ditava.
Mesmo padrão dos ajustes mortos da varredura anterior, agora no caminho
crítico de subir o motor. Ver ADR-011.

A ordem de busca é testada **por dentro** (`interno_test.go`), porque é a única
forma de controlar os dois diretórios: pela API pública, o diretório do
executável é o que `os.Executable` diz, e isso não se finge. Foi exatamente
essa limitação que fez a primeira versão da regra passar nos testes e falhar na
máquina do usuário.

| Teste | O que prova |
|---|---|
| `EnginePathEm prefere o diretório do executável` | com motor nos **dois** lugares, ganha o da instalação |
| `EnginePathEm cai para o diretório corrente` | o segundo degrau só entra quando o primeiro não tem motor |
| `EnginePathEm sem motor nomeia o lugar da instalação` | o erro aponta onde o motor deveria estar |
| `EnginePathEm sem diretório corrente não gera caminho relativo` | `os.Getwd` falhando não produz `engine\...` relativo |
| `EnginePath respeita o caminho configurado` | o override volta **intacto**, sem ser recomposto |
| `EnginePath padrão fica em engine` | absoluto, e termina em `engine\whisper-server[.exe]` |
| `EnginePath sem motor não depende do diretório corrente` | a propriedade que vale na mensagem de erro |
| `EnginePath não fica no diretório de dados` | o motor é parte do programa, não dado do usuário |
| `GPU não oferece vulkan` | o valor é recusado pela validação |
| `GPU aceita o que tem pacote` | `auto`, `off` e `cuda` continuam válidos |

Os dois últimos pares existem para fechar o teste do par anterior: sem
`GPU aceita o que tem pacote`, recusar **todos** os valores passaria no teste do
`vulkan`; sem `EnginePathEm prefere o diretório do executável`, inverter a ordem
de busca passaria no teste da queda.

Verificados por mutação: inverter a ordem de busca, remover a queda para o
diretório corrente, nomear o diretório corrente no caso sem motor, remover a
guarda do diretório vazio, ignorar o caminho configurado, perder o segmento
`engine`, pôr o motor no diretório de dados, voltar a aceitar `vulkan` e recusar
tudo — cada um mata exatamente um teste.

> **Uma dessas mutações sobreviveu primeiro, e o teste estava errado.** Remover
> a guarda do diretório vazio não quebrava nada: o `existe` do teste dizia "sim"
> para tudo, então a função devolvia no **primeiro** degrau e a guarda nunca era
> alcançada. O teste afirmava cobrir um ramo que não executava. Corrigido, a
> montagem passou a ser "não existe na instalação, existe no caminho relativo" —
> e aí a mutação morre.
>
> No mesmo exame apareceu que a outra metade da guarda, `dirAtual != dirExe`,
> era **inalcançável por qualquer teste**: o caminho calculado seria o mesmo que
> `existe` acabou de recusar. Foi removida, em vez de ficar como ramo que nenhum
> teste pode exercitar.
>
> E a primeira versão destes testes, com os diretórios escritos como `"/app"`,
> passou em Linux e reprovou no runner do Windows — ver
> [o ponto cego que o `GOOS=windows` não fecha](#o-ponto-cego-que-o-gooswindows-não-fecha).

**O que isto não cobre.** Que o binário *sobe* nesta máquina: isso é o
`lunnactl doctor`, que passou a resolver o caminho pelo mesmo `EnginePath` (três
pontos dele liam o campo cru) e por isso agora consegue de fato testar o motor
em vez de dizer "pendente". O script de download é PowerShell e não tem teste
automático — o `release.yml` o executa, o que o exercita de verdade, e ele falha
fechado quando o hash não confere.


#### Duas mentiras que a primeira execução real revelou

Nenhuma delas é bug de comportamento — são afirmações falsas, que custam mais
caro que falhas, porque mandam quem está depurando para o lugar errado.

**`config_criada=true` sobre um arquivo que nunca foi criado.** O `doctor` dizia
*"arquivo ausente; usando padrões"* e, no mesmo terminal, o boot do app logava
`config_criada=true`. Um dos dois estava errado, e nada no repositório dizia
qual.

A causa era o nome do campo: `LoadResult.Created` significava *"o arquivo não
existia, então usei os padrões"* — e `Load` **nunca grava nada**. Dois lugares
leram o nome e reportaram o contrário (`config_criada` no log, `criado agora:
true` no `lunnactl config`). O `doctor` era o único certo.

| Teste | O que prova |
|---|---|
| `Load não cria o arquivo` | `os.Stat` depois do `Load` ainda dá `ErrNotExist` |
| `depois de salvar, o arquivo existe e os padrões não são usados` | o par: sem ele, `UsedDefaults` sempre true passaria no teste de cima |

Verificados por mutação: fazer o `Load` gravar os padrões, e fixar
`UsedDefaults` em true — cada um mata um.

O campo virou `UsedDefaults`. Vale notar que **nenhum teste cobria a
invariante** "`Load` não escreve": era ela que estava sendo mal reportada, e
nada a prendia.

**O teste de microfone que mandava fazer algo inútil.** O `doctor` imprimia
sempre:

```
microfone  PENDENTE  requer o adaptador de captura (-tags malgo)
```

Quem seguiu a instrução e rodou `go run -tags malgo ./cmd/lunnactl doctor`
recebeu **exatamente a mesma linha** — porque era texto fixo, atrás de um
`TODO(impl)` que dizia que `wasapi.Devices` não existia. Ele passou a existir e
o TODO envelheceu. Uma instrução que não muda nada é pior que nenhuma: consome
a confiança de quem a seguiu.

Não precisou de arquivo por build tag no `lunnactl`: o adaptador **já** é
dividido (`capture_malgo.go` / `capture_stub.go`), e o stub devolve
`ErrNotImplemented`. O `doctor` só precisava distinguir *"este build não tem
captura"* de *"tem captura e algo deu errado"*.

| Teste | O que prova |
|---|---|
| `microfone sem captura fica pendente e não erro` | num build sem a tag, a resposta é sobre o **build**, não sobre o microfone |
| `resumo sem configuração aponta o padrão` | nomeia o dispositivo marcado como padrão |
| `resumo com configuração aponta o escolhido` | o `deviceId` da config é respeitado |
| `resumo diz quando o configurado não existe mais` | fone desconectado aparece no diagnóstico, não só ao ditar |
| `resumo sem padrão marcado não inventa nome` | diz "padrão do Windows", que é o que o adaptador faz |

O primeiro carrega a tag `!malgo`, a mesma do adaptador, porque com a captura
presente a resposta certa passa a ser `OK` ou `ERRO`. Ele também fixa a
**cadeia de erro**: se `domain.Wrap` parasse de preservar o sentinela, a linha
viraria `ERRO` em silêncio, e só quem rodasse num Windows sem compilador C
perceberia.

Verificados por mutação: ignorar o `deviceId` configurado, deixar o configurado
ausente passar como encontrado, não marcar qual é o padrão, e trocar o
sentinela do `errors.Is` — cada um mata ao menos um.

### Testes do pop-up do atalho

O pop-up é onde mora o risco crítico do projeto (R-01), e é testado em três
camadas, cada uma cobrindo o que a outra não alcança.

**1. Lógica pura, em qualquer plataforma** (`internal/adapters/overlay`):

| Teste | O que prova |
|---|---|
| `TestNearCursorNaBordaNaoVazaDaTela` | com o cursor em qualquer canto, o pop-up entra inteiro na tela — fora dela ele seria invisível e sem como ser resgatado |
| `TestMonitorComCoordenadaNegativa` | monitor secundário à esquerda do primário tem coordenada negativa; tratar a área como se começasse em zero jogaria o pop-up na tela errada |
| `TestAreaMenorQueOPopupPreservaOCantoSuperiorEsquerdo` | quando o pop-up não cabe, o que sobra para fora é a parte de baixo, não o indicador de estado |
| `TestChamadaJSEscapaOQuePodeQuebrarOScript` | **segurança**: a transcrição é texto que o usuário falou e é entregue ao documento por `Eval`. `</script>`, aspas e os invisíveis U+2028/U+2029 não sobrevivem sem escape |
| `TestAssetServerEscutaSoNoLoopback`, `...ProibeCache` | a interface expõe o histórico: só loopback. E sem cache, senão o pop-up desenha o HTML da versão anterior depois de uma atualização |

**2. A janela Win32 de verdade, no runner do Windows**
(`window_windows_test.go`): cria a janela e lê os estilos **de volta do
sistema** — não o valor que passamos a `CreateWindowExW`. `TestJanelaTemOsEstilosQueOR01Exigiu`
confere os cinco, cada um com o motivo no próprio teste; perder qualquer um
quebra o produto de um jeito que só aparece em uso real.

Dois testes desta camada nasceram de falhas que **só o runner do Windows
encontrou**, e valem registro porque nenhum lint em `GOOS=windows` os pegaria:

| Teste | O que prova, e de onde veio |
|---|---|
| `TestDestruirNaoDeixaWMQuitNaFila` | a primeira versão do window proc chamava `PostQuitMessage` no `WM_DESTROY`, como manda o manual. A fila de mensagens é do **thread**, e o thread que `run()` travou volta ao pool do runtime do Go quando o pop-up encerra — com o `WM_QUIT` dentro. Quem pegar esse thread depois e drenar a fila recebe um encerramento que não é dele, e o candidato óbvio é o listener do atalho global, que faz `case wmQuit: return nil`: o push-to-talk morreria em silêncio. O teste trava o thread com `LockOSThread`, porque sem isso o `DestroyWindow` e o `PeekMessage` poderiam cair em threads diferentes e o teste passaria sem testar nada |
| `TestRunComContextoCanceladoNaoMontaNada` | `run()` montava servidor HTTP, classe de janela e WebView2 antes de olhar o `ctx`. Num encerramento que corre com a inicialização isso é trabalho jogado fora — e o `Embed` do WebView2 ainda pode **bloquear**. O teste mede tempo, com o timeout num `select` em vez de deixar o teste pendurar: foi assim que o job inteiro do Windows se perdeu uma vez, por dez minutos |

**3. O documento e o shim, num Chromium** (`scripts/test-ui.mjs`), com o shim
injetado exatamente como o host Go faz.

E entre eles, **o teste mais importante deste repositório**:

> `o pop-up NÃO contém nada focável (restrição do R-01)`

A medição do R-01 mostrou que clicar em conteúdo focável dentro do pop-up o
ativa apesar do `MA_NOACTIVATE`, e a partir dali o ditado é colado no nosso
próprio app em vez de no editor. A regra está escrita em comentário no
`index.html` — mas comentário não impede ninguém de adicionar um botão de
fechar. Este teste impede: ele varre o documento por
`a[href], button, input, select, textarea, [tabindex], [contenteditable]` **e**
tenta focar cada elemento por programa, para pegar um caminho que o seletor não
preveja.

Foi verificado que ele falha: adicionando um `<button>` ao pop-up, o teste
reprova citando o HTML do culpado.

### Testes da janela principal, num Chromium de verdade

`scripts/test-ui.mjs` abre `frontend/main/index.html` num Chromium headless com
um **backend falso** instalado em `window.go.app.Service`, e dirige a interface
como um usuário faria. Nenhum Wails, nenhum WebView2, nenhum Windows.

Isso só é possível por uma decisão tomada antes: `bridge.js` é a única camada
do frontend que conhece o objeto global do Wails. A regra existia no
`frontend/README.md` desde o esqueleto; aqui ela paga.

**Para rodar localmente**, o Playwright e o Chromium dele precisam estar
instalados — não são dependência do módulo Go, e `node scripts/test-ui.mjs` num
repositório recém-clonado falha com `Cannot find module 'playwright'`:

```bash
npm install --no-save playwright@1.49.1
```

```bash
npx playwright install --with-deps chromium
```

```bash
node scripts/test-ui.mjs
```

A versão é fixada de propósito, e é a mesma do CI: um Playwright que se
atualiza sozinho transformaria uma mudança de renderização do Chromium numa
falha de teste sem commit que a explique. `--no-save` porque o projeto não tem
`package.json` — é Go com um frontend de arquivos estáticos, e não se cria uma
árvore de dependências npm para rodar dois scripts.

| Teste | O que prova |
|---|---|
| `transcrição com < e & entra como texto, não como HTML` | **o mais importante num frontend sem framework**: o texto ditado pelo usuário nunca é interpretado como marcação |
| `Salvar envia só o campo alterado, como patch aninhado` | o formulário manda `{hotkeys:{dictate:…}}`, não a config inteira — mandar tudo sobrescreveria o que outra janela mudou |
| `Salvar sem mudar nada não chama o backend` | nenhuma escrita em disco por um clique sem efeito |
| `"testar" manda o combo ao TestHotkey e mostra conflito` | o usuário descobre que o atalho está tomado **antes** de salvar |
| `as abas trocam e cada uma busca seus dados` | cada aba chama o método de `uibridge.API` que lhe corresponde |
| `model.progress preenche a barra do modelo certo` | o evento atualiza só a barra, sem recriar a lista 4× por segundo |
| `transcript.final recarrega o histórico quando a aba está visível` / `…não recarrega o histórico oculto` | nenhuma consulta ao banco por ditado quando ninguém está vendo |
| `protocolo incompatível para a UI com erro` | divergência de `protocolVersion` **para** a UI em vez de desenhar telas que ela não entende (regra 3 do `frontend/README.md`) |
| `falha no ListHistory mostra o erro em vez de tela vazia` | erro do backend vira mensagem, não tela em branco |
| `a janela abre no Início` / `o Início mostra o que está pronto, e com que estado` | a tela de chegada responde "dá para ditar agora?" sem o usuário abrir nada; cada item de prontidão tem um `data-nivel`, que é o que comanda a cor do trilho |
| `o Início põe o atalho no centro, em teclas` | o atalho **é** a interface do app; vem do backend como `ctrl+alt+space`, e mostrar isso cru obrigaria o usuário a traduzir |
| `sem modelo pronto o Início diz o que falta` / `…leva para Modelos` | um aviso sem saída obriga o usuário a procurar sozinho onde resolver |
| `sem atalho o Início avisa e desabilita o teste` | sem combinação registrada não há o que testar, e um botão que não faz nada é pior que botão nenhum |
| `o cabeçalho descreve a aba aberta` | título e subtítulo acompanham a tela |
| `quadro de níveis sem cronômetro não escreve NaN` | encontrado **ao gerar as imagens**: um quadro sem `elapsedMs` escrevia `NaN s` no pop-up |

Dois destes nasceram de defeitos que o redesenho expôs, e vale registrar como:

- **a navegação não travava.** O `protocolo incompatível` só afirmava que
  nenhuma aba tinha sido *montada*. Quando o arcabouço passou a clicar numa aba
  depois do boot, o teste reprovou: `iniciar()` parava, mas os botões já estavam
  ligados, e um clique montava exatamente as telas que a janela acabara de
  declarar que não entende. O teste hoje confere as duas coisas — nada montado
  **e** a navegação desabilitada.
- **`NaN s` no pop-up.** Apareceu numa imagem gerada com um quadro de níveis
  sem `elapsedMs`. O contrato de `uibridge` diz que o campo existe, mas esta é a
  janela que abre por cima do trabalho do usuário: ela não pode mostrar lixo por
  causa de um quadro torto.

### Animação da lua

O movimento da lua no pop-up **é dado**, não enfeite: ele vem do `rms` que o
backend manda em `audio.levels`. Isso o torna testável — e exige que seja,
porque ninguém abre um app para conferir se um ícone ainda se mexe.

| Teste | O que prova |
|---|---|
| `a lua segue o nível da voz` | `--voz` sai do repouso quando chega nível; é o que liga o desenho ao microfone |
| `silêncio devolve a lua ao repouso` | sair de `recording` zera o alvo — sem isso a escala congelaria no último valor e a lua ficaria grande para sempre |
| `transcript.final dispara o pop e a classe sai sozinha` | a classe **sai** no fim: grudada, o segundo ditado não animaria |
| `quem pediu menos movimento não recebe nenhum` | `prefers-reduced-motion` desliga também o que o JS escreve |

O último merece destaque: a regra de `prefers-reduced-motion` em `base.css`
cobre as animações **CSS**, mas não cobre uma propriedade que o JS escreve 60
vezes por segundo — que é justamente a que move a lua durante a fala. Sem a
verificação explícita em `overlay.js`, o ajuste de acessibilidade silenciaria
tudo menos a animação mais insistente do app.

E um defeito que o teste pegou na primeira rodada: a remoção da classe `pop`
usava `{ once: true }` **junto** com um filtro pelo nome da animação. São duas
animações sob a mesma classe (a da lua, 420 ms, e a do anel, 520 ms); a
primeira a terminar consumia o ouvinte, o filtro rejeitava, e a classe ficava
grudada para sempre — o segundo ditado não animaria.

### Microinterações

Duas animações do sistema, definidas uma vez em `shared/base.css` e usadas
pelas duas janelas — `pop` (entrada e interação, 250 ms com overshoot) e
`flutuar` (levitação contínua, 4 s). Definir cada uma no CSS da sua janela
faria as duas saírem de sincronia no primeiro ajuste de duração.

| Teste | O que prova |
|---|---|
O vocabulário do movimento, igual nas duas janelas:

| estado | a lua |
|---|---|
| nada acontecendo | **parada** |
| a pessoa falando, ou o motor transcrevendo | **levitando** |
| terminou | **pop**, e volta a parar |

Movimento significa atividade. Levitar no ocioso diria o contrário — que algo
acontece quando não acontece nada — e tiraria do gesto o único trabalho que ele
tem. E sem o repouso o `pop` perde o contraste: ele só avisa que terminou
porque o que vem depois é a quietude.

| Teste | O que prova |
|---|---|
| `o cartão entra com a animação elástica ao gravar` | o pop-up **chega** em vez de surgir pronto por cima do trabalho; a classe sai sozinha, senão a gravação seguinte não animaria |
| `transcript.final dispara o pop e a classe sai sozinha` | o gesto do fim (`estalo`) **não** é o da entrada (`pop`): a entrada começa em `opacity 0` porque o elemento está chegando, e a lua já está na tela — começar do zero a faria piscar |
| `os anéis do pop cabem dentro do cartão` | o cartão tem `overflow: hidden`; um anel maior que a folga é cortado e metade do gesto some. A primeira versão ia a 2,1× — 109 px de diâmetro contra 16 px de folga |
| `a transcrição entra junto com o pop` | o texto é o **resultado** do ciclo, a lua só anuncia; trocá-lo sem transição ao lado de um gesto elaborado deixa o olho no lugar errado |
| `a lua levita enquanto a pessoa fala` | ciclo, curva e repetição conferidos no estilo computado, não no arquivo |
| `a lua continua levitando enquanto transcreve` | o motor trabalhando ainda é "algo acontecendo"; o usuário precisa saber que não travou |
| `parado, a lua não se mexe` | no ocioso, e de volta ao ocioso depois de colar |
| `as duas luas levitam fora de fase` | dois objetos em uníssono leem como um bloco deslizando |
| `a lua do Início também dá o pop ao terminar` | o mesmo gesto para o mesmo evento nas duas janelas |

Dois detalhes que custaram uma rodada de CI local, e que valem como aviso para
quem for testar animação:

- **`getBoundingClientRect` vem já escalado** pela animação em curso, enquanto
  `transform-origin` é medido no espaço **não** transformado. Comparar os dois
  reprovava um cartão perfeitamente centrado, só porque a medição caiu no
  quadro em que ele estava a 1,12. O certo é `offsetWidth`/`offsetHeight`;
- **afirmar pixels é afirmar o viewport.** A primeira versão do teste cravou o
  centro em `220px`, supondo a largura real do pop-up; o arcabouço abre a
  página em 1280. A afirmação certa é o invariante — a origem é metade do
  tamanho do próprio elemento — e não o número que ele tem hoje.

#### O tema, e a duplicação que um teste segura

> `o tema forçado bate com o tema do sistema`

Os tokens do tema claro existem em **dois blocos** — um dentro de
`@media (prefers-color-scheme: light)` e outro em `:root[data-theme="light"]`
— porque o CSS não deixa combinar uma media query e um seletor na mesma lista,
e resolver tudo no JS faria a página abrir escura e piscar para clara antes do
primeiro quadro.

O teste compara os tokens **computados** pelos dois caminhos e reprova se um
bloco for alterado sem o outro. Foi verificado por mutação: mudar o `--bg` de
um dos blocos reprova.

Isso corrigiu um bug real: `data-theme="light"` num sistema escuro trocava o
`color-scheme` e **mantinha a paleta escura** — página escura com controles de
formulário claros. A escotilha estava documentada como se funcionasse.

> `o pop-up aplica tema e toggles vindos do host`

O pop-up não fala com o backend — não há `go.app.Service` ali, de propósito
(R-01: ele é não interativo). Quem lê `ui.theme` e `ui.overlay.*` é o host Go,
que empurra por uma mensagem `ui.settings` na mesma ponte dos eventos. O teste
cobre aplicar, **voltar atrás** sem recarregar o documento, e ignorar payload
torto sem quebrar.

### Aparência: revisão humana, não teste de pixel

Não há comparação de screenshot, e é uma decisão ([ADR-010](DECISOES.md)): um
teste de pixel quebraria a cada ajuste de CSS sem apontar defeito real. O que
falta quando não há teste de pixel não é a comparação — é **olhar**:

```bash
node scripts/screenshot-ui.mjs
```

Dez telas em `docs/telas/`, nos dois temas, geradas pelo **mesmo arcabouço**
dos testes (`scripts/ui-harness.mjs`): mesmo backend falso, mesmos dados. Se as
imagens viessem de uma montagem própria, mostrariam um app diferente do que os
testes verificam, e a revisão visual deixaria de valer como revisão.
| `erro de validação do backend aparece na barra de status` | o texto exibido é o que o backend mandou, em pt-BR (regra 5) |

**Não há comparação de screenshot.** Um teste de pixel quebraria a cada ajuste
de CSS sem apontar defeito real; o que vale verificar aqui é comportamento. A
aparência continua sendo item de conferência manual.

### Cores da barra de título, conferidas contra o `base.css`

`internal/adapters/wintheme` guarda as cores da barra de título nativa como
literais em Go, e `frontend/shared/base.css` é quem declara ser a única fonte
da paleta. O teste `TestCoresBatemComOsTokensDoBaseCSS` lê o CSS **do embed** e
compara cada campo com o token correspondente, nos dois temas.

Sem ele a divergência seria invisível: a barra de título é nativa, não aparece
em teste de interface nem em captura de tela, e continuaria na cor antiga
depois de qualquer mudança de paleta.

O pacote **não tem build tag** justamente para este teste rodar no job de
Linux: `wails/v2/pkg/options/windows` é só declaração de tipos, sem cgo. Atrás
da tag `wails`, o CI só faria build cruzado e nenhum teste.

Os outros quatro:

| teste | o que reprova |
|---|---|
| `TestNenhumCampoFicaZerado` | um dos 12 campos em branco — zero é **preto** no DWM, não "padrão" |
| `TestOrdemDosBytesDoDWM` | `0x00BBGGRR` trocado por RGB: os dois valores são plausíveis numa revisão |
| `TestModo` | `"system"` (ou lixo, ou `"Dark"`) deixar de cair em `SystemDefault` |
| `TestCoresDevolveValorNovo` | devolver um ponteiro compartilhado, que viraria estado mutável entre janelas |

As cinco mutações foram verificadas, incluindo a que importa: trocar
`escuro.fundo` pelo valor de `--surface` reprova, porque o teste compara contra
`--bg` nomeadamente.

### O pop-up em telas com escala

`TestEscalarPorDpi` cobre a conta que o Windows fazia sozinho enquanto o
processo era DPI-unaware (ver [ADR-015](DECISOES.md#adr-015--ícone-manifest-e-metadados-num-syso-commitado)):
100%, 125%, 150%, 175%, DPI inválido e — o caso que separa arredondar de
truncar — 132 px a 100 dpi, que dá 137,5.

O que **não** é coberto aqui: `GetDpiForMonitor` em si, e o `Resize()` do
WebView2 depois da mudança de tamanho. Os dois só existem em Windows, e a
verificação é manual (seção 2).

### Barra de rolagem: o contrato das regras, e não a geometria

Dois testes em `scripts/test-ui.mjs`:

| teste | o que reprova |
|---|---|
| `nenhuma folha define scrollbar-width ou scrollbar-color` | qualquer regra, em qualquer folha das duas janelas, que reintroduza uma dessas propriedades |
| `as setas da barra de rolagem estão desligadas` | a regra `::-webkit-scrollbar-button` ter sido apagada ou deixado de ser `display: none` |

**Por que não há teste de geometria.** Foi medido, não suposto: num Chromium
headless as barras são sobrepostas e reservam **0 px** de layout nas três
configurações — `scrollbar-width: thin`, os `::-webkit-scrollbar` e nenhuma das
duas. Certo e errado dão o mesmo número, que é a forma de falha que este
documento já cataloga. Então o que se afirma é o contrato das regras; a
aparência fica para conferência na máquina Windows.

**O que o primeiro teste protege** é um desligamento silencioso: `scrollbar-width`
ou `scrollbar-color` em qualquer regra faz o Chromium ignorar **todos** os
pseudo-elementos `::-webkit-scrollbar`. Quem reintroduzir uma daquelas
propriedades apaga o bloco inteiro sem nenhum erro, e as setas voltam
([ADR-010](DECISOES.md#adr-010--identidade-visual-própria-em-tokens-css-sem-framework-nem-fonte-embutida)).

As três mutações foram verificadas: devolver `scrollbar-width: thin`, trocar
`display: none` por `display: block` e apagar a regra das setas. Cada uma
reprova exatamente um dos dois testes.

### Testes da captura de áudio, com o backend nulo do miniaudio

O adaptador de captura é o único código com cgo do projeto, atrás da tag
`malgo` ([ADR-003](DECISOES.md#adr-003--malgo-para-captura-de-áudio-o-único-cgo-do-projeto)).
Seria natural assumir que testá-lo exige microfone — e **não exige**: o
miniaudio tem um backend nulo, que simula um dispositivo e entrega silencio.
Com ele o adaptador roda inteiro num runner Linux sem placa de som, e é isso
que o job `audio` do CI faz.

| Teste | O que prova |
|---|---|
| `TestEntregaFramesDoTamanhoExato` | frames de **320 amostras** (20 ms a 16 kHz) e `Seq` monotônico. Tamanho errado aqui significa taxa errada chegando ao whisper — um bug que não dá erro, só transcrição ruim |
| `TestFrameMillisMudaOTamanhoDoFrame` | a configuração não é decorativa: 40 ms dá 640 amostras |
| `TestConsumidorParadoGeraDescarteSemTravar` | com o consumidor parado 1,5 s houve **~67 descartes** e a captura continuou viva — se o envio travasse o thread de áudio, não viria mais nada |
| `TestSeqRevelaODescarteNaFronteira` | o `Seq` salta na retomada (observado: de 1 para 44), que é como o consumidor detecta perda sem comparar relógio |
| `TestStopFechaOCanal`, `TestStopEhIdempotente` | encerramento determinístico, e `Stop` duas vezes não é erro |
| `TestCtxCanceladoEncerraACaptura` | cancelar o `ctx` encerra — é por aí que o orquestrador desliga |
| `TestStartComCapturaAtivaRecusa` | `Start` não é reentrante, como o contrato exige |
| `TestReiniciarACapturaDepoisDoStop` | trocar de microfone nas configurações não exige reiniciar o processo |
| `TestDeviceIDInvalidoFalhaClaro` | `ErrDeviceNotFound` antes de tocar no dispositivo |
| `TestDevicesListaODispositivoSimulado` | a enumeração devolve id e nome utilizáveis pela tela de configurações |

**Uma correção de teste que vale registrar**, porque a primeira versão estava
errada e o erro é sutil. Eu esperava que uma rajada de leituras após uma pausa
mostrasse buraco no `Seq`. Não mostra: como o descarte tira sempre o **mais
antigo**, o canal guarda em todo momento os N frames mais **recentes**, que são
contíguos entre si. O buraco aparece na *fronteira* — entre o último frame lido
antes da pausa e o primeiro depois. O teste passou a afirmar isso, que é
também o que o consumidor real observa.

### Testes dos adaptadores Win32, executados no runner do Windows

Estes são os únicos testes do repositório que **só** rodam num sistema
operacional específico (`//go:build windows`). Existem porque o job do Windows
do CI *executa* testes, e uma parte maior do que parece do código Win32 não
precisa de sessão interativa:

| Teste | O que prova |
|---|---|
| `TestSendInputAceitaOLayoutDoINPUT` | o Windows **aceita** o `cbSize` do nosso `INPUT`: a asserção de ABI confirmada em tempo de execução, não só em compilação |
| `TestScanCodeResolveTeclasReais` | `MapVirtualKeyW` resolve Ctrl e V — sem isso o Ctrl+V sai sem scancode |
| `TestClipboardRoundTrip` | `SetText` → `Snapshot` devolve o mesmo texto, com acento e emoji |
| `TestRestoreDeSnapshotVazioLimpaOClipboard` | "estava vazio antes" é um estado a preservar como outro qualquer |
| `TestFormatosRegistradosResolvem` | `HTML Format` e `Rich Text Format` registram, e `CF_BITMAP` **não** está na allowlist (o handle não é `HGLOBAL`) |
| `TestNivelDeIntegridadeDoProprioProcesso` | a leitura de integridade funciona — é ela que evita o app "colar e nada acontecer" |
| `TestNaoSomosElevadosEmRelacaoANosMesmos` | a comparação não dá falso positivo, que recusaria colar em qualquer janela |
| `TestTypeTextAceitaEmojiSemTocarOClipboard` | o caminho alternativo aceita par surrogate e **não** mexe no clipboard |
| `TestRegistraEDesregistra`, `TestComboJaTomadoDaConflito`, `TestReRegistrarAMesmaAcaoSubstitui` | `RegisterHotKey` de verdade: registro, `ErrHotkeyConflict` com outro listener disputando, e troca de atalho |
| `TestRunLiberaOsAtalhosAoSair` | o `defer` de `UnregisterHotKey` roda — provado porque um segundo listener consegue o mesmo combo depois |
| `TestRegisterNaoTravaSemRun`, `TestRegisterDepoisDoRunEncerrarFalhaNaHora` | nenhum `Register` fica pendurado esperando resposta de um `Run` que não existe |
| `TestPublicarDescartaEmVezDeTravar` | com o buffer cheio, publicar descarta — travar pararia o bombeamento de mensagens e o Windows marcaria o app como "não respondendo" |

Dois cuidados deliberados nesses testes:

- **Teclas e clipboard só sob pedido.** Os testes que chamam `SendInput` ou
  alteram o clipboard são pulados sem `LUNNA_TEST_INPUT=1`; o CI e o release
  ligam a variável. Sem isso, um `go test ./...` digitava `a🎙b` na janela em
  foco de quem estava trabalhando.
- **Eles tentam devolver o clipboard.** O teste tira um snapshot antes e
  restaura no fim — o mesmo fluxo da produção, limitado aos formatos que o
  snapshot sabe restaurar.
- **Usam `F24`/`F23` como atalho.** Nenhum programa comum registra essas
  teclas; um teste não deve disputar o atalho de ninguém, nem injetar uma tecla
  com efeito visível.

Quando o ambiente não suporta a operação (sem janela em foco num runner
*headless*, clipboard tomado por outro processo), o teste usa `t.Skip` com o
motivo — nunca mascara falha real como "ambiente".

### Testes do download de modelos, com servidor que mente

`download_test.go` sobe um `httptest.Server` que sabe fazer `Range` — e sabe
**não** fazer. Os bugs sérios de um downloader com retomada não estão no
caminho feliz; estão nos servidores que se comportam de forma inesperada, e é
isso que o servidor de teste reproduz sob demanda (`suportaRange`, `cortarEm`,
`statusForcado`).

| Teste | O que prova |
|---|---|
| `TestEnsureBaixaVerificaERenomeia` | caminho feliz: `.part` → verifica → `rename`, progresso até o fim, fase `Verifying` reportada |
| `TestEnsureNaoDeixaArquivoFinalComHashErrado` | **a garantia central**: hash divergente nunca produz arquivo com nome final, e o `.part` é descartado |
| `TestEnsureRetomaDepoisDeQueda` | a segunda tentativa manda `Range` e continua de onde parou, não do zero |
| `TestEnsureDescartaParcialQuandoServidorIgnoraRange` | servidor que responde `200` a um `Range` faz o `.part` ser truncado — sem isso o arquivo viraria "pedaço antigo + arquivo inteiro" |
| `TestEnsureRecomecaQuandoRangeEhRecusado` | `416` (o `.part` é maior que o remoto) descarta e recomeça limpo |
| `TestEnsureNaoInsisteEm404` | erro definitivo falha na primeira, sem gastar backoff |
| `TestEnsureCancelamentoNaoDeixaArquivoFinal` | cancelar no meio não deixa nome definitivo para trás |
| `TestEnsureNaoBaixaSeJaEstaCorreto` | arquivo correto presente ⇒ **zero** pedidos ao servidor |
| `TestEnsureSubstituiArquivoCorrompido` | arquivo com nome certo e conteúdo errado é apagado e rebaixado |
| `TestEnsureRecusaDownloadConcorrente` | dois `Ensure` do mesmo modelo não escrevem no mesmo `.part` |
| `TestStatesMostraDownloadEmAndamento` | a tela de configurações vê `downloading` enquanto o download corre |

Duas costuras de teste, ambas em `export_test.go` e sem caminho de produção:
`SetCatalogForTest` (o catálogo real tem `SHA256` vazio por decisão de
projeto, então o download só é testável com um modelo de hash conhecido) e
`ShortenBackoffForTest` (esperar os 6 s reais de backoff triplicava o tempo do
pacote sem provar nada a mais: 0,28 s contra 6,1 s).

### Testes do cliente HTTP, contra um servidor de verdade

`client_test.go` exercita `Transcribe` contra um `httptest.Server`, não contra
um `http.RoundTripper` falso. A diferença importa: parte do que se quer provar
é a **serialização do multipart**, e um transporte falso devolveria o corpo que
o próprio teste montou, sem nunca provar que ele é parseável do outro lado. O
handler chama `ParseMultipartForm` e confere que o `file` é um RIFF/WAVE de
verdade, com o tamanho exato esperado.

| Teste | O que prova |
|---|---|
| `TestTranscribeEnviaOMultipartEsperado` | `file` é WAV válido, e `language`, `prompt`, `temperature`, `threads` e `response_format=verbose_json` chegam como o binário espera |
| `TestTranscribeMedeOTempoDeInferencia` | `ProcessingTime` é o round-trip real, não zero nem lixo |
| `TestTranscribeSemEndpointNaoTentaFalarComNinguem` | sem `SetEndpoint` (motor não subiu) falha com motivo claro, sem POST para uma URL sem host |
| `TestTranscribe503EhMotorCarregando` | `503` é "carregando o modelo" — transitório, não motor quebrado |
| `TestTranscribe4xxTrazAMensagemDoMotor` | a recusa do binário aparece no `Hint`; é a única pista quando um campo do formulário muda de nome (R-11) |
| `TestTranscribe429EhOcupado` | `429` vira `ErrEngineBusy`, não `ErrEngineUnavailable` |
| `TestTranscribeCancelamentoNaoEhFalhaDoMotor` | cancelar dá `ErrCanceled`; a UI trata diferente de falha |
| `TestTranscribeTimeoutEhMotorIndisponivel` | e timeout **não** vira cancelamento |
| `TestTranscribeRecusaChamadaConcorrente` | o segundo pedido simultâneo recebe `ErrEngineBusy` na hora, e o cliente volta a aceitar depois |
| `TestSetEndpointRedirecionaOProximoPedido` | a porta nova do supervisor passa a valer, com barra final tolerada |

### Testes do supervisor do motor, com processo filho de verdade

`internal/adapters/whisper/supervisor_test.go` é o único teste do repositório
que **sobe um processo de verdade** — e deliberadamente. O que se quer provar
ali é o ciclo de vida do `whisper-server` (ele morreu? reiniciou? o watchdog
desistiu na hora certa?), e um fake de `exec.Cmd` provaria apenas que o fake
funciona.

O processo filho é o **próprio binário de teste**, reexecutado: `TestMain` vê
`LUNNA_FAKE_WHISPER_MODE` no ambiente e, em vez de rodar os testes, se comporta
como um `whisper-server` (serve `/health`, grava o `argv` recebido num arquivo).
Não há binário externo, nem download, nem modelo de 500 MB — e roda em Linux.

| Teste | O que prova |
|---|---|
| `TestSupervisorSobeEFicaSaudavel` | `Start` só retorna depois de `/health` passar; `Status()` traz endpoint, PID e `ModelID` |
| `TestSupervisorStartEhIdempotente` | dois `Start` não geram dois processos |
| `TestFalhaDeBootTrazASaidaDoProcesso` | o `stderr` do filho ("modelo corrompido") chega ao `Hint` do erro — sem isso o usuário vê "o motor não subiu" e nada mais |
| `TestBootFalhaRapidoQuandoOProcessoMorreNaHora` | um binário que nem sobe falha em milissegundos, **não** nos 15 s do timeout de boot |
| `TestStopEhIdempotenteEDerrubaOMotor` | `Stop` duas vezes não entra em pânico; o processo morre |
| `TestWatchdogReiniciaQuandoOProcessoMorre` | morte inesperada ⇒ novo processo, `Restarts` incrementado |
| `TestWatchdogDesisteNoLimiteDeReinicios` | `MaxRestarts` é um disjuntor real: para de reiniciar e explica no `LastError` |
| `TestSwitchModelUsaONovoCaminhoDoModelo` | troca de modelo reinicia o processo com o `--model` novo (verificado no `argv` gravado) |
| `TestStartRecusaConfiguracaoIncompleta` | binário/modelo vazios falham com `ErrInvalidConfig` antes de tentar executar nada |
| `TestBuildArgs` / `TestFreePortDevolvePortaUsavel` | `--no-gpu` só com GPU `off`; a porta efêmera é de fato vinculável |

O pacote roda com `-race`: o supervisor tem o watchdog, a espera de `/health` e
`Stop` concorrendo pelos mesmos campos, e é a classe de bug mais provável ali.

### Os fakes

Escritos a mão, não gerados — eles documentam o contrato de forma executável
([ADR-009](DECISOES.md#adr-009--build-tags-em-vez-de-mocks-para-o-código-de-plataforma)):

| Fake | Recursos relevantes |
|---|---|
| `audio/fake` | áudio pré-carregado ou senoide; `Realtime` entrega no ritmo real (para medir a taxa de 30 fps); `FailOnStart` e `CloseErr` simulam microfone tomado |
| `whisper/fake` | texto fixo ou função do pedido; `Latency` respeitando `ctx` (testa timeout e cancelamento); grava os pedidos para asserção do `initial_prompt` |
| `inject/fake` | registra a **sequência** de operações do clipboard; `Elevated()` simula UIPI |
| `hotkey/fake` | injeta press/release; `ConflictOn` simula atalho já tomado |
| `storage/memory` | `FailWith` no `Append` para o teste de "persistência não é crítica" |

### Verificações estruturais (feitas pelo compilador e pelo CI)

- `var _ ports.X = (*T)(nil)` em cada adaptador — inclusive nos stubs
  `_other.go`, que por isso não podem sair de sincronia com a interface.
- O job `linux` do CI compila e testa em Linux: **importar Win32 fora de um
  arquivo `*_windows.go` quebra o build** ali.
- `go vet` e `staticcheck` cruzados para `windows/amd64` com `CGO_ENABLED=0`.
- `go mod tidy` sem diff.
- `go test -race ./...` no Windows: o pipeline tem cinco goroutines
  interagindo, e é exatamente a classe de bug mais provável aqui. **E ele faz
  mais que detectar corrida:** `-race` liga o `checkptr`, que valida as regras
  de `unsafe.Pointer` em tempo de execução. Num projeto que fala com o Win32
  por `syscall`, esse é o segundo motivo — e já pagou: ver abaixo.

#### O ponto cego das build tags, e como ele é fechado

Rodar `staticcheck ./...` em Linux analisa os arquivos `_other.go` e **não vê
os `_windows.go`** — eles estão excluídos por build constraint. O mesmo vale
para `go vet`. Um problema que só existe no código Windows passa batido e só
aparece no job do Windows, o mais lento do CI.

Por isso o job `linux` roda as duas ferramentas com `GOOS=windows`. Localmente:

```bash
GOOS=windows CGO_ENABLED=0 go vet ./...
```

```bash
go install honnef.co/go/tools/cmd/staticcheck@2026.2.2
```

```bash
GOOS=windows CGO_ENABLED=0 staticcheck ./...
```

O binário é instalado **sem** `GOOS` e só então executado com `GOOS=windows`:
instalar com `GOOS=windows` geraria um `.exe` que o Linux não executa.

#### `-race` no Windows é também o portão do `checkptr`

Um caso real deste repositório, que vale guardar porque a lição não é óbvia.

A leitura do nível de integridade do processo em foco usava
`sid.SubAuthorityCount()` e `sid.SubAuthority(n)`, do `x/sys/windows` — o
caminho óbvio. Esses métodos chamam a API do Windows e convertem o `uintptr`
devolvido de volta em ponteiro. Como o SID vive **dentro** de um buffer
alocado pelo Go (é onde `GetTokenInformation` escreve), essa conversão viola as
regras de `unsafe.Pointer`.

O que aconteceu no CI:

| Passo | Resultado |
|---|---|
| `go test ./...` no Windows | **passou** |
| `go test ./... -v` nos pacotes Win32 | **passou**, todos os 13 |
| `go test -race ./...` | `fatal error: checkptr: pointer arithmetic result points to invalid allocation` |

Em build normal a conversão passa calada, porque o ponteiro é de fato válido —
é o tipo de código que funciona até um dia não funcionar. A correção foi ler os
bytes do SID direto (layout fixo e documentado), sem chamar os acessores.

Duas conclusões para quem mexer aqui:

1. **Um teste Win32 que passa sem `-race` não está verificado.** O passo com
   `-race` é parte do contrato, não um extra.
2. **A direção da conversão é o que importa.** `ponteiro → uintptr` é sempre
   permitido e é o que se usa para passar argumentos a `syscall`. O caminho
   proibido é `uintptr de syscall → ponteiro`, e ele aparece disfarçado dentro
   de bibliotecas. O mesmo motivo já havia ditado o uso de `RtlMoveMemory` em
   vez de `unsafe.Slice` na cópia do clipboard (ver `globalBytes`).

#### O ponto cego que o `GOOS=windows` **não** fecha

`go vet` e `staticcheck` cruzados pegam problemas de compilação e de lint no
código Windows, mas não executam nada. Um teste que **passa em Linux e falha
em Windows** por diferença de comportamento em tempo de execução escapa dos
dois, e o primeiro a reclamar é o job do Windows.

O caso concreto que já aconteceu: `filepath.Clean("/modelos/x.bin")` devolve
`/modelos/x.bin` em Linux e `\modelos\x.bin` em Windows. O supervisor está
certo em normalizar o separador; eram as **asserções** dos testes que fixavam
a string POSIX na mão. Dois testes verdes aqui, vermelhos lá.

A regra prática: em asserção sobre caminho, compare com
`filepath.Clean`/`filepath.Join`, nunca com uma string literal com `/`. Como
**entrada** de teste, a string POSIX é legítima — é só do lado esperado que
ela mente.

**Segundo caso, e ele corrige a regra acima.** Os testes da ordem de busca do
motor usavam `"/app"` e `"/repo"` como *entrada*, o que a regra dizia ser
legítimo, e asseriam `filepath.IsAbs` no resultado. Verdes em Linux, vermelho
no Windows:

```
o caminho tem de ser absoluto, veio "\app\engine\whisper-server.exe"
```

No Windows, um caminho que começa com `\` e **não traz letra de unidade não é
absoluto** — é "rooted", que é outra coisa. `filepath.Join("/app", …)` produz
exatamente isso.

Então a entrada POSIX também mente, quando o que se afirma é uma **propriedade
do caminho** (absoluto, mesmo volume, dentro de outro) e não só igualdade de
strings. A correção foi tirar os literais: os diretórios vêm de `t.TempDir()`,
que é absoluto de verdade nas duas plataformas.

Regra ampliada: literal POSIX serve como entrada apenas quando a asserção é
igualdade contra algo montado pelo mesmo `filepath.Join`. Se o teste afirma
qualquer propriedade de caminho, a entrada tem de vir do sistema de arquivos.

Não existe atalho local para essa classe: `GOOS=windows go test` não executa
(binário de Windows em Linux). O job do Windows é a única rede, e é por isso
que ele existe mesmo sendo o mais lento.

#### Exceções de lint, e quando removê-las

**Não há mais nenhuma.** Dois pacotes tiveram `staticcheck.conf` desligando
`U1000` ("unused") enquanto eram esqueleto — `internal/adapters/whisper` e
`internal/adapters/inject/win32` —, cada um com justificativa e um `TODO` no
arquivo. Os dois arquivos foram apagados quando os adaptadores ganharam corpo,
porque nenhum símbolo ali é mais só desenho.

Essa é a forma certa de usar o mecanismo: a exceção é temporária por
construção, carrega o motivo, e vence quando o código a torna desnecessária. O
`U1000` segue ligado em todo o repositório.

A alternativa — apagar os símbolos e re-adicioná-los na implementação —
esconderia essas decisões de quem vai implementar. O `U1000` segue ligado em
todo o resto do repositório, que é onde ele tem valor.

### O que deliberadamente **não** é testado automaticamente

- **Corpo dos adaptadores Win32.** Testar `SendInput` exigiria uma sessão
  interativa com janela em foco; um teste que mocka a API do Windows só testaria
  o mock.
- **Qualidade da transcrição.** Não é teste, é medição — vai para
  [`BENCHMARK.md`](BENCHMARK.md) com conjunto versionado e números comparáveis.
- **Aparência da UI.** Teste de screenshot em duas janelas, uma delas
  translúcida e sem borda, custa mais do que entrega.

---

## 2. O que exige teste manual no Windows

Checklist de release. Cada item tem o **motivo** de não ser automatizável e o
resultado esperado.

### Atalho global

| # | Verificação | Esperado |
|---|---|---|
| A1 | Segurar e soltar `Ctrl+Alt+Space` com o Notepad em foco | pop-up aparece ao segurar, texto colado ao soltar |
| A2 | Mesmo teste com o app em foco | texto vai para a janela principal (confirma que o pop-up **não** rouba foco) |
| A3 | Registrar um atalho já usado por outro programa | `ErrHotkeyConflict` com mensagem clara, app continua funcionando |
| A4 | Toque rápido no atalho (< `minHoldMs`) | nenhum ciclo iniciado |
| A5 | Segurar por 10 s | sem repetição de ciclo (`MOD_NOREPEAT`) |
| A6 | Janela de processo **elevado** em foco (ex.: `cmd` como admin) | o atalho não chega; mensagem explicando (limitação de UIPI, [RISCOS R-02](RISCOS.md)) |

*Não automatizável:* o **pressionar** da tecla. `RegisterHotKey` em si funciona
sem sessão gráfica (vincula-se ao thread, não a uma janela) e por isso o
registro, o conflito e a liberação no encerramento **são** testados no CI — ver
abaixo. O que nenhum teste produz é entrada física: sem press não há release, e
A1, A2, A4, A5 e A6 dependem dos dois.

### Colagem

| # | Verificação | Esperado |
|---|---|---|
| B1 | Windows Terminal, VS Code, Chrome, Word, Slack | texto colado corretamente nos cinco |
| B2 | Clipboard com texto antes do ditado | conteúdo anterior restaurado |
| B3 | Clipboard com **imagem** antes do ditado | aviso de restauração parcial, uma vez só |
| B4 | Gerenciador de clipboard ativo (Ditto, Win+V) | registra o ditado — comportamento conhecido, documentado |
| B5 | Texto de ~2000 caracteres | colado inteiro, sem truncar |
| B6 | `output.method = type` em um terminal | digitação funciona, visivelmente mais lenta |
| B7 | Clipboard travado por outro processo durante a colagem | `clipboard_locked`, texto salvo no histórico, "colar de novo" funciona |

*Não automatizável:* o comportamento varia por app de destino, que é justamente
o que se quer verificar. O que **é** automatizável, e está no CI, é a camada
abaixo: o round-trip do clipboard, o layout do `INPUT` aceito pelo `SendInput`
e a leitura do nível de integridade — ver abaixo.

### Áudio

| # | Verificação | Esperado |
|---|---|---|
| C1 | Microfone padrão | onda de frequência reage à voz |
| C2 | Trocar de microfone com o app aberto | o novo dispositivo é usado no ciclo seguinte |
| C3 | Desconectar o microfone USB **durante** a gravação | `device_unavailable`, sem travar |
| C4 | Permissão de microfone negada nas Configurações do Windows | mensagem apontando a configuração do sistema |
| C5 | Microfone tomado em modo exclusivo por outro app | `device_unavailable` com explicação |
| C6 | Dispositivo de 48 kHz estéreo | transcrição normal (confirma downmix e reamostragem) |
| C7 | Falar por 3 minutos com `maxSegmentSeconds = 120` | áudio truncado no início, aviso na UI, sem estouro de memória |

*Não automatizável:* o que depende de **hardware e de voz** — reação da onda,
troca de dispositivo a quente, permissão do Windows, modo exclusivo. O ciclo de
vida do adaptador e a conversão de formato **são** automatizados e rodam no CI
com o backend nulo do miniaudio; ver abaixo. C6 em particular é verificado em
parte: o downmix e a reamostragem têm teste, mas só um dispositivo real de
48 kHz estéreo confirma a cadeia inteira.

### Motor

| # | Verificação | Esperado |
|---|---|---|
| D1 | Primeiro boot sem modelo | download com progresso, SHA-256 verificado, ciclo funciona depois |
| D2 | Matar o `whisper-server.exe` no Gerenciador de Tarefas | watchdog reinicia; o ditado em voo falha com `engine_unavailable` |
| D3 | Matar o `lunna-speak.exe` | o `whisper-server` morre junto (Job Object) — verificar no Gerenciador |
| D4 | Corromper o `.bin` do modelo | `ErrChecksumMismatch`, oferta de baixar de novo |
| D5 | Trocar `ggml-small` → `large-v3-turbo` pela UI | motor reinicia, novo modelo em uso, sem reiniciar o app |
| D6 | Porta ocupada em `whisper.port` fixo | erro claro (com `port: 0` não acontece) |
| D7 | Máquina sem GPU com `gpu = cuda` | erro claro, sugestão de voltar para `auto` |

### Instalação

| # | Verificação | Esperado |
|---|---|---|
| E1 | Instalar em Windows 11 limpo | sem UAC (instalação por usuário) |
| E2 | Primeira execução do instalador baixado | aviso do SmartScreen; "Mais informações" → "Executar assim mesmo" ([RELEASE](RELEASE.md)) |
| E3 | Windows sem WebView2 | instalador avisa antes, não abre janela branca |
| E4 | Desinstalar | binários saem; **config, histórico e modelos ficam** (por decisão) |
| E5 | Reinstalar por cima | configuração e histórico preservados |
| E6 | Tarefa "iniciar com o Windows" | app sobe na bandeja após reboot |

### Diagnóstico

| # | Verificação | Esperado |
|---|---|---|
| F1 | `lunnactl doctor` em máquina saudável | tudo OK, nada PENDENTE depois da implementação completa |
| F1b | `lunnactl doctor` com o `whisper-server` presente | a verificação `motor de transcricao` **sobe o processo de verdade**, espera `/health`, reporta `OK subiu em http://127.0.0.1:NNNNN (pid N)` e o derruba; com `MaxRestarts: 0`, para que um crash apareça em vez de ser escondido por um reinício |
| F1c | `lunnactl doctor` com `whisper.binary_path` apontando para lixo | `ERRO o processo do motor terminou antes de ficar pronto`, em milissegundos |
| F2 | `lunnactl doctor` sem modelo | `AVISO` no modelo, demais verificações continuam |
| F3 | `config.json` corrompido à mão | app sobe com padrões, **arquivo preservado**, UI avisa |

---

## 3. CI

[`.github/workflows/ci.yml`](../.github/workflows/ci.yml) — três jobs:

| Job | Runner | Passos |
|---|---|---|
| `windows` | `windows-latest` | `gofmt -l` (falha se houver saída) → `go vet` → `staticcheck` → `go build` → `go test` → `go test -race` |
| `linux` | `ubuntu-latest` | build e testes nativos → build cruzado `windows/amd64` sem cgo → `go vet` cruzado → `staticcheck` cruzado |
| `tidy` | `ubuntu-latest` | `go mod tidy` e `git diff --exit-code` |

`scripts/check.ps1` roda o mesmo conjunto localmente, instalando o
`staticcheck` na versão do CI se ele não estiver no `PATH`.

**Fim de linha.** O `.gitattributes` fixa `eol=lf` para todo arquivo de texto
(exceto `.ps1`, `.bat`, `.cmd` e `.iss`, que ficam em CRLF). Sem isso, o
checkout no runner Windows converte os `.go` para CRLF e o `gofmt -l` reprova o
repositório inteiro — a falha não é de formatação, é de fim de linha.

Ordem deliberada do mais rápido para o mais lento, para falhar cedo.
`concurrency` cancela execuções anteriores do mesmo ref.

#### A versão do Go é um pino de segurança, e nada no CI o verifica

`go.mod` fixa uma versão **de patch**, não `1.26`: todos os cinco jobs usam
`go-version-file: go.mod`, então essa linha é o único lugar onde a versão do
Go do projeto é decidida — e subir o patch ali atualiza o CI inteiro.

Isso importa porque a biblioteca padrão recebe correções de segurança nos
patches. Numa varredura com [`govulncheck`](https://pkg.go.dev/golang.org/x/vuln/cmd/govulncheck),
o `go 1.26.0` dava **48 vulnerabilidades, todas da stdlib** e nenhuma em
dependência, das quais **29 alcançáveis** pelo código:

| vulnerabilidade | por onde o código chega nela |
|---|---|
| `net/url`, parsing de IPv6 | `config.Config.Validate` chama `url.Parse` |
| `crypto/x509` (três) | `overlay.StartAssetServer` → `http.Server.Serve` |
| `net/url` | `whisper.Client.Health` → `http.Client.Do` |

Com `go 1.26.11`: `No vulnerabilities found`.

**O CI não roda `govulncheck`**, e por isso as 48 ficaram ali sem ninguém
notar até alguém rodar à mão. Um job novo fecharia isso — é a versão durável
da correção, e está proposto, não feito. Enquanto não existir, a verificação é
manual:

```bash
go run golang.org/x/vuln/cmd/govulncheck@latest ./...
```

**Por que não há cobertura mínima como gate.** Boa parte do código é adaptador
de plataforma, que não roda no CI; uma meta de porcentagem premiaria testar
getters e penalizaria o código de borda, que é honestamente verificado à mão.
O que vale é a lista de comportamentos acima — e ela é explícita.

**O que entra no CI junto com a implementação:** o job com `-tags malgo`
(o runner `windows-latest` já traz MinGW) e o build com `-tags wails`, hoje fora
do CI para mantê-lo rápido e sem toolchain C. Os dois precisam de `staticcheck`
com a tag correspondente, pelo mesmo motivo do `GOOS=windows` acima: código
atrás de tag não é analisado sem a tag.
