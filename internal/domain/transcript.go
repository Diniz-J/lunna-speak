package domain

import "time"

// Mode define como o texto transcrito deve ser tratado antes de ser entregue.
type Mode string

const (
	// ModeProse: texto corrido, pontuacao preservada. Padrao.
	ModeProse Mode = "prose"
	// ModePrompt: pensado para terminal/IDE. Previsto na arquitetura, aplicado
	// por TextPostProcessor: sem pontuacao final, sem maiuscula inicial,
	// numeros e termos tecnicos preservados do dicionario.
	ModePrompt Mode = "prompt"
)

// Phrase e um trecho com marca de tempo devolvido pelo whisper.
type Phrase struct {
	Text  string
	Start time.Duration
	End   time.Duration
	// NoSpeechProb vem do whisper e alimenta o descarte de alucinacao
	// ("Obrigado por assistir", legendas fantasma) no pos-processamento.
	NoSpeechProb float32
}

// Transcript e o resultado da transcricao de um Segment.
type Transcript struct {
	Text     string
	Phrases  []Phrase
	Language string
	Mode     Mode
	// Partial distingue um resultado provisorio (streaming, futuro) do final.
	Partial bool
}

// Metrics guarda a instrumentacao de um ciclo completo. Alimenta o plano de
// benchmark (docs/BENCHMARK.md) e a barra de status da UI.
//
// Convencao: todos os campos sao medidos no backend, com um unico relogio
// monotonico, para que as somas fechem.
type Metrics struct {
	AudioDuration      time.Duration // quanto o usuario falou
	CaptureToClose     time.Duration // soltar o atalho -> segmento fechado
	TranscribeWait     time.Duration // fila/ocupacao do motor antes de comecar
	TranscribeTime     time.Duration // tempo de inferencia do whisper-server
	PostProcessTime    time.Duration // dicionario + LLM local opcional
	InjectTime         time.Duration // clipboard + SendInput + restauracao
	EndToEnd           time.Duration // fim da fala -> texto colado (metrica principal)
	ModelID            string
	DroppedLevelFrames uint64 // quadros de visualizacao descartados (backpressure)
}

// RealTimeFactor e TranscribeTime / AudioDuration. Abaixo de 1.0 significa mais
// rapido que tempo real. Retorna 0 quando nao ha audio medido.
func (m Metrics) RealTimeFactor() float64 {
	if m.AudioDuration <= 0 {
		return 0
	}
	return m.TranscribeTime.Seconds() / m.AudioDuration.Seconds()
}

// HistoryEntry e uma linha do historico persistido.
type HistoryEntry struct {
	ID        int64
	CreatedAt time.Time
	Text      string
	// TextRaw guarda a saida crua do whisper antes do pos-processamento, para
	// permitir medir o ganho do dicionario sem regravar audio.
	TextRaw       string
	Language      string
	Mode          Mode
	ModelID       string
	AudioMillis   int64
	LatencyMillis int64
	// AppName e o executavel da janela que recebeu o texto ("code.exe"),
	// usado para o modo prompt automatico e para estatisticas de uso.
	AppName string
	// Injected e false quando a colagem falhou e o texto ficou apenas no
	// historico (o usuario pode recolar da janela principal).
	Injected bool
}

// Replacement e uma substituicao pronta do dicionario: a grafia correta e o
// termo que a originou.
//
// O ID vem junto porque quem aplica a substituicao precisa dizer DEPOIS quais
// termos foram usados de verdade (DictionaryRepository.BumpUsage), e o
// contador alimenta a prioridade do initial_prompt. Um mapa so de texto
// obrigaria uma segunda consulta ao banco para redescobrir ids que a primeira
// ja tinha em maos.
type Replacement struct {
	TermID int64
	// Term e a grafia correta, que substitui a variante.
	Term string
}

// Term e uma entrada do dicionario de termos tecnicos.
type Term struct {
	ID int64
	// Term e a forma correta, do jeito que deve aparecer no texto final
	// ("kubectl", "PostgreSQL", "gRPC").
	Term string
	// Variants sao as grafias que o whisper costuma produzir e que devem ser
	// substituidas ("cube city elle", "kube cuttle").
	Variants []string
	// Weight ordena a insercao no initial_prompt quando o orcamento de
	// caracteres nao cabe tudo. Maior = mais prioritario.
	Weight int
	// Enabled permite desligar um termo sem perder o cadastro.
	Enabled    bool
	UsageCount int64
}
