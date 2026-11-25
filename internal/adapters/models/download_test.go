package models_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/adapters/models"
	"github.com/Diniz-J/lunna-speak/internal/domain"
)

// conteudoFalso e o "modelo" usado nos testes: pequeno, mas grande o bastante
// para passar por varias iteracoes do laco de copia quando o servidor manda em
// pedacos.
func conteudoFalso(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i % 251)
	}
	return b
}

func sha256Hex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// servidorDeModelo serve conteudo com suporte a Range, e conta os pedidos.
// rangesRecebidos guarda o cabecalho Range de cada pedido, que e o que varios
// testes precisam afirmar.
type servidorDeModelo struct {
	conteudo []byte
	// suportaRange false faz o servidor ignorar o Range e responder 200 com
	// o arquivo inteiro -- o comportamento de CDN que mais causa estrago.
	suportaRange bool
	// cortarEm > 0 encerra a resposta depois de N bytes, simulando queda.
	cortarEm int
	// statusForcado > 0 responde esse status e nada mais.
	statusForcado int

	mu               sync.Mutex
	rangesRecebidos  []string
	pedidos          atomic.Int64
	cortarSoNaPrimei bool
}

func (s *servidorDeModelo) handler(w http.ResponseWriter, r *http.Request) {
	n := s.pedidos.Add(1)
	rng := r.Header.Get("Range")
	s.mu.Lock()
	s.rangesRecebidos = append(s.rangesRecebidos, rng)
	s.mu.Unlock()

	if s.statusForcado > 0 {
		http.Error(w, "nao", s.statusForcado)
		return
	}

	inicio := 0
	if rng != "" && s.suportaRange {
		// Formato unico que o cliente manda: "bytes=N-".
		txt := strings.TrimSuffix(strings.TrimPrefix(rng, "bytes="), "-")
		v, err := strconv.Atoi(txt)
		if err != nil {
			http.Error(w, "range ilegivel", http.StatusBadRequest)
			return
		}
		if v >= len(s.conteudo) {
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		inicio = v
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", inicio, len(s.conteudo)-1, len(s.conteudo)))
		w.Header().Set("Content-Length", strconv.Itoa(len(s.conteudo)-inicio))
		w.WriteHeader(http.StatusPartialContent)
	} else {
		w.Header().Set("Content-Length", strconv.Itoa(len(s.conteudo)))
		w.WriteHeader(http.StatusOK)
	}

	corpo := s.conteudo[inicio:]
	corta := s.cortarEm > 0 && (!s.cortarSoNaPrimei || n == 1)
	if corta && s.cortarEm < len(corpo) {
		_, _ = w.Write(corpo[:s.cortarEm])
		// Sem Flush + sem escrever o resto: o cliente ve o corpo terminar
		// antes do Content-Length anunciado.
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		return
	}
	_, _ = w.Write(corpo)
}

func (s *servidorDeModelo) ranges() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.rangesRecebidos...)
}

// montar cria um Manager com catalogo falso apontado para o servidor.
func montar(t *testing.T, srv *servidorDeModelo, conteudo []byte) (*models.Manager, string, *httptest.Server) {
	t.Helper()
	srv.conteudo = conteudo
	hs := httptest.NewServer(http.HandlerFunc(srv.handler))
	t.Cleanup(hs.Close)

	dir := t.TempDir()
	m := models.NewManager(dir, true)
	models.SetCatalogForTest(m, []domain.ModelInfo{{
		ID:          domain.ModelSmall,
		DisplayName: "falso",
		URL:         hs.URL + "/ggml-small.bin",
		SHA256:      sha256Hex(conteudo),
		SizeBytes:   int64(len(conteudo)),
	}})
	return m, dir, hs
}

// TestMain encurta o backoff de retentativa: tres testes passam por ele, e
// esperar os 6 s de producao triplicaria o tempo do pacote sem provar nada
// que os 30 ms nao provem. O valor real continua coberto pela constante.
func TestMain(m *testing.M) {
	restaurar := models.ShortenBackoffForTest(30 * time.Millisecond)
	code := m.Run()
	restaurar()
	os.Exit(code)
}

func TestEnsureBaixaVerificaERenomeia(t *testing.T) {
	conteudo := conteudoFalso(300_000)
	srv := &servidorDeModelo{suportaRange: true}
	m, dir, _ := montar(t, srv, conteudo)

	var ultimo domain.DownloadProgress
	var viuVerificacao bool
	path, err := m.Ensure(context.Background(), domain.ModelSmall, func(p domain.DownloadProgress) {
		ultimo = p
		if p.Verifying {
			viuVerificacao = true
		}
	})
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}

	if quer := filepath.Join(dir, "ggml-small.bin"); path != quer {
		t.Errorf("caminho = %q, quer %q", path, quer)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if sha256Hex(b) != sha256Hex(conteudo) {
		t.Error("o conteudo baixado nao confere")
	}

	// O .part nao pode sobrar: ele e o sinal de "download pendente".
	if _, err := os.Stat(path + ".part"); !errors.Is(err, os.ErrNotExist) {
		t.Error(".part deveria ter sido renomeado, nao copiado")
	}
	if ultimo.BytesDone != int64(len(conteudo)) {
		t.Errorf("progresso final = %d, quer %d", ultimo.BytesDone, len(conteudo))
	}
	if !viuVerificacao {
		t.Error("a fase de verificacao deveria ter sido reportada (Verifying)")
	}
}

// A garantia central do esquema: em nenhum momento existe um arquivo com nome
// definitivo e conteudo nao verificado. Se o hash nao bate, o nome final nunca
// aparece.
func TestEnsureNaoDeixaArquivoFinalComHashErrado(t *testing.T) {
	conteudo := conteudoFalso(50_000)
	srv := &servidorDeModelo{suportaRange: true}
	m, dir, hs := montar(t, srv, conteudo)

	// O catalogo passa a esperar outro hash: e o que acontece quando a origem
	// troca o arquivo, ou quando alguem serve um binario diferente.
	models.SetCatalogForTest(m, []domain.ModelInfo{{
		ID:        domain.ModelSmall,
		URL:       hs.URL + "/ggml-small.bin",
		SHA256:    sha256Hex([]byte("outra coisa")),
		SizeBytes: int64(len(conteudo)),
	}})

	_, err := m.Ensure(context.Background(), domain.ModelSmall, nil)
	if !errors.Is(err, domain.ErrChecksumMismatch) {
		t.Fatalf("quer ErrChecksumMismatch, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "ggml-small.bin")); !errors.Is(err, os.ErrNotExist) {
		t.Error("nao deveria existir arquivo com nome final: o hash nao bate")
	}
	// E o .part tambem sai: insistir baixaria o mesmo conteudo errado.
	if _, err := os.Stat(filepath.Join(dir, "ggml-small.bin.part")); !errors.Is(err, os.ErrNotExist) {
		t.Error(".part deveria ter sido descartado apos divergencia de hash")
	}
}

// Queda no meio da transferencia: a segunda tentativa manda Range e retoma,
// em vez de baixar tudo de novo.
func TestEnsureRetomaDepoisDeQueda(t *testing.T) {
	conteudo := conteudoFalso(200_000)
	srv := &servidorDeModelo{suportaRange: true, cortarEm: 80_000, cortarSoNaPrimei: true}
	m, _, _ := montar(t, srv, conteudo)

	path, err := m.Ensure(context.Background(), domain.ModelSmall, nil)
	if err != nil {
		t.Fatalf("Ensure deveria ter retomado: %v", err)
	}
	b, _ := os.ReadFile(path)
	if sha256Hex(b) != sha256Hex(conteudo) {
		t.Fatal("o arquivo retomado nao confere")
	}

	rs := srv.ranges()
	if len(rs) < 2 {
		t.Fatalf("esperava pelo menos 2 pedidos, got %d", len(rs))
	}
	if rs[0] != "" {
		t.Errorf("o primeiro pedido nao deveria ter Range: %q", rs[0])
	}
	if !strings.HasPrefix(rs[1], "bytes=") {
		t.Errorf("a retomada deveria mandar Range, got %q", rs[1])
	}
	// E tem de retomar de onde parou, nao do zero.
	if rs[1] == "bytes=0-" {
		t.Error("retomou do zero: o .part nao foi aproveitado")
	}
}

// O caso que mais estraga na pratica: o servidor (ou um CDN no meio) ignora o
// Range e responde 200 com o arquivo inteiro. Sem truncar o .part, o resultado
// seria "pedaco antigo + arquivo completo".
func TestEnsureDescartaParcialQuandoServidorIgnoraRange(t *testing.T) {
	conteudo := conteudoFalso(120_000)
	srv := &servidorDeModelo{suportaRange: false, cortarEm: 40_000, cortarSoNaPrimei: true}
	m, _, _ := montar(t, srv, conteudo)

	path, err := m.Ensure(context.Background(), domain.ModelSmall, nil)
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) != len(conteudo) {
		t.Fatalf("tamanho = %d, quer %d: o pedaco antigo nao foi descartado", len(b), len(conteudo))
	}
	if sha256Hex(b) != sha256Hex(conteudo) {
		t.Error("conteudo divergente apos 200 em resposta a Range")
	}
}

// 416: o .part esta do tamanho do remoto (ou maior). Descarta e recomeca.
func TestEnsureRecomecaQuandoRangeEhRecusado(t *testing.T) {
	conteudo := conteudoFalso(60_000)
	srv := &servidorDeModelo{suportaRange: true}
	m, dir, _ := montar(t, srv, conteudo)

	// Planta um .part maior que o arquivo remoto.
	part := filepath.Join(dir, "ggml-small.bin.part")
	if err := os.WriteFile(part, conteudoFalso(90_000), 0o644); err != nil {
		t.Fatal(err)
	}

	path, err := m.Ensure(context.Background(), domain.ModelSmall, nil)
	if err != nil {
		t.Fatalf("Ensure deveria recomecar limpo: %v", err)
	}
	b, _ := os.ReadFile(path)
	if sha256Hex(b) != sha256Hex(conteudo) {
		t.Error("o arquivo nao confere depois do 416")
	}
}

// 404 nao melhora com nova tentativa: falha na primeira, sem gastar o backoff.
func TestEnsureNaoInsisteEm404(t *testing.T) {
	srv := &servidorDeModelo{suportaRange: true, statusForcado: http.StatusNotFound}
	m, _, _ := montar(t, srv, conteudoFalso(1000))

	inicio := time.Now()
	_, err := m.Ensure(context.Background(), domain.ModelSmall, nil)
	levou := time.Since(inicio)

	if err == nil {
		t.Fatal("esperava erro")
	}
	if hint := domain.Hint(err); !strings.Contains(hint, "404") {
		t.Errorf("o erro deveria citar o status: %q", hint)
	}
	if n := srv.pedidos.Load(); n != 1 {
		t.Errorf("fez %d pedidos: 404 e definitivo, deveria tentar uma vez", n)
	}
	if levou > 2*time.Second {
		t.Errorf("levou %v: nao deveria esperar backoff para erro definitivo", levou)
	}
}

func TestEnsureCancelamentoNaoDeixaArquivoFinal(t *testing.T) {
	conteudo := conteudoFalso(400_000)
	liberado := make(chan struct{})
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(len(conteudo)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(conteudo[:1000])
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		<-liberado
	}))
	defer hs.Close()
	defer close(liberado)

	dir := t.TempDir()
	m := models.NewManager(dir, true)
	models.SetCatalogForTest(m, []domain.ModelInfo{{
		ID: domain.ModelSmall, URL: hs.URL, SHA256: sha256Hex(conteudo), SizeBytes: int64(len(conteudo)),
	}})

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(100 * time.Millisecond)
		cancel()
	}()

	_, err := m.Ensure(ctx, domain.ModelSmall, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("quer context.Canceled, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "ggml-small.bin")); !errors.Is(err, os.ErrNotExist) {
		t.Error("cancelar nao deveria deixar arquivo com nome final")
	}
}

// Arquivo final ja presente e correto: nao baixa nada de novo.
func TestEnsureNaoBaixaSeJaEstaCorreto(t *testing.T) {
	conteudo := conteudoFalso(20_000)
	srv := &servidorDeModelo{suportaRange: true}
	m, dir, _ := montar(t, srv, conteudo)

	if err := os.WriteFile(filepath.Join(dir, "ggml-small.bin"), conteudo, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Ensure(context.Background(), domain.ModelSmall, nil); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if n := srv.pedidos.Load(); n != 0 {
		t.Errorf("fez %d pedidos: o arquivo ja estava correto", n)
	}
}

// Arquivo final presente mas corrompido: apaga e baixa de novo.
func TestEnsureSubstituiArquivoCorrompido(t *testing.T) {
	conteudo := conteudoFalso(30_000)
	srv := &servidorDeModelo{suportaRange: true}
	m, dir, _ := montar(t, srv, conteudo)

	final := filepath.Join(dir, "ggml-small.bin")
	if err := os.WriteFile(final, []byte("lixo com o nome certo"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Ensure(context.Background(), domain.ModelSmall, nil); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	b, _ := os.ReadFile(final)
	if sha256Hex(b) != sha256Hex(conteudo) {
		t.Error("o arquivo corrompido nao foi substituido")
	}
	if n := srv.pedidos.Load(); n == 0 {
		t.Error("deveria ter baixado de novo")
	}
}

// Dois Ensure simultaneos para o mesmo modelo: o segundo recusa em vez de
// escrever no mesmo .part.
func TestEnsureRecusaDownloadConcorrente(t *testing.T) {
	conteudo := conteudoFalso(200_000)
	entrou := make(chan struct{}, 1)
	liberado := make(chan struct{})
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case entrou <- struct{}{}:
		default:
		}
		<-liberado
		_, _ = w.Write(conteudo)
	}))
	defer hs.Close()

	dir := t.TempDir()
	m := models.NewManager(dir, true)
	models.SetCatalogForTest(m, []domain.ModelInfo{{
		ID: domain.ModelSmall, URL: hs.URL, SHA256: sha256Hex(conteudo), SizeBytes: int64(len(conteudo)),
	}})

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		if _, err := m.Ensure(context.Background(), domain.ModelSmall, nil); err != nil {
			t.Errorf("o primeiro Ensure deveria ter sucesso: %v", err)
		}
	}()

	<-entrou
	if _, err := m.Ensure(context.Background(), domain.ModelSmall, nil); !errors.Is(err, domain.ErrEngineBusy) {
		t.Errorf("o segundo deveria recusar com ErrEngineBusy, got %v", err)
	}

	close(liberado)
	wg.Wait()
}

// States tem de enxergar o modelo baixando enquanto o download corre: e o que
// alimenta a tela de configuracoes.
func TestStatesMostraDownloadEmAndamento(t *testing.T) {
	conteudo := conteudoFalso(100_000)
	entrou := make(chan struct{}, 1)
	liberado := make(chan struct{})
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case entrou <- struct{}{}:
		default:
		}
		<-liberado
		_, _ = w.Write(conteudo)
	}))
	defer hs.Close()

	m := models.NewManager(t.TempDir(), true)
	models.SetCatalogForTest(m, []domain.ModelInfo{{
		ID: domain.ModelSmall, URL: hs.URL, SHA256: sha256Hex(conteudo), SizeBytes: int64(len(conteudo)),
	}})

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _ = m.Ensure(context.Background(), domain.ModelSmall, nil)
	}()

	<-entrou
	sts, err := m.States(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(sts) != 1 || sts[0].Status != domain.ModelStatusDownloading {
		t.Errorf("status = %v, quer downloading", sts)
	}

	close(liberado)
	wg.Wait()
}
