package main

import (
	"testing"

	"github.com/Diniz-J/lunna-speak/internal/domain"
)

// O que importa no diagnostico nao e QUANTOS microfones existem, e sim qual a
// captura usaria. Um deviceId que nao existe mais -- fone desconectado, dock
// trocada -- e uma falha que de outro modo so aparece ao ditar.

func micros() []domain.Device {
	return []domain.Device{
		{ID: "mic-0", Name: "Microfone interno"},
		{ID: "mic-1", Name: "Headset USB", IsDefault: true},
	}
}

func TestResumoSemConfiguracaoAponta0Padrao(t *testing.T) {
	got := resumoDeMicrofones(micros(), "")

	if quer := "2 dispositivo(s); em uso: Headset USB (padrao)"; got != quer {
		t.Errorf("resumo = %q, quer %q", got, quer)
	}
}

func TestResumoComConfiguracaoApontaOEscolhido(t *testing.T) {
	got := resumoDeMicrofones(micros(), "mic-0")

	if quer := "2 dispositivo(s); em uso: Microfone interno"; got != quer {
		t.Errorf("resumo = %q, quer %q", got, quer)
	}
}

// O caso que justifica a funcao: o dispositivo configurado sumiu. Dizer so
// "2 dispositivos" esconderia justamente o problema.
func TestResumoDizQuandoOConfiguradoNaoExisteMais(t *testing.T) {
	got := resumoDeMicrofones(micros(), "mic-que-foi-desconectado")

	if quer := "2 dispositivo(s); em uso: configurado nao encontrado: mic-que-foi-desconectado"; got != quer {
		t.Errorf("resumo = %q, quer %q", got, quer)
	}
}

// Sem nenhum padrao marcado, nao inventa um nome: diz que vai pegar o padrao
// do Windows, que e o que o adaptador faz com deviceId vazio.
func TestResumoSemPadraoMarcadoNaoInventaNome(t *testing.T) {
	devs := []domain.Device{{ID: "mic-0", Name: "Microfone interno"}}

	got := resumoDeMicrofones(devs, "")

	if quer := "1 dispositivo(s); em uso: padrao do Windows"; got != quer {
		t.Errorf("resumo = %q, quer %q", got, quer)
	}
}
