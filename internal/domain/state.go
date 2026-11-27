package domain

// State e a maquina de estados da sessao de ditado. A UI espelha estes valores
// diretamente (ver uibridge).
type State string

const (
	StateIdle         State = "idle"         // ocioso: atalho armado, nada gravando
	StateRecording    State = "recording"    // gravando
	StateAwaiting     State = "awaiting"     // limite atingido: transcrever ou descartar?
	StateTranscribing State = "transcribing" // transcrevendo: audio fechado, whisper trabalhando
	StateInjecting    State = "injecting"    // colando: clipboard + Ctrl+V + restauracao
	StateError        State = "error"        // erro: ultimo ciclo falhou, aguardando reset
)

// Trigger e o evento que provoca uma transicao.
type Trigger string

const (
	TriggerPressed     Trigger = "pressed"     // hotkey pressionado
	TriggerReleased    Trigger = "released"    // fim da fala: soltou, tocou de novo ou confirmou
	TriggerLimit       Trigger = "limit"       // modo alternado chegou ao limite de gravacao
	TriggerTranscribed Trigger = "transcribed" // texto final disponivel
	TriggerInjected    Trigger = "injected"    // texto entregue na janela em foco
	TriggerCanceled    Trigger = "canceled"    // usuario cancelou (Esc) ou audio curto demais
	TriggerFailed      Trigger = "failed"      // qualquer falha do ciclo
	TriggerReset       Trigger = "reset"       // usuario reconheceu o erro / timeout de exibicao
)

// transitions e a tabela unica e explicita de transicoes validas.
// Qualquer par ausente e erro (ErrInvalidTransition), nunca um no-op silencioso.
var transitions = map[State]map[Trigger]State{
	StateIdle: {
		TriggerPressed: StateRecording,
		TriggerReset:   StateIdle,
	},
	StateRecording: {
		TriggerReleased: StateTranscribing,
		TriggerLimit:    StateAwaiting,
		TriggerCanceled: StateIdle,
		TriggerFailed:   StateError,
	},
	StateAwaiting: {
		TriggerReleased: StateTranscribing,
		TriggerCanceled: StateIdle,
		TriggerFailed:   StateError,
	},
	StateTranscribing: {
		TriggerTranscribed: StateInjecting,
		TriggerCanceled:    StateIdle,
		TriggerFailed:      StateError,
	},
	StateInjecting: {
		TriggerInjected: StateIdle,
		TriggerCanceled: StateIdle,
		TriggerFailed:   StateError,
	},
	StateError: {
		TriggerReset:   StateIdle,
		TriggerPressed: StateRecording, // falar de novo limpa o erro
	},
}

// Next calcula a proxima fase do ciclo. Retorna ErrInvalidTransition quando o
// par (estado, gatilho) nao existe na tabela: isso denuncia bug de
// orquestracao em vez de esconde-lo.
func (s State) Next(t Trigger) (State, error) {
	byTrigger, ok := transitions[s]
	if !ok {
		return s, Wrap("domain.State.Next", "estado desconhecido: "+string(s), ErrInvalidTransition)
	}
	next, ok := byTrigger[t]
	if !ok {
		return s, Wrap("domain.State.Next", string(s)+" nao aceita "+string(t), ErrInvalidTransition)
	}
	return next, nil
}

// Busy indica que um ciclo esta em andamento. Usado para rejeitar um novo
// acionamento do atalho sem derrubar o ciclo corrente.
func (s State) Busy() bool {
	return s == StateRecording || s == StateAwaiting ||
		s == StateTranscribing || s == StateInjecting
}
