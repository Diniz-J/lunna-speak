package domain

// ModelID identifica um modelo do whisper.cpp no catalogo local.
type ModelID string

const (
	ModelSmall        ModelID = "ggml-small"          // padrao: equilibrio qualidade/latencia
	ModelLargeV3Turbo ModelID = "ggml-large-v3-turbo" // opcional: melhor WER, exige mais VRAM/CPU
)

// ModelInfo descreve uma entrada do catalogo. O catalogo e codigo (nao vem da
// rede) justamente para que o SHA-256 esperado seja auditavel no repositorio.
type ModelInfo struct {
	ID ModelID
	// DisplayName e o rotulo da UI.
	DisplayName string
	// URL de download direto (Hugging Face).
	URL string
	// SHA256 em hexadecimal minusculo. Obrigatorio: download sem checksum
	// conhecido e recusado com ErrModelUnknown.
	SHA256 string
	// SizeBytes serve para a barra de progresso e para checar espaco em disco
	// antes de comecar.
	SizeBytes int64
	// MinRAMBytes e a recomendacao minima de memoria livre.
	MinRAMBytes int64
	// Multilingual indica suporte a pt-BR (todos os usados aqui sao).
	Multilingual bool
}

// ModelStatus e o estado local de um modelo.
type ModelStatus string

const (
	ModelStatusAbsent      ModelStatus = "absent"
	ModelStatusDownloading ModelStatus = "downloading"
	ModelStatusCorrupt     ModelStatus = "corrupt" // presente mas com SHA-256 divergente
	ModelStatusReady       ModelStatus = "ready"
)

// ModelState junta catalogo e disco.
type ModelState struct {
	Info   ModelInfo
	Status ModelStatus
	Path   string
}

// DownloadProgress e reportado durante Ensure. Chamadas sao no mesmo goroutine
// do download e devem retornar rapido; quem precisa de taxa menor amostra.
type DownloadProgress struct {
	ID         ModelID
	BytesDone  int64
	BytesTotal int64
	// Verifying indica a fase de calculo do SHA-256 (apos o download).
	Verifying bool
}
