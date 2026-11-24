package whisper

import (
	"bytes"
	"context"
	"encoding/json"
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

// Transcribe implementa ports.Transcriber.
//
// TODO(impl): montar o multipart, enviar e decodificar. O esqueleto deixa a
// serializacao WAV, a montagem dos campos e o tratamento de erro ja definidos
// para que a implementacao seja mecanica.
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

	body, contentType, err := c.buildForm(req)
	if err != nil {
		return ports.TranscribeResult{}, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"/inference", body)
	if err != nil {
		return ports.TranscribeResult{}, domain.Wrap("whisper.Transcribe", "pedido invalido", err)
	}
	httpReq.Header.Set("Content-Type", contentType)

	_ = httpReq
	_ = modelID
	// TODO(impl): c.http.Do(httpReq), checar status, decodificar
	// inferenceResponse e converter em ports.TranscribeResult (ver parseResponse).
	return ports.TranscribeResult{}, domain.Wrap("whisper.Transcribe",
		"cliente HTTP do whisper-server ainda nao implementado", domain.ErrNotImplemented)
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
	if req.Threads > 0 {
		fields["threads"] = strconv.Itoa(req.Threads)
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

// parseResponse converte a resposta do servidor em tipos de dominio.
// Separada de Transcribe para ser testavel com JSON fixo, sem rede.
func parseResponse(raw []byte, modelID string) (ports.TranscribeResult, error) {
	var r inferenceResponse
	if err := json.Unmarshal(raw, &r); err != nil {
		return ports.TranscribeResult{}, domain.Wrap("whisper.parseResponse",
			"resposta do motor ilegivel", err)
	}
	tr := domain.Transcript{
		Text:     strings.TrimSpace(r.Text),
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
