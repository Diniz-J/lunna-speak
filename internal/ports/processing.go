package ports

import (
	"context"

	"github.com/Diniz-J/lunna-speak/internal/domain"
)

// VoiceActivityDetector separa fala de silencio. Opcional: nil = desligado.
//
// Dois usos, e os dois reduzem o que chega ao motor:
//  1. recortar o silencio das pontas do segmento (menos audio = menos latencia);
//  2. descartar acionamentos acidentais do atalho sem nenhuma fala.
//
// Contrato:
//   - Process e chamado por frame, na goroutine do pipeline, e deve ser
//     alocacao-zero no caminho comum. Reset limpa o estado entre sessoes;
//   - Trim recebe o segmento inteiro e devolve o trecho com fala. Recorta
//     apenas as PONTAS: uma pausa no meio e informacao que o motor usa para
//     pontuar. Devolve um segmento de comprimento ZERO quando nao ha fala
//     nenhuma -- a politica para esse caso e de quem chama, nao do detector.
//     Nao deve copiar o audio: um segmento pode ter minutos, e copia-lo para
//     economizar latencia seria contraditorio.
type VoiceActivityDetector interface {
	Reset()
	Process(f domain.Frame) (speech bool, energy float32)
	Trim(seg domain.Segment) domain.Segment
}

// TextPostProcessor refina o texto antes da entrega.
//
// Implementacoes previstas, aplicadas em cadeia nesta ordem:
//  1. dicionario: substitui variantes por termos canonicos (deterministico);
//  2. modo prompt: ajusta pontuacao/capitalizacao para terminal e IDE;
//  3. LLM local opcional: limpa hesitacoes e repeticoes via endpoint
//     compativel com OpenAI em 127.0.0.1 (llama.cpp/Ollama).
//
// Contrato:
//   - Process NAO pode piorar o resultado: em qualquer erro ou timeout, o
//     processador devolve o transcript de entrada inalterado junto com o erro,
//     e o orquestrador segue com a entrada. Essa e a razao de a assinatura
//     devolver Transcript e error juntos.
//   - Deve ser puro em relacao ao estado da sessao (nada de I/O de UI).
type TextPostProcessor interface {
	Name() string
	Process(ctx context.Context, in domain.Transcript, target FocusTarget) (domain.Transcript, error)
}
