package whisper

import (
	"testing"

	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
)

// O DIMENSIONAMENTO DO ENCODER, que e a maior alavanca de latencia do projeto.
//
// Uma posicao = 320 amostras = 20 ms. O encoder do whisper processa sempre uma
// janela de 30 s (1500 posicoes), entao um ditado de 3 s paga pelos outros 27 s
// de silencio -- e o custo e praticamente linear nesse numero.
//
// Teste interno porque audioContext nao e exportada: ela e detalhe do
// adaptador, nao do contrato da porta.

func pedidoCom(amostras int, ctxConfigurado int) ports.TranscribeRequest {
	return ports.TranscribeRequest{
		Segment:      domain.Segment{Samples: make([]float32, amostras), Format: domain.CanonicalFormat()},
		AudioContext: ctxConfigurado,
	}
}

func TestAudioContextAcompanhaADuracao(t *testing.T) {
	const taxa = 16000 // amostras por segundo, formato canonico
	casos := []struct {
		segundos float64
		quer     int
	}{
		{1, 50 + 64},   // 16000/320 = 50
		{2, 100 + 64},  //
		{4, 200 + 64},  // o ditado tipico medido: 200 posicoes, nao 1500
		{10, 500 + 64}, //
		{30, 1500},     // o teto: 1500+64 seria recusado pelo motor
		{60, 1500},     // muito acima do teto, continua no teto
	}
	for _, c := range casos {
		got := audioContext(pedidoCom(int(c.segundos*taxa), 0))
		if got != c.quer {
			t.Errorf("%.0fs de audio: audio_ctx = %d, quer %d", c.segundos, got, c.quer)
		}
	}
}

// A MARGEM E ADITIVA, nao proporcional: folga fixa de 1,28 s serve igualmente
// bem para um ditado de 2 s e para um de 20 s. Uma margem percentual daria
// folga de menos no curto -- que e justamente onde a cauda cortada apareceria.
func TestAMargemEhFixaENaoProporcional(t *testing.T) {
	const taxa = 16000
	curto := audioContext(pedidoCom(2*taxa, 0)) - 2*taxa/320
	longo := audioContext(pedidoCom(20*taxa, 0)) - 20*taxa/320

	if curto != longo {
		t.Errorf("a folga mudou com a duracao: %d posicoes no curto, %d no longo", curto, longo)
	}
	if curto != margemDePosicoes {
		t.Errorf("folga = %d, quer %d", curto, margemDePosicoes)
	}
}

// Valor explicito na configuracao manda, e 1500 e a saida documentada para
// restaurar o contexto cheio se a qualidade com contexto curto decepcionar.
func TestAudioContextConfiguradoVenceOCalculo(t *testing.T) {
	const taxa = 16000
	if got := audioContext(pedidoCom(2*taxa, 1500)); got != 1500 {
		t.Errorf("1500 configurado deveria valer, veio %d", got)
	}
	if got := audioContext(pedidoCom(2*taxa, 300)); got != 300 {
		t.Errorf("300 configurado deveria valer, veio %d", got)
	}
}

// Nem o valor configurado passa do teto: acima do n_audio_ctx do modelo o
// whisper.cpp recusa e registra ERROR. A validacao da config ja barra, mas o
// adaptador nao depende dela para nao mandar pedido invalido.
func TestAudioContextConfiguradoAcimaDoTetoEhLimitado(t *testing.T) {
	if got := audioContext(pedidoCom(16000, 9999)); got != maxAudioContext {
		t.Errorf("deveria limitar em %d, veio %d", maxAudioContext, got)
	}
}

// Segmento vazio nao gera campo: devolver a margem sozinha mandaria audio_ctx
// para um pedido que o Transcribe ja recusa antes de montar o formulario.
func TestAudioContextSemAmostrasNaoManda(t *testing.T) {
	if got := audioContext(pedidoCom(0, 0)); got != 0 {
		t.Errorf("sem amostras deveria devolver 0, veio %d", got)
	}
}
