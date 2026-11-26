//go:build windows

package win32

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
)

// Estes testes rodam no job do Windows do CI. Nao cobrem o que exige uma
// sessao interativa com janela em foco (a colagem chegar num app de verdade),
// mas cobrem bastante mais do que "compila": as ligacoes Win32 respondem, os
// structs tem o layout que a API aceita, o clipboard faz round-trip, e o
// nivel de integridade e lido.
//
// Regra de cada teste aqui: quando o ambiente nao suporta a operacao, usar
// t.Skip com o motivo — e nunca mascarar uma falha real como "ambiente".

// exigeEntradaReal pula o teste que envia teclas ou mexe no clipboard de
// verdade. Sao efeitos na sessao de quem esta usando a maquina (o "a🎙b" cai
// na janela em foco), entao so rodam quando pedidos. O CI liga a variavel.
func exigeEntradaReal(t *testing.T) {
	t.Helper()
	if os.Getenv("LUNNA_TEST_INPUT") != "1" {
		t.Skip("envia teclas ou altera o clipboard; rode com LUNNA_TEST_INPUT=1")
	}
}

func TestScanCodeResolveTeclasReais(t *testing.T) {
	// Se MapVirtualKeyW nao estiver ligado direito, isto devolve zero e o
	// Ctrl+V sai sem scancode — justamente o que sendCtrlV quer evitar.
	for _, c := range []struct {
		nome string
		vk   uint32
	}{{"Ctrl", vkControl}, {"V", vkV}} {
		if got := scanCode(c.vk); got == 0 {
			t.Errorf("scanCode(%s) = 0: MapVirtualKeyW nao resolveu", c.nome)
		}
	}
}

// Prova em TEMPO DE EXECUCAO o que a assercao de ABI prova em compilacao: o
// Windows aceita o cbSize do nosso struct INPUT. Se o layout estivesse errado,
// SendInput recusaria a chamada e nada seria inserido.
func TestSendInputAceitaOLayoutDoINPUT(t *testing.T) {
	exigeEntradaReal(t)
	// VK_F24: nenhuma aplicacao comum liga nada nela, entao mesmo que o runner
	// tenha alguma janela em foco, o evento nao causa efeito visivel.
	const vkF24 = 0x87
	err := sendInputs([]keyInput{
		{typ: inputKeyboard, wVk: vkF24, wScan: scanCode(vkF24)},
		{typ: inputKeyboard, wVk: vkF24, wScan: scanCode(vkF24), dwFlags: keyEventFKeyUp},
	})
	if err != nil {
		t.Fatalf("SendInput recusou o struct INPUT: %v", err)
	}
}

func TestFormatosRegistradosResolvem(t *testing.T) {
	if htmlFormat() == 0 {
		t.Error("RegisterClipboardFormatW(\"HTML Format\") devolveu 0")
	}
	if rtfFormat() == 0 {
		t.Error("RegisterClipboardFormatW(\"Rich Text Format\") devolveu 0")
	}
	fs := formatosRestauraveis()
	if !fs[cfUnicodeText] {
		t.Error("CF_UNICODETEXT deveria ser restauravel")
	}
	// CF_BITMAP e um HBITMAP, nao um HGLOBAL: tratar como restauravel faria
	// GlobalSize ler memoria que nao e nossa.
	const cfBitmap = 2
	if fs[cfBitmap] {
		t.Error("CF_BITMAP nao pode estar na allowlist: o handle nao e HGLOBAL")
	}
}

// Round-trip real no clipboard do sistema.
//
// O teste e educado por construcao: tira um snapshot antes, faz o que precisa,
// e restaura no fim — que e exatamente o fluxo que o adaptador usa em
// producao, para devolver o clipboard como estava.
func TestClipboardRoundTrip(t *testing.T) {
	exigeEntradaReal(t)
	inj := New()
	ctx := context.Background()

	antes, err := inj.Snapshot(ctx)
	if err != nil {
		if errors.Is(err, domain.ErrClipboardLocked) {
			t.Skip("o clipboard esta tomado por outro processo neste ambiente")
		}
		t.Fatalf("Snapshot: %v", err)
	}
	t.Cleanup(func() {
		if err := inj.Restore(context.Background(), antes); err != nil {
			t.Logf("aviso: nao foi possivel devolver o clipboard original: %v", err)
		}
	})

	const texto = "ditado de teste: acentuação, ç e emoji 🎙"
	if err := inj.SetText(ctx, texto); err != nil {
		t.Fatalf("SetText: %v", err)
	}

	depois, err := inj.Snapshot(ctx)
	if err != nil {
		t.Fatalf("Snapshot depois do SetText: %v", err)
	}
	b, ok := depois.Formats[ports.ClipboardFormat(cfUnicodeText)]
	if !ok {
		t.Fatalf("CF_UNICODETEXT ausente; formatos: %v", chaves(depois.Formats))
	}
	if lido := decodeUTF16(b); lido != texto {
		t.Errorf("texto lido = %q, quer %q", lido, texto)
	}
}

// Restaurar um snapshot vazio tem de LIMPAR o clipboard, nao deixar o que
// estava: "estava vazio antes do ditado" e um estado a preservar como outro
// qualquer.
func TestRestoreDeSnapshotVazioLimpaOClipboard(t *testing.T) {
	exigeEntradaReal(t)
	inj := New()
	ctx := context.Background()

	antes, err := inj.Snapshot(ctx)
	if err != nil {
		if errors.Is(err, domain.ErrClipboardLocked) {
			t.Skip("o clipboard esta tomado por outro processo neste ambiente")
		}
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = inj.Restore(context.Background(), antes) })

	if err := inj.SetText(ctx, "alguma coisa"); err != nil {
		t.Fatal(err)
	}
	if err := inj.Restore(ctx, ports.Snapshot{Empty: true}); err != nil {
		t.Fatalf("Restore(vazio): %v", err)
	}

	depois, err := inj.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(depois.Formats) != 0 {
		t.Errorf("o clipboard deveria estar vazio, tem %v", chaves(depois.Formats))
	}
}

func TestSetTextRecusaTextoComNUL(t *testing.T) {
	err := New().SetText(context.Background(), "antes\x00depois")
	if err == nil {
		t.Fatal("esperava erro: o clipboard nao aceita NUL no meio")
	}
	if hint := domain.Hint(err); !strings.Contains(hint, "nao aceita") {
		t.Errorf("hint = %q", hint)
	}
}

func TestInjectTextoVazioEhNoOp(t *testing.T) {
	if err := New().Inject(context.Background(), "", ports.InjectOptions{}); err != nil {
		t.Errorf("texto vazio deveria ser no-op, got %v", err)
	}
}

func TestInjectMetodoDesconhecido(t *testing.T) {
	err := New().Inject(context.Background(), "x", ports.InjectOptions{Method: "telepatia"})
	if !errors.Is(err, domain.ErrInvalidConfig) {
		t.Fatalf("quer ErrInvalidConfig, got %v", err)
	}
}

func TestCtxCanceladoNaoMexeNoClipboard(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	inj := New()
	if err := inj.SetText(ctx, "nao deveria escrever"); !errors.Is(err, context.Canceled) {
		t.Errorf("SetText com ctx cancelado: quer context.Canceled, got %v", err)
	}
	if _, err := inj.Snapshot(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("Snapshot com ctx cancelado: quer context.Canceled, got %v", err)
	}
	if _, err := inj.FocusInfo(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("FocusInfo com ctx cancelado: quer context.Canceled, got %v", err)
	}
}

// Le o nivel de integridade do PROPRIO processo. Se esta leitura falhar, a
// deteccao de janela elevada (que evita o app "colar e nada acontecer") esta
// quebrada.
func TestNivelDeIntegridadeDoProprioProcesso(t *testing.T) {
	rid, err := nivelDeIntegridadeDoProcesso(windows.CurrentProcess())
	if err != nil {
		t.Fatalf("nao foi possivel ler o proprio nivel de integridade: %v", err)
	}
	// Qualquer processo real fica entre untrusted (0x0) e system (0x4000).
	if rid == 0 || rid > 0x4000 {
		t.Errorf("RID de integridade implausivel: 0x%X", rid)
	}
	t.Logf("integridade do processo de teste: 0x%X", rid)
}

// Nao somos elevados em relacao a nos mesmos. Se isto der true, o adaptador
// recusaria colar em qualquer janela.
func TestNaoSomosElevadosEmRelacaoANosMesmos(t *testing.T) {
	if elevadoEmRelacaoANos(windows.CurrentProcess()) {
		t.Error("o proprio processo nao pode ser considerado elevado em relacao a si")
	}
}

// Num runner de CI nao ha janela em foco, e o esperado e um erro claro em vez
// de um alvo com campos zerados. Numa maquina com sessao grafica, o esperado e
// um alvo preenchido. Os dois sao corretos; o teste afirma a coerencia.
func TestFocusInfoOuTrazAlvoOuExplicaAAusencia(t *testing.T) {
	alvo, err := New().FocusInfo(context.Background())
	if err != nil {
		if !errors.Is(err, domain.ErrNoFocusTarget) {
			t.Fatalf("quer ErrNoFocusTarget, got %v", err)
		}
		t.Skip("sem janela em foco neste ambiente (esperado em CI headless)")
	}
	if alvo.HWND == 0 {
		t.Error("FocusInfo devolveu sucesso com HWND zero")
	}
	t.Logf("janela em foco: hwnd=%#x pid=%d exe=%q titulo=%q elevada=%v",
		alvo.HWND, alvo.ProcessID, alvo.Executable, alvo.Title, alvo.Elevated)
}

// typeText com o clipboard intocado: o caminho alternativo nao pode depender
// dele. Nao da para verificar o que chegou (nao ha app de destino), mas da
// para verificar que a sequencia de SendInput e aceita com texto que inclui
// par surrogate.
func TestTypeTextAceitaEmojiSemTocarOClipboard(t *testing.T) {
	exigeEntradaReal(t)
	inj := New()
	ctx := context.Background()

	antes, err := inj.Snapshot(ctx)
	if err != nil {
		if errors.Is(err, domain.ErrClipboardLocked) {
			t.Skip("clipboard tomado")
		}
		t.Fatal(err)
	}
	marcador := "marcador-" + time.Now().Format("150405.000")
	if err := inj.SetText(ctx, marcador); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = inj.Restore(context.Background(), antes) })

	// FocusInfo recusa em CI headless; o teste exercita typeText direto.
	if err := inj.typeText(ctx, "a🎙b", ports.InjectOptions{}); err != nil {
		t.Fatalf("typeText: %v", err)
	}

	depois, err := inj.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	b := depois.Formats[ports.ClipboardFormat(cfUnicodeText)]
	if decodeUTF16(b) != marcador {
		t.Error("typeText alterou o clipboard: o caminho de digitacao nao deveria toca-lo")
	}
}

// --- auxiliares ---

func decodeUTF16(b []byte) string {
	if len(b) < 2 {
		return ""
	}
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		u = append(u, uint16(b[i])|uint16(b[i+1])<<8)
	}
	return windows.UTF16ToString(u)
}

func chaves(m map[ports.ClipboardFormat][]byte) []ports.ClipboardFormat {
	out := make([]ports.ClipboardFormat, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
