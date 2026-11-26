//go:build !windows

package tray

import "context"

// Run nao mostra nada fora do Windows: o app so e distribuido para ele.
func Run(ctx context.Context, _ Opcoes) error {
	<-ctx.Done()
	return nil
}
