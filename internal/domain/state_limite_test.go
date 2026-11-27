package domain_test

import (
	"testing"

	"github.com/Diniz-J/lunna-speak/internal/domain"
)

func TestTransicoesDoLimiteDeGravacao(t *testing.T) {
	for _, c := range []struct {
		de      domain.State
		gatilho domain.Trigger
		quer    domain.State
	}{
		{domain.StateRecording, domain.TriggerLimit, domain.StateAwaiting},
		{domain.StateAwaiting, domain.TriggerReleased, domain.StateTranscribing},
		{domain.StateAwaiting, domain.TriggerCanceled, domain.StateIdle},
		{domain.StateAwaiting, domain.TriggerFailed, domain.StateError},
	} {
		got, err := c.de.Next(c.gatilho)
		if err != nil || got != c.quer {
			t.Errorf("%s + %s = %s (%v), quer %s", c.de, c.gatilho, got, err, c.quer)
		}
	}
	if !domain.StateAwaiting.Busy() {
		t.Error("aguardando resposta e um ciclo em andamento")
	}
}
