package whisper

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
)

// Client implementa ports.Transcriber contra um whisper-server em loopback.
//
// Uma unica transcricao por vez: o whisper-server processa serialmente e
// enfileirar no cliente so esconderia latencia do usuario. Um segundo pedido
// concorrente recebe ErrEngineBusy imediatamente.
type Client struct {
	endpoint string
	http     *http.Client
	modelID  string

	inFlight bool
	mu       sync.Mutex
}

var _ ports.Transcriber = (*Client)(nil)

// Options parametriza o cliente.
type Options struct {
	// Endpoint e a base do servidor, ex.: "http://127.0.0.1:8178".
	Endpoint string
	// ModelID aparece no resultado e no historico.
	ModelID string
	// Timeout e o teto de uma requisicao; 0 usa 120 s.
	Timeout time.Duration
}

// NewClient cria o cliente.
func NewClient(opts Options) *Client {
	if opts.Timeout <= 0 {
		opts.Timeout = 120 * time.Second
	}
	return &Client{
		endpoint: strings.TrimSuffix(opts.Endpoint, "/"),
		modelID:  opts.ModelID,
		http: &http.Client{
			Timeout: opts.Timeout,
			// Loopback: desligar proxy evita que variaveis HTTP_PROXY do
			// ambiente corporativo do usuario quebrem a chamada local.
			Transport: &http.Transport{Proxy: nil, DisableCompression: true},
		},
	}
}

// SetEndpoint atualiza o endereco (usado quando o supervisor escolhe a porta).
func (c *Client) SetEndpoint(ep string) {
	c.mu.Lock()
	c.endpoint = strings.TrimSuffix(ep, "/")
	c.mu.Unlock()
}

// SetModelID atualiza o rotulo do modelo ativo.
func (c *Client) SetModelID(id string) {
	c.mu.Lock()
	c.modelID = id
	c.mu.Unlock()
}

// inferenceResponse e a resposta do POST /inference do whisper-server.
// O binario oficial devolve {"text": "..."} e, com response_format=verbose_json,
// tambem os segmentos com marcas de tempo.
type inferenceResponse struct {
	Text     string `json:"text"`
	Language string `json:"language"`
	Segments []struct {
		Start        float64 `json:"start"`
		End          float64 `json:"end"`
		Text         string  `json:"text"`
		NoSpeechProb float64 `json:"no_speech_prob"`
	} `json:"segments"`
}

// maxResponseBytes limita a leitura da resposta. Um verbose_json de 30 s de
// fala tem alguns KB; o teto existe para que um servidor com defeito (ou um
// binario trocado) nao consiga crescer a memoria do app sem limite.
const maxResponseBytes = 8 << 20

// maxErrorBodyBytes e quanto do corpo de uma resposta de erro vai para a
// mensagem. O suficiente para o motor explicar o que recusou, sem despejar
// uma pagina HTML inteira no log.
const maxErrorBodyBytes = 2 << 10

// Transcribe implementa ports.Transcriber.
//
// Uma transcricao por vez (ver o comentario de Client): o segundo pedido
// concorrente recebe ErrEngineBusy em vez de ficar na fila, porque enfileirar
// aqui so esconderia latencia de quem esta falando.
func (c *Client) Transcribe(ctx context.Context, req ports.TranscribeRequest) (ports.TranscribeResult, error) {
	if len(req.Segment.Samples) == 0 {
		return ports.TranscribeResult{}, domain.Wrap("whisper.Transcribe",
			"segmento vazio", domain.ErrAudioTooShort)
	}

	c.mu.Lock()
	if c.inFlight {
		c.mu.Unlock()
		return ports.TranscribeResult{}, domain.Wrap("whisper.Transcribe",
			"o motor ainda esta transcrevendo o ditado anterior", domain.ErrEngineBusy)
	}
	c.inFlight = true
	endpoint, modelID := c.endpoint, c.modelID
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.inFlight = false
		c.mu.Unlock()
	}()

	// Endpoint vazio = o supervisor ainda nao chamou SetEndpoint, ou seja o
	// motor nao subiu. Falhar aqui, com o motivo certo, evita um POST para
	// "/inference" (sem host) e um erro de URL que nao explica nada.
	if endpoint == "" {
		return ports.TranscribeResult{}, domain.Wrap("whisper.Transcribe",
			"o motor de transcricao ainda nao esta de pe", domain.ErrEngineUnavailable)
	}

	body, contentType, err := c.buildForm(req)
	if err != nil {
		return ports.TranscribeResult{}, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"/inference", body)
	if err != nil {
		return ports.TranscribeResult{}, domain.Wrap("whisper.Transcribe", "pedido invalido", err)
	}
	httpReq.Header.Set("Content-Type", contentType)

	inicio := time.Now()
	resp, err := c.http.Do(httpReq)
	if err != nil {
		// Cancelamento do usuario (soltou o atalho, apertou Esc) nao e falha
		// do motor: a UI trata os dois de formas diferentes.
		if ctxErr := ctx.Err(); ctxErr != nil {
			if errors.Is(ctxErr, context.Canceled) {
				return ports.TranscribeResult{}, domain.Wrap("whisper.Transcribe",
					"ditado cancelado", domain.ErrCanceled)
			}
			return ports.TranscribeResult{}, domain.Wrap("whisper.Transcribe",
				"o motor nao respondeu dentro do tempo limite", domain.ErrEngineUnavailable)
		}
		return ports.TranscribeResult{}, domain.Wrap("whisper.Transcribe",
			"o motor nao respondeu", fmt.Errorf("%w: %v", domain.ErrEngineUnavailable, err))
	}
	defer func() {
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}()

	if resp.StatusCode != http.StatusOK {
		return ports.TranscribeResult{}, statusError(resp)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return ports.TranscribeResult{}, domain.Wrap("whisper.Transcribe",
			"a resposta do motor foi interrompida", fmt.Errorf("%w: %v", domain.ErrEngineUnavailable, err))
	}

	res, err := parseResponse(raw, modelID)
	if err != nil {
		return ports.TranscribeResult{}, err
	}
	// Round-trip em loopback: o custo de HTTP e de ordem de microssegundos
	// contra centenas de milissegundos de inferencia, entao isto mede o motor
	// com fidelidade suficiente. Vem daqui, e nao de um campo do JSON, porque
	// os nomes de campo variam entre releases do whisper.cpp (RISCOS.md, R-11).
	res.ProcessingTime = time.Since(inicio).Milliseconds()
	return res, nil
}

// statusError traduz uma resposta nao-200 em erro de dominio, carregando o
// comeco do corpo: quando o whisper-server recusa um campo do formulario (o
// risco R-11), a explicacao dele e a unica pista util.
func statusError(resp *http.Response) error {
	detalhe, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes))
	msg := strings.TrimSpace(string(detalhe))
	if msg != "" {
		msg = "; o motor respondeu: " + strings.Join(strings.Fields(msg), " ")
	}

	switch {
	case resp.StatusCode == http.StatusServiceUnavailable:
		// 503 no whisper-server e "ainda carregando o modelo". E transitorio:
		// o proximo ditado tende a funcionar, e a UI nao deve tratar como
		// motor quebrado.
		return domain.Wrap("whisper.Transcribe",
			"o motor ainda esta carregando o modelo"+msg, domain.ErrEngineUnavailable)
	case resp.StatusCode == http.StatusTooManyRequests:
		return domain.Wrap("whisper.Transcribe",
			"o motor esta ocupado"+msg, domain.ErrEngineBusy)
	case resp.StatusCode >= 400 && resp.StatusCode < 500:
		// 4xx e culpa do pedido, nao do audio: quase sempre um campo do
		// formulario que o binario desta release nao conhece.
		return domain.Wrap("whisper.Transcribe",
			"o motor recusou o pedido ("+resp.Status+")"+msg, domain.ErrEngineUnavailable)
	default:
		return domain.Wrap("whisper.Transcribe",
			"o motor falhou ("+resp.Status+")"+msg, domain.ErrEngineUnavailable)
	}
}

// buildForm monta o multipart/form-data esperado pelo whisper-server.
//
// Campos usados (nomes definidos pelo binario oficial):
//
//	file              WAV mono 16 kHz
//	language          "pt"
//	prompt            initial_prompt com o dicionario tecnico
//	temperature       0 para saida deterministica
//	response_format   "verbose_json" para receber segmentos e no_speech_prob
//	no_timestamps     "false" (precisamos das marcas para o filtro de alucinacao)
func (c *Client) buildForm(req ports.TranscribeRequest) (io.Reader, string, error) {
	wav, err := EncodeWAV(req.Segment)
	if err != nil {
		return nil, "", domain.Wrap("whisper.buildForm", "nao foi possivel codificar o audio", err)
	}

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreateFormFile("file", "audio.wav")
	if err != nil {
		return nil, "", domain.Wrap("whisper.buildForm", "multipart invalido", err)
	}
	if _, err := part.Write(wav); err != nil {
		return nil, "", domain.Wrap("whisper.buildForm", "nao foi possivel escrever o audio", err)
	}

	fields := map[string]string{
		"response_format": "verbose_json",
		"no_timestamps":   "false",
		"temperature":     strconv.FormatFloat(float64(req.Temperature), 'f', 2, 32),
	}
	if req.Language != "" {
		fields["language"] = req.Language
	}
	if req.InitialPrompt != "" {
		fields["prompt"] = req.InitialPrompt
	}
	if ctx := audioContext(req); ctx > 0 {
		fields["audio_ctx"] = strconv.Itoa(ctx)
	}
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			return nil, "", domain.Wrap("whisper.buildForm", "campo invalido: "+k, err)
		}
	}
	if err := mw.Close(); err != nil {
		return nil, "", domain.Wrap("whisper.buildForm", "multipart nao fechou", err)
	}
	return &buf, mw.FormDataContentType(), nil
}

// audioContext decide o tamanho do encoder enviado em `audio_ctx`.
//
// POR QUE ISTO E A MAIOR ALAVANCA DE LATENCIA DO PROJETO. O encoder do whisper
// processa sempre uma janela de 30 s: o tensor de entrada do mel e dimensionado
// `2*n_ctx` (whisper.cpp, whisper_build_graph_conv), e n_ctx vale 1500 por
// padrao. Um ditado de 3 s paga pelos outros 27 s de silencio -- na convolucao
// e em cada camada de auto-atencao.
//
// E o custo e praticamente LINEAR nesse numero. Medido no i5-1235U com 4,3 s de
// fala e ggml-small, 4 threads: contexto cheio 15,75 s; 768 (0,512 do cheio)
// 8,15 s (0,517); 512 (0,341) 5,20 s (0,330). Tres pontos, tres coincidencias.
//
// UMA POSICAO = 320 AMOSTRAS = 20 ms. Vem de WHISPER_CHUNK_SIZE (30 s) dividido
// por n_audio_ctx (1500), e a 16 kHz isso da 320 amostras.
//
// A MARGEM E ADITIVA, nao proporcional: +64 posicoes sao 1,28 s de folga fixa,
// que serve igualmente bem para um ditado de 2 s e para um de 20 s. Uma margem
// percentual daria folga de menos no curto e de sobra no longo.
//
// O RISCO, e por que a margem existe: o whisper.cpp valida SO o limite de cima
// (recusa audio_ctx maior que o do modelo e registra ERROR). Nao ha aviso para
// valor pequeno demais -- audio alem do que `2*n_ctx` cobre simplesmente nao
// esta na saida do encoder, e a cauda do ditado pode sumir em silencio.
//
// A formula e a mesma que o Arara-voice usa em producao (WhisperTranscriber.
// audioCtx), e la ela esta medida: 9,5 s de fala, contexto cheio 16,5 s contra
// 5,0 s com contexto proporcional, MESMO TEXTO. Nao e evidencia nossa, mas e
// evidencia de alguem que rodou com usuarios.
//
// NAO ARREDONDAMOS para multiplo de 4. O Arara faz isso, mas so na GPU: o
// Metal do whisper.cpp aborta com GGML_ASSERT(nb01 % 8 == 0) quando o
// audio_ctx nao e multiplo de 4. Em CPU o problema nao existe, e eles anotam o
// motivo de nao arredondar sempre -- poucas posicoes a mais ja mudam o texto
// de um trecho. Se este projeto algum dia usar GPU, isto volta a importar.
func audioContext(req ports.TranscribeRequest) int {
	if req.AudioContext > 0 {
		// Valor explicito da configuracao: vai como esta. 1500 restaura o
		// contexto cheio, que e a saida se a qualidade decepcionar.
		return min(req.AudioContext, maxAudioContext)
	}
	n := len(req.Segment.Samples)
	if n == 0 {
		// Sem amostras nao ha o que dimensionar, e o Transcribe ja recusa
		// segmento vazio antes de chegar aqui.
		return 0
	}
	return min(n/amostrasPorPosicao+margemDePosicoes, maxAudioContext)
}

const (
	// amostrasPorPosicao: 20 ms a 16 kHz. Ver audioContext.
	amostrasPorPosicao = 320
	// margemDePosicoes sao 1,28 s de folga sobre a duracao medida.
	margemDePosicoes = 64
	// maxAudioContext e o n_audio_ctx do modelo; acima dele o motor recusa.
	maxAudioContext = 1500
)

// parseResponse converte a resposta do servidor em tipos de dominio.
// Separada de Transcribe para ser testavel com JSON fixo, sem rede.
func parseResponse(raw []byte, modelID string) (ports.TranscribeResult, error) {
	var r inferenceResponse
	if err := json.Unmarshal(raw, &r); err != nil {
		return ports.TranscribeResult{}, domain.Wrap("whisper.parseResponse",
			"resposta do motor ilegivel", err)
	}
	tr := domain.Transcript{
		// O motor poe "\n" depois de cada segmento; colado assim, o ditado sai
		// picado em paragrafos. So se remove a quebra: o espaco entre palavras
		// ja vem no comeco do segmento seguinte.
		Text:     strings.TrimSpace(strings.ReplaceAll(r.Text, "\n", "")),
		Language: r.Language,
	}
	for _, s := range r.Segments {
		tr.Phrases = append(tr.Phrases, domain.Phrase{
			Text:         strings.TrimSpace(s.Text),
			Start:        time.Duration(s.Start * float64(time.Second)),
			End:          time.Duration(s.End * float64(time.Second)),
			NoSpeechProb: float32(s.NoSpeechProb),
		})
	}
	if tr.Text == "" && len(tr.Phrases) > 0 {
		parts := make([]string, 0, len(tr.Phrases))
		for _, p := range tr.Phrases {
			parts = append(parts, p.Text)
		}
		tr.Text = strings.Join(parts, " ")
	}
	return ports.TranscribeResult{Transcript: tr, ModelID: modelID}, nil
}

// Health implementa ports.Transcriber consultando GET /health.
func (c *Client) Health(ctx context.Context) error {
	c.mu.Lock()
	endpoint := c.endpoint
	c.mu.Unlock()
	if endpoint == "" {
		return domain.Wrap("whisper.Health", "endereco do motor nao configurado", domain.ErrEngineUnavailable)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"/health", nil)
	if err != nil {
		return domain.Wrap("whisper.Health", "pedido invalido", err)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return domain.Wrap("whisper.Health", "o motor nao respondeu", fmt.Errorf("%w: %v", domain.ErrEngineUnavailable, err))
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode != http.StatusOK {
		return domain.Wrap("whisper.Health",
			"o motor respondeu "+resp.Status, domain.ErrEngineUnavailable)
	}
	return nil
}
