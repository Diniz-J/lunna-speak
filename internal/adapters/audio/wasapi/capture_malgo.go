//go:build malgo

package wasapi

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/gen2brain/malgo"

	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
)

// Capture implementa ports.AudioCapture e ports.DeviceEnumerator sobre
// miniaudio (via malgo). Ver doc.go para a decisao de build e ADR-003.
type Capture struct {
	mu    sync.Mutex
	alloc *malgo.AllocatedContext
	dev   *malgo.Device
	// ultimaSess guarda a sessao encerrada. O contrato de ports.AudioCapture
	// diz que Err() e valido DEPOIS do canal fechar, entao zerar o estado no
	// Stop deixaria justamente quem pergunta "por que fechou?" sem resposta.
	ultimaSess *session
	// sess e a sessao de captura ativa. Nil quando parado.
	//
	// Toda a mutabilidade de uma captura vive aqui, e nao em Capture, por um
	// motivo concreto: o callback de parada do miniaudio pode disparar
	// enquanto Stop() ainda segura o mutex de Capture. Se o callback
	// precisasse desse mutex, seria deadlock. Com a sessao auto-contida, o
	// callback so toca no que e dela.
	sess *session
}

var _ ports.AudioCapture = (*Capture)(nil)
var _ ports.DeviceEnumerator = (*Capture)(nil)

// backends e a lista passada a InitContext. Nil deixa o miniaudio escolher, o
// que no Windows da WASAPI. Trocada nos testes para o backend nulo, que gera
// silencio sem hardware (ver export_malgo_test.go).
var backends []malgo.Backend

// New cria o adaptador. O contexto do miniaudio sobe no primeiro uso, nao
// aqui: enumerar dispositivos ou capturar sao operacoes que podem falhar, e
// construir o adaptador nao deve.
func New() *Capture { return &Capture{} }

// session e o estado de UMA captura.
type session struct {
	out       chan domain.Frame
	closeOnce sync.Once
	// cancelCtx desliga o vigia de ctx quando a sessao termina.
	cancelCtx context.CancelFunc

	// errMu protege err e normal, lidos depois do canal fechar.
	errMu sync.Mutex
	err   error
	// normal marca que a parada foi PEDIDA. Sem isso o callback de parada do
	// miniaudio -- que dispara igual nos dois casos -- registraria "o
	// dispositivo caiu" para um Stop() que o proprio app pediu.
	normal bool

	seq    atomic.Uint64
	drops  atomic.Uint64
	frames atomic.Uint64

	// Campos abaixo pertencem ao THREAD DE AUDIO. Nenhum outro goroutine os
	// toca enquanto a sessao vive, e por isso nao tem lock: um mutex no
	// callback de audio e justamente o que nao se pode ter.
	inChannels   int
	inRate       int
	frameSamples int
	monoBuf      []float32
	rsBuf        []float32
	accum        []float32
}

// setErr guarda o motivo do encerramento. Primeiro erro vence: o que interessa
// e a causa raiz, nao o efeito colateral que vem depois dela.
func (s *session) setErr(err error) {
	s.errMu.Lock()
	if s.err == nil {
		s.err = err
	}
	s.errMu.Unlock()
}

func (s *session) loadErr() error {
	s.errMu.Lock()
	defer s.errMu.Unlock()
	return s.err
}

func (s *session) foiNormal() bool {
	s.errMu.Lock()
	defer s.errMu.Unlock()
	return s.normal
}

// finish fecha o canal uma unica vez. Chamado por Stop(), pelo callback de
// parada do miniaudio e pelo vigia de ctx -- os tres podem correr.
func (s *session) finish() {
	s.closeOnce.Do(func() {
		if s.cancelCtx != nil {
			s.cancelCtx()
		}
		close(s.out)
	})
}

// contextLocked devolve o contexto do miniaudio, subindo-o se necessario.
// Requer c.mu.
func (c *Capture) contextLocked() (*malgo.AllocatedContext, error) {
	if c.alloc != nil {
		return c.alloc, nil
	}
	alloc, err := malgo.InitContext(backends, malgo.ContextConfig{}, nil)
	if err != nil {
		return nil, domain.Wrap("wasapi.context",
			"nao foi possivel inicializar o subsistema de audio", err)
	}
	c.alloc = alloc
	return alloc, nil
}

// Devices implementa ports.DeviceEnumerator.
func (c *Capture) Devices(ctx context.Context) ([]domain.Device, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	alloc, err := c.contextLocked()
	c.mu.Unlock()
	if err != nil {
		return nil, err
	}

	infos, err := alloc.Devices(malgo.Capture)
	if err != nil {
		return nil, domain.Wrap("wasapi.Devices",
			"nao foi possivel listar os microfones", err)
	}

	out := make([]domain.Device, 0, len(infos))
	for i := range infos {
		d := domain.Device{
			ID:        infos[i].ID.String(),
			Name:      infos[i].Name(),
			IsDefault: infos[i].IsDefault != 0,
		}
		// Formats pode vir vazio: a enumeracao nao garante a lista completa em
		// todos os backends. Canais 0 significa "desconhecido", e quem exibe
		// trata assim.
		if len(infos[i].Formats) > 0 {
			d.Channels = int(infos[i].Formats[0].Channels)
		}
		out = append(out, d)
	}
	return out, nil
}

// Start implementa ports.AudioCapture.
func (c *Capture) Start(ctx context.Context, cfg ports.CaptureConfig) (<-chan domain.Frame, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.sess != nil {
		return nil, domain.Wrap("wasapi.Start",
			"a captura ja esta ativa", domain.ErrDeviceUnavailable)
	}

	alloc, err := c.contextLocked()
	if err != nil {
		return nil, err
	}

	formato := cfg.Format
	if formato.SampleRate <= 0 {
		formato = domain.CanonicalFormat()
	}
	quadroMs := cfg.FrameMillis
	if quadroMs <= 0 {
		quadroMs = 20
	}

	devCfg := malgo.DefaultDeviceConfig(malgo.Capture)
	// FormatF32 e a unica conversao que se delega ao miniaudio, porque e
	// trivial (inteiro para ponto flutuante) e evita um laco por amostra do
	// lado Go.
	devCfg.Capture.Format = malgo.FormatF32
	// Canais e taxa em zero pedem o NATIVO do dispositivo. O downmix e a
	// reamostragem ficam deste lado de proposito (ADR-003): sao funcoes puras,
	// testadas, e o benchmark de WER precisa poder trocar a reamostragem sem
	// depender da configuracao interna do miniaudio (RISCOS.md, R-13).
	devCfg.Capture.Channels = 0
	devCfg.SampleRate = 0
	// Pedir o periodo do tamanho do frame aproxima um callback de um frame.
	// Nao e garantia -- o driver arredonda --, e e por isso que o callback
	// acumula em vez de assumir.
	devCfg.PeriodSizeInMilliseconds = uint32(quadroMs)

	var idParaLiberar *malgo.DeviceID
	if cfg.DeviceID != "" {
		id, err := malgo.ParseDeviceID(cfg.DeviceID)
		if err != nil {
			return nil, domain.Wrap("wasapi.Start",
				"identificador de microfone invalido: "+cfg.DeviceID, domain.ErrDeviceNotFound)
		}
		idParaLiberar = &id
		devCfg.Capture.DeviceID = id.Pointer()
	}
	_ = idParaLiberar // mantido vivo pelo escopo ate InitDevice copiar o id

	sess := &session{
		// Buffer pequeno de proposito: o contrato manda descartar o frame mais
		// antigo quando o consumidor atrasa, e uma fila grande so trocaria
		// descarte por latencia -- pior para ditado.
		out: make(chan domain.Frame, 8),
	}

	dev, err := malgo.InitDevice(alloc.Context, devCfg, malgo.DeviceCallbacks{
		Data: sess.onData,
		Stop: func() {
			// Dispara tanto no Stop() pedido quanto quando o dispositivo cai
			// (microfone desconectado, driver reiniciado). So o segundo caso e
			// erro, e e Stop() quem marca a diferenca antes de parar o
			// dispositivo.
			if !sess.foiNormal() {
				sess.setErr(domain.Wrap("wasapi.capture",
					"o microfone parou de responder (desconectado?)", domain.ErrDeviceUnavailable))
			}
			sess.finish()
		},
	})
	if err != nil {
		return nil, traduzirErroDeDispositivo("wasapi.Start", err)
	}

	// O que o dispositivo REALMENTE entrega. Pedir nativo e depois assumir o
	// pedido seria o bug classico aqui: o audio sairia com a taxa errada e a
	// transcricao viria embolada, sem nenhum erro aparente.
	sess.inChannels = int(dev.CaptureChannels())
	sess.inRate = int(dev.SampleRate())
	if sess.inChannels <= 0 || sess.inRate <= 0 {
		dev.Uninit()
		return nil, domain.Wrap("wasapi.Start",
			fmt.Sprintf("o dispositivo informou formato invalido (%d canais, %d Hz)",
				sess.inChannels, sess.inRate), domain.ErrDeviceUnavailable)
	}
	sess.frameSamples = formato.FrameSamples(time.Duration(quadroMs) * time.Millisecond)
	if sess.frameSamples <= 0 {
		dev.Uninit()
		return nil, domain.Wrap("wasapi.Start",
			"tamanho de frame invalido", domain.ErrInvalidConfig)
	}
	sess.prealocar(formato.SampleRate, quadroMs)

	if err := dev.Start(); err != nil {
		dev.Uninit()
		return nil, traduzirErroDeDispositivo("wasapi.Start", err)
	}

	// Vigia de ctx: encerrar a captura quando o chamador cancelar e parte do
	// contrato de ports.AudioCapture.
	vigiaCtx, cancelar := context.WithCancel(context.WithoutCancel(ctx))
	sess.cancelCtx = cancelar
	go func() {
		select {
		case <-ctx.Done():
			_ = c.Stop()
		case <-vigiaCtx.Done():
		}
	}()

	c.dev = dev
	c.sess = sess
	return sess.out, nil
}

// prealocar dimensiona os buffers do callback com folga.
//
// Folga de 2x porque o driver nao entrega exatamente o periodo pedido: pede-se
// 20 ms e vem 21, ou vem 2 periodos de uma vez quando a maquina engasga.
// Crescer um slice DENTRO do callback de audio e o que se quer evitar.
func (s *session) prealocar(taxaSaida, quadroMs int) {
	porCallback := s.inRate * quadroMs / 1000
	if porCallback < 1 {
		porCallback = 1
	}
	s.monoBuf = make([]float32, 0, porCallback*2)
	s.rsBuf = make([]float32, 0, taxaSaida*quadroMs/1000*2+8)
	s.accum = make([]float32, 0, s.frameSamples*4)
}

// onData e o callback do thread de audio. NAO pode bloquear, e nao bloqueia:
// a unica interacao com o resto do programa e um envio nao-bloqueante.
func (s *session) onData(_, entrada []byte, quadros uint32) {
	if quadros == 0 || len(entrada) == 0 {
		return
	}

	// Os bytes vem de memoria do C (miniaudio), em f32 nativo. A fatia e
	// reinterpretada sem copia; a aritmetica fica dentro da mesma alocacao,
	// que e o que as regras de unsafe.Pointer exigem.
	n := int(quadros) * s.inChannels
	if max := len(entrada) / 4; n > max {
		n = max
	}
	if n == 0 {
		return
	}
	amostras := unsafe.Slice((*float32)(unsafe.Pointer(&entrada[0])), n)

	// Downmix e reamostragem usam os buffers pre-alocados. As duas funcoes
	// devolvem a propria entrada quando nao ha o que fazer (1 canal, mesma
	// taxa), e por isso o resultado e sempre lido do retorno.
	mono := DownmixToMono(amostras, s.inChannels, s.monoBuf)
	s.monoBuf = mono[:0]

	pronto := ResampleLinear(mono, s.inRate, taxaCanonica, s.rsBuf)
	if &pronto[0] != &mono[0] {
		s.rsBuf = pronto[:0]
	}

	s.accum = append(s.accum, pronto...)
	for len(s.accum) >= s.frameSamples {
		// Slice NOVO por frame, nao reaproveitado: o contrato de domain.Frame
		// diz que as amostras passam a pertencer ao consumidor. E 320 float32
		// a cada 20 ms -- 64 KB/s de lixo, irrelevante para o alocador do Go e
		// barato frente ao risco de entregar um buffer que ainda vai mudar.
		frame := make([]float32, s.frameSamples)
		copy(frame, s.accum[:s.frameSamples])
		s.accum = append(s.accum[:0], s.accum[s.frameSamples:]...)
		s.enviar(frame)
	}
}

// enviar entrega o frame sem nunca bloquear o thread de audio.
//
// Canal cheio significa consumidor atrasado. O contrato manda DESCARTAR O MAIS
// ANTIGO, e nao o mais novo: em ditado, o audio recente e o que importa, e
// manter o antigo so aumentaria o atraso percebido.
func (s *session) enviar(amostras []float32) {
	frame := domain.Frame{
		Samples:    amostras,
		Seq:        s.seq.Add(1),
		CapturedAt: time.Now(),
	}
	select {
	case s.out <- frame:
		s.frames.Add(1)
		return
	default:
	}

	// Abre espaco jogando fora o frame mais antigo e tenta de novo. As duas
	// operacoes sao nao-bloqueantes: se o consumidor acordar no meio e o canal
	// encher outra vez, perde-se este frame, que e o comportamento desejado --
	// nunca travar aqui.
	select {
	case <-s.out:
		s.drops.Add(1)
	default:
	}
	select {
	case s.out <- frame:
		s.frames.Add(1)
	default:
		s.drops.Add(1)
	}
}

// Stop implementa ports.AudioCapture.
func (c *Capture) Stop() error {
	c.mu.Lock()
	dev, sess := c.dev, c.sess
	c.dev, c.sess = nil, nil
	if sess != nil {
		c.ultimaSess = sess
	}
	c.mu.Unlock()

	if sess == nil {
		// Idempotente de proposito: o vigia de ctx e o usuario podem chamar
		// Stop quase junto, e o segundo nao deve virar erro.
		return nil
	}

	// A ordem importa: marcar o encerramento normal ANTES de parar o
	// dispositivo, senao o callback de parada do miniaudio registraria
	// "parou inesperadamente" para uma parada que foi pedida.
	sess.encerramentoNormal()

	var errs []error
	if dev != nil {
		if err := dev.Stop(); err != nil && !errors.Is(err, malgo.ErrDeviceNotStarted) {
			errs = append(errs, err)
		}
		dev.Uninit()
	}
	sess.finish()

	if len(errs) > 0 {
		return domain.Wrap("wasapi.Stop", "falha ao encerrar a captura", errors.Join(errs...))
	}
	return nil
}

// encerramentoNormal marca que a parada foi pedida, para o callback de parada
// do miniaudio nao classificar como queda do dispositivo.
func (s *session) encerramentoNormal() {
	s.errMu.Lock()
	s.normal = true
	s.errMu.Unlock()
}

// Err implementa ports.AudioCapture.
func (c *Capture) Err() error {
	c.mu.Lock()
	sess := c.sess
	if sess == nil {
		sess = c.ultimaSess
	}
	c.mu.Unlock()
	if sess == nil {
		return nil
	}
	return sess.loadErr()
}

// Close implementa ports.AudioCapture.
func (c *Capture) Close() error {
	err := c.Stop()

	c.mu.Lock()
	alloc := c.alloc
	c.alloc = nil
	c.mu.Unlock()

	if alloc != nil {
		// Uninit antes de Free: liberar a memoria do contexto sem desligar o
		// backend deixaria o subsistema de audio em estado invalido.
		if e := alloc.Uninit(); e != nil && err == nil {
			err = domain.Wrap("wasapi.Close", "falha ao desligar o subsistema de audio", e)
		}
		alloc.Free()
	}
	return err
}

// Drops devolve quantos frames foram descartados por consumidor atrasado na
// sessao atual (ou na ultima). Alimenta o diagnostico: descarte sustentado e
// sintoma de maquina sobrecarregada, nao de bug de audio.
func (c *Capture) Drops() uint64 {
	c.mu.Lock()
	sess := c.sess
	if sess == nil {
		sess = c.ultimaSess
	}
	c.mu.Unlock()
	if sess == nil {
		return 0
	}
	return sess.drops.Load()
}

// traduzirErroDeDispositivo mapeia os codigos do miniaudio para o dominio, com
// mensagem que diz ao usuario o que fazer.
func traduzirErroDeDispositivo(op string, err error) error {
	switch {
	case errors.Is(err, malgo.ErrNoDevice):
		return domain.Wrap(op,
			"nenhum microfone foi encontrado", domain.ErrDeviceNotFound)
	case errors.Is(err, malgo.ErrBusy):
		return domain.Wrap(op,
			"o microfone esta em uso por outro programa", domain.ErrDeviceUnavailable)
	default:
		return domain.Wrap(op,
			"nao foi possivel abrir o microfone (verifique a permissao de microfone do Windows)",
			fmt.Errorf("%w: %v", domain.ErrDeviceUnavailable, err))
	}
}

// taxaCanonica e a taxa de saida exigida pelo whisper. Constante porque o
// pipeline inteiro assume 16 kHz (ver domain.CanonicalFormat).
const taxaCanonica = 16000
