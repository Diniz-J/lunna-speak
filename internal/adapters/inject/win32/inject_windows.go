//go:build windows

package win32

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
)

// Injector implementa ports.TextInjector e ports.Clipboard no Windows.
//
// Serializa internamente: duas colagens simultaneas embaralhariam o clipboard
// e a restauracao.
type Injector struct {
	mu sync.Mutex
	// warnedLossy evita repetir o aviso de clipboard nao restauravel.
	warnedLossy bool
	// onLossy recebe o aviso de clipboard parcialmente preservado, uma unica
	// vez por processo. Nulo = ninguem escutando.
	onLossy func(detalhe string)
}

var _ ports.TextInjector = (*Injector)(nil)
var _ ports.Clipboard = (*Injector)(nil)

// New cria o injetor.
func New() *Injector { return &Injector{} }

// OnLossyClipboard registra o aviso de "nao consegui preservar tudo que estava
// no clipboard". Chamado no maximo uma vez por processo: repetir a cada ditado
// transformaria um aviso util em barulho.
func (i *Injector) OnLossyClipboard(fn func(detalhe string)) {
	i.mu.Lock()
	i.onLossy = fn
	i.mu.Unlock()
}

// clipboardRetry e a politica de retry do OpenClipboard. Totaliza ~210 ms, o
// que cobre o caso comum (outro app abriu o clipboard por um instante) sem
// travar o ciclo de ditado.
var clipboardRetry = []time.Duration{0, 10 * time.Millisecond, 20 * time.Millisecond,
	40 * time.Millisecond, 60 * time.Millisecond, 80 * time.Millisecond}

// restoreDelayPadrao e a espera entre o Ctrl+V e a restauracao do clipboard.
//
// Existe porque o Ctrl+V e ASSINCRONO: SendInput apenas enfileira a tecla, e o
// app de destino le o clipboard quando processa a propria fila de mensagens.
// Restaurar antes disso faz o usuario colar o conteudo antigo — o bug mais
// visivel possivel neste adaptador.
const restoreDelayPadrao = 150 * time.Millisecond

// formatosRestauraveis sao os formatos de clipboard baseados em HGLOBAL que
// este adaptador sabe copiar e devolver.
//
// A lista e uma ALLOWLIST por necessidade de seguranca, nao por preguica:
// GetClipboardData devolve um HANDLE cujo tipo depende do formato. Para
// CF_UNICODETEXT e companhia e um HGLOBAL, e GlobalSize/GlobalLock valem. Para
// CF_BITMAP e um HBITMAP, para CF_PALETTE um HPALETTE: chamar GlobalSize
// nesses handles le memoria que nao e nossa. Qualquer formato fora desta lista
// e contado como perda e marca Lossy, que e exatamente o que o contrato de
// ports.Snapshot permite.
func formatosRestauraveis() map[uint32]bool {
	m := map[uint32]bool{
		cfUnicodeText: true,
		cfText:        true,
		cfOEMText:     true,
		cfLocale:      true,
		cfDIB:         true,
		cfDIBV5:       true,
		cfHDrop:       true,
	}
	if f := htmlFormat(); f != 0 {
		m[f] = true
	}
	if f := rtfFormat(); f != 0 {
		m[f] = true
	}
	return m
}

// Inject implementa ports.TextInjector.
//
// Sequencia obrigatoria (a mesma verificada contra o fake em internal/app):
//
//	FocusInfo -> Snapshot -> SetText -> SendInput(Ctrl+V) -> sleep -> Restore
func (i *Injector) Inject(ctx context.Context, text string, opts ports.InjectOptions) error {
	if text == "" {
		return nil
	}
	i.mu.Lock()
	defer i.mu.Unlock()

	switch opts.Method {
	case ports.MethodType:
		return i.typeText(ctx, text, opts)
	case ports.MethodPaste, "":
		return i.pasteText(ctx, text, opts)
	default:
		return domain.Wrap("win32.Inject", "metodo de entrega desconhecido: "+string(opts.Method),
			domain.ErrInvalidConfig)
	}
}

// pasteText implementa o caminho clipboard + Ctrl+V.
func (i *Injector) pasteText(ctx context.Context, text string, opts ports.InjectOptions) error {
	alvo, err := i.focusInfo()
	if err != nil {
		return err
	}
	// Checagem ANTES de mexer no clipboard: se o destino roda com privilegio
	// maior, o UIPI descarta o SendInput em silencio. Sem esta verificacao o
	// app pareceria quebrado ("falei e nada aconteceu") em vez de explicar.
	if alvo.Elevated {
		return domain.Wrap("win32.pasteText",
			"a janela em foco ("+alvo.Executable+") roda como administrador; o Windows bloqueia a colagem"+
				" a menos que o Lunna tambem rode elevado", domain.ErrNoFocusTarget)
	}

	var snap ports.Snapshot
	if opts.RestoreClipboard {
		// Falha no snapshot nao aborta o ditado: o texto transcrito vale mais
		// que o conteudo anterior do clipboard. Segue sem restaurar.
		s, err := i.snapshot()
		if err == nil {
			snap = s
		} else {
			i.avisarPerda("nao foi possivel ler o clipboard anterior: " + domain.Hint(err))
		}
	}

	if err := ctx.Err(); err != nil {
		return err
	}
	if err := i.setText(text); err != nil {
		return err
	}

	// Ultimo ponto de cancelamento: depois do SendInput o texto ja saiu.
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := sendCtrlV(); err != nil {
		return domain.Wrap("win32.pasteText", "nao foi possivel enviar Ctrl+V", err)
	}

	if !opts.RestoreClipboard || (snap.Formats == nil && !snap.Empty) {
		return nil
	}

	espera := opts.RestoreDelay
	if espera <= 0 {
		espera = restoreDelayPadrao
	}
	select {
	case <-ctx.Done():
		// O ctx terminou depois da colagem. O texto ja chegou ao destino,
		// entao o ditado foi um sucesso; so a restauracao se perde. Nao e erro.
		return nil
	case <-time.After(espera):
	}

	// Restore e best-effort por contrato: falhar aqui nao invalida o ditado.
	if err := i.restore(snap); err != nil {
		i.avisarPerda("o conteudo anterior do clipboard nao pode ser restaurado: " + domain.Hint(err))
	}
	return nil
}

// sendCtrlV envia Ctrl+V como quatro eventos em uma unica chamada.
//
// DESVIO do plano original (que previa KEYEVENTF_SCANCODE): aqui vao wVk E
// wScan preenchidos, SEM a flag de scancode. O motivo e que a flag faz o
// Windows IGNORAR wVk e enviar apenas o scancode, e aplicativos que leem o
// virtual-key (a maioria) deixariam de reconhecer o atalho. Preenchendo os
// dois campos sem a flag, tanto quem le wVk quanto quem le wScan funciona —
// que era a intencao do plano. Se MapVirtualKeyW falhar, wScan fica zero e o
// comportamento e o de sempre (so virtual-key).
func sendCtrlV() error {
	ctrl, v := uint16(vkControl), uint16(vkV)
	sCtrl, sV := scanCode(vkControl), scanCode(vkV)
	return sendInputs([]keyInput{
		{typ: inputKeyboard, wVk: ctrl, wScan: sCtrl},
		{typ: inputKeyboard, wVk: v, wScan: sV},
		{typ: inputKeyboard, wVk: v, wScan: sV, dwFlags: keyEventFKeyUp},
		{typ: inputKeyboard, wVk: ctrl, wScan: sCtrl, dwFlags: keyEventFKeyUp},
	})
}

// typeText implementa o caminho SendInput tecla por tecla (KEYEVENTF_UNICODE).
//
// Reserva para apps que ignoram Ctrl+V. Nao toca no clipboard, o que o torna o
// unico caminho seguro quando o clipboard esta tomado por outro processo.
func (i *Injector) typeText(ctx context.Context, text string, opts ports.InjectOptions) error {
	alvo, err := i.focusInfo()
	if err != nil {
		return err
	}
	if alvo.Elevated {
		return domain.Wrap("win32.typeText",
			"a janela em foco ("+alvo.Executable+") roda como administrador; o Windows bloqueia a digitacao simulada",
			domain.ErrNoFocusTarget)
	}

	// UTF-16 e nao runes: KEYEVENTF_UNICODE transporta uma unidade de codigo
	// UTF-16 por evento, entao um emoji (par surrogate) precisa de DOIS
	// eventos. Iterar por rune mandaria metade do caractere.
	unidades := utf16.Encode([]rune(text))

	// Blocos de 32 unidades: uma chamada por caractere multiplicaria o custo
	// de syscall, e um bloco unico gigante estouraria a fila de entrada do
	// Windows em textos longos.
	const bloco = 32
	for inicio := 0; inicio < len(unidades); inicio += bloco {
		if err := ctx.Err(); err != nil {
			return err
		}
		fim := min(inicio+bloco, len(unidades))

		eventos := make([]keyInput, 0, (fim-inicio)*2)
		for _, u := range unidades[inicio:fim] {
			eventos = append(eventos,
				keyInput{typ: inputKeyboard, wScan: u, dwFlags: keyEventFUnicode},
				keyInput{typ: inputKeyboard, wScan: u, dwFlags: keyEventFUnicode | keyEventFKeyUp},
			)
		}
		if err := sendInputs(eventos); err != nil {
			return domain.Wrap("win32.typeText", "a digitacao simulada foi interrompida", err)
		}
		if opts.TypeInterval > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(opts.TypeInterval):
			}
		}
	}
	return nil
}

// FocusInfo implementa ports.TextInjector.
func (i *Injector) FocusInfo(ctx context.Context) (ports.FocusTarget, error) {
	if err := ctx.Err(); err != nil {
		return ports.FocusTarget{}, err
	}
	return i.focusInfo()
}

// focusInfo e a versao sem ctx, usada internamente pelos caminhos de colagem
// que ja checaram cancelamento.
func (i *Injector) focusInfo() (ports.FocusTarget, error) {
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		// Acontece de verdade: tela de bloqueio, troca de usuario, ou o
		// instante em que nenhuma janela esta ativa.
		return ports.FocusTarget{}, domain.Wrap("win32.FocusInfo",
			"nenhuma janela esta em foco agora", domain.ErrNoFocusTarget)
	}

	alvo := ports.FocusTarget{HWND: hwnd, Title: windowTitle(hwnd)}

	var pid uint32
	procGetWindowThreadProcessID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	alvo.ProcessID = pid
	if pid == 0 {
		return alvo, nil
	}

	// PROCESS_QUERY_LIMITED_INFORMATION existe justamente para permitir
	// consultar processos de privilegio maior; PROCESS_QUERY_INFORMATION seria
	// negado e nos deixaria sem o nome do executavel.
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		// Sem handle nao ha executavel nem nivel de integridade. Tratar como
		// elevado e a suposicao conservadora: se nem abrir o processo podemos,
		// o UIPI tambem vai nos bloquear.
		alvo.Elevated = true
		return alvo, nil
	}
	defer windows.CloseHandle(h)

	alvo.Executable = exeDoProcesso(h)
	alvo.Elevated = elevadoEmRelacaoANos(h)
	return alvo, nil
}

// exeDoProcesso devolve apenas o nome do arquivo ("code.exe"), nao o caminho
// completo: e assim que a configuracao de modo prompt o compara.
func exeDoProcesso(h windows.Handle) string {
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return ""
	}
	caminho := windows.UTF16ToString(buf[:n])
	for j := len(caminho) - 1; j >= 0; j-- {
		if caminho[j] == '\\' || caminho[j] == '/' {
			return caminho[j+1:]
		}
	}
	return caminho
}

// Niveis de integridade (RIDs do SID de label obrigatorio). Nao estao em
// x/sys/windows, por isso ficam aqui com o nome original.
const (
	securityMandatoryMediumRID uint32 = 0x2000
	securityMandatoryHighRID   uint32 = 0x3000
)

// elevadoEmRelacaoANos diz se o processo tem integridade MAIOR que a nossa.
//
// O que importa nao e "ele e administrador", e sim a comparacao: o UIPI
// bloqueia SendInput de um processo para outro de integridade superior. Dois
// processos elevados conversam normalmente.
func elevadoEmRelacaoANos(h windows.Handle) bool {
	nosso, err := nivelDeIntegridadeDoProcesso(windows.CurrentProcess())
	if err != nil {
		// Sem saber o nosso nivel, o unico palpite seguro e o padrao: processo
		// de usuario roda em integridade media.
		nosso = securityMandatoryMediumRID
	}
	dele, err := nivelDeIntegridadeDoProcesso(h)
	if err != nil {
		// Acesso negado ao token e, na pratica, o sinal mais confiavel de que
		// o processo esta acima de nos: um processo de integridade igual ou
		// menor deixa o token ser aberto.
		return errors.Is(err, windows.ERROR_ACCESS_DENIED)
	}
	return dele > nosso
}

// nivelDeIntegridadeDoProcesso le o RID de integridade do token do processo.
func nivelDeIntegridadeDoProcesso(h windows.Handle) (uint32, error) {
	var token windows.Token
	if err := windows.OpenProcessToken(h, windows.TOKEN_QUERY, &token); err != nil {
		return 0, err
	}
	defer token.Close()

	// Duas passadas: a primeira descobre o tamanho (o SID tem comprimento
	// variavel), a segunda le. GetTokenInformation nao tem como devolver isso
	// de uma vez.
	var tamanho uint32
	err := windows.GetTokenInformation(token, windows.TokenIntegrityLevel, nil, 0, &tamanho)
	if err != nil && !errors.Is(err, windows.ERROR_INSUFFICIENT_BUFFER) {
		return 0, err
	}
	if tamanho == 0 {
		return 0, fmt.Errorf("TokenIntegrityLevel devolveu tamanho zero")
	}
	buf := make([]byte, tamanho)
	if err := windows.GetTokenInformation(token, windows.TokenIntegrityLevel, &buf[0], tamanho, &tamanho); err != nil {
		return 0, err
	}

	if uintptr(tamanho) < unsafe.Sizeof(windows.Tokenmandatorylabel{}) {
		return 0, fmt.Errorf("TOKEN_MANDATORY_LABEL menor que a estrutura (%d bytes)", tamanho)
	}
	label := (*windows.Tokenmandatorylabel)(unsafe.Pointer(&buf[0]))
	sid := label.Label.Sid
	if sid == nil {
		return 0, fmt.Errorf("label de integridade sem SID")
	}

	// O SID fica DENTRO de buf: GetTokenInformation escreve a estrutura e o
	// SID no mesmo bloco que passamos. Entao o que se faz aqui e descobrir o
	// deslocamento dele e ler os bytes.
	//
	// Por que nao sid.SubAuthorityCount()/SubAuthority(), que seria o obvio:
	// esses metodos do x/sys chamam a API do Windows e convertem o uintptr
	// devolvido de volta em ponteiro. Esse ponteiro cai dentro de memoria
	// alocada pelo Go, e a conversao viola as regras de unsafe.Pointer. Em
	// build normal passa calado; com checkptr ligado (que e o que `go test
	// -race` faz) o processo ABORTA com "pointer arithmetic result points to
	// invalid allocation". Foi assim que este bug apareceu no CI.
	//
	// Ler os bytes e, alem de correto, mais simples: o layout do SID e fixo e
	// documentado.
	//
	//	byte 0      Revision
	//	byte 1      SubAuthorityCount
	//	bytes 2-7   IdentifierAuthority
	//	bytes 8+    SubAuthority[], uint32 little-endian cada
	//
	// Converter ponteiro em uintptr e sempre permitido; o caminho proibido e
	// o inverso, e ele nao acontece aqui -- so indexacao de slice, com limites
	// conferidos.
	inicio := uintptr(unsafe.Pointer(sid)) - uintptr(unsafe.Pointer(&buf[0]))
	if inicio >= uintptr(len(buf)) {
		return 0, fmt.Errorf("o SID aponta para fora do buffer do token")
	}
	sidBytes := buf[inicio:]

	const cabecalhoSID = 8 // revisao + contagem + 6 de IdentifierAuthority
	if len(sidBytes) < cabecalhoSID {
		return 0, fmt.Errorf("SID truncado (%d bytes)", len(sidBytes))
	}
	n := int(sidBytes[1])
	if n == 0 {
		return 0, fmt.Errorf("SID de integridade sem subautoridade")
	}
	fim := cabecalhoSID + 4*n
	if len(sidBytes) < fim {
		return 0, fmt.Errorf("SID declara %d subautoridades mas tem %d bytes", n, len(sidBytes))
	}
	// A ULTIMA subautoridade e o RID de integridade.
	return binary.LittleEndian.Uint32(sidBytes[fim-4 : fim]), nil
}

// Snapshot implementa ports.Clipboard.
func (i *Injector) Snapshot(ctx context.Context) (ports.Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return ports.Snapshot{}, err
	}
	return i.snapshot()
}

func (i *Injector) snapshot() (ports.Snapshot, error) {
	fechar, err := abrirClipboard()
	if err != nil {
		return ports.Snapshot{}, domain.Wrap("win32.Snapshot",
			"o clipboard esta ocupado por outro programa", err)
	}
	defer fechar()

	snap := ports.Snapshot{TakenAt: time.Now()}
	restauraveis := formatosRestauraveis()

	var perdidos []string
	var formato uint32
	for {
		r, _, _ := procEnumClipboardFormats.Call(uintptr(formato))
		formato = uint32(r)
		if formato == 0 {
			break
		}
		if !restauraveis[formato] {
			nome := formatName(formato)
			if nome == "" {
				nome = fmt.Sprintf("CF_%d", formato)
			}
			perdidos = append(perdidos, nome)
			continue
		}
		h, _, _ := procGetClipboardData.Call(uintptr(formato))
		if h == 0 {
			continue
		}
		b, err := globalBytes(h)
		if err != nil || len(b) == 0 {
			continue
		}
		if snap.Formats == nil {
			snap.Formats = map[ports.ClipboardFormat][]byte{}
		}
		snap.Formats[ports.ClipboardFormat(formato)] = b
	}

	if len(perdidos) > 0 {
		snap.Lossy = true
	}
	if len(snap.Formats) == 0 && !snap.Lossy {
		snap.Empty = true
	}
	if snap.Lossy {
		i.avisarPerda("o clipboard tinha formatos que o Lunna nao sabe preservar: " + juntar(perdidos))
	}
	return snap, nil
}

// SetText implementa ports.Clipboard.
func (i *Injector) SetText(ctx context.Context, text string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return i.setText(text)
}

func (i *Injector) setText(text string) error {
	u16, err := windows.UTF16FromString(text)
	if err != nil {
		// UTF16FromString recusa texto com NUL no meio. Vir de uma
		// transcricao e improvavel, mas o erro tem de ser claro se vier.
		return domain.Wrap("win32.SetText", "o texto tem caractere que o clipboard nao aceita", err)
	}
	// unsafe.Slice sobre um slice Go, nao sobre ponteiro de syscall: conversao
	// permitida, ao contrario do caso comentado em globalBytes.
	bytes := unsafe.Slice((*byte)(unsafe.Pointer(&u16[0])), len(u16)*2)

	h, err := newGlobalFrom(bytes)
	if err != nil {
		return domain.Wrap("win32.SetText", "nao foi possivel alocar o texto para o clipboard", err)
	}

	fechar, err := abrirClipboard()
	if err != nil {
		procGlobalFree.Call(h)
		return domain.Wrap("win32.SetText", "o clipboard esta ocupado por outro programa", err)
	}
	defer fechar()

	if r, _, errno := procEmptyClipboard.Call(); r == 0 {
		procGlobalFree.Call(h)
		return domain.Wrap("win32.SetText", "nao foi possivel limpar o clipboard", errno)
	}
	if r, _, errno := procSetClipboardData.Call(uintptr(cfUnicodeText), h); r == 0 {
		// Falhou: a memoria ainda e nossa e tem de ser liberada. Em caso de
		// SUCESSO o sistema passa a ser dono dela e liberar seria use-after-free.
		procGlobalFree.Call(h)
		return domain.Wrap("win32.SetText", "nao foi possivel escrever no clipboard", errno)
	}
	return nil
}

// Restore implementa ports.Clipboard. Best-effort por contrato: falhar aqui
// nao invalida o ditado que ja foi colado.
func (i *Injector) Restore(ctx context.Context, s ports.Snapshot) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return i.restore(s)
}

func (i *Injector) restore(s ports.Snapshot) error {
	fechar, err := abrirClipboard()
	if err != nil {
		return domain.Wrap("win32.Restore", "o clipboard esta ocupado por outro programa", err)
	}
	defer fechar()

	if r, _, errno := procEmptyClipboard.Call(); r == 0 {
		return domain.Wrap("win32.Restore", "nao foi possivel limpar o clipboard", errno)
	}
	// Clipboard vazio antes do ditado: deixar vazio E a restauracao correta.
	if s.Empty || len(s.Formats) == 0 {
		return nil
	}

	var falhas []error
	for formato, b := range s.Formats {
		h, err := newGlobalFrom(b)
		if err != nil {
			falhas = append(falhas, fmt.Errorf("formato %d: %w", formato, err))
			continue
		}
		if r, _, errno := procSetClipboardData.Call(uintptr(formato), h); r == 0 {
			procGlobalFree.Call(h)
			falhas = append(falhas, fmt.Errorf("formato %d: %w", formato, errno))
		}
	}
	if len(falhas) > 0 {
		return domain.Wrap("win32.Restore",
			fmt.Sprintf("%d de %d formatos nao voltaram ao clipboard", len(falhas), len(s.Formats)),
			errors.Join(falhas...))
	}
	return nil
}

// abrirClipboard abre o clipboard com retry e devolve a funcao que o fecha.
//
// O clipboard e um recurso global com lock: outro processo pode te-lo aberto
// por um instante (o proprio Explorer faz isso). O retry curto cobre esse caso
// sem travar o ciclo de ditado; depois dele, ErrClipboardLocked.
func abrirClipboard() (func(), error) {
	var ultimo error
	for _, espera := range clipboardRetry {
		if espera > 0 {
			time.Sleep(espera)
		}
		// hwnd nulo: o clipboard fica associado a TAREFA, nao a uma janela.
		// Serve porque este adaptador nao tem janela propria, e e o que o
		// prototipo de pop-up sem foco ja exercitou.
		r, _, errno := procOpenClipboard.Call(0)
		if r != 0 {
			return func() { procCloseClipboard.Call() }, nil
		}
		ultimo = errno
	}
	return nil, fmt.Errorf("%w: OpenClipboard falhou apos %d tentativas: %v",
		domain.ErrClipboardLocked, len(clipboardRetry), ultimo)
}

// avisarPerda emite o aviso de clipboard parcialmente preservado UMA vez.
// Assume i.mu ja travado pelos caminhos de Inject; os caminhos publicos de
// Clipboard chamam sem o lock, e por isso ele e reentrante por desenho:
// warnedLossy e onLossy so sao tocados aqui e em OnLossyClipboard.
func (i *Injector) avisarPerda(detalhe string) {
	if i.warnedLossy {
		return
	}
	i.warnedLossy = true
	if i.onLossy != nil {
		i.onLossy(detalhe)
	}
}

// juntar formata a lista de formatos perdidos, cortando listas longas para a
// mensagem nao virar um paragrafo.
func juntar(nomes []string) string {
	const maxNomes = 5
	if len(nomes) > maxNomes {
		return strings.Join(nomes[:maxNomes], ", ") + fmt.Sprintf(" (e %d outros)", len(nomes)-maxNomes)
	}
	return strings.Join(nomes, ", ")
}
