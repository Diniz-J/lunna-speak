// Package windows_test confere os recursos que o executavel do Windows embute.
// O diretorio nao tem codigo: so os arquivos que o goversioninfo le.
package windows_test

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"testing"
)

const (
	caminhoDoManifesto = "lunna-speak.exe.manifest"
	caminhoDoSyso      = "../../cmd/lunna-speak/resource_windows_amd64.syso"
)

// ler devolve o arquivo com fim de linha normalizado: o checkout usa LF, mas um
// editor no Windows pode gravar CRLF, e isso nao e o que se esta conferindo.
func ler(t *testing.T, caminho string) []byte {
	t.Helper()
	b, err := os.ReadFile(caminho)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
}

// Um manifest com XML invalido compila e linka sem aviso, mas o Windows recusa
// iniciar o processo ("configuracao lado a lado incorreta"). O caso real foi um
// "--" dentro de comentario, que o XML proibe.
func TestManifestoEXMLValido(t *testing.T) {
	d := xml.NewDecoder(bytes.NewReader(ler(t, caminhoDoManifesto)))
	for {
		_, err := d.Token()
		if errors.Is(err, io.EOF) {
			return
		}
		if err != nil {
			t.Fatalf("XML invalido: %v", err)
		}
	}
}

// O que vai no executavel e a copia dentro do .syso commitado, e nao o arquivo
// fonte. Corrigir um sem regerar o outro nao corrige nada.
func TestSysoEmbuteOManifestoAtual(t *testing.T) {
	if !bytes.Contains(ler(t, caminhoDoSyso), ler(t, caminhoDoManifesto)) {
		t.Fatal("o .syso nao contem o manifest atual; regere-o (docs/RELEASE.md, Recursos do executavel)")
	}
}
