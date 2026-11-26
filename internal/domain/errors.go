package domain

import (
	"errors"
	"fmt"
)

// Erros sentinela do dominio. Adaptadores devem embrulhar causas concretas com
// %w em cima de um destes, para que as camadas de cima decidam por errors.Is
// sem conhecer a tecnologia por baixo.
var (
	// ErrNotImplemented marca um stub do esqueleto que ainda nao tem corpo.
	ErrNotImplemented = errors.New("nao implementado")
	// ErrUnsupportedPlatform: o adaptador existe, mas nao nesta plataforma
	// (ex.: Win32 em Linux, usado no build de CI/desenvolvimento).
	ErrUnsupportedPlatform = errors.New("plataforma nao suportada")

	// Audio
	ErrDeviceNotFound    = errors.New("dispositivo de audio nao encontrado")
	ErrDeviceUnavailable = errors.New("dispositivo de audio indisponivel")
	ErrCaptureOverrun    = errors.New("estouro do buffer de captura")

	// Motor de transcricao
	ErrEngineUnavailable = errors.New("motor de transcricao indisponivel")
	ErrEngineBusy        = errors.New("motor de transcricao ocupado")
	ErrAudioTooShort     = errors.New("audio curto demais para transcrever")

	// Modelos
	ErrModelUnknown      = errors.New("modelo desconhecido no catalogo")
	ErrModelMissing      = errors.New("arquivo do modelo ausente")
	ErrChecksumMismatch  = errors.New("checksum SHA-256 divergente")
	ErrDownloadForbidden = errors.New("download de modelo desabilitado na configuracao")

	// Integracao com o sistema
	ErrHotkeyConflict  = errors.New("atalho global ja registrado por outro processo")
	ErrHotkeyOwn       = errors.New("atalho ja usado pelo proprio app")
	ErrClipboardLocked = errors.New("clipboard bloqueado por outro processo")
	ErrNoFocusTarget   = errors.New("nenhuma janela em foco para receber o texto")

	// Sessao
	ErrInvalidTransition = errors.New("transicao de estado invalida")
	ErrCanceled          = errors.New("sessao cancelada pelo usuario")

	// Configuracao e persistencia
	ErrInvalidConfig = errors.New("configuracao invalida")
	ErrNotFound      = errors.New("registro nao encontrado")
)

// Error e o embrulho padrao do projeto. Op identifica a operacao logica
// ("whisper.Transcribe", "inject.Paste") e Hint guarda um texto curto, em
// portugues, que pode ir direto para a UI sem vazar detalhe tecnico.
type Error struct {
	Op   string
	Hint string
	Err  error
}

func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Hint != "" {
		return fmt.Sprintf("%s: %s: %v", e.Op, e.Hint, e.Err)
	}
	return fmt.Sprintf("%s: %v", e.Op, e.Err)
}

func (e *Error) Unwrap() error { return e.Err }

// Wrap anexa operacao e dica a um erro. Retorna nil se err for nil, para
// permitir "return domain.Wrap(op, hint, err)" no caminho felizmente vazio.
func Wrap(op, hint string, err error) error {
	if err == nil {
		return nil
	}
	return &Error{Op: op, Hint: hint, Err: err}
}

// Hint extrai a dica amigavel mais externa de uma cadeia de erros.
// Retorna "" quando nenhuma camada anexou dica.
func Hint(err error) string {
	var de *Error
	for err != nil {
		if errors.As(err, &de) {
			if de.Hint != "" {
				return de.Hint
			}
			err = de.Unwrap()
			de = nil
			continue
		}
		return ""
	}
	return ""
}
