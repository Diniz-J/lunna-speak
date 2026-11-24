package domain_test

import (
	"errors"
	"testing"

	"github.com/Diniz-J/lunna-speak/internal/domain"
)

func TestCicloFelizCompleto(t *testing.T) {
	st := domain.StateIdle
	passos := []struct {
		trigger domain.Trigger
		quer    domain.State
	}{
		{domain.TriggerPressed, domain.StateRecording},
		{domain.TriggerReleased, domain.StateTranscribing},
		{domain.TriggerTranscribed, domain.StateInjecting},
		{domain.TriggerInjected, domain.StateIdle},
	}
	for i, p := range passos {
		next, err := st.Next(p.trigger)
		if err != nil {
			t.Fatalf("passo %d (%s): erro inesperado: %v", i, p.trigger, err)
		}
		if next != p.quer {
			t.Fatalf("passo %d: got %s, quer %s", i, next, p.quer)
		}
		st = next
	}
}

func TestTransicaoInvalidaEhErroExplicito(t *testing.T) {
	_, err := domain.StateIdle.Next(domain.TriggerInjected)
	if !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("quer ErrInvalidTransition, got %v", err)
	}
}

func TestErroVoltaAoOciosoComReset(t *testing.T) {
	next, err := domain.StateError.Next(domain.TriggerReset)
	if err != nil || next != domain.StateIdle {
		t.Fatalf("got (%s, %v)", next, err)
	}
}

func TestBusy(t *testing.T) {
	for _, s := range []domain.State{domain.StateRecording, domain.StateTranscribing, domain.StateInjecting} {
		if !s.Busy() {
			t.Errorf("%s deveria ser Busy", s)
		}
	}
	for _, s := range []domain.State{domain.StateIdle, domain.StateError} {
		if s.Busy() {
			t.Errorf("%s nao deveria ser Busy", s)
		}
	}
}

func TestHintAtravessaCadeia(t *testing.T) {
	base := domain.ErrEngineUnavailable
	err := domain.Wrap("app.run", "", domain.Wrap("whisper.Transcribe", "o motor de transcricao nao respondeu", base))
	if got := domain.Hint(err); got != "o motor de transcricao nao respondeu" {
		t.Fatalf("hint = %q", got)
	}
	if !errors.Is(err, domain.ErrEngineUnavailable) {
		t.Fatal("errors.Is deve atravessar o Wrap")
	}
}
