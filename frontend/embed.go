// Package frontend embute os arquivos da interface no binario.
//
// Este arquivo existe aqui, e nao em cmd/ ou internal/, por uma restricao da
// diretiva de embutir: os padroes nao podem subir diretorios, porque ".." e
// recusado. Entao o pacote que embute precisa estar no mesmo nivel dos
// arquivos, ou acima deles.
//
// Fica FORA da tag `wails` de proposito. Embutir alguns KB de HTML custa nada
// no binario headless, e em troca `go build ./...` passa a falhar se alguem
// renomear ou apagar uma pasta da interface -- em vez de o erro so aparecer no
// build de release, que e o unico que usa a tag.
package frontend

import "embed"

// Assets e a arvore servida pelo Wails.
//
// Os padroes listam as pastas uma a uma, em vez de um `all:.`, para que este
// proprio arquivo .go e qualquer coisa que venha a aparecer na raiz de
// frontend/ (README, notas) nao acabem dentro do binario.
//
//go:embed main/index.html main/main.css main/main.js
//go:embed overlay/index.html overlay/overlay.css overlay/overlay.js overlay/webview2-shim.js
//go:embed shared/base.css shared/bridge.js shared/icons.js
var Assets embed.FS
