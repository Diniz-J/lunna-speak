package whisper

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
)

// Os testes abaixo usam httptest em vez de um fake de http.RoundTripper: o que
// se quer verificar inclui a serializacao do multipart, e um RoundTripper
// falso devolveria o corpo que eu mesmo montei sem nunca prova-lo parseavel
// do outro lado.

func segmentoDeTeste() domain.Segment {
	return domain.Segment{
		Samples: []float32{0, 0.5, -0.5, 1, -1, 0.25},
		Format:  domain.CanonicalFormat(),
	}
}

func pedidoDeTeste() ports.TranscribeRequest {
	return ports.TranscribeRequest{
		Segment:       segmentoDeTeste(),
		Language:      "pt",
		InitialPrompt: "Kubernetes, goroutine, PostgreSQL.",
		Temperature:   0,
	}
}

// clienteContra devolve um Client apontado para um servidor de teste.
func clienteContra(t *testing.T, h http.HandlerFunc) (*Client, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return NewClient(Options{Endpoint: srv.URL, ModelID: "ggml-small", Timeout: 5 * time.Second}), srv
}

func TestTranscribeEnviaOMultipartEsperado(t *testing.T) {
	type recebido struct {
		wavBytes       int
		wavNome        string
		language       string
		prompt         string
		responseFormat string
		temperature    string
		audioCtx       string
		threads        string
	}
	var got recebido

	c, _ := clienteContra(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("metodo = %s, quer POST", r.Method)
		}
		if r.URL.Path != "/inference" {
			t.Errorf("caminho = %s, quer /inference", r.URL.Path)
		}
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			t.Fatalf("o corpo nao e um multipart valido: %v", err)
		}
		f, fh, err := r.FormFile("file")
		if err != nil {
			t.Fatalf("campo file ausente: %v", err)
		}
		defer f.Close()
		b, _ := io.ReadAll(f)
		got.wavBytes = len(b)
		got.wavNome = fh.Filename
		got.language = r.FormValue("language")
		got.prompt = r.FormValue("prompt")
		got.responseFormat = r.FormValue("response_format")
		got.temperature = r.FormValue("temperature")
		got.audioCtx = r.FormValue("audio_ctx")
		got.threads = r.FormValue("threads")

		// Um RIFF de verdade, nao qualquer coisa: o motor real recusaria.
		if len(b) < 12 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
			t.Error("o arquivo enviado nao e um WAV RIFF")
		}

		_, _ = w.Write([]byte(`{"text":"testando um dois tres","language":"pt",
			"segments":[{"start":0.0,"end":1.5,"text":"testando um dois tres","no_speech_prob":0.01}]}`))
	})

	req := pedidoDeTeste()
	res, err := c.Transcribe(context.Background(), req)
	if err != nil {
		t.Fatalf("Transcribe: %v", err)
	}

	if res.Transcript.Text != "testando um dois tres" {
		t.Errorf("texto = %q", res.Transcript.Text)
	}
	if res.ModelID != "ggml-small" {
		t.Errorf("ModelID = %q, quer ggml-small", res.ModelID)
	}
	if len(res.Transcript.Phrases) != 1 {
		t.Fatalf("esperava 1 frase, got %d", len(res.Transcript.Phrases))
	}
	if res.Transcript.Phrases[0].End != 1500*time.Millisecond {
		t.Errorf("fim da frase = %v, quer 1.5s", res.Transcript.Phrases[0].End)
	}

	// 6 amostras * 2 bytes + 44 de cabecalho.
	if quer := 44 + 6*2; got.wavBytes != quer {
		t.Errorf("WAV com %d bytes, quer %d", got.wavBytes, quer)
	}
	if got.wavNome != "audio.wav" {
		t.Errorf("nome do arquivo = %q", got.wavNome)
	}
	if got.language != "pt" {
		t.Errorf("language = %q, quer pt", got.language)
	}
	if got.prompt != req.InitialPrompt {
		t.Errorf("prompt = %q, quer %q", got.prompt, req.InitialPrompt)
	}
	// verbose_json e o que traz segmentos e no_speech_prob; sem ele o filtro
	// de alucinacao nao tem com que trabalhar.
	if got.responseFormat != "verbose_json" {
		t.Errorf("response_format = %q, quer verbose_json", got.responseFormat)
	}
	if got.temperature != "0.00" {
		t.Errorf("temperature = %q, quer 0.00", got.temperature)
	}
	// O ENCODER VAI DO TAMANHO DO AUDIO. segmentoDeTeste tem 6 amostras, menos
	// de uma posicao: 6/320 = 0, e sobra so a margem de 64. Os tamanhos de
	// verdade estao nos testes de audioContext, com tabela.
	if got.audioCtx != "64" {
		t.Errorf("audio_ctx = %q, quer 64 (0 posicoes de audio + 64 de margem)", got.audioCtx)
	}
	// E NAO VAI CAMPO `threads` NENHUM.
	//
	// A versao anterior mandava, e este teste afirmava que mandava -- passando,
	// porque o servidor de teste le qualquer campo que chegue. O whisper-server
	// de verdade nao conhece `threads` no formulario (a lista que ele aceita
	// esta em examples/server/server.cpp) e descartava em silencio. Era um
	// teste verde sobre um contrato que o outro lado nao honra.
	//
	// Threads e do PROCESSO: entra por --threads na linha de comando, no
	// supervisor. Ver ADR-014.
	if got.threads != "" {
		t.Errorf("nao deveria mandar campo threads (o servidor ignora), mandou %q", got.threads)
	}
}

func TestTranscribeMedeOTempoDeInferencia(t *testing.T) {
	c, _ := clienteContra(t, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(60 * time.Millisecond)
		_, _ = w.Write([]byte(`{"text":"ok"}`))
	})

	res, err := c.Transcribe(context.Background(), pedidoDeTeste())
	if err != nil {
		t.Fatal(err)
	}
	if res.ProcessingTime < 50 {
		t.Errorf("ProcessingTime = %d ms, esperava >= 50", res.ProcessingTime)
	}
	if res.ProcessingTime > 5000 {
		t.Errorf("ProcessingTime = %d ms: suspeito de nao ser o round-trip", res.ProcessingTime)
	}
}

func TestTranscribeSemEndpointNaoTentaFalarComNinguem(t *testing.T) {
	c := NewClient(Options{ModelID: "ggml-small"})
	_, err := c.Transcribe(context.Background(), pedidoDeTeste())
	if !errors.Is(err, domain.ErrEngineUnavailable) {
		t.Fatalf("quer ErrEngineUnavailable, got %v", err)
	}
	if hint := domain.Hint(err); !strings.Contains(hint, "nao esta de pe") {
		t.Errorf("a mensagem deveria dizer que o motor nao subiu: %q", hint)
	}
}

func TestTranscribeSegmentoVazio(t *testing.T) {
	c, _ := clienteContra(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("nao deveria ter chamado o motor com segmento vazio")
	})
	_, err := c.Transcribe(context.Background(), ports.TranscribeRequest{})
	if !errors.Is(err, domain.ErrAudioTooShort) {
		t.Fatalf("quer ErrAudioTooShort, got %v", err)
	}
}

// 503 e "ainda carregando o modelo": transitorio, e a UI nao deve declarar o
// motor quebrado por causa dele.
func TestTranscribe503EhMotorCarregando(t *testing.T) {
	c, _ := clienteContra(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "loading model", http.StatusServiceUnavailable)
	})
	_, err := c.Transcribe(context.Background(), pedidoDeTeste())
	if !errors.Is(err, domain.ErrEngineUnavailable) {
		t.Fatalf("quer ErrEngineUnavailable, got %v", err)
	}
	hint := domain.Hint(err)
	if !strings.Contains(hint, "carregando o modelo") {
		t.Errorf("hint = %q", hint)
	}
	if !strings.Contains(hint, "loading model") {
		t.Errorf("a resposta do motor deveria aparecer no hint: %q", hint)
	}
}

// 4xx e quase sempre um campo do formulario que esta release do binario nao
// conhece (RISCOS.md, R-11). A mensagem do motor e a unica pista, e ela tem
// de chegar ao diagnostico.
func TestTranscribe4xxTrazAMensagemDoMotor(t *testing.T) {
	c, _ := clienteContra(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unknown field: no_timestamps", http.StatusBadRequest)
	})
	_, err := c.Transcribe(context.Background(), pedidoDeTeste())
	if !errors.Is(err, domain.ErrEngineUnavailable) {
		t.Fatalf("quer ErrEngineUnavailable, got %v", err)
	}
	if hint := domain.Hint(err); !strings.Contains(hint, "unknown field: no_timestamps") {
		t.Errorf("a recusa do motor deveria aparecer no hint: %q", hint)
	}
}

func TestTranscribe429EhOcupado(t *testing.T) {
	c, _ := clienteContra(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "busy", http.StatusTooManyRequests)
	})
	_, err := c.Transcribe(context.Background(), pedidoDeTeste())
	if !errors.Is(err, domain.ErrEngineBusy) {
		t.Fatalf("quer ErrEngineBusy, got %v", err)
	}
}

func TestTranscribeRespostaIlegivel(t *testing.T) {
	c, _ := clienteContra(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`isto nao e json`))
	})
	_, err := c.Transcribe(context.Background(), pedidoDeTeste())
	if err == nil {
		t.Fatal("esperava erro")
	}
	if hint := domain.Hint(err); !strings.Contains(hint, "ilegivel") {
		t.Errorf("hint = %q", hint)
	}
}

// Cancelar o ditado nao e falha do motor: a UI distingue os dois.
func TestTranscribeCancelamentoNaoEhFalhaDoMotor(t *testing.T) {
	liberado := make(chan struct{})
	c, _ := clienteContra(t, func(w http.ResponseWriter, r *http.Request) {
		<-liberado
	})
	t.Cleanup(func() { close(liberado) })

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()

	_, err := c.Transcribe(ctx, pedidoDeTeste())
	if !errors.Is(err, domain.ErrCanceled) {
		t.Fatalf("quer ErrCanceled, got %v", err)
	}
	if errors.Is(err, domain.ErrEngineUnavailable) {
		t.Error("cancelamento nao deveria virar motor indisponivel")
	}
}

func TestTranscribeTimeoutEhMotorIndisponivel(t *testing.T) {
	liberado := make(chan struct{})
	c, _ := clienteContra(t, func(w http.ResponseWriter, r *http.Request) {
		<-liberado
	})
	t.Cleanup(func() { close(liberado) })

	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()

	_, err := c.Transcribe(ctx, pedidoDeTeste())
	if !errors.Is(err, domain.ErrEngineUnavailable) {
		t.Fatalf("quer ErrEngineUnavailable, got %v", err)
	}
	if errors.Is(err, domain.ErrCanceled) {
		t.Error("timeout nao deveria virar cancelamento do usuario")
	}
	if hint := domain.Hint(err); !strings.Contains(hint, "tempo limite") {
		t.Errorf("hint = %q", hint)
	}
}

// O segundo pedido concorrente falha na hora em vez de enfileirar: o motor
// processa serialmente, e uma fila aqui so esconderia latencia de quem fala.
func TestTranscribeRecusaChamadaConcorrente(t *testing.T) {
	entrou := make(chan struct{})
	liberado := make(chan struct{})
	c, _ := clienteContra(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case entrou <- struct{}{}:
		default:
		}
		<-liberado
		_, _ = w.Write([]byte(`{"text":"primeiro"}`))
	})

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		if _, err := c.Transcribe(context.Background(), pedidoDeTeste()); err != nil {
			t.Errorf("a primeira chamada deveria ter sucesso: %v", err)
		}
	}()

	<-entrou // a primeira esta dentro do servidor
	_, err := c.Transcribe(context.Background(), pedidoDeTeste())
	if !errors.Is(err, domain.ErrEngineBusy) {
		t.Errorf("a segunda chamada deveria dar ErrEngineBusy, got %v", err)
	}

	close(liberado)
	wg.Wait()

	// E depois de terminar, o cliente volta a aceitar.
	if _, err := c.Transcribe(context.Background(), pedidoDeTeste()); err != nil {
		t.Errorf("deveria aceitar depois da primeira terminar: %v", err)
	}
}

func TestHealthOKeFalha(t *testing.T) {
	var status int
	c, _ := clienteContra(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			t.Errorf("caminho = %s, quer /health", r.URL.Path)
		}
		w.WriteHeader(status)
	})

	status = http.StatusOK
	if err := c.Health(context.Background()); err != nil {
		t.Errorf("Health deveria passar: %v", err)
	}

	status = http.StatusServiceUnavailable
	if err := c.Health(context.Background()); !errors.Is(err, domain.ErrEngineUnavailable) {
		t.Errorf("quer ErrEngineUnavailable, got %v", err)
	}

	vazio := NewClient(Options{})
	if err := vazio.Health(context.Background()); !errors.Is(err, domain.ErrEngineUnavailable) {
		t.Errorf("sem endpoint quer ErrEngineUnavailable, got %v", err)
	}
}

// SetEndpoint existe porque o supervisor escolhe a porta a cada (re)inicio.
func TestSetEndpointRedirecionaOProximoPedido(t *testing.T) {
	c, _ := clienteContra(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"text":"primeiro servidor"}`))
	})

	// Comeca apontado para um endereco que nao responde.
	c.SetEndpoint("http://127.0.0.1:1")
	if _, err := c.Transcribe(context.Background(), pedidoDeTeste()); !errors.Is(err, domain.ErrEngineUnavailable) {
		t.Fatalf("quer ErrEngineUnavailable, got %v", err)
	}

	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"text":"novo servidor"}`))
	}))
	defer srv2.Close()

	c.SetEndpoint(srv2.URL + "/") // a barra final deve ser tolerada
	c.SetModelID("ggml-large-v3-turbo")
	res, err := c.Transcribe(context.Background(), pedidoDeTeste())
	if err != nil {
		t.Fatalf("depois do SetEndpoint deveria funcionar: %v", err)
	}
	if res.Transcript.Text != "novo servidor" {
		t.Errorf("texto = %q", res.Transcript.Text)
	}
	if res.ModelID != "ggml-large-v3-turbo" {
		t.Errorf("ModelID = %q", res.ModelID)
	}
}
