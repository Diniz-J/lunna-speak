package ports

import (
	"context"

	"github.com/Diniz-J/lunna-speak/internal/domain"
)

// TranscribeRequest e o pedido enviado ao motor.
type TranscribeRequest struct {
	Segment domain.Segment
	// Language em ISO-639-1 ("pt"). Vazio deixa o whisper detectar, o que custa
	// tempo e erra com audio curto: a configuracao fixa "pt" por padrao.
	Language string
	// InitialPrompt recebe o dicionario de termos tecnicos montado por
	// DictionaryRepository.PromptFor. Limite pratico do whisper.cpp: 224 tokens.
	InitialPrompt string
	// Temperature 0 = deterministico (recomendado para ditado).
	Temperature float32
	// AudioContext limita o encoder, em posicoes de 20 ms. 0 = o adaptador
	// calcula pela duracao do segmento; > 0 vai como esta.
	//
	// NAO EXISTE "Threads" AQUI, e isso e deliberado. O numero de threads do
	// whisper-server e do PROCESSO, nao da requisicao: entra na linha de
	// comando (--threads) e so muda com o motor reiniciando. A versao anterior
	// mandava um campo `threads` no formulario, que o servidor nao conhece e
	// descartava em silencio -- e havia teste afirmando esse campo, porque o
	// servidor de teste lia qualquer coisa. Ver ADR-014.
	AudioContext int
}

// TranscribeResult e a resposta do motor.
type TranscribeResult struct {
	Transcript domain.Transcript
	ModelID    string
	// ProcessingTime e o tempo de inferencia em milissegundos, medido como o
	// round-trip da chamada ao motor. Em loopback o custo de HTTP e
	// desprezivel contra a inferencia, e medir no cliente nao depende de um
	// campo do JSON que muda entre releases do whisper.cpp.
	ProcessingTime int64
}

// Transcriber converte audio em texto.
//
// Contrato:
//   - Transcribe e sincrono e respeita ctx: cancelar ctx deve abortar a
//     requisicao HTTP em andamento e retornar context.Canceled.
//   - Uma unica transcricao por vez e garantida pelo chamador (o orquestrador);
//     se o motor ja estiver ocupado, retorna ErrEngineBusy em vez de enfileirar.
//   - Audio abaixo do minimo configurado retorna ErrAudioTooShort sem chamar o
//     motor, para nao gastar 300 ms em um toque acidental no atalho.
//
// Erros esperados: ErrEngineUnavailable (processo caiu, porta fechada),
// ErrEngineBusy, ErrAudioTooShort, context.Canceled, context.DeadlineExceeded.
type Transcriber interface {
	Transcribe(ctx context.Context, req TranscribeRequest) (TranscribeResult, error)
	// Health verifica se o motor responde. Usado no boot e no watchdog.
	Health(ctx context.Context) error
}

// EngineStatus descreve o processo filho whisper-server.
type EngineStatus struct {
	Running  bool
	PID      int
	Endpoint string // ex.: http://127.0.0.1:8178
	ModelID  string
	// Restarts conta reinicios automaticos desde o boot do app; usado para
	// parar de tentar (circuit breaker) e avisar o usuario.
	Restarts  int
	LastError string
}

// EngineSupervisor gerencia o ciclo de vida do processo filho whisper-server.
//
// Contrato:
//   - Start sobe o processo, aguarda Health passar dentro de StartupTimeout e
//     so entao retorna. Falha => ErrEngineUnavailable com a saida do processo
//     anexada ao Hint.
//   - O processo filho e criado em um Job Object do Windows para que morra
//     junto com o app, inclusive em crash (ver adapters/whisper).
//   - SwitchModel troca o modelo ativo reiniciando o processo; e serializado
//     internamente e seguro de chamar com transcricoes em voo (elas falham com
//     ErrEngineUnavailable, nao travam).
//   - Stop e idempotente.
type EngineSupervisor interface {
	Start(ctx context.Context) error
	Stop(ctx context.Context) error
	SwitchModel(ctx context.Context, id domain.ModelID) error
	Status() EngineStatus
}
