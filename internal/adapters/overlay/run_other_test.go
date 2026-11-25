//go:build !windows

package overlay_test

import (
	"context"
	"errors"
	"testing"

	"github.com/Diniz-J/lunna-speak/internal/adapters/overlay"
	"github.com/Diniz-J/lunna-speak/internal/domain"
)

// Fora do Windows o pop-up recusa de forma explicita, em vez de fingir que
// subiu. Isso e o que mantem o desenvolvimento em Linux honesto.
//
// A TAG DE BUILD E O PONTO DESTE ARQUIVO. A primeira versao deste teste morava
// no arquivo multiplataforma e se protegia com um t.Skip quando Run nao
// devolvia erro -- o que parecia cuidadoso e era pior que nada: no job do
// Windows ele chamava o Run DE VERDADE, o Embed do WebView2 travava esperando
// um CoInitialize que teste nenhum fez, e o pacote reprovava por timeout de 10
// minutos. Um teste cujo nome diz "fora do Windows" tem de ser impedido pelo
// compilador de rodar no Windows, nao por um if.
func TestRunForaDoWindows(t *testing.T) {
	o := overlay.New(overlay.Options{Assets: arquivosDeTeste()})

	err := o.Run(context.Background())
	if err == nil {
		t.Fatal("Run deveria recusar fora do Windows")
	}
	if !errors.Is(err, domain.ErrUnsupportedPlatform) {
		t.Errorf("erro deveria ser ErrUnsupportedPlatform, foi %v", err)
	}
}
