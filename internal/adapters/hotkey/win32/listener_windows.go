//go:build windows

package win32

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"time"

	"golang.org/x/sys/windows"

	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
)

// errListenerStopped indica que Run encerrou e nao ha mais ninguem para atender
// os pedidos de registro. Sem isso, um send() em voo bloquearia para sempre
// esperando uma resposta que nunca vem.
var errListenerStopped = errors.New("win32: listener de atalhos encerrado")

// Listener implementa ports.HotkeyListener no Windows.
type Listener struct {
	mu sync.Mutex
	// events tem buffer pequeno: perder um press e preferivel a travar o
	// bombeamento de mensagens do Windows (ver doc.go).
	events chan ports.HotkeyEvent
	// requests leva pedidos de registro para o thread que roda Run.
	requests chan registerRequest
	// pollMillis e o intervalo de GetAsyncKeyState para detectar o release.
	pollMillis int
	closed     bool

	// done e fechado quando Run encerra, liberando qualquer send() travado a
	// espera de resposta. runErr guarda o motivo do encerramento e so pode ser
	// lido depois de done fechar.
	done     chan struct{}
	doneOnce sync.Once
	runErr   error
}

type registerRequest struct {
	binding    ports.Binding
	unregister bool
	reply      chan error
}

var _ ports.HotkeyListener = (*Listener)(nil)

// New cria o listener. pollMillis vem de config.Hotkeys.ReleasePollMillis.
func New(pollMillis int) *Listener {
	if pollMillis <= 0 {
		pollMillis = 15
	}
	return &Listener{
		events:     make(chan ports.HotkeyEvent, 8),
		requests:   make(chan registerRequest, 4),
		pollMillis: pollMillis,
		done:       make(chan struct{}),
	}
}

// Register implementa ports.HotkeyListener.
//
// Valida o combo imediatamente (erro de configuracao aparece na hora) e
// delega o RegisterHotKey para o thread de Run.
func (l *Listener) Register(ctx context.Context, b ports.Binding) error {
	if _, err := ParseCombo(b.Combo); err != nil {
		return err
	}
	return l.send(ctx, registerRequest{binding: b})
}

// Unregister implementa ports.HotkeyListener.
func (l *Listener) Unregister(ctx context.Context, a ports.HotkeyAction) error {
	return l.send(ctx, registerRequest{binding: ports.Binding{Action: a}, unregister: true})
}

func (l *Listener) send(ctx context.Context, req registerRequest) error {
	req.reply = make(chan error, 1)
	select {
	case l.requests <- req:
	case <-l.done:
		return l.stoppedErr()
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case err := <-req.reply:
		return err
	case <-l.done:
		return l.stoppedErr()
	case <-ctx.Done():
		return ctx.Err()
	}
}

// stoppedErr e o erro devolvido quando Run ja encerrou: o motivo real do
// encerramento, se houver, ou um sentinela generico.
func (l *Listener) stoppedErr() error {
	if l.runErr != nil {
		return l.runErr
	}
	return errListenerStopped
}

// finish marca o fim de Run uma unica vez, publicando o motivo e liberando os
// send() a espera. runErr e escrito antes de fechar done, entao sua leitura em
// stoppedErr (que so ocorre apos <-l.done) nao corre.
func (l *Listener) finish(err error) {
	l.doneOnce.Do(func() {
		l.runErr = err
		close(l.done)
	})
}

// Events implementa ports.HotkeyListener.
func (l *Listener) Events() <-chan ports.HotkeyEvent { return l.events }

// registro guarda um atalho ativo e o estado do push-to-talk dele.
type registro struct {
	id    int
	combo Combo
	// segurada marca que o press ja foi publicado e estamos esperando o
	// release via GetAsyncKeyState.
	segurada bool
}

// Run implementa ports.HotkeyListener.
//
// Este laco e o unico lugar do adaptador que chama Win32, e e de proposito:
// RegisterHotKey vincula o atalho ao THREAD que chamou, e os WM_HOTKEY chegam
// na fila desse thread. Register/Unregister apenas enfileiram pedidos para ca.
//
// O laco atende tres coisas ao mesmo tempo, e e isso que dita o desenho:
//
//  1. mensagens do Windows (os WM_HOTKEY);
//  2. pedidos de registro vindos de outras goroutines;
//  3. o polling do release, porque RegisterHotKey nao gera evento de "soltou".
//
// Por isso a espera e MsgWaitForMultipleObjectsEx com timeout de pollMillis, e
// nao GetMessageW: GetMessageW bloqueia sem timeout e mataria os itens 2 e 3.
func (l *Listener) Run(ctx context.Context) (err error) {
	// Sinaliza o encerramento em qualquer saida, para nenhum send() ficar
	// travado esperando uma resposta que nao vira mais.
	defer func() { l.finish(err) }()

	// O atalho e a fila de mensagens pertencem a este thread do SO. Sem o
	// lock, o runtime do Go poderia mover a goroutine para outro thread entre
	// duas iteracoes, e os WM_HOTKEY ficariam numa fila que ninguem le.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	registros := map[ports.HotkeyAction]*registro{}
	proximoID := 1
	defer func() {
		for _, r := range registros {
			unregisterHotKey(r.id)
		}
	}()

	for {
		// Cancelamento tem prioridade: checado antes de qualquer trabalho.
		if ctx.Err() != nil {
			return nil
		}

		// 1. Pedidos de registro. Drenados sem bloquear: este thread nao pode
		// parar para esperar, senao as mensagens do Windows acumulam.
		for atendeu := true; atendeu; {
			select {
			case req := <-l.requests:
				req.reply <- l.atender(req, registros, &proximoID)
			default:
				atendeu = false
			}
		}

		// 2. Mensagens do Windows. Drenadas por completo a cada volta: uma
		// mensagem deixada na fila atrasaria o press do push-to-talk.
		var m msgBuf
		for peekMessage(&m) {
			switch m.message() {
			case wmHotkey:
				// O wParam do WM_HOTKEY e o id que passamos a RegisterHotKey.
				l.pressionou(int(m.wParam()), registros)
			case wmQuit:
				return nil
			}
		}

		// 3. Polling do release. Vem depois do Peek porque um press recebido
		// agora deve ser verificado nesta mesma volta: se o usuario deu um
		// toque curtissimo, a tecla pode ja ter subido.
		l.verificarReleases(registros)

		// 4. Espera. Acorda por mensagem nova, por mensagem ja na fila
		// (MWMO_INPUTAVAILABLE) ou por timeout. O timeout e o que define a
		// resolucao do release, e entra no orcamento de latencia
		// (docs/BENCHMARK.md).
		esperarMensagem(uint32(l.pollMillis))
	}
}

// atender executa um pedido de registro no thread correto.
func (l *Listener) atender(req registerRequest, registros map[ports.HotkeyAction]*registro, proximoID *int) error {
	acao := req.binding.Action

	if req.unregister {
		r, ok := registros[acao]
		if !ok {
			// Desregistrar o que nao esta registrado e sucesso: o estado
			// desejado (nenhum atalho para esta acao) ja vale.
			return nil
		}
		unregisterHotKey(r.id)
		delete(registros, acao)
		return nil
	}

	combo, err := ParseCombo(req.binding.Combo)
	if err != nil {
		return err
	}

	// Combo de outra acao nossa: recusado antes de chegar ao Windows, que
	// responderia como se fosse "outro programa".
	for outra, r := range registros {
		if outra != acao && r.combo.Modifiers == combo.Modifiers && r.combo.VK == combo.VK {
			return domain.Wrap("win32.Register",
				"o atalho "+combo.Raw+" ja e usado por outra acao do app", domain.ErrHotkeyOwn)
		}
	}

	// Re-registrar a mesma acao substitui: e o que acontece quando o usuario
	// troca o atalho nas configuracoes. O antigo sai primeiro, senao o novo
	// poderia falhar por conflito com ele mesmo.
	if antigo, ok := registros[acao]; ok {
		unregisterHotKey(antigo.id)
		delete(registros, acao)
	}

	id := *proximoID
	if err := registerHotKey(id, combo.Modifiers, combo.VK); err != nil {
		// O erro tipico aqui e ERROR_HOTKEY_ALREADY_REGISTERED: outro programa
		// (ou outra instancia do Lunna) tem a combinacao. Merece erro proprio
		// porque a acao do usuario e clara — escolher outro atalho.
		if errors.Is(err, windows.ERROR_HOTKEY_ALREADY_REGISTERED) {
			return domain.Wrap("win32.Register",
				"o atalho "+combo.Raw+" ja esta em uso por outro programa", domain.ErrHotkeyConflict)
		}
		return domain.Wrap("win32.Register",
			"nao foi possivel registrar o atalho "+combo.Raw, err)
	}
	*proximoID++
	registros[acao] = &registro{id: id, combo: combo}
	return nil
}

// pressionou publica o press e arma a deteccao do release.
func (l *Listener) pressionou(id int, registros map[ports.HotkeyAction]*registro) {
	for acao, r := range registros {
		if r.id != id {
			continue
		}
		// MOD_NOREPEAT (posto por ParseCombo) evita enxurrada de WM_HOTKEY com
		// a tecla segurada. Mesmo assim guardamos o estado: se um segundo
		// press chegar com a tecla ainda marcada como segurada, ignoramos, em
		// vez de publicar dois presses para um unico toque.
		if r.segurada {
			return
		}
		r.segurada = true
		l.publicar(ports.HotkeyEvent{Action: acao, Kind: ports.KindPressed, At: time.Now()})
		return
	}
}

// verificarReleases consulta o estado fisico das teclas seguradas.
func (l *Listener) verificarReleases(registros map[ports.HotkeyAction]*registro) {
	for acao, r := range registros {
		if !r.segurada || teclaPressionada(r.combo.VK) {
			continue
		}
		r.segurada = false
		l.publicar(ports.HotkeyEvent{Action: acao, Kind: ports.KindReleased, At: time.Now()})
	}
}

// publicar entrega o evento sem NUNCA bloquear.
//
// Travar aqui pararia o bombeamento de mensagens do Windows, e o sistema
// trataria o processo como "nao respondendo" — bem pior que perder um evento.
// O contrato de ports.HotkeyListener autoriza o descarte explicitamente.
func (l *Listener) publicar(ev ports.HotkeyEvent) {
	l.mu.Lock()
	fechado := l.closed
	l.mu.Unlock()
	if fechado {
		return
	}
	select {
	case l.events <- ev:
	default:
	}
}

// Close implementa ports.HotkeyListener.
func (l *Listener) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.closed {
		close(l.events)
		l.closed = true
	}
	return nil
}
