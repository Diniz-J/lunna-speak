//go:build windows

package win32

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
)

// Estes testes rodam no job do Windows. RegisterHotKey nao precisa de janela
// nem de sessao interativa — ele se vincula ao thread —, entao o registro, o
// conflito, a substituicao e o encerramento sao verificaveis de verdade no CI.
//
// O que NAO e verificavel aqui: o usuario apertar a tecla. O press depende de
// entrada fisica, e o release depende do press. Isso fica em docs/TESTES.md
// como teste manual (itens A1, A2, A4, A5 e A6).

// Combos de teste: F15/F16 com os tres modificadores.
//
// A escolha e restrita pelo PARSER, nao pelo Win32. F17-F24 existem como
// virtual-key e ninguem os registra -- seriam ideais aqui --, mas keyNames
// para em f16 de proposito, porque nao existem em teclado comum. Estender a
// API publica para servir um teste seria o teste ditando o produto.
//
// Com ctrl+alt+shift a chance de colisao e minima; e se houver, os testes que
// esperam sucesso dao Skip com o motivo em vez de falhar (ver registrar).
const (
	comboDeTeste     = "ctrl+alt+shift+f16"
	comboAlternativo = "ctrl+alt+shift+f15"
)

// registrar faz o Register e separa "o ambiente nao deixa" de "o adaptador
// esta errado": um combo tomado por outro programa nesta maquina e motivo de
// Skip, nao de falha.
func registrar(t *testing.T, l *Listener, acao ports.HotkeyAction, combo string) {
	t.Helper()
	err := l.Register(context.Background(), ports.Binding{Action: acao, Combo: combo})
	if errors.Is(err, domain.ErrHotkeyConflict) {
		t.Skipf("o combo %s esta tomado por outro programa nesta maquina", combo)
	}
	if err != nil {
		t.Fatalf("Register(%s): %v", combo, err)
	}
}

// rodando sobe o Run numa goroutine e garante, no fim do teste, que ele
// encerra limpo quando o ctx e cancelado.
func rodando(t *testing.T, l *Listener) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	erros := make(chan error, 1)
	go func() { erros <- l.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-erros:
			if err != nil {
				t.Errorf("Run devolveu erro: %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Error("Run nao encerrou depois do cancelamento")
		}
		_ = l.Close()
	})
}

func TestRegistraEDesregistra(t *testing.T) {
	l := New(15)
	rodando(t, l)
	ctx := context.Background()

	registrar(t, l, ports.ActionDictate, comboDeTeste)
	if err := l.Unregister(ctx, ports.ActionDictate); err != nil {
		t.Fatalf("Unregister: %v", err)
	}
	// Desregistrar duas vezes e sucesso: o estado desejado ja vale.
	if err := l.Unregister(ctx, ports.ActionDictate); err != nil {
		t.Errorf("Unregister idempotente deveria passar, got %v", err)
	}
}

// O erro que o usuario mais provavelmente vai encontrar: outro programa (aqui,
// outro listener) ja tem a combinacao. Tem de virar ErrHotkeyConflict, porque
// a acao do usuario e clara — escolher outro atalho.
func TestComboJaTomadoDaConflito(t *testing.T) {
	primeiro := New(15)
	rodando(t, primeiro)
	ctx := context.Background()

	registrar(t, primeiro, ports.ActionDictate, comboDeTeste)

	segundo := New(15)
	rodando(t, segundo)
	err := segundo.Register(ctx, ports.Binding{Action: ports.ActionDictate, Combo: comboDeTeste})
	if !errors.Is(err, domain.ErrHotkeyConflict) {
		t.Fatalf("quer ErrHotkeyConflict, got %v", err)
	}
	if hint := domain.Hint(err); hint == "" {
		t.Error("o conflito precisa de Hint: e o que a UI mostra")
	} else {
		t.Logf("hint do conflito: %s", hint)
	}
}

// Trocar o atalho nas configuracoes re-registra a mesma acao. O antigo tem de
// sair primeiro, senao o novo falharia por conflito consigo mesmo.
func TestReRegistrarAMesmaAcaoSubstitui(t *testing.T) {
	l := New(15)
	rodando(t, l)
	ctx := context.Background()

	registrar(t, l, ports.ActionDictate, comboDeTeste)
	// O MESMO combo, de novo: so passa se o antigo foi desregistrado antes.
	if err := l.Register(ctx, ports.Binding{Action: ports.ActionDictate, Combo: comboDeTeste}); err != nil {
		t.Fatalf("re-registrar o mesmo combo deveria substituir, got %v", err)
	}
	if err := l.Register(ctx, ports.Binding{Action: ports.ActionDictate, Combo: comboAlternativo}); err != nil {
		t.Fatalf("trocar o combo deveria passar: %v", err)
	}
}

// O Windows recusa o mesmo combo para duas acoes, com o mesmo codigo que usa
// para "outro programa". O adaptador tem de distinguir.
func TestComboDeOutraAcaoDoProprioListener(t *testing.T) {
	l := New(15)
	rodando(t, l)
	ctx := context.Background()

	registrar(t, l, ports.ActionDictate, comboDeTeste)
	err := l.Register(ctx, ports.Binding{Action: ports.ActionCancel, Combo: comboDeTeste})
	if !errors.Is(err, domain.ErrHotkeyOwn) {
		t.Fatalf("quer ErrHotkeyOwn, got %v", err)
	}

	// A recusa nao pode derrubar o atalho que ja estava ativo: outro listener
	// continua sem conseguir o combo.
	outro := New(15)
	rodando(t, outro)
	err = outro.Register(ctx, ports.Binding{Action: ports.ActionDictate, Combo: comboDeTeste})
	if !errors.Is(err, domain.ErrHotkeyConflict) {
		t.Errorf("o atalho original se perdeu: %v", err)
	}
}

// Combo invalido falha ANTES de chegar ao Win32: erro de digitacao na
// configuracao aparece na hora, com ErrInvalidConfig.
func TestComboInvalidoNaoChegaAoWin32(t *testing.T) {
	l := New(15)
	// Nem precisa de Run: a validacao e sincrona, no Register.
	err := l.Register(context.Background(), ports.Binding{Action: ports.ActionDictate, Combo: "ctrl+tecla-que-nao-existe"})
	if !errors.Is(err, domain.ErrInvalidConfig) {
		t.Fatalf("quer ErrInvalidConfig, got %v", err)
	}
}

// Sem Run no ar, um Register nao pode ficar pendurado para sempre esperando
// uma resposta que nunca vem: ou o ctx corta, ou o listener diz que encerrou.
func TestRegisterNaoTravaSemRun(t *testing.T) {
	l := New(15)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	feito := make(chan error, 1)
	go func() {
		feito <- l.Register(ctx, ports.Binding{Action: ports.ActionDictate, Combo: comboDeTeste})
	}()
	select {
	case err := <-feito:
		if err == nil {
			t.Error("sem Run, Register nao deveria ter sucesso")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Register travou sem Run no ar")
	}
}

// Depois do Run encerrar, os pedidos tem de falhar de imediato — nao travar.
func TestRegisterDepoisDoRunEncerrarFalhaNaHora(t *testing.T) {
	l := New(15)
	ctx, cancel := context.WithCancel(context.Background())
	parou := make(chan error, 1)
	go func() { parou <- l.Run(ctx) }()

	// Garante que o Run entrou no laco antes de cancelar.
	registrar(t, l, ports.ActionCancel, comboDeTeste)
	cancel()
	select {
	case err := <-parou:
		if err != nil {
			t.Fatalf("Run deveria encerrar com nil no cancelamento, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run nao encerrou")
	}
	defer l.Close()

	feito := make(chan error, 1)
	go func() {
		feito <- l.Register(context.Background(), ports.Binding{Action: ports.ActionDictate, Combo: comboDeTeste})
	}()
	select {
	case err := <-feito:
		if err == nil {
			t.Error("Register depois do encerramento deveria falhar")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Register travou depois do Run encerrar")
	}
}

// Run tem de desregistrar tudo ao sair. A prova: depois que o primeiro
// listener encerra, um segundo consegue registrar o mesmo combo. Se o
// UnregisterHotKey do defer nao rodasse, daria conflito.
func TestRunLiberaOsAtalhosAoSair(t *testing.T) {
	primeiro := New(15)
	ctx, cancel := context.WithCancel(context.Background())
	parou := make(chan error, 1)
	go func() { parou <- primeiro.Run(ctx) }()

	registrar(t, primeiro, ports.ActionDictate, comboDeTeste)
	cancel()
	select {
	case <-parou:
	case <-time.After(2 * time.Second):
		t.Fatal("Run nao encerrou")
	}
	_ = primeiro.Close()

	segundo := New(15)
	rodando(t, segundo)
	if err := segundo.Register(context.Background(), ports.Binding{Action: ports.ActionDictate, Combo: comboDeTeste}); err != nil {
		t.Fatalf("o combo nao foi liberado no encerramento: %v", err)
	}
}

// GetAsyncKeyState tem de responder. Nao da para afirmar o estado de uma tecla
// num runner (ninguem esta digitando), mas da para afirmar que a ligacao
// funciona e nao reporta uma tecla impossivel como pressionada.
func TestTeclaPressionadaRespondeSemEntradaFisica(t *testing.T) {
	const vkF24 = 0x87
	if teclaPressionada(vkF24) {
		t.Error("F24 nao deveria estar pressionada num ambiente de teste")
	}
}

// O contrato diz que Events() devolve SEMPRE o mesmo canal: quem guardou a
// referencia no boot continua recebendo depois de qualquer Register.
func TestEventsEhSempreOMesmoCanal(t *testing.T) {
	l := New(15)
	defer l.Close()

	inicial := l.Events()
	_ = l.Register(context.Background(), ports.Binding{Action: ports.ActionDictate, Combo: "ctrl+invalido"})
	if depois := l.Events(); depois != inicial {
		t.Error("Events() devolveu um canal diferente")
	}
}

func TestCloseEhIdempotente(t *testing.T) {
	l := New(15)
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if err := l.Close(); err != nil {
		t.Errorf("segundo Close deveria ser no-op, got %v", err)
	}
}

// publicar nunca pode bloquear: travar ali pararia o bombeamento de mensagens
// do Windows e o sistema marcaria o app como "nao respondendo". Encher o
// buffer e publicar mais um tem de descartar, nao travar.
func TestPublicarDescartaEmVezDeTravar(t *testing.T) {
	l := New(15)
	defer l.Close()

	for i := 0; i < cap(l.events)+5; i++ {
		feito := make(chan struct{})
		go func() {
			l.publicar(ports.HotkeyEvent{Action: ports.ActionDictate, Kind: ports.KindPressed, At: time.Now()})
			close(feito)
		}()
		select {
		case <-feito:
		case <-time.After(time.Second):
			t.Fatalf("publicar travou no evento %d (buffer = %d)", i, cap(l.events))
		}
	}
}
