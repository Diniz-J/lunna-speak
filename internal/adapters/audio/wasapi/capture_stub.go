//go:build !malgo

package wasapi

import (
	"context"

	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
)

// Capture e o stub sem cgo. Ver doc.go para a decisao de build.
type Capture struct{}

var _ ports.AudioCapture = (*Capture)(nil)
var _ ports.DeviceEnumerator = (*Capture)(nil)

// New cria o stub.
func New() *Capture { return &Capture{} }

func (c *Capture) Start(context.Context, ports.CaptureConfig) (<-chan domain.Frame, error) {
	return nil, domain.Wrap("wasapi.Start",
		"captura de audio exige o build com -tags malgo", domain.ErrNotImplemented)
}

func (c *Capture) Stop() error  { return nil }
func (c *Capture) Err() error   { return nil }
func (c *Capture) Close() error { return nil }

func (c *Capture) Devices(context.Context) ([]domain.Device, error) {
	return nil, domain.Wrap("wasapi.Devices",
		"enumeracao de microfones exige o build com -tags malgo", domain.ErrNotImplemented)
}
