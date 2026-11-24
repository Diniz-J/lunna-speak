package ports

import (
	"context"

	"github.com/Diniz-J/lunna-speak/internal/domain"
)

// CaptureConfig parametriza uma sessao de captura.
type CaptureConfig struct {
	// DeviceID vazio significa "dispositivo padrao do sistema".
	DeviceID string
	// Format e sempre domain.CanonicalFormat() no uso atual; o adaptador deve
	// reamostrar e converter para mono float32 internamente.
	Format domain.Format
	// FrameMillis e o tamanho do bloco entregue no canal (padrao 20 ms).
	// Valores menores aumentam a responsividade da onda e o custo de sincronizacao.
	FrameMillis int
}

// AudioCapture entrega PCM do microfone.
//
// Contrato:
//   - Start abre o dispositivo e devolve um canal de frames. O canal e fechado
//     quando Stop e chamado, quando ctx termina, ou quando a captura falha de
//     forma irrecuperavel; nesse ultimo caso Err() explica o motivo.
//   - O canal tem buffer pequeno e o produtor roda no thread de audio do
//     sistema: se o consumidor atrasar, o adaptador DESCARTA o frame mais
//     antigo e contabiliza o descarte (ErrCaptureOverrun fica em Err() apenas
//     se o descarte for sustentado). Nunca bloqueia o thread de audio.
//   - Start e Stop nao sao reentrantes; chamar Start com captura ativa retorna
//     erro. Close libera o dispositivo e invalida o adaptador.
//
// Erros esperados: ErrDeviceNotFound, ErrDeviceUnavailable (microfone tomado
// por outro app ou permissao do Windows negada), ErrUnsupportedPlatform.
type AudioCapture interface {
	Start(ctx context.Context, cfg CaptureConfig) (<-chan domain.Frame, error)
	Stop() error
	// Err devolve o motivo do fechamento do ultimo canal, ou nil se foi
	// encerramento normal. Valido apenas apos o canal fechar.
	Err() error
	Close() error
}

// DeviceEnumerator lista microfones para a tela de configuracoes.
// A lista pode mudar a qualquer momento (USB, Bluetooth): quem exibe deve
// tratar DeviceID salvo que nao esta mais presente como "usar o padrao".
type DeviceEnumerator interface {
	Devices(ctx context.Context) ([]domain.Device, error)
}
