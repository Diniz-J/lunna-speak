-- 0001_init: esquema inicial do lunna-speak.
--
-- Convencoes:
--   * timestamps em TEXT no formato RFC3339 UTC ("2026-01-31T12:00:00Z").
--     Escolhido em vez de INTEGER unix para que o banco seja legivel com
--     qualquer cliente SQLite durante o diagnostico.
--   * nenhuma coluna aceita texto do usuario em nome de tabela/coluna; todas
--     as queries do app sao parametrizadas.
--   * nada de audio no banco: apenas texto e metricas.

CREATE TABLE IF NOT EXISTS dictation_history (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    created_at      TEXT    NOT NULL,
    text            TEXT    NOT NULL,
    -- text_raw guarda a saida crua do whisper antes do pos-processamento.
    -- Permite medir o ganho do dicionario sem regravar audio (docs/BENCHMARK.md).
    text_raw        TEXT    NOT NULL DEFAULT '',
    language        TEXT    NOT NULL DEFAULT 'pt',
    mode            TEXT    NOT NULL DEFAULT 'prose' CHECK (mode IN ('prose','prompt')),
    model_id        TEXT    NOT NULL DEFAULT '',
    audio_ms        INTEGER NOT NULL DEFAULT 0,
    latency_ms      INTEGER NOT NULL DEFAULT 0,
    app_name        TEXT    NOT NULL DEFAULT '',
    injected        INTEGER NOT NULL DEFAULT 1 CHECK (injected IN (0,1))
);

-- A listagem padrao e "mais recentes primeiro"; o indice evita full scan
-- quando o historico passa de alguns milhares de linhas.
CREATE INDEX IF NOT EXISTS idx_history_created_at
    ON dictation_history (created_at DESC);

CREATE TABLE IF NOT EXISTS dictionary_terms (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    term         TEXT    NOT NULL,
    -- variants e um JSON array de strings. Normalizar em tabela filha seria
    -- mais "correto", mas o dicionario e lido inteiro em memoria a cada ciclo:
    -- um JOIN por ditado nao compra nada.
    variants     TEXT    NOT NULL DEFAULT '[]',
    weight       INTEGER NOT NULL DEFAULT 0,
    enabled      INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0,1)),
    usage_count  INTEGER NOT NULL DEFAULT 0,
    created_at   TEXT    NOT NULL,
    updated_at   TEXT    NOT NULL
);

-- term e a chave natural: o mesmo termo nao deve ser cadastrado duas vezes.
-- NOCASE porque "Kubectl" e "kubectl" sao o mesmo termo para o usuario.
CREATE UNIQUE INDEX IF NOT EXISTS idx_terms_term
    ON dictionary_terms (term COLLATE NOCASE);

-- Ordem de insercao no initial_prompt.
CREATE INDEX IF NOT EXISTS idx_terms_priority
    ON dictionary_terms (enabled, weight DESC, usage_count DESC);

-- Metadados de instalacao (versao que criou o banco, id anonimo local).
CREATE TABLE IF NOT EXISTS app_metadata (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

-- Resultados de benchmark (docs/BENCHMARK.md). Ficam no mesmo banco para que
-- "lunnactl bench" e a UI leiam da mesma fonte.
CREATE TABLE IF NOT EXISTS benchmark_runs (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    created_at    TEXT    NOT NULL,
    -- dataset identifica o conjunto de audios usado.
    dataset       TEXT    NOT NULL,
    model_id      TEXT    NOT NULL,
    gpu           TEXT    NOT NULL DEFAULT 'off',
    threads       INTEGER NOT NULL DEFAULT 0,
    -- with_dictionary separa as rodadas com e sem initial_prompt.
    with_dictionary INTEGER NOT NULL DEFAULT 0 CHECK (with_dictionary IN (0,1)),
    samples       INTEGER NOT NULL DEFAULT 0,
    wer           REAL    NOT NULL DEFAULT 0,
    -- wer_terms e a taxa de erro restrita ao vocabulario tecnico.
    wer_terms     REAL    NOT NULL DEFAULT 0,
    rtf_median    REAL    NOT NULL DEFAULT 0,
    e2e_p50_ms    INTEGER NOT NULL DEFAULT 0,
    e2e_p95_ms    INTEGER NOT NULL DEFAULT 0,
    notes         TEXT    NOT NULL DEFAULT ''
);
