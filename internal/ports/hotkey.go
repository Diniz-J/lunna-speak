package ports

import (
	"context"
	"time"
)

// HotkeyAction identifica o que um atalho faz.
type HotkeyAction string

const (
	// ActionDictate e o push-to-talk: grava enquanto pressionado.
	ActionDictate HotkeyAction = "dictate"
	// ActionCancel aborta o ciclo em andamento.
	ActionCancel HotkeyAction = "cancel"
	// ActionTogglePromptMode alterna prose/prompt (previsto, nao implementado).
	ActionTogglePromptMode HotkeyAction = "toggle_prompt_mode"
)

// Binding e a descricao textual de um atalho, como aparece na configuracao
// ("ctrl+alt+space"). O parser do adaptador converte em modificadores Win32 +
// virtual-key code e rejeita combinacoes invalidas com ErrInvalidConfig.
type Binding struct {
	Action HotkeyAction
	Combo  string
}

// HotkeyKind distingue pressionar de soltar.
type HotkeyKind string

const (
	KindPressed  HotkeyKind = "pressed"
	KindReleased HotkeyKind = "released"
)

// HotkeyEvent e uma transicao de tecla ja normalizada.
type HotkeyEvent struct {
	Action HotkeyAction
	Kind   HotkeyKind
	At     time.Time
}

// HotkeyListener registra atalhos globais no Windows.
//
// Contrato (importante, porque Win32 impoe isso):
//   - RegisterHotKey vincula o atalho ao THREAD que chamou, e as mensagens
//     WM_HOTKEY chegam na fila desse thread. Portanto Run DEVE ser executado em
//     uma goroutine com runtime.LockOSThread e e ela que registra, bombeia e
//     desregistra. Register/Unregister apenas enfileiram pedidos para esse
//     thread; chamar de outro thread e seguro.
//   - RegisterHotKey nao gera WM_HOTKEY de "soltar". O push-to-talk e obtido
//     registrando o atalho (recebe o press) e, a partir dai, consultando
//     GetAsyncKeyState em um timer de ~15 ms ate a tecla soltar. A latencia de
//     deteccao do release entra no orcamento de latencia (docs/BENCHMARK.md).
//   - Events() devolve sempre o mesmo canal, com buffer pequeno. Eventos sao
//     descartados se ninguem consumir: perder um press e melhor que travar o
//     bombeamento de mensagens do Windows.
//   - Run bloqueia ate ctx terminar e retorna nil nesse caso.
//
// Erros esperados: ErrHotkeyConflict (outro app ja tem a combinacao),
// ErrInvalidConfig (combo impossivel de parsear), ErrUnsupportedPlatform.
type HotkeyListener interface {
	Register(ctx context.Context, b Binding) error
	Unregister(ctx context.Context, action HotkeyAction) error
	Events() <-chan HotkeyEvent
	Run(ctx context.Context) error
	Close() error
}
