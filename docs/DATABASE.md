# Banco de dados

SQLite local em `%LOCALAPPDATA%\lunna-speak\lunna.db`, acessado por
`database/sql` com SQL escrito a mão. Driver `modernc.org/sqlite` (Go puro, sem
cgo) — ver [ADR-005](DECISOES.md#adr-005--sqlite-sem-cgo-sql-puro-e-migrations-versionadas).

- Esquema: [`migrations/0001_init.sql`](../internal/adapters/storage/sqlite/migrations/0001_init.sql)
- Migrador: [`migrate.go`](../internal/adapters/storage/sqlite/migrate.go)
- Repositórios: [`history.go`](../internal/adapters/storage/sqlite/history.go), [`dictionary.go`](../internal/adapters/storage/sqlite/dictionary.go)

```powershell
lunnactl migrate -list     # lista as migrations embutidas
lunnactl migrate           # aplica as pendentes e imprime a versão
```

## Convenções

- **Timestamps em `TEXT`**, RFC3339 UTC (`2026-01-31T12:00:00Z`). Escolhido em
  vez de `INTEGER` unix para que o banco seja legível com qualquer cliente
  SQLite durante o suporte.
- **Toda query é parametrizada.** Nenhum valor de usuário entra em string de SQL.
- **Nada de áudio no banco**: só texto e métricas.
- **Sem ORM.** Os `SELECT` são explícitos e a ordem das colunas é compartilhada
  com o `Scan` por uma constante.

## PRAGMAs

Aplicados na abertura (`sqlite.Pragmas()`), cada um com motivo:

| PRAGMA | Valor | Por quê |
|---|---|---|
| `journal_mode` | `WAL` | a UI lê o histórico sem bloquear a escrita do ciclo de ditado |
| `synchronous` | `NORMAL` | com WAL, perde no máximo as últimas transações em queda de energia — aceitável para histórico de ditado, e evita um `fsync` por inserção no caminho quente |
| `foreign_keys` | `ON` | o SQLite desliga por padrão |
| `busy_timeout` | `5000` | espera em vez de devolver `SQLITE_BUSY` na UI |

O pool é de **uma** conexão (`SetMaxOpenConns(1)`): o SQLite escreve melhor com
um escritor único, e um pool maior só geraria `SQLITE_BUSY`. Leituras
concorrentes continuam funcionando via WAL.

## Migrations

Nome: `NNNN_descricao.sql`, embutidas por `embed.FS`.

Garantias do migrador:

1. **Numeração sequencial sem lacunas** — lacuna ou duplicata falha no boot, não
   aplica metade do esquema (é erro do desenvolvedor, e aparece em teste).
2. **Uma transação por migration**, junto com a inserção em
   `schema_migrations`: ou a migration inteira vale, ou nada vale.
3. **Idempotente**: migrations já aplicadas são ignoradas (testado).
4. **Banco mais novo que o binário é recusado** com mensagem explícita — o
   usuário instalou uma versão antiga por cima. Corromper dados em silêncio
   seria pior.

## Tabelas

### `schema_migrations`

Controle do migrador: `version` (PK), `name`, `applied_at`.

### `dictation_history`

Uma linha por ditado concluído.

| Coluna | Tipo | Notas |
|---|---|---|
| `id` | INTEGER PK | — |
| `created_at` | TEXT | RFC3339 UTC |
| `text` | TEXT | texto final, após pós-processamento |
| `text_raw` | TEXT | saída crua do whisper. Permite medir o ganho do dicionário **sem regravar áudio** ([BENCHMARK](BENCHMARK.md)) |
| `language` | TEXT | padrão `pt` |
| `mode` | TEXT | `CHECK (mode IN ('prose','prompt'))` |
| `model_id` | TEXT | qual modelo produziu o texto |
| `audio_ms` | INTEGER | duração falada |
| `latency_ms` | INTEGER | fim da fala → texto colado |
| `app_name` | TEXT | executável que recebeu o texto (`code.exe`) |
| `injected` | INTEGER | `0` quando a colagem falhou e o texto ficou só no histórico |

Índice `idx_history_created_at (created_at DESC)` — a listagem padrão é "mais
recentes primeiro"; sem ele, *full scan* acima de alguns milhares de linhas.

`injected = 0` não é curiosidade: é o que permite o botão "colar de novo" após
um `ErrClipboardLocked`.

### `dictionary_terms`

| Coluna | Tipo | Notas |
|---|---|---|
| `id` | INTEGER PK | — |
| `term` | TEXT | forma correta (`kubectl`, `PostgreSQL`, `gRPC`) |
| `variants` | TEXT | **JSON array** das grafias que o whisper produz (`["cube cuttle"]`) |
| `weight` | INTEGER | ordena a inserção no `initial_prompt` quando o orçamento não cabe tudo |
| `enabled` | INTEGER | desliga sem perder o cadastro |
| `usage_count` | INTEGER | incrementado quando o termo é efetivamente aplicado; prioriza o vocabulário real do usuário |
| `created_at` / `updated_at` | TEXT | — |

- `variants` como JSON, não tabela filha: o dicionário é lido **inteiro em
  memória** a cada ciclo, então um `JOIN` por ditado não compraria nada.
- `idx_terms_term (term COLLATE NOCASE)` **UNIQUE**: `term` é a chave natural, e
  "Kubectl" e "kubectl" são o mesmo termo para o usuário. O `Upsert` usa
  `ON CONFLICT` nesse índice, então recadastrar atualiza em vez de duplicar
  (testado).
- `idx_terms_priority (enabled, weight DESC, usage_count DESC)` é a ordem exata
  de montagem do `initial_prompt`.

**Determinismo do `initial_prompt`.** A ordenação é
`weight DESC, usage_count DESC, term COLLATE NOCASE ASC`, e os repositórios
SQLite e memória compartilham a função de montagem (`memory.BuildPrompt`). Os
dois **têm de** produzir a mesma string, senão o benchmark compararia coisas
diferentes — há teste para isso nos dois pacotes.

### `app_metadata`

`key`/`value`. Versão que criou o banco, identificador local anônimo, avisos já
mostrados ("o clipboard anterior não pôde ser restaurado por completo").

### `benchmark_runs`

Resultados de `lunnactl bench`, no mesmo banco para que a CLI e a UI leiam da
mesma fonte.

| Coluna | Notas |
|---|---|
| `dataset`, `model_id`, `gpu`, `threads` | a configuração medida |
| `with_dictionary` | separa as rodadas com e sem `initial_prompt` |
| `samples` | itens do conjunto |
| `wer` | taxa de erro de palavras global |
| `wer_terms` | WER restrito ao vocabulário técnico — a métrica que importa aqui |
| `rtf_median` | mediana do fator de tempo real |
| `e2e_p50_ms` / `e2e_p95_ms` | latência ponta a ponta |
| `notes` | máquina, versão, observações |

## Retenção

`PurgeOlderThan(cutoff)` apaga o que é mais antigo que `history.retentionDays`
(padrão 90; `0` = guardar para sempre) e devolve quantas linhas removeu.

## Busca

`List` usa `LIKE ? ESCAPE '\'` com `%`, `_` e `\` **escapados** no termo do
usuário: um `%` digitado é literal. Sem isso, buscar `100%` casaria com tudo
(testado).

Acima de ~10⁵ linhas, o próximo passo é FTS5 (suportado pelo `modernc`) — é a
condição de revisão registrada no ADR-005.
