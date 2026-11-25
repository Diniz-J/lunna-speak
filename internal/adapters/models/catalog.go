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
// DE ONDE VIERAM OS HASHES, e com qual grau de confianca. A distincao importa
// e nao deve ser apagada numa atualizacao futura:
//
//	ggml-small          CONFERIDO POR DOIS CAMINHOS. O arquivo foi baixado,
//	                    hasheado localmente (scripts/update-model-hashes.ps1) e
//	                    o valor bate com o digest LFS que o Hugging Face
//	                    declara no cabecalho `x-linked-etag`. Se o arquivo
//	                    tivesse sido corrompido ou trocado em transito, os dois
//	                    nao bateriam.
//
//	ggml-large-v3-turbo UM CAMINHO SO: o digest declarado pelo Hugging Face.
//	                    Ninguem baixou o arquivo para conferir. O hash cumpre
//	                    seu papel -- um download futuro que divirja falha --
//	                    mas ele nao foi cruzado com uma segunda medicao.
//	                    Para fechar: baixe com scripts/fetch-model.ps1 e rode
//	                    scripts/update-model-hashes.ps1; o valor tem de ser
//	                    identico ao que esta aqui.
//
// Nenhum dos dois prova que o Hugging Face serve "o arquivo certo" -- isso e
// uma questao de raiz de confianca, e nenhuma forma de obter o hash resolve.
// O que eles garantem e o que o projeto precisa: um download futuro que nao
// corresponda ao que foi revisado aqui e RECUSADO.
//
// Enquanto um hash estiver vazio, ModelManager.Ensure recusa o download com
// ErrModelUnknown — e o comportamento correto: baixar 500 MB sem poder
// verificar e pior que falhar.
func Catalog() []domain.ModelInfo {
	return []domain.ModelInfo{
		{
			ID:           domain.ModelSmall,
			DisplayName:  "Small (padrao) — 466 MB",
			URL:          "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-small.bin",
			SHA256:       "1be3a9b2063867b937e64e2ec7483364a79917e157fa98c5d94b5c1fffea987b",
			SizeBytes:    487601967,
			MinRAMBytes:  2 << 30,
			Multilingual: true,
		},
		{
			ID:           domain.ModelLargeV3Turbo,
			DisplayName:  "Large v3 Turbo (opcional) — 1,5 GB",
			URL:          "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-large-v3-turbo.bin",
			SHA256:       "1fc70f774d38eb169993ac391eea357ef47c88757ef72ee5943879b7e8e2bc69",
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
