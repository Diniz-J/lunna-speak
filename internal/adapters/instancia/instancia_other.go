//go:build !windows

package instancia

// Trava nao tem efeito fora do Windows: o app so e distribuido para ele.
type Trava struct{}

// Adquirir sempre concede a trava.
func Adquirir(string) (*Trava, error) { return &Trava{}, nil }

// Chamados devolve um canal nulo: nunca ha aviso.
func (*Trava) Chamados() <-chan struct{} { return nil }

// Fechar nao tem o que liberar.
func (*Trava) Fechar() error { return nil }
