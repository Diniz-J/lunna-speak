// Command popup-sem-foco responde, com medicao e nao com inspecao visual, a
// pergunta do risco R-01 de docs/RISCOS.md:
//
//	uma janela Win32 sem borda, sempre no topo e com WS_EX_NOACTIVATE
//	consegue aparecer SEM roubar o foco da janela de destino?
//
// Isso importa porque o ditado inteiro depende disso: se o pop-up roubar o
// foco, o Ctrl+V do adaptador de colagem vai para o nosso proprio app em vez
// de ir para o editor do usuario, e o produto nao funciona. O ADR-001 assume
// que da; este programa verifica.
//
// O que ele NAO responde: se o WebView2 hospedado dentro desse pop-up tambem
// se comporta. Isso e o estagio 3, que exige cgo e o runtime do WebView2 — ver
// README.md. O estagio 2 daqui aproxima o problema colocando um controle
// focavel (um EDIT) dentro do pop-up, que e a parte do WebView2 que
// efetivamente tenta tomar o foco.
//
// Veredito por tres sinais independentes, nao por "pareceu ok":
//
//  1. GetForegroundWindow() continua apontando para a MESMA janela de antes;
//  2. GetActiveWindow() da nossa thread continua zero (nada nosso ativo);
//  3. o pop-up nao recebeu WM_ACTIVATE nem WM_SETFOCUS.
//
// Qualquer um dos tres falhando reprova o estagio.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"
)

// options parametriza a sondagem.
type options struct {
	// Wait e a contagem antes de medir, para o operador clicar na janela de
	// destino (um Notepad, um terminal) e sair do console deste programa.
	Wait time.Duration
	// Hold e quanto o pop-up fica visivel no fim, para inspecao a olho e para
	// o operador tentar CLICAR nele — um clique que ative a janela seria
	// reprovacao, e o contador de WM_MOUSEACTIVATE registra a tentativa.
	Hold time.Duration
	// Stage2 adiciona um controle focavel (EDIT) dentro do pop-up.
	Stage2 bool
	// Paste faz o teste ponta a ponta: poe um marcador no clipboard e envia
	// Ctrl+V por SendInput, com o pop-up visivel.
	Paste bool
}

// observation e uma medicao em um instante do experimento.
type observation struct {
	Label string `json:"label"`

	ForegroundHWND  uintptr `json:"foregroundHwnd"`
	ForegroundTitle string  `json:"foregroundTitle"`
	ForegroundExe   string  `json:"foregroundExe"`

	// OurActiveHWND e GetActiveWindow() na thread que criou o pop-up. Zero
	// significa que nenhuma janela nossa esta ativa — que e o esperado.
	OurActiveHWND uintptr `json:"ourActiveHwnd"`

	ActivateCount      int `json:"wmActivate"`
	SetFocusCount      int `json:"wmSetFocus"`
	MouseActivateCount int `json:"wmMouseActivate"`
}

// result e o relatorio completo da sondagem.
type result struct {
	OS        string        `json:"os"`
	Baseline  observation   `json:"baseline"`
	Stages    []observation `json:"stages"`
	PasteSent bool          `json:"pasteSent"`
	// PasteMarker e o texto posto no clipboard; o operador confere se ele
	// apareceu na janela de destino.
	PasteMarker string   `json:"pasteMarker"`
	Notes       []string `json:"notes"`
}

// pass diz se uma observacao manteve o foco onde estava.
func (r result) pass(o observation) bool {
	return o.ForegroundHWND == r.Baseline.ForegroundHWND &&
		o.OurActiveHWND == 0 &&
		o.ActivateCount == 0 &&
		o.SetFocusCount == 0
}

func main() {
	o := options{}
	var wait, hold int
	flag.IntVar(&wait, "wait", 6, "segundos de espera antes de medir (clique na janela de destino nesse tempo)")
	flag.IntVar(&hold, "hold", 10, "segundos com o pop-up visivel no fim, para inspecao e para tentar clicar nele")
	flag.BoolVar(&o.Stage2, "stage2", true, "estagio 2: adiciona um controle focavel (EDIT) dentro do pop-up")
	flag.BoolVar(&o.Paste, "paste", false, "teste ponta a ponta: poe um marcador no clipboard e envia Ctrl+V")
	asJSON := flag.Bool("json", false, "imprime o relatorio em JSON (para colar de volta na conversa)")
	flag.Parse()

	o.Wait = time.Duration(wait) * time.Second
	o.Hold = time.Duration(hold) * time.Second

	res, err := probe(o)
	if err != nil {
		fmt.Fprintf(os.Stderr, "popup-sem-foco: %v\n", err)
		os.Exit(1)
	}

	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(res); err != nil {
			fmt.Fprintf(os.Stderr, "popup-sem-foco: %v\n", err)
			os.Exit(1)
		}
	} else {
		printReport(res)
	}

	// Codigo de saida util em script: 0 se todos os estagios passaram.
	for _, s := range res.Stages {
		if !res.pass(s) {
			os.Exit(2)
		}
	}
}

func printReport(r result) {
	fmt.Printf("\n%s\n", strings.Repeat("=", 72))
	fmt.Printf("R-01: o pop-up consegue aparecer sem roubar o foco?\n")
	fmt.Printf("%s\n\n", strings.Repeat("=", 72))

	fmt.Printf("Janela de destino medida antes de tudo:\n")
	fmt.Printf("  HWND  %#x\n", r.Baseline.ForegroundHWND)
	fmt.Printf("  exe   %s\n", orDash(r.Baseline.ForegroundExe))
	fmt.Printf("  titulo %q\n\n", r.Baseline.ForegroundTitle)

	fmt.Printf("%-44s %-8s %s\n", "ESTAGIO", "VEREDITO", "POR QUE")
	for _, s := range r.Stages {
		verdict := "PASSOU"
		if !r.pass(s) {
			verdict = "FALHOU"
		}
		fmt.Printf("%-44s %-8s %s\n", trunc(s.Label, 44), verdict, reason(r, s))
	}

	if r.PasteSent {
		fmt.Printf("\nTeste de colagem: enviei Ctrl+V com o marcador %q no clipboard.\n", r.PasteMarker)
		fmt.Printf("  CONFIRA A MAO: o marcador apareceu na janela de destino acima?\n")
		fmt.Printf("  Se apareceu, o caminho clipboard + SendInput funciona com o pop-up visivel.\n")
		fmt.Printf("  Se nao apareceu, o foco foi para outro lugar — reprova, mesmo que a\n")
		fmt.Printf("  tabela acima diga PASSOU (o foco pode ter voltado antes da medicao).\n")
	}

	if len(r.Notes) > 0 {
		fmt.Printf("\nObservacoes:\n")
		for _, n := range r.Notes {
			fmt.Printf("  - %s\n", n)
		}
	}
	fmt.Println()
}

// reason explica o veredito pelos tres sinais, para o relatorio nao exigir
// que quem le saiba de cor o que foi medido.
func reason(r result, o observation) string {
	var bad []string
	if o.ForegroundHWND != r.Baseline.ForegroundHWND {
		bad = append(bad, fmt.Sprintf("o foreground mudou para %#x (%s)", o.ForegroundHWND, orDash(o.ForegroundExe)))
	}
	if o.OurActiveHWND != 0 {
		bad = append(bad, fmt.Sprintf("uma janela nossa ficou ativa (%#x)", o.OurActiveHWND))
	}
	if o.ActivateCount != 0 {
		bad = append(bad, fmt.Sprintf("recebemos %d WM_ACTIVATE", o.ActivateCount))
	}
	if o.SetFocusCount != 0 {
		bad = append(bad, fmt.Sprintf("recebemos %d WM_SETFOCUS", o.SetFocusCount))
	}
	if len(bad) == 0 {
		s := "foreground intacto, nada nosso ativo, sem WM_ACTIVATE/WM_SETFOCUS"
		if o.MouseActivateCount > 0 {
			s += fmt.Sprintf("; %d clique(s) recusado(s) com MA_NOACTIVATE", o.MouseActivateCount)
		}
		return s
	}
	return strings.Join(bad, "; ")
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func trunc(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-3] + "..."
}
