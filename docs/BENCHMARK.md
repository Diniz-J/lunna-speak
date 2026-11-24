# Plano de benchmark

Duas perguntas, e nada além delas:

1. **Latência** — quanto tempo passa entre o fim da fala e o texto aparecer?
2. **Precisão** — quantas palavras saem erradas em pt-BR com vocabulário
   técnico de dev/infra, e quanto o dicionário melhora isso?

Executor: `lunnactl bench`. Resultados em
[`benchmark_runs`](DATABASE.md#benchmark_runs), para que CLI e UI leiam da mesma
fonte.

---

## 1. Latência

### O que é medido, e o que não é

A métrica que importa é **fim da fala → texto colado**, não "tempo de
inferência". O usuário sente a primeira.

```
t0  usuário solta a tecla
      │ ~15 ms   detecção do release (GetAsyncKeyState, ADR-008)
      │  < 1 ms  fechamento do segmento (ring buffer já em memória)
      │ ~0–5 ms  montagem do initial_prompt (consulta ao SQLite)
      │  ~1 ms   serialização WAV + HTTP local
      │  *****   INFERÊNCIA (whisper-server) ← domina tudo
      │ ~0–2 ms  pós-processamento (dicionário)
      │  ~2 ms   clipboard + SendInput(Ctrl+V)
t1  texto visível na janela de destino
      │ 150 ms   espera antes de restaurar o clipboard
t2  clipboard anterior restaurado
```

- **`endToEndMs` = t1 − t0.** É a métrica principal. Os 150 ms de restauração
  ficam **fora**: o texto já está na tela: o usuário já pode continuar.
- **`transcribeMs`** isola a inferência, para separar "o modelo é lento" de "o
  pipeline é lento".
- **RTF (fator de tempo real)** = `transcribeMs / audioMs`. Abaixo de 1,0 é mais
  rápido que tempo real. É o número que prevê o comportamento em falas longas.

Instrumentação já no código: `domain.Metrics` preenchido por `app.runCycle` com
um único relógio monotônico (as somas fecham), publicado em `metrics.cycle` e
persistido em `dictation_history.latency_ms`.
`observability.LatencyRecorder` calcula p50/p95 em janela deslizante de 200
amostras — janela, e não histórico, porque o interesse é "como está agora": uma
troca de modelo distorceria a média histórica.

### Como medir sem a mão humana no meio

O adaptador `audio/fake` com `Realtime = true` entrega os frames **no ritmo do
áudio real**. Isso faz o benchmark exercitar o pipeline inteiro — ring buffer,
ticker de níveis, backpressure, goroutines — e não só a chamada HTTP. A
alternativa (chamar `Transcriber.Transcribe` direto) mediria o whisper, não o
app.

Os dois componentes que **não** dão para medir assim são constantes conhecidas,
somadas no relatório: 15 ms de detecção do release e ~2 ms de `SendInput`. O
checklist manual confirma a ordem de grandeza com cronômetro em tela.

### Metas (hipóteses a validar, não promessas)

Referência: notebook mediano, 8 núcleos, sem GPU dedicada; fala de ~5 s.

| Modelo | RTF esperado | `endToEnd` p50 | p95 |
|---|---|---|---|
| `small`, CPU, 4 threads | 0,35–0,6 | < 2,5 s | < 4 s |
| `small`, CUDA | 0,10–0,20 | < 1,2 s | < 2 s |
| `large-v3-turbo`, CPU | 0,8–1,5 | < 6 s | < 9 s |
| `large-v3-turbo`, CUDA | 0,15–0,30 | < 1,8 s | < 3 s |

Critério de aceitação do produto: **p95 abaixo de 4 s** na configuração padrão
(`small`, CPU). Acima disso o ditado deixa de ser mais rápido que digitar, que é
a razão de o app existir.

### Variáveis controladas

Cada rodada fixa: modelo, `gpu`, `threads`, `beamSize`, `dictionary` (on/off).
Entre rodadas: reiniciar o `whisper-server` (para não medir cache de modelo
quente), rodar com a máquina ociosa, 3 repetições por item e usar a **mediana**
(a média seria dominada por um pico de agendamento do SO).

---

## 2. Taxa de erro de palavras (WER)

### Métrica

WER clássico sobre texto normalizado:

```
WER = (substituições + inserções + remoções) / palavras_na_referência
```

Normalização antes de comparar — e **só** isto, para não esconder erro real:
minúsculas, remoção de pontuação de fim de frase, colapso de espaços.
Acentuação **não** é normalizada: errar "nao" por "não" é erro em pt-BR.

### A métrica que realmente interessa: `wer_terms`

WER global em pt-BR com áudio limpo fica baixo e esconde o problema real deste
app: o whisper erra justamente os **termos técnicos**. Daí uma segunda métrica,
restrita às palavras marcadas como vocabulário técnico na referência:

```
wer_terms = erros nos termos marcados / total de termos marcados
```

Exemplo do que se quer capturar: a frase "rodar kubectl apply no cluster de
staging" tem 7 palavras; errar `kubectl` dá WER global de 14% — e `wer_terms` de
**100%**. O segundo número é o que diz se o dicionário funciona.

### Conjunto de avaliação

`testdata/bench/manifest.json`, versionado no repositório (os WAV ficam fora do
git e são baixados por script, por tamanho).

```jsonc
{
  "name": "ptbr-devinfra-v1",
  "items": [
    {
      "audio": "001.wav",                  // 16 kHz mono
      "reference": "rodar kubectl apply no cluster de staging",
      "terms": ["kubectl", "cluster", "staging"],
      "speaker": "a",
      "noise": "quiet"                     // quiet | fan | street
    }
  ]
}
```

Composição planejada — ~60 itens, 3 a 15 s cada:

| Categoria | Itens | Exemplo |
|---|---|---|
| Comandos de terminal | 15 | "git rebase interativo na branch de feature" |
| Infra e cloud | 15 | "aplicar o Terraform no workspace de produção" |
| Código e revisão | 15 | "essa goroutine vaza porque o context não é cancelado" |
| Português corrente | 10 | controle: mede se o `initial_prompt` **piora** o texto comum |
| Fala difícil | 5 | hesitação, ruído de ventilador, fala rápida |

Os 10 itens de controle existem para pegar o efeito colateral mais provável do
`initial_prompt`: enviesar o modelo para termos técnicos **onde não há nenhum**.
Se `wer` subir no controle enquanto `wer_terms` cai, o orçamento de prompt está
grande demais.

Gravação: o próprio `lunnactl`, com dois ou três falantes e os três perfis de
ruído, para o número não medir um único timbre.

### Matriz de comparação

```
modelo        × {small, large-v3-turbo}
aceleração    × {CPU, GPU se disponível}
dicionário    × {sem, só initial_prompt, só pós-processamento, ambos}
```

As quatro variantes de dicionário são a parte mais útil do benchmark, e a razão
de `dictation_history.text_raw` existir: comparar `text` com `text_raw` mede o
pós-processamento **sem regravar áudio**. Hipóteses a testar:

- o `initial_prompt` sozinho melhora `wer_terms` mais que a substituição textual,
  porque acerta o termo na decodificação e não só depois;
- a substituição textual sozinha é menos eficaz e pode **introduzir** erro em
  homófono legítimo;
- os dois juntos dão o melhor `wer_terms`, com risco de piorar o `wer` do
  controle.

### Saída

```
$ lunnactl bench -dataset testdata/bench/manifest.json

conjunto: ptbr-devinfra-v1 (60 itens, 3 repetições)
máquina:  AMD Ryzen 7 5800H, 16 GB, sem GPU

MODELO                GPU  THR  DICIONARIO     WER    WER_TERMOS  RTF    E2E p50   E2E p95
ggml-small            off    4  nenhum        8,4%        31,0%   0,42     2,1 s     3,4 s
ggml-small            off    4  prompt        7,9%        12,5%   0,44     2,2 s     3,6 s
ggml-small            off    4  prompt+pos    7,7%         9,0%   0,44     2,2 s     3,6 s
ggml-large-v3-turbo   off    4  prompt+pos    4,1%         4,5%   1,10     5,8 s     8,2 s

(números ilustrativos do formato — não medidos)
```

A tabela vai para `benchmark_runs` e para o README quando houver números reais.
**Nenhum número de desempenho entra no README antes de ser medido.**

---

## 3. Reprodutibilidade

O que o benchmark fixa para que duas execuções sejam comparáveis:

| Fator | Como é fixado |
|---|---|
| `temperature` | `0` — saída determinística do whisper |
| `beamSize` | registrado na rodada; greedy por padrão |
| Ordem do `initial_prompt` | determinística por contrato (`weight DESC, usage_count DESC, term NOCASE ASC`), com teste nos **dois** repositórios |
| Versão do `whisper-server` e do modelo | gravadas em `notes`, junto com CPU/GPU e versão do app |
| Estado térmico | 3 repetições, mediana; rodada de aquecimento descartada |
| Cache de modelo | processo reiniciado entre rodadas |

Limitação honesta: `wer_terms` depende da marcação manual de termos na
referência, que é subjetiva nas bordas ("cluster" é termo técnico?). A regra
adotada é marcar o que está no dicionário do app — o que torna a métrica
circular de propósito: ela mede exatamente aquilo que o dicionário se propõe a
consertar.
