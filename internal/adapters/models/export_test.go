package models

import (
	"context"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/domain"
)

// VerifyFileForTest expoe verifyFile para os testes do pacote externo
// (models_test). Mantem verifyFile privada na API real.
func VerifyFileForTest(m *Manager, ctx context.Context, path, want string) error {
	return m.verifyFile(ctx, path, want, nil, "teste")
}

// SetCatalogForTest troca o catalogo do Manager.
//
// Existe porque o catalogo de producao tem SHA256 vazio por decisao de
// projeto (os hashes entram no release, ver catalog.go) e o download so pode
// ser testado com um modelo de hash conhecido. Em producao o campo e sempre
// Catalog; nenhum caminho de producao chama isto.
func SetCatalogForTest(m *Manager, infos []domain.ModelInfo) {
	m.catalog = func() []domain.ModelInfo { return infos }
}

// ShortenBackoffForTest encurta a espera entre tentativas de download.
// Devolve uma funcao que restaura o valor de producao.
func ShortenBackoffForTest(d time.Duration) func() {
	anterior := downloadBackoff
	downloadBackoff = d
	return func() { downloadBackoff = anterior }
}
