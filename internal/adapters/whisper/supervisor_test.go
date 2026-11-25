package whisper

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
)

// O supervisor so faz sentido testado contra um processo filho de verdade:
// sem processo nao ha saida para capturar, nem morte para o watchdog notar.
// Em vez de depender do whisper-server (que nao existe no CI), o PROPRIO
// binario de teste faz o papel dele quando ve a variavel de ambiente abaixo.
// Isso roda igual em Linux e em Windows.
const (
	fakeModeEnv = "LUNNA_FAKE_WHISPER_MODE"
	fakeArgvEnv = "LUNNA_FAKE_WHISPER_ARGV"

	// A linha que o falso escreve em stderr quando simula modelo quebrado;
	// os testes conferem que ela chega ao erro de boot.
	fakeLoadError = "error: failed to load model: modelo corrompido"
)

func TestMain(m *testing.M) {
	if mode := os.Getenv(fakeModeEnv); mode != "" {
		fakeWhisperServer(mode)
		return
	}
	os.Exit(m.Run())
}

// fakeWhisperServer e o processo filho. Cada modo reproduz uma falha real do
// whisper-server.
func fakeWhisperServer(mode string) {
	recordArgv()
	port := argValue("--port")

	switch mode {
	case "instantfail":
		// Binario que nem sobe: modelo ausente, DLL faltando.
		fmt.Fprintln(os.Stderr, fakeLoadError)
		os.Exit(3)

	case "unhealthy":
		// Sobe, abre a porta, mas nunca fica pronto.
		fmt.Fprintln(os.Stderr, fakeLoadError)
		serve(port, http.StatusServiceUnavailable)

	case "diesoon":
		// Fica pronto e morre depois: o caso que o watchdog existe para cobrir.
		go func() {
			time.Sleep(250 * time.Millisecond)
			os.Exit(7)
		}()
		serve(port, http.StatusOK)

	default: // "ok"
		serve(port, http.StatusOK)
	}
}

func serve(port string, healthCode int) {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(healthCode)
	})
	// A porta foi reservada e liberada pelo supervisor; em maquina carregada o
	// bind pode perder a corrida, entao tenta por um tempo curto.
	var lastErr error
	for i := 0; i < 40; i++ {
		srv := &http.Server{Addr: "127.0.0.1:" + port, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
		if lastErr = srv.ListenAndServe(); lastErr == nil {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	fmt.Fprintf(os.Stderr, "falso whisper-server nao conseguiu escutar em %s: %v\n", port, lastErr)
	os.Exit(4)
}

// recordArgv anexa o argv desta execucao a um arquivo, para os testes
// conferirem qual --model o supervisor passou em cada (re)inicio.
func recordArgv() {
	path := os.Getenv(fakeArgvEnv)
	if path == "" {
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintln(f, strings.Join(os.Args[1:], " "))
}

func argValue(name string) string {
	for i, a := range os.Args {
		if a == name && i+1 < len(os.Args) {
			return os.Args[i+1]
		}
	}
	return ""
}

// --- apoio aos testes ---------------------------------------------------

type harness struct {
	sup       *Supervisor
	endpoints chan string
	argvFile  string
}

func newHarness(t *testing.T, mode string, tune func(*SupervisorOptions)) *harness {
	t.Helper()

	h := &harness{
		endpoints: make(chan string, 16),
		argvFile:  t.TempDir() + string(os.PathSeparator) + "argv.txt",
	}

	opts := SupervisorOptions{
		BinaryPath:     os.Args[0], // o proprio binario de teste
		ModelPath:      "/modelos/ggml-small.bin",
		ModelID:        domain.ModelSmall,
		Host:           "127.0.0.1",
		StartupTimeout: 4 * time.Second,
		MaxRestarts:    0,
		Env: []string{
			fakeModeEnv + "=" + mode,
			fakeArgvEnv + "=" + h.argvFile,
		},
		Health: func(ctx context.Context, endpoint string) error {
			return NewClient(Options{Endpoint: endpoint, Timeout: time.Second}).Health(ctx)
		},
		OnReady: func(st ports.EngineStatus) {
			select {
			case h.endpoints <- st.Endpoint:
			default:
			}
		},
	}
	if tune != nil {
		tune(&opts)
	}

	h.sup = NewSupervisor(opts)
	t.Cleanup(func() {
		_ = h.sup.Stop(context.Background())
	})
	return h
}

// waitFor espera uma condicao sobre o Status por ate d, para os testes nao
// dependerem de sleeps fixos.
func waitFor(t *testing.T, d time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("tempo esgotado esperando: %s", what)
}

func (h *harness) argvLines(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile(h.argvFile)
	if err != nil {
		t.Fatalf("argv nao registrado: %v", err)
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

// --- testes -------------------------------------------------------------

func TestSupervisorSobeEFicaSaudavel(t *testing.T) {
	h := newHarness(t, "ok", nil)

	if err := h.sup.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}

	st := h.sup.Status()
	if !st.Running {
		t.Error("Running deveria ser true")
	}
	if st.PID == 0 {
		t.Error("PID nao foi preenchido")
	}
	if !strings.HasPrefix(st.Endpoint, "http://127.0.0.1:") {
		t.Errorf("Endpoint = %q", st.Endpoint)
	}
	if st.ModelID != string(domain.ModelSmall) {
		t.Errorf("ModelID = %q", st.ModelID)
	}
	if st.LastError != "" {
		t.Errorf("LastError = %q", st.LastError)
	}

	// O endpoint foi anunciado: sem isso o cliente HTTP falaria com a porta
	// errada depois de um reinicio.
	select {
	case ep := <-h.endpoints:
		if ep != st.Endpoint {
			t.Errorf("OnReady recebeu %q, Status diz %q", ep, st.Endpoint)
		}
	case <-time.After(time.Second):
		t.Error("OnReady nao foi chamado")
	}

	// E o motor responde de verdade.
	cli := NewClient(Options{Endpoint: st.Endpoint, Timeout: time.Second})
	if err := cli.Health(context.Background()); err != nil {
		t.Errorf("o motor nao respondeu ao /health: %v", err)
	}
}

func TestSupervisorStartEhIdempotente(t *testing.T) {
	h := newHarness(t, "ok", nil)
	ctx := context.Background()

	if err := h.sup.Start(ctx); err != nil {
		t.Fatal(err)
	}
	first := h.sup.Status().PID

	if err := h.sup.Start(ctx); err != nil {
		t.Fatalf("segundo Start deveria ser no-op: %v", err)
	}
	if got := h.sup.Status().PID; got != first {
		t.Fatalf("o segundo Start subiu outro processo: %d -> %d", first, got)
	}
	if lines := h.argvLines(t); len(lines) != 1 {
		t.Fatalf("o binario foi executado %d vezes, quer 1", len(lines))
	}
}

func TestFalhaDeBootTrazASaidaDoProcesso(t *testing.T) {
	h := newHarness(t, "unhealthy", func(o *SupervisorOptions) {
		o.StartupTimeout = 700 * time.Millisecond
	})

	err := h.sup.Start(context.Background())
	if err == nil {
		t.Fatal("Start deveria falhar: o motor nunca fica pronto")
	}
	if !errors.Is(err, domain.ErrEngineUnavailable) {
		t.Errorf("quer ErrEngineUnavailable, got %v", err)
	}
	// O ponto do tailBuffer: sem ele o usuario veria apenas "nao respondeu".
	if hint := domain.Hint(err); !strings.Contains(hint, "modelo corrompido") {
		t.Errorf("o erro nao trouxe a saida do processo: %q", hint)
	}

	st := h.sup.Status()
	if st.Running {
		t.Error("Running deveria ser false")
	}
	if st.PID != 0 {
		t.Errorf("o processo deveria ter sido derrubado, PID = %d", st.PID)
	}
	if st.LastError == "" {
		t.Error("LastError deveria explicar a falha")
	}
}

// Um binario que nem sobe nao deve custar o timeout inteiro de boot: a espera
// de saude tambem vigia a morte do processo.
func TestBootFalhaRapidoQuandoOProcessoMorreNaHora(t *testing.T) {
	h := newHarness(t, "instantfail", func(o *SupervisorOptions) {
		o.StartupTimeout = 15 * time.Second
	})

	inicio := time.Now()
	err := h.sup.Start(context.Background())
	levou := time.Since(inicio)

	if err == nil {
		t.Fatal("Start deveria falhar")
	}
	if !errors.Is(err, domain.ErrEngineUnavailable) {
		t.Errorf("quer ErrEngineUnavailable, got %v", err)
	}
	if levou > 5*time.Second {
		t.Errorf("esperou %v: deveria desistir ao ver o processo morrer, nao no timeout de 15s", levou)
	}
	if hint := domain.Hint(err); !strings.Contains(hint, "terminou antes de ficar pronto") {
		t.Errorf("o erro deveria dizer que o processo morreu: %q", hint)
	}
	if hint := domain.Hint(err); !strings.Contains(hint, "modelo corrompido") {
		t.Errorf("o erro deveria trazer a saida do processo: %q", hint)
	}
}

func TestStopEhIdempotenteEDerrubaOMotor(t *testing.T) {
	h := newHarness(t, "ok", nil)
	ctx := context.Background()

	if err := h.sup.Start(ctx); err != nil {
		t.Fatal(err)
	}
	endpoint := h.sup.Status().Endpoint

	if err := h.sup.Stop(ctx); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if err := h.sup.Stop(ctx); err != nil {
		t.Fatalf("segundo Stop deveria ser no-op: %v", err)
	}

	st := h.sup.Status()
	if st.Running || st.PID != 0 {
		t.Errorf("estado apos Stop: %+v", st)
	}

	// Prova portavel de que o processo morreu: a porta deixou de responder.
	cli := NewClient(Options{Endpoint: endpoint, Timeout: 500 * time.Millisecond})
	waitFor(t, 3*time.Second, "o endpoint parar de responder", func() bool {
		return cli.Health(context.Background()) != nil
	})
}

func TestWatchdogReiniciaQuandoOProcessoMorre(t *testing.T) {
	h := newHarness(t, "diesoon", func(o *SupervisorOptions) {
		o.MaxRestarts = 3
	})

	if err := h.sup.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	firstEndpoint := h.sup.Status().Endpoint

	waitFor(t, 10*time.Second, "o watchdog reiniciar o motor", func() bool {
		st := h.sup.Status()
		return st.Restarts >= 1 && st.Running
	})

	st := h.sup.Status()
	if st.PID == 0 {
		t.Error("PID deveria ser do processo novo")
	}
	// Porta nova a cada reinicio: e por isso que OnReady existe.
	if st.Endpoint == firstEndpoint {
		t.Errorf("o endpoint deveria ter mudado no reinicio (%q)", st.Endpoint)
	}
	if n := len(h.argvLines(t)); n < 2 {
		t.Errorf("o binario foi executado %d vez(es), esperava >= 2", n)
	}
}

func TestWatchdogDesisteNoLimiteDeReinicios(t *testing.T) {
	h := newHarness(t, "diesoon", func(o *SupervisorOptions) {
		o.MaxRestarts = 1
	})

	if err := h.sup.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}

	waitFor(t, 10*time.Second, "o watchdog desistir", func() bool {
		st := h.sup.Status()
		return st.Restarts == 1 && !st.Running
	})

	// Desistir significa parar de verdade: insistir para sempre esconderia um
	// modelo quebrado atras de um processo que reaparece.
	before := h.sup.Status().Restarts
	time.Sleep(2 * time.Second)
	after := h.sup.Status()
	if after.Restarts != before {
		t.Errorf("continuou reiniciando: %d -> %d", before, after.Restarts)
	}
	if after.Running {
		t.Error("Running deveria ser false depois de desistir")
	}
	if !strings.Contains(after.LastError, "desisti") {
		t.Errorf("LastError deveria dizer que desistiu: %q", after.LastError)
	}
}

func TestSwitchModelUsaONovoCaminhoDoModelo(t *testing.T) {
	// filepath.Clean, e nao a string crua: o supervisor normaliza o caminho
	// para o separador do SO, entao no Windows o argv traz \modelos\... Comparar
	// com a string POSIX passaria em Linux e falharia no CI do Windows.
	novo := filepath.Clean("/modelos/ggml-large-v3-turbo.bin")
	h := newHarness(t, "ok", func(o *SupervisorOptions) {
		o.ResolveModelPath = func(id domain.ModelID) string {
			return "/modelos/" + string(id) + ".bin"
		}
	})
	ctx := context.Background()

	if err := h.sup.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := h.sup.SwitchModel(ctx, domain.ModelLargeV3Turbo); err != nil {
		t.Fatalf("SwitchModel: %v", err)
	}

	st := h.sup.Status()
	if st.ModelID != string(domain.ModelLargeV3Turbo) {
		t.Errorf("ModelID = %q", st.ModelID)
	}
	if !st.Running {
		t.Error("o motor deveria estar de pe depois da troca")
	}

	// A regressao que isto cobre: antes, SwitchModel trocava o ModelID e
	// reiniciava com o --model do modelo ANTERIOR.
	lines := h.argvLines(t)
	if len(lines) < 2 {
		t.Fatalf("esperava duas execucoes, got %d", len(lines))
	}
	last := lines[len(lines)-1]
	if !strings.Contains(last, novo) {
		t.Errorf("o reinicio nao usou o modelo novo.\nargv: %s", last)
	}
	if strings.Contains(last, "ggml-small") {
		t.Errorf("o reinicio ainda carrega o modelo antigo.\nargv: %s", last)
	}
}

func TestStartRecusaConfiguracaoIncompleta(t *testing.T) {
	ctx := context.Background()
	base := func() SupervisorOptions {
		return SupervisorOptions{
			BinaryPath: os.Args[0],
			ModelPath:  "/m.bin",
			Health:     func(context.Context, string) error { return nil },
		}
	}

	casos := []struct {
		nome string
		tune func(*SupervisorOptions)
		quer error
	}{
		{"sem binario", func(o *SupervisorOptions) { o.BinaryPath = "" }, domain.ErrEngineUnavailable},
		{"sem modelo", func(o *SupervisorOptions) { o.ModelPath = "" }, domain.ErrModelMissing},
		{"sem health", func(o *SupervisorOptions) { o.Health = nil }, domain.ErrEngineUnavailable},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			o := base()
			c.tune(&o)
			err := NewSupervisor(o).Start(ctx)
			if !errors.Is(err, c.quer) {
				t.Fatalf("quer %v, got %v", c.quer, err)
			}
		})
	}
}

func TestBuildArgs(t *testing.T) {
	s := NewSupervisor(SupervisorOptions{
		ModelPath: "/modelos/ggml-small.bin",
		Host:      "127.0.0.1",
		Language:  "pt",
		Threads:   4,
		BeamSize:  5,
		GPU:       "off",
		ExtraArgs: []string{"--flash-attn"},
	})
	got := strings.Join(s.buildArgs(8178), " ")

	for _, quer := range []string{
		// Mesma razao do teste de SwitchModel: o separador e o do SO.
		"--model " + filepath.Clean("/modelos/ggml-small.bin"),
		"--host 127.0.0.1",
		"--port 8178",
		"--language pt",
		"--threads 4",
		"--beam-size 5",
		"--no-gpu",
		"--flash-attn",
	} {
		if !strings.Contains(got, quer) {
			t.Errorf("falta %q em: %s", quer, got)
		}
	}

	// Com GPU automatica nao ha flag: a aceleracao vem do pacote baixado.
	s2 := NewSupervisor(SupervisorOptions{ModelPath: "/m.bin", Host: "127.0.0.1", GPU: "auto"})
	if a := strings.Join(s2.buildArgs(1), " "); strings.Contains(a, "--no-gpu") {
		t.Errorf("gpu=auto nao deveria passar --no-gpu: %s", a)
	}
}

func TestFreePortDevolvePortaUsavel(t *testing.T) {
	p, err := freePort("127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if p <= 0 || p > 65535 {
		t.Fatalf("porta invalida: %d", p)
	}
}
