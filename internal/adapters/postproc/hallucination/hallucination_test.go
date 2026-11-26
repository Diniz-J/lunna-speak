package hallucination_test

import (
	"context"
	"testing"

	"github.com/Diniz-J/lunna-speak/internal/adapters/postproc/hallucination"
	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
)

// Alimentado com silencio, o whisper nao devolve vazio: devolve a frase mais
// provavel do corpus de treino. Em pt-BR sao os creditos de legenda de video,
// que dominam os dados.
const creditoFantasma = "Legendas pela comunidade Amara.org"

func frase(texto string, prob float32) domain.Phrase {
	return domain.Phrase{Text: texto, NoSpeechProb: prob}
}

func processar(t *testing.T, limiar float32, in domain.Transcript) domain.Transcript {
	t.Helper()
	out, err := hallucination.New(limiar).Process(context.Background(), in, ports.FocusTarget{})
	if err != nil {
		t.Fatalf("Process nao deveria falhar: %v", err)
	}
	return out
}

// O caso que a funcao existe para resolver: o usuario rocou o atalho e o motor
// inventou creditos de legenda.
func TestDescartaAFraseInventadaSobreSilencio(t *testing.T) {
	out := processar(t, 0.6, domain.Transcript{
		Text:    creditoFantasma,
		Phrases: []domain.Phrase{frase(creditoFantasma, 0.93)},
	})
	if out.Text != "" {
		t.Errorf("a invencao deveria ter sido descartada, sobrou %q", out.Text)
	}
	if len(out.Phrases) != 0 {
		t.Errorf("as frases deveriam sumir junto: %+v", out.Phrases)
	}
}

// Fala de verdade tem no_speech_prob baixa e nao pode ser tocada.
func TestNaoTocaNaFalaDeVerdade(t *testing.T) {
	in := domain.Transcript{
		Text:    "subir o cluster com kubectl apply",
		Phrases: []domain.Phrase{frase("subir o cluster com kubectl apply", 0.02)},
	}
	out := processar(t, 0.6, in)
	if out.Text != in.Text {
		t.Errorf("texto = %q, quer %q", out.Text, in.Text)
	}
}

// O caso mais importante, porque e o mais comum de verdade: a pessoa fala, e o
// motor anexa a invencao no fim, sobre o silencio depois da fala.
func TestDescartaSoAParteInventada(t *testing.T) {
	out := processar(t, 0.6, domain.Transcript{
		Text: "subir o cluster. " + creditoFantasma,
		Phrases: []domain.Phrase{
			frase("subir o cluster.", 0.03),
			frase(creditoFantasma, 0.88),
		},
	})
	if out.Text != "subir o cluster." {
		t.Errorf("texto = %q", out.Text)
	}
	if len(out.Phrases) != 1 {
		t.Errorf("deveria sobrar uma frase, sobraram %d", len(out.Phrases))
	}
}

// O Text vinha do campo `text` do motor, a transcricao inteira numa string so.
// Mante-lo depois de descartar uma frase entregaria ao usuario justamente o
// texto julgado invencao.
func TestOTextoERemontadoEnaoApenasCortado(t *testing.T) {
	out := processar(t, 0.6, domain.Transcript{
		Text: "um  dois  tres",
		Phrases: []domain.Phrase{
			frase("um", 0.01), frase("dois", 0.95), frase("tres", 0.01),
		},
	})
	if out.Text != "um tres" {
		t.Errorf("texto = %q, quer %q", out.Text, "um tres")
	}
}

// Sem segmentos nao ha o que julgar -- o motor pode ter respondido em `json`
// simples, ou a versao do whisper-server pode nao emitir no_speech_prob.
// Adivinhar pela aparencia da frase seria a lista de frases proibidas que o
// desenho recusou.
func TestSemFrasesODocumentoPassaIntacto(t *testing.T) {
	in := domain.Transcript{Text: creditoFantasma}
	out := processar(t, 0.6, in)
	if out.Text != in.Text {
		t.Errorf("sem frases nao ha o que filtrar: %q", out.Text)
	}
}

// Limiar zero DESLIGA, em vez de significar "o mais agressivo possivel": com
// zero toda frase teria prob >= limiar e o filtro apagaria a transcricao
// inteira, que nunca e o que alguem quer dizer ao escrever zero.
func TestLimiarZeroDesligaOFiltro(t *testing.T) {
	in := domain.Transcript{
		Text:    "qualquer coisa",
		Phrases: []domain.Phrase{frase("qualquer coisa", 0.99)},
	}
	out := processar(t, 0, in)
	if out.Text != in.Text {
		t.Errorf("limiar zero deveria desligar o filtro, texto = %q", out.Text)
	}
}

// Fronteira: >= limiar descarta. Se fosse >, um limiar de 0,6 deixaria passar
// exatamente 0,6, e o numero da configuracao perderia o sentido literal.
func TestOLimiarEInclusivo(t *testing.T) {
	out := processar(t, 0.6, domain.Transcript{
		Text:    "no limite",
		Phrases: []domain.Phrase{frase("no limite", 0.6)},
	})
	if out.Text != "" {
		t.Errorf("exatamente no limiar deveria ser descartado: %q", out.Text)
	}
}

// Descartar tudo e um RESULTADO valido (foi silencio), nao uma falha: o
// orquestrador ja responde "nada foi reconhecido no audio" para texto vazio, e
// devolver erro aqui faria o contrato do pos-processamento descartar o
// resultado e colar a invencao.
func TestDescartarTudoNaoEErro(t *testing.T) {
	out, err := hallucination.New(0.6).Process(context.Background(), domain.Transcript{
		Text:    creditoFantasma,
		Phrases: []domain.Phrase{frase(creditoFantasma, 0.99)},
	}, ports.FocusTarget{})
	if err != nil {
		t.Fatalf("nao deveria ser erro: %v", err)
	}
	if out.Text != "" {
		t.Errorf("texto = %q", out.Text)
	}
}

// A REGRA ESTRUTURAL, e o caso real que a motivou.
//
// Na primeira execucao do ciclo numa maquina Windows, com o tom sintetico no
// lugar do microfone, o ditado terminou colando `[MÚSICA DE FUNDO] `. A regra
// do limiar estava ligada e correta -- o caso simplesmente nao era dela: o
// modelo nao ficou inseguro sobre haver fala, ele identificou um evento sonoro
// e o anotou. O no_speech_prob fica BAIXO, e por isso os testes abaixo usam
// probabilidade de fala legitima.

// O caso exato do log, com o espaco a direita que ele tinha.
func TestDescartaAAnotacaoDeMusicaQueFoiColada(t *testing.T) {
	out := processar(t, 0.6, domain.Transcript{
		Text:    "[MÚSICA DE FUNDO] ",
		Phrases: []domain.Phrase{frase("[MÚSICA DE FUNDO] ", 0.02)},
	})
	if out.Text != "" {
		t.Errorf("a anotacao deveria ter sido descartada, sobrou %q", out.Text)
	}
}

func TestDescartaAnotacoesEmQualquerDelimitador(t *testing.T) {
	for _, anotacao := range []string{
		"[MÚSICA DE FUNDO]", "[BLANK_AUDIO]", "[APPLAUSE]",
		"(música)", "(risos)", "♪♪", "♪ ♪ ♪", "[ silêncio ]",
	} {
		out := processar(t, 0.6, domain.Transcript{
			Text:    anotacao,
			Phrases: []domain.Phrase{frase(anotacao, 0.01)},
		})
		if out.Text != "" {
			t.Errorf("%q deveria ser descartado, sobrou %q", anotacao, out.Text)
		}
	}
}

// O CASO QUE PROTEGE O PROPOSITO DO APP. O alvo e ditado tecnico: se a regra
// comesse pontuacao, ela faria o que o --suppress-nst do motor faria, que e
// destruir justamente o que o produto existe para transcrever.
func TestNaoTocaEmDitadoTecnico(t *testing.T) {
	for _, texto := range []string{
		"kubectl apply -f deploy.yaml",
		"@decorator em cima da função",
		"o campo user_id é obrigatório",
		"x = 1 e y = 2",
		"roda em C++ e em Go",
		"abre https://exemplo.com/api",
		"o pod (o que subiu agora) caiu",
		"vamos (eu acho) subir o cluster",
	} {
		in := domain.Transcript{
			Text:    texto,
			Phrases: []domain.Phrase{frase(texto, 0.02)},
		}
		out := processar(t, 0.6, in)
		if out.Text != texto {
			t.Errorf("texto tecnico foi alterado: %q -> %q", texto, out.Text)
		}
	}
}

// Dois grupos com fala entre eles nao sao uma anotacao. Sem esta guarda,
// olhar so o primeiro e o ultimo caractere descartaria a frase inteira.
func TestDoisGruposComFalaNoMeioNaoSaoAnotacao(t *testing.T) {
	texto := "[a] e [b]"
	out := processar(t, 0.6, domain.Transcript{
		Text:    texto,
		Phrases: []domain.Phrase{frase(texto, 0.02)},
	})
	if out.Text != texto {
		t.Errorf("texto = %q, quer %q", out.Text, texto)
	}
}

// A regra estrutural age mesmo SEM segmentos: num `json` simples o texto vem
// inteiro numa string so, que e exatamente a forma em que a anotacao chega.
func TestAnotacaoSemSegmentosTambemEDescartada(t *testing.T) {
	out := processar(t, 0.6, domain.Transcript{Text: "[MÚSICA DE FUNDO]"})
	if out.Text != "" {
		t.Errorf("sem segmentos a anotacao deveria cair, sobrou %q", out.Text)
	}
}

// E sem segmentos a fala de verdade continua intacta -- sem este par, apagar
// tudo passaria no teste de cima.
func TestSemSegmentosAFalaDeVerdadeFicaIntacta(t *testing.T) {
	in := domain.Transcript{Text: "subir o cluster com kubectl"}
	out := processar(t, 0.6, in)
	if out.Text != in.Text {
		t.Errorf("texto = %q, quer %q", out.Text, in.Text)
	}
}

// Limiar zero desliga SO a regra do limiar. Zero significa "sem regra de
// probabilidade", e nunca "aceite anotacao de musica".
func TestLimiarZeroNaoDesligaARegraEstrutural(t *testing.T) {
	out := processar(t, 0, domain.Transcript{
		Text:    "[MÚSICA DE FUNDO]",
		Phrases: []domain.Phrase{frase("[MÚSICA DE FUNDO]", 0.99)},
	})
	if out.Text != "" {
		t.Errorf("com limiar zero a anotacao ainda deveria cair, sobrou %q", out.Text)
	}
}

// Anotacao no meio de fala: cai a anotacao, fica a fala. E o caso realista de
// alguem que fala, para, e o modelo anota o silencio com musica ao fundo.
func TestDescartaSoAAnotacaoEMantemAFala(t *testing.T) {
	out := processar(t, 0.6, domain.Transcript{
		Text: "subir o cluster. [MÚSICA DE FUNDO]",
		Phrases: []domain.Phrase{
			frase("subir o cluster.", 0.03),
			frase("[MÚSICA DE FUNDO]", 0.02),
		},
	})
	if out.Text != "subir o cluster." {
		t.Errorf("texto = %q", out.Text)
	}
	if len(out.Phrases) != 1 {
		t.Errorf("deveria sobrar uma frase, sobraram %d", len(out.Phrases))
	}
}

// ANOTACAO TEM DE COMECAR A FRASE. Os dois testes abaixo existem porque a
// mutacao que removia essa exigencia SOBREVIVEU a primeira versao da suite:
// todos os exemplos de ditado tecnico tinham texto DEPOIS do grupo, e a guarda
// dos "dois grupos" os salvava por acidente.
//
// Sem a exigencia, qualquer fala terminada em parentese cairia inteira.
func TestFalaTerminadaEmParenteseNaoEAnotacao(t *testing.T) {
	for _, texto := range []string{
		"subir o cluster (eu acho)",
		"usa o kubectl (versão nova)",
		"o erro é no handler [auth]",
	} {
		in := domain.Transcript{
			Text:    texto,
			Phrases: []domain.Phrase{frase(texto, 0.02)},
		}
		out := processar(t, 0.6, in)
		if out.Text != texto {
			t.Errorf("fala com grupo no fim foi descartada: %q -> %q", texto, out.Text)
		}
	}
}

// E com limiar zero a regra estrutural tem de agir POR FRASE, nao sobre o
// texto inteiro. A mutacao que mandava o limiar zero para o caminho "sem
// frases" tambem sobreviveu: o teste anterior usava a anotacao sozinha, e ali
// os dois caminhos dao o mesmo resultado. Com fala junto eles divergem -- o
// caminho errado olha o texto completo, que nao comeca com delimitador, e
// deixa a anotacao passar.
func TestLimiarZeroAindaDescartaAnotacaoNoMeioDaFala(t *testing.T) {
	out := processar(t, 0, domain.Transcript{
		Text: "subir o cluster. [MÚSICA DE FUNDO]",
		Phrases: []domain.Phrase{
			frase("subir o cluster.", 0.03),
			frase("[MÚSICA DE FUNDO]", 0.02),
		},
	})
	if out.Text != "subir o cluster." {
		t.Errorf("texto = %q, quer %q", out.Text, "subir o cluster.")
	}
	if len(out.Phrases) != 1 {
		t.Errorf("deveria sobrar uma frase, sobraram %d", len(out.Phrases))
	}
}
