# scripts

Scripts de desenvolvimento e release. PowerShell porque o alvo é Windows.

| Script | Para quê |
|---|---|
| `fetch-whisper-server.ps1` | baixa o `whisper-server.exe` pré-compilado para `engine/` |
| `fetch-model.ps1` | baixa um modelo `.bin` e confere o SHA-256 |
| `update-model-hashes.ps1` | calcula os SHA-256 e imprime o bloco Go para `internal/adapters/models/catalog.go` |
| `build.ps1` | compila o app (headless e, com `-Wails`, a UI) |
| `package.ps1` | gera o instalador Inno Setup |
| `check.ps1` | roda vet, lint, testes e cross-build — o mesmo que o CI |

Todos aceitam `-Help`. Nenhum deles baixa nada sem imprimir a URL antes.
