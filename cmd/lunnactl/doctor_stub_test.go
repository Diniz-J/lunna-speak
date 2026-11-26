//go:build !malgo

package main

import (
	"context"
	"testing"

	"github.com/Diniz-J/lunna-speak/internal/config"
)

// Num build SEM a captura, o doctor tem de dizer que e o build que nao tem --
// e nao dar um ERRO, que mandaria o usuario procurar problema no microfone.
//
// Este teste tambem fixa a cadeia de erro: o stub embrulha
// domain.ErrNotImplemented, e checkMicrofone depende de errors.Is atravessar o
// domain.Wrap. Se o embrulho parar de preservar o sentinela, a linha viraria
// ERRO silenciosamente, e so quem rodasse num Windows sem MinGW perceberia.
//
// A tag e a mesma do adaptador: com -tags malgo este arquivo sai do build,
// porque ai a resposta certa passa a ser OK ou ERRO de verdade.
func TestMicrofoneSemCapturaFicaPendenteENaoErro(t *testing.T) {
	var nome, veredito, detalhe string
	captura := func(n, v, d string) { nome, veredito, detalhe = n, v, d }

	checkMicrofone(context.Background(), config.Default(), captura)

	if nome != "microfone" {
		t.Errorf("nome = %q", nome)
	}
	if veredito != "PENDENTE" {
		t.Errorf("veredito = %q, quer PENDENTE (detalhe: %q)", veredito, detalhe)
	}
	if detalhe == "" {
		t.Error("o detalhe deveria dizer como habilitar a captura")
	}
}
