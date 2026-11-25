//go:build !windows

package overlay

import (
	"context"

	"github.com/Diniz-J/lunna-speak/internal/domain"
)

// run fora do Windows. Existe para que o pacote compile e seja testado em
// Linux -- o calculo de posicao e o servidor de assets sao independentes de
// plataforma e tem testes que rodam aqui.
func (o *Overlay) run(ctx context.Context) error {
	return domain.Wrap("overlay.Run",
		"o pop-up exige Windows", domain.ErrUnsupportedPlatform)
}

// ActivationCounters fora do Windows: nada para contar.
func ActivationCounters() (ativacoes, focos, cliquesRecusados uint64) { return 0, 0, 0 }
