package overlay

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/domain"
)

// O pop-up roda num WebView2 que NAO e gerenciado pelo Wails -- o Wails v2
// cuida de uma janela so (ADR-001). Entao ele nao tem o servidor de assets do
// Wails, e precisa de um proprio.
//
// Alternativas descartadas:
//
//   - NavigateToString com o HTML embutido: o documento do overlay carrega
//     ../shared/base.css e ../shared/bridge.js, e caminhos relativos nao
//     resolvem a partir de uma string sem origem.
//   - SetVirtualHostNameToFolderMapping: mapeia um host virtual para uma PASTA
//     em disco, e os arquivos estao dentro do binario (embed.FS). Extrai-los
//     para o disco a cada boot so para servi-los seria pior.
//
// Sobra um servidor HTTP em loopback. Porta efemera, escuta so em 127.0.0.1, e
// vive o tempo do processo.

// AssetServer serve os arquivos da interface para o WebView2 do pop-up.
type AssetServer struct {
	ln  net.Listener
	srv *http.Server
}

// StartAssetServer sobe o servidor numa porta efemera do loopback.
//
// Porta efemera e nao fixa: uma porta fixa colidiria com outra instancia do
// app ou com qualquer outro programa, e a falha apareceria como "o pop-up nao
// carrega" sem explicar por que.
func StartAssetServer(arquivos fs.FS) (*AssetServer, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, domain.Wrap("overlay.assets",
			"nao foi possivel abrir a porta local para a interface do pop-up", err)
	}

	mux := http.NewServeMux()
	mux.Handle("/", semCache(http.FileServer(http.FS(arquivos))))

	s := &AssetServer{
		ln: ln,
		srv: &http.Server{
			Handler: somenteLoopback(mux),
			// Timeouts curtos: isto serve alguns KB de arquivos locais. Uma
			// conexao presa aqui so poderia ser defeito ou abuso.
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       10 * time.Second,
			WriteTimeout:      30 * time.Second,
			IdleTimeout:       60 * time.Second,
		},
	}
	go func() {
		// ErrServerClosed e o encerramento normal, nao falha.
		if err := s.srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			_ = err
		}
	}()
	return s, nil
}

// URL devolve o endereco de um caminho servido, ex.: "overlay/index.html".
func (s *AssetServer) URL(caminho string) string {
	return fmt.Sprintf("http://%s/%s", s.ln.Addr().String(), strings.TrimPrefix(caminho, "/"))
}

// Origin devolve a origem servida, para o shim restringir a quem ele responde.
func (s *AssetServer) Origin() string {
	return "http://" + s.ln.Addr().String()
}

// Close derruba o servidor.
func (s *AssetServer) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return s.srv.Shutdown(ctx)
}

// somenteLoopback recusa qualquer requisicao que nao venha da propria maquina.
//
// O listener ja escuta so em 127.0.0.1, entao isto e defesa em profundidade:
// protege contra um encaminhamento de porta mal configurado expondo a
// interface -- que inclui o historico de ditados -- para a rede.
func somenteLoopback(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			http.Error(w, "origem invalida", http.StatusForbidden)
			return
		}
		if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
			http.Error(w, "somente loopback", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// semCache impede o WebView2 de guardar a interface entre execucoes.
//
// Sem isto, atualizar o app deixaria o pop-up desenhando o HTML da versao
// anterior ate o cache expirar -- um bug que so aparece depois de uma
// atualizacao e e dificil de associar a causa.
func semCache(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store, must-revalidate")
		next.ServeHTTP(w, r)
	})
}
