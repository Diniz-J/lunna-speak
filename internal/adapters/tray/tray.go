// Package tray mostra o icone do app na area de notificacao, com o menu para
// reabrir a janela e para encerrar. Ver docs/DECISOES.md, ADR-018.
package tray

// Opcoes parametriza o icone. AoAbrir e AoSair sao chamadas numa goroutine
// propria, nunca no thread da bandeja.
type Opcoes struct {
	// Dica aparece ao parar o mouse sobre o icone.
	Dica string
	// AoAbrir roda no clique esquerdo e no item "Abrir".
	AoAbrir func()
	// AoSair roda no item "Sair". Encerrar o app e responsabilidade de quem
	// chamou; o icone so some quando o contexto de Run e cancelado.
	AoSair func()
	// AoErro recebe falhas que nao encerram a bandeja. Pode ser nulo.
	AoErro func(error)
}
