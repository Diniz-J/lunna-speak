//go:build windows

package instancia

import (
	"errors"
	"fmt"
	"sync"

	"golang.org/x/sys/windows"
)

var procCederPrimeiroPlano = windows.NewLazySystemDLL("user32.dll").NewProc("AllowSetForegroundWindow")

// asfwQualquer e ASFW_ANY: (DWORD)-1.
const asfwQualquer = 0xFFFFFFFF

// Trava e a posse da instancia unica.
type Trava struct {
	mutex, aviso, parar windows.Handle
	chamados            chan struct{}
	fim                 chan struct{}
	umaVez              sync.Once
}

// Adquirir toma a trava identificada por nome. Se ela ja tem dono, avisa o
// dono e devolve ErrJaAberta.
func Adquirir(nome string) (*Trava, error) {
	// O evento vem ANTES do mutex: quem perde a disputa pelo mutex encontra o
	// evento ja criado, e o aviso nao se perde.
	aviso, err := criarEvento(nome + "-aviso")
	if err != nil {
		return nil, fmt.Errorf("instancia.Adquirir: evento de aviso: %w", err)
	}

	nomeDoMutex, err := windows.UTF16PtrFromString(nome + "-mutex")
	if err != nil {
		_ = windows.CloseHandle(aviso)
		return nil, fmt.Errorf("instancia.Adquirir: nome invalido: %w", err)
	}
	// Com ERROR_ALREADY_EXISTS o handle vem valido junto do erro.
	mutex, err := windows.CreateMutex(nil, false, nomeDoMutex)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		defer func() {
			_ = windows.CloseHandle(mutex)
			_ = windows.CloseHandle(aviso)
		}()
		// Este processo acabou de ser aberto pelo usuario, entao pode trazer
		// janelas para a frente; ele cede esse direito ao dono da trava. O
		// retorno e ignorado: sem o direito, a janela so pisca na barra.
		_, _, _ = procCederPrimeiroPlano.Call(asfwQualquer)
		if err := windows.SetEvent(aviso); err != nil {
			return nil, errors.Join(ErrJaAberta, fmt.Errorf("instancia.Adquirir: aviso: %w", err))
		}
		return nil, ErrJaAberta
	}
	if err != nil {
		_ = windows.CloseHandle(aviso)
		return nil, fmt.Errorf("instancia.Adquirir: mutex: %w", err)
	}

	parar, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		_ = windows.CloseHandle(mutex)
		_ = windows.CloseHandle(aviso)
		return nil, fmt.Errorf("instancia.Adquirir: evento de parada: %w", err)
	}

	t := &Trava{
		mutex: mutex, aviso: aviso, parar: parar,
		// Buffer 1: um aviso que chega antes de a janela existir espera por
		// ela, e varios seguidos viram um so.
		chamados: make(chan struct{}, 1),
		fim:      make(chan struct{}),
	}
	go t.escutar()
	return t, nil
}

// Chamados recebe um valor quando outra abertura do app e recusada.
func (t *Trava) Chamados() <-chan struct{} { return t.chamados }

// Fechar libera a trava. Idempotente.
func (t *Trava) Fechar() error {
	var erro error
	t.umaVez.Do(func() {
		if err := windows.SetEvent(t.parar); err != nil {
			erro = fmt.Errorf("instancia.Fechar: %w", err)
			return
		}
		// Espera o laco sair antes de fechar os handles que ele observa.
		<-t.fim
		erro = errors.Join(
			windows.CloseHandle(t.parar),
			windows.CloseHandle(t.aviso),
			windows.CloseHandle(t.mutex),
		)
	})
	return erro
}

func (t *Trava) escutar() {
	defer close(t.fim)
	alvos := []windows.Handle{t.parar, t.aviso}
	for {
		r, err := windows.WaitForMultipleObjects(alvos, false, windows.INFINITE)
		if err != nil || r != windows.WAIT_OBJECT_0+1 {
			return
		}
		select {
		case t.chamados <- struct{}{}:
		default:
		}
	}
}

// criarEvento cria, ou abre se ja existir, um evento nomeado de reset
// automatico.
func criarEvento(nome string) (windows.Handle, error) {
	p, err := windows.UTF16PtrFromString(nome)
	if err != nil {
		return 0, err
	}
	h, err := windows.CreateEvent(nil, 0, 0, p)
	if err != nil && !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return 0, err
	}
	return h, nil
}
