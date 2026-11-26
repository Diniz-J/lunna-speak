//go:build windows

package instancia_test

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/adapters/instancia"
)

// nomeDeTeste isola cada teste, e o app aberto na mesma maquina, dos demais.
func nomeDeTeste(t *testing.T) string {
	return fmt.Sprintf(`Local\lunna-speak-teste-%d-%s`, os.Getpid(), t.Name())
}

func adquirir(t *testing.T, nome string) *instancia.Trava {
	t.Helper()
	trava, err := instancia.Adquirir(nome)
	if err != nil {
		t.Fatalf("Adquirir: %v", err)
	}
	t.Cleanup(func() {
		if err := trava.Fechar(); err != nil {
			t.Errorf("Fechar: %v", err)
		}
	})
	return trava
}

func TestSegundaAberturaERecusadaEAvisaAPrimeira(t *testing.T) {
	nome := nomeDeTeste(t)
	primeira := adquirir(t, nome)

	semAviso := func(quando string) {
		t.Helper()
		select {
		case <-primeira.Chamados():
			t.Fatalf("%s: aviso sem nova abertura", quando)
		case <-time.After(100 * time.Millisecond):
		}
	}
	semAviso("no inicio")

	// Duas rodadas: o aviso tem de funcionar tambem da segunda vez em diante.
	for rodada := 1; rodada <= 2; rodada++ {
		segunda, err := instancia.Adquirir(nome)
		if !errors.Is(err, instancia.ErrJaAberta) {
			t.Fatalf("rodada %d: erro = %v, quer ErrJaAberta", rodada, err)
		}
		if segunda != nil {
			t.Fatalf("rodada %d: abertura recusada devolveu uma trava", rodada)
		}
		select {
		case <-primeira.Chamados():
		case <-time.After(2 * time.Second):
			t.Fatalf("rodada %d: a primeira nao foi avisada", rodada)
		}
		// Uma abertura, um aviso: se ele se repetisse, a janela voltaria a
		// pular para a frente sozinha.
		semAviso(fmt.Sprintf("rodada %d", rodada))
	}
}

func TestFecharLiberaATrava(t *testing.T) {
	nome := nomeDeTeste(t)
	primeira := adquirir(t, nome)
	if err := primeira.Fechar(); err != nil {
		t.Fatalf("Fechar: %v", err)
	}
	adquirir(t, nome)
}
