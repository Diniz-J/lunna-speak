package app_test

import (
	"errors"
	"testing"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
	"github.com/Diniz-J/lunna-speak/internal/uibridge"
)

// esperarCombo aguarda o atalho da acao chegar ao valor pedido.
func esperarCombo(t *testing.T, c *cenario, a ports.HotkeyAction, quer string) {
	t.Helper()
	limite := time.Now().Add(2 * time.Second)
	for c.atalhos.Combo(a) != quer {
		if time.Now().After(limite) {
			t.Fatalf("%s = %q, quer %q", a, c.atalhos.Combo(a), quer)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// Com os atalhos registrados, o Windows consome a combinacao e a janela nunca
// a recebe: capturar exige solta-los.
func TestPauseHotkeysSoltaEResumeDevolve(t *testing.T) {
	c := montarServico(t)
	hk := comAtalhosAtivos(t, c)

	if err := c.svc.PauseHotkeys(); err != nil {
		t.Fatalf("PauseHotkeys: %v", err)
	}
	if d, x := c.atalhos.Combo(ports.ActionDictate), c.atalhos.Combo(ports.ActionCancel); d != "" || x != "" {
		t.Fatalf("atalhos continuam ativos: %q %q", d, x)
	}
	if err := c.svc.ResumeHotkeys(); err != nil {
		t.Fatalf("ResumeHotkeys: %v", err)
	}
	if got := c.atalhos.Combo(ports.ActionDictate); got != hk.Dictate {
		t.Errorf("ditado = %q, quer %q", got, hk.Dictate)
	}
	if got := c.atalhos.Combo(ports.ActionCancel); got != hk.Cancel {
		t.Errorf("cancelar = %q, quer %q", got, hk.Cancel)
	}
}

// Se a tela morrer no meio da captura, o ditado nao pode ficar sem atalho.
func TestPausaDosAtalhosExpiraSozinha(t *testing.T) {
	c := montarServicoComPausa(t, 30*time.Millisecond)
	hk := comAtalhosAtivos(t, c)

	if err := c.svc.PauseHotkeys(); err != nil {
		t.Fatal(err)
	}
	esperarCombo(t, c, ports.ActionDictate, hk.Dictate)
}

func TestResumeCancelaAExpiracao(t *testing.T) {
	c := montarServicoComPausa(t, 50*time.Millisecond)
	comAtalhosAtivos(t, c)

	if err := c.svc.PauseHotkeys(); err != nil {
		t.Fatal(err)
	}
	if err := c.svc.ResumeHotkeys(); err != nil {
		t.Fatal(err)
	}
	// Um prazo esquecido registraria de novo por cima do que mudou depois.
	if err := c.atalhos.Unregister(t.Context(), ports.ActionDictate); err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	if got := c.atalhos.Combo(ports.ActionDictate); got != "" {
		t.Errorf("o prazo antigo disparou: %q", got)
	}
}

// Passar de um campo ao outro pausa de novo: o prazo conta do ultimo pedido.
func TestPausarDeNovoRenovaOPrazo(t *testing.T) {
	c := montarServicoComPausa(t, 400*time.Millisecond)
	comAtalhosAtivos(t, c)

	for range 2 {
		if err := c.svc.PauseHotkeys(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(250 * time.Millisecond)
	}
	if got := c.atalhos.Combo(ports.ActionDictate); got != "" {
		t.Errorf("o primeiro prazo encerrou a segunda pausa: %q", got)
	}
}

func TestResumeSemPausaNaoRegistraNada(t *testing.T) {
	c := montarServico(t)
	if err := c.svc.ResumeHotkeys(); err != nil {
		t.Fatal(err)
	}
	if got := c.atalhos.Combo(ports.ActionDictate); got != "" {
		t.Errorf("registrou sem pausa: %q", got)
	}
}

func TestResumeRelataAtalhoOcupado(t *testing.T) {
	c := montarServico(t)
	hk := comAtalhosAtivos(t, c)
	if err := c.svc.PauseHotkeys(); err != nil {
		t.Fatal(err)
	}
	c.atalhos.Taken = map[string]bool{hk.Dictate: true}

	if err := c.svc.ResumeHotkeys(); !errors.Is(err, domain.ErrHotkeyConflict) {
		t.Fatalf("quer ErrHotkeyConflict, got %v", err)
	}
	// O outro atalho volta mesmo assim.
	if got := c.atalhos.Combo(ports.ActionCancel); got != hk.Cancel {
		t.Errorf("cancelar = %q", got)
	}
}

func TestExpiracaoComAtalhoOcupadoAvisaATela(t *testing.T) {
	c := montarServicoComPausa(t, 30*time.Millisecond)
	hk := comAtalhosAtivos(t, c)
	// Antes da pausa: depois dela o prazo le o mapa de outra goroutine.
	c.atalhos.Taken = map[string]bool{hk.Dictate: true}
	if err := c.svc.PauseHotkeys(); err != nil {
		t.Fatal(err)
	}

	c.bus.esperarTipo(t, uibridge.EventSessionError)
}
