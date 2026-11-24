package ports

import (
	"context"

	"github.com/Diniz-J/lunna-speak/internal/domain"
)

// ModelManager cuida do catalogo, do download e da integridade dos modelos.
//
// Contrato:
//   - Catalog e estatico e vem do codigo (auditavel no repositorio), nunca da
//     rede: isso e o que torna a verificacao de SHA-256 significativa.
//   - Ensure e idempotente. Se o arquivo existe e o SHA-256 confere, retorna o
//     caminho sem tocar a rede. Se existe e divergiu, apaga e baixa de novo.
//   - O download e retomavel (HTTP Range) e grava em "<nome>.part", renomeando
//     para o nome final SOMENTE depois da verificacao. Nunca existe um arquivo
//     com nome definitivo e conteudo nao verificado.
//   - progress pode ser nil. Quando nao nil, e chamado na goroutine do
//     download, no maximo ~4x por segundo; o callback nao deve bloquear.
//   - Ensure respeita ctx: cancelar preserva o ".part" para retomada futura.
//
// Erros esperados: ErrModelUnknown, ErrChecksumMismatch, ErrDownloadForbidden
// (quando a configuracao proibe baixar), erros de rede embrulhados.
type ModelManager interface {
	Catalog() []domain.ModelInfo
	States(ctx context.Context) ([]domain.ModelState, error)
	Ensure(ctx context.Context, id domain.ModelID, progress func(domain.DownloadProgress)) (path string, err error)
	Verify(ctx context.Context, id domain.ModelID) error
	Remove(ctx context.Context, id domain.ModelID) error
}
