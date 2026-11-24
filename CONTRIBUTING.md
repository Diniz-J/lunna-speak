# Contribuindo

Obrigado pelo interesse no lunna-speak. É um projeto de portfólio, mas
contribuições são bem-vindas.

## Antes de começar

1. Abra uma issue descrevendo o bug ou a ideia, para alinharmos o escopo.
2. Leia [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) e
   [`docs/DECISOES.md`](docs/DECISOES.md). Mudanças que contrariam um ADR são
   aceitáveis — mas vêm com um ADR novo explicando o que mudou e por quê.

## Fluxo

1. Fork e branch a partir da `main`.
2. Commits pequenos, no padrão abaixo.
3. Rode as verificações antes de abrir o PR:

```bash
go build ./... && go vet ./... && go test ./...
```

No Windows, o conjunto completo (o mesmo do CI):

```powershell
.\scripts\check.ps1 -Race
```

4. PR para a `main`, explicando **o quê** e **por quê**.

## Commits e branches

[Conventional Commits](https://www.conventionalcommits.org/) com escopo, assunto
em **português**, minúsculo e sem ponto final:

```
<tipo>(<escopo>): <o que muda, no presente>
```

Tipos: `feat`, `fix`, `docs`, `refactor`, `test`, `perf`, `build`, `ci`, `chore`.

Escopos deste repositório:

| Escopo | Corresponde a |
|---|---|
| `domain` | `internal/domain` |
| `ports` | `internal/ports` |
| `core` | `internal/app`, `config`, `dsp`, `events`, `adapters`, `bootstrap` |
| `app` | `cmd/`, `frontend/` |
| `windows` | adaptadores Win32 e empacotamento |
| `db` | esquema e migrations |

Exemplos:

```
feat(core): recorta silencio das pontas do segmento antes de transcrever
fix(windows): restaurar o clipboard depois que o destino le o Ctrl+V
docs: registra o ADR da janela sem foco do pop-up
```

O corpo explica **por quê**, não o quê — o diff já diz o quê. Um commit por
mudança lógica: o PR tem de ser legível commit por commit, e `git bisect` tem de
funcionar (cada commit compila e passa nos testes).

Branches: `<tipo>/<descricao-curta-com-hifens>`, no mesmo vocabulário dos
commits — `feat/filtro-de-silencio`, `fix/clipboard-restaurado-cedo`,
`docs/adr-pop-up-sem-foco`.

O título do PR segue o mesmo padrão do commit, porque o merge é squash e o
título vira a mensagem na `main`.

Nada de atribuição de ferramenta no commit: `Co-Authored-By` é para pessoas.

## Regras de código

Estas não são preferências de estilo; são o que sustenta a arquitetura.

- **Dependências apontam para dentro.** `domain` importa só a stdlib. `ports`
  importa só `domain`. Nenhum adaptador importa outro adaptador. Só
  `internal/bootstrap` conhece adaptadores concretos.
- **Nada de `panic`** fora da inicialização do programa. Erros são retornados.
- **`context.Context` como primeiro parâmetro** em tudo que bloqueia, e
  respeitado de verdade (não ignorado com `_`).
- **Erros embrulhados** com `domain.Wrap(op, hint, err)` sobre um sentinela de
  `internal/domain/errors.go`. `hint` é texto curto em pt-BR, exibível ao
  usuário.
- **Queries parametrizadas.** Nenhum valor de usuário em string de SQL.
- **Código de plataforma atrás de build tag**, com par `_windows.go` /
  `_other.go` e `var _ ports.X = (*T)(nil)` nos dois.
- **Partes puras fora das tags.** Se der para testar sem Windows, fica em um
  arquivo sem tag e ganha teste.
- **Comentário explica o *porquê*, não o *o quê*.** Comentários em português são
  bem-vindos; identificadores, em inglês.
- Interface nova em `internal/ports` vem com o contrato documentado: quem é o
  dono do dado, o que acontece sob pressão, e quais erros são esperados.

## Adicionando uma dependência

O módulo tem duas dependências diretas, e isso é proposital. Uma nova precisa de
justificativa no PR: o que ela resolve, por que a stdlib não resolve, e se ela
exige cgo (se exigir, qual tag de build a isola).

## Dúvidas

Abra uma issue com a label `docs` ou `question`.
