// Package models cuida do catalogo, do download e da verificacao de
// integridade dos modelos do whisper.cpp.
package models

import (
	"github.com/Diniz-J/lunna-speak/internal/domain"
)

// Catalog e a lista de modelos suportados.
//
// O catalogo vive no CODIGO, nao em um JSON remoto. Isso e deliberado: o
// SHA-256 so protege o usuario se o valor esperado vier de uma fonte
// auditavel. Um manifesto baixado da mesma origem do arquivo nao protege de
// nada.
//
// ATENCAO: os valores de SHA-256 abaixo estao marcados como pendentes. O
// script scripts/update-model-hashes.ps1 baixa cada modelo, calcula o hash e
// imprime o bloco Go pronto para colar aqui. Enquanto um hash estiver vazio,
// ModelManager.Ensure recusa o download com ErrModelUnknown — e o
// comportamento correto: baixar 500 MB sem poder verificar e pior que falhar.
func Catalog() []domain.ModelInfo {
	return []domain.ModelInfo{
		{
			ID:           domain.ModelSmall,
			DisplayName:  "Small (padrao) — 466 MB",
			URL:          "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-small.bin",
			SHA256:       "", // TODO(release): preencher via scripts/update-model-hashes.ps1
			SizeBytes:    487601967,
			MinRAMBytes:  2 << 30,
			Multilingual: true,
		},
		{
			ID:           domain.ModelLargeV3Turbo,
			DisplayName:  "Large v3 Turbo (opcional) — 1,5 GB",
			URL:          "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-large-v3-turbo.bin",
			SHA256:       "", // TODO(release): preencher via scripts/update-model-hashes.ps1
			SizeBytes:    1624555275,
			MinRAMBytes:  6 << 30,
			Multilingual: true,
		},
	}
}

// Lookup busca um modelo no catalogo.
func Lookup(id domain.ModelID) (domain.ModelInfo, bool) {
	for _, m := range Catalog() {
		if m.ID == id {
			return m, true
		}
	}
	return domain.ModelInfo{}, false
}
