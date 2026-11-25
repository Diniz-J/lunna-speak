# Protótipo: o pop-up consegue aparecer sem roubar o foco?

Experimento que responde ao **R-01** de [`docs/RISCOS.md`](../../docs/RISCOS.md),
o risco crítico do projeto.

## A pergunta, e por que ela decide a arquitetura da UI

O [ADR-001](../../docs/DECISOES.md#adr-001--wails-para-a-ui-e-janela-win32-própria-para-o-pop-up)
assume que o pop-up de ditado pode aparecer sobre a janela do usuário **sem
roubar o foco dela**. Se essa premissa for falsa, o `SendInput(Ctrl+V)` do
adaptador de colagem entrega o texto no nosso próprio app em vez de no editor —
e a função principal do produto para de funcionar.

Antes de construir qualquer janela, vale gastar meia hora provando que a
premissa se sustenta. Se não se sustentar, o plano B (desenhar o pop-up com
GDI/Direct2D, sem WebView) entra em cena e o trabalho de UI feito antes disso
seria desperdício.

## Três estágios, do seguro ao arriscado

| Estágio | O que monta | Dependências |
|---|---|---|
| **1** | janela Win32 nua: `WS_POPUP` + `WS_EX_NOACTIVATE｜TOPMOST｜TOOLWINDOW｜LAYERED` | nenhuma (Go puro + `x/sys`) |
| **2** | o mesmo, com um controle **`EDIT` focável** dentro | nenhuma |
| **3** | o mesmo, com um **WebView2** dentro | cgo + WebView2 Runtime — **não implementado** |

O estágio 2 existe porque o risco real não é a janela: é o conteúdo que *quer*
o foco. Um `EDIT` é o aproximador mais barato de "um WebView2 com um campo de
texto", e custa zero dependência. Se o estágio 2 reprovar, o estágio 3 não tem
chance e o plano B é decidido sem escrever uma linha de cgo.

**O estágio 3 continua em aberto.** Um estágio 1 e 2 verdes são condição
necessária, não suficiente: o WebView2 roda em processo separado e suas regras
de ativação não são as de um controle filho comum.

## Resultado (25/11/2026, Windows 11)

**Executado.** A pergunta foi respondida: os estágios 1, 2 e 3 passam — a janela
não rouba o foco e o `Ctrl+V` chega ao destino, confirmado a olho pelo marcador
aparecendo na janela correta.

O estágio 4 (depois de cliques) **falha com o `EDIT` dentro e passa sem ele**,
com 3 cliques recusados por `MA_NOACTIVATE`. Essa comparação isola a causa:
conteúdo focável, não o estilo da janela. Daí a restrição de projeto registrada
em `RISCOS.md`, R-01 — o pop-up é não interativo.

O estágio 3 do README (WebView2 dentro) **continua não implementado**, e é a
única parte do R-01 ainda em aberto.

## Como rodar

No Windows 10/11, em uma sessão gráfica (não funciona por SSH sem desktop):

```powershell
go run ./prototypes/popup-sem-foco -wait 6 -hold 10 -paste
```

O programa dá 6 segundos para você **clicar na janela que deve receber o
texto** — um Notepad vazio é o alvo mais fácil de ler. Depois ele mede, mostra
o pop-up por 10 segundos e imprime o veredito.

Para me mandar o resultado:

```powershell
go run ./prototypes/popup-sem-foco -paste -json > resultado.json
```

Compilar só para conferir, sem rodar:

```bash
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./prototypes/popup-sem-foco
```

## Como o veredito é formado

Três sinais independentes, nenhum deles "pareceu ok":

1. **`GetForegroundWindow()` não mudou** — a janela em primeiro plano continua
   a mesma de antes do pop-up existir;
2. **`GetActiveWindow()` da nossa thread é zero** — nada nosso ficou ativo;
3. **o pop-up não recebeu `WM_ACTIVATE` nem `WM_SETFOCUS`** — contados dentro
   do próprio window proc.

Qualquer um falhando reprova o estágio. O relatório diz **qual** falhou, e o
processo sai com código 2 se algum estágio reprovou (serve em script).

O contador de `WM_MOUSEACTIVATE` é informativo: ele registra que você clicou
no pop-up e que a ativação foi recusada com `MA_NOACTIVATE`. Vale clicar
durante os segundos de `-hold`, porque `WS_EX_NOACTIVATE` **não** impede
ativação por clique — só `MA_NOACTIVATE` impede.

### O teste de colagem exige o seu olho

Com `-paste`, o programa põe um marcador tipo `[lunna-proto-1764...]` no
clipboard e envia `Ctrl+V`. **Nenhuma medição programática confirma onde o
texto caiu** — você tem de olhar se o marcador apareceu no Notepad.

Isso importa: a tabela pode dizer PASSOU e a colagem ainda ter ido para o lugar
errado, se o foco saiu e voltou entre as medições. O relatório avisa isso em
voz alta.

## O que este protótipo não é

- **Não é código de produção.** Ele não trata erro de recurso com cuidado, não
  libera o `GlobalAlloc` em todos os caminhos de falha e não tem teste
  automatizado. É um instrumento de medição descartável.
- **Não importa nada de `internal/`**, de propósito: deve ser copiável para um
  repositório vazio sem arrastar o projeto.
- **Não substitui o checklist manual** de
  [`docs/TESTES.md`](../../docs/TESTES.md) — ele responde uma pergunta, não
  valida o produto.

## Sobre a verificação do layout de memória

`WNDCLASSEXW` e `INPUT` são passados por ponteiro para o Win32; um tamanho
errado faz a API ler lixo, e o `SendInput` rejeita a chamada por `cbSize`
divergente. O arquivo carrega **asserções que o compilador verifica**:

```go
var (
    _ [unsafe.Sizeof(wndClassExW{})]byte = [80]byte{} // WNDCLASSEXW, amd64
    _ [unsafe.Sizeof(keyInput{})]byte    = [40]byte{} // INPUT, amd64
)
```

Se um campo ou preenchimento mudar, o **build quebra** — em vez de falhar em
tempo de execução na máquina do usuário. O build cruzado do CI já exercita
isso, então o ABI está conferido mesmo sem ninguém rodar o programa.
