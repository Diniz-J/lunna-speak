package models

import "context"

// VerifyFileForTest expoe verifyFile para os testes do pacote externo
// (models_test). Mantem verifyFile privada na API real.
func VerifyFileForTest(m *Manager, ctx context.Context, path, want string) error {
	return m.verifyFile(ctx, path, want, nil, "teste")
}
