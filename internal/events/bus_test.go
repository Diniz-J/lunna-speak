package events_test

import (
	"sync"
	"testing"

	"github.com/Diniz-J/lunna-speak/internal/events"
	"github.com/Diniz-J/lunna-speak/internal/uibridge"
)

func TestNiveisSaoDescartadosQuandoCheio(t *testing.T) {
	b := events.New(4)
	for i := 0; i < 10; i++ {
		b.Publish(uibridge.EventAudioLevels, i)
	}
	if got := len(b.Drain()); got != 4 {
		t.Fatalf("fila deveria ficar em 4, got %d", got)
	}
	if b.Dropped() != 6 {
		t.Fatalf("dropped = %d, quer 6", b.Dropped())
	}
}

func TestEventoConfiavelExpulsaDescartavel(t *testing.T) {
	b := events.New(3)
	b.Publish(uibridge.EventAudioLevels, 1)
	b.Publish(uibridge.EventAudioLevels, 2)
	b.Publish(uibridge.EventAudioLevels, 3)
	b.Publish(uibridge.EventStateChanged, uibridge.StateChanged{To: "recording"})

	got := b.Drain()
	if len(got) != 3 {
		t.Fatalf("len = %d", len(got))
	}
	if got[len(got)-1].Type != uibridge.EventStateChanged {
		t.Fatalf("ultimo evento = %s, quer state.changed", got[len(got)-1].Type)
	}
	if b.CriticalLoss() != 0 {
		t.Fatalf("nao deveria perder evento confiavel, got %d", b.CriticalLoss())
	}
}

func TestPublishEhConcorrenteESequencial(t *testing.T) {
	b := events.New(1024)
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				b.Publish(uibridge.EventStateChanged, i)
			}
		}()
	}
	wg.Wait()

	got := b.Drain()
	if len(got) != 800 {
		t.Fatalf("len = %d, quer 800", len(got))
	}
	for i := 1; i < len(got); i++ {
		if got[i].Seq <= got[i-1].Seq {
			t.Fatalf("Seq nao monotonico em %d: %d <= %d", i, got[i].Seq, got[i-1].Seq)
		}
	}
}

func TestNotifyNaoBloqueia(t *testing.T) {
	b := events.New(8)
	for i := 0; i < 8; i++ {
		b.Publish(uibridge.EventStateChanged, i) // ninguem consome Notify
	}
	select {
	case <-b.Notify():
	default:
		t.Fatal("Notify deveria estar sinalizado")
	}
}
