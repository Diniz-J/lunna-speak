# Documentação

| Documento | Conteúdo |
|---|---|
| [`ARCHITECTURE.md`](ARCHITECTURE.md) | camadas, diagramas de componentes e de fluxo, máquina de estados, contrato de eventos, concorrência e backpressure, interfaces |
| [`DECISOES.md`](DECISOES.md) | 9 ADRs: Wails, whisper sidecar, malgo, clipboard, SQLite, modelo/GPU, config, push-to-talk, build tags |
| [`CONFIG.md`](CONFIG.md) | esquema completo de configuração, variáveis de ambiente, regras de validação |
| [`DATABASE.md`](DATABASE.md) | esquema SQLite, PRAGMAs, migrations, decisões de modelagem |
| [`TESTES.md`](TESTES.md) | o que é automatizado, o que exige Windows (checklist), CI |
| [`RELEASE.md`](RELEASE.md) | empacotamento, SmartScreen, pipeline, atualização |
| [`BENCHMARK.md`](BENCHMARK.md) | protocolo de medição de latência e de WER em pt-BR técnico |
| [`RISCOS.md`](RISCOS.md) | 17 riscos com mitigação e 8 questões abertas |

Ordem sugerida de leitura: `ARCHITECTURE` → `DECISOES` → o resto conforme a
necessidade.
