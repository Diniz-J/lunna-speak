# frontend

Interface do lunna-speak. HTML/CSS/JS puros, sem framework e sem build step:
o Wails embute esta pasta no binario via `embed.FS`.

## Duas janelas, dois documentos

| Pasta      | Janela                        | Papel |
|------------|-------------------------------|-------|
| `main/`    | janela principal              | histórico, configurações, dicionário, modelos, diagnóstico |
| `overlay/` | pop-up flutuante do atalho    | estado, texto transcrito e onda de frequência |

O pop-up é um documento separado porque ele vive em uma janela Win32 própria
(`WS_EX_NOACTIVATE`, sem borda, sempre no topo) — ver `docs/DECISOES.md`,
ADR-001. Compartilhar um documento com a janela principal obrigaria a
sincronizar dois estados de roteamento sem nenhum ganho.

## Contrato com o backend

A fonte da verdade é `internal/uibridge/contract.go`:

- **backend → UI:** eventos nomeados (`state.changed`, `audio.levels`,
  `transcript.final`, `session.error`, `engine.status`, `model.progress`,
  `config.changed`, `metrics.cycle`), entregues por `runtime.EventsOn`.
- **UI → backend:** chamadas de método nos bindings do Wails, exatamente a
  interface `uibridge.API`.

Regras que o frontend deve respeitar:

1. **`audio.levels` é descartável.** Chegam ~30 por segundo e podem faltar.
   Nunca acumule; desenhe o último e descarte o resto.
2. **Use `requestAnimationFrame` para desenhar**, não um callback por evento:
   30 eventos/s não significam 30 repaints/s úteis.
3. **Confira o `protocolVersion`** no `Handshake()` antes de assinar eventos.
   Divergência mostra erro em vez de quebrar silenciosamente.
4. **`cycleId`** descarta eventos atrasados de um ciclo anterior.
5. **Nada de texto de erro no frontend.** O backend já manda `message` em
   pt-BR pronto para exibir (`SessionError`); o frontend escolhe o ícone pelo
   `code`.

## Testes

A janela principal é verificada num Chromium de verdade, sem Wails e sem
Windows:

```bash
node scripts/test-ui.mjs
```

Isso é possível justamente por causa da regra do `bridge.js` acima: como ele é
a única camada que conhece o objeto global do Wails, o script instala um
backend falso em `window.go.app.Service` e dirige a UI como um usuário faria.
Roda no CI (job `ui`).

O que esses testes cobrem é comportamento, não aparência: que cada aba chama o
método certo, que o formulário envia **patch parcial**, que texto do usuário
nunca vira HTML, que erro do backend aparece na barra de status, e que
divergência de protocolo para a UI. Não há comparação de screenshot — um teste
de pixel aqui quebraria a cada ajuste de CSS sem apontar defeito real.

## Desenvolvimento

```bash
wails dev -tags wails
```

O `wails dev` serve esta pasta com hot reload. Sem o Wails instalado, o núcleo
roda headless (`go run ./cmd/lunna-speak`) e os eventos saem no log em nível
debug.
