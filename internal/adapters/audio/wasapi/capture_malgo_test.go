//go:build malgo

package wasapi_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/adapters/audio/wasapi"
	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
)

// Estes testes rodam o adaptador de captura DE VERDADE, contra o backend nulo
// do miniaudio: um dispositivo simulado que entrega silencio sem hardware.
//
// Eles exigem a tag `malgo` e cgo, e por isso nao entram no build padrao. O
// que cobrem e o que mais erra num adaptador de audio: o recorte em frames de
// tamanho exato, o descarte quando o consumidor atrasa, e o ciclo de vida do
// dispositivo. Com -race, cobrem tambem as regras de unsafe.Pointer na
// reinterpretacao do buffer que vem do C.
//
// O que eles NAO cobrem, e nenhum teste cobriria: a qualidade do que o
// microfone real entrega. Isso e medicao, e vai para docs/BENCHMARK.md.

func TestMain(m *testing.M) {
	restaurar := wasapi.UsarBackendNuloNoTeste()
	code := m.Run()
	restaurar()
	os.Exit(code)
}

func capturaDeTeste(t *testing.T) *wasapi.Capture {
	t.Helper()
	c := wasapi.New()
	t.Cleanup(func() {
		if err := c.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return c
}

func cfgPadrao() ports.CaptureConfig {
	return ports.CaptureConfig{Format: domain.CanonicalFormat(), FrameMillis: 20}
}

func TestDevicesListaODispositivoSimulado(t *testing.T) {
	devs, err := capturaDeTeste(t).Devices(context.Background())
	if err != nil {
		t.Fatalf("Devices: %v", err)
	}
	if len(devs) == 0 {
		t.Fatal("o backend nulo deveria expor ao menos um dispositivo")
	}
	for _, d := range devs {
		t.Logf("dispositivo: id=%q nome=%q padrao=%v canais=%d", d.ID, d.Name, d.IsDefault, d.Channels)
		if d.Name == "" {
			t.Error("dispositivo sem nome: a tela de configuracoes nao teria o que mostrar")
		}
	}
}

// O teste central: o adaptador entrega frames do tamanho exato pedido, com Seq
// monotonico. Frame de tamanho errado significa taxa de amostragem errada
// chegando ao whisper -- um bug que nao da erro, so transcricao ruim.
func TestEntregaFramesDoTamanhoExato(t *testing.T) {
	c := capturaDeTeste(t)
	cfg := cfgPadrao()

	frames, err := c.Start(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}

	querAmostras := domain.CanonicalFormat().FrameSamples(20 * time.Millisecond)
	if querAmostras != 320 {
		t.Fatalf("premissa do teste errada: 20 ms a 16 kHz deveria dar 320 amostras, deu %d", querAmostras)
	}

	const quantos = 5
	var ultimoSeq uint64
	prazo := time.After(5 * time.Second)
	for i := 0; i < quantos; i++ {
		select {
		case f, ok := <-frames:
			if !ok {
				t.Fatalf("o canal fechou depois de %d frames; Err = %v", i, c.Err())
			}
			if len(f.Samples) != querAmostras {
				t.Fatalf("frame %d com %d amostras, quer %d", i, len(f.Samples), querAmostras)
			}
			if f.Seq <= ultimoSeq {
				t.Errorf("Seq nao avancou: %d depois de %d", f.Seq, ultimoSeq)
			}
			ultimoSeq = f.Seq
			if f.CapturedAt.IsZero() {
				t.Error("CapturedAt vazio")
			}
		case <-prazo:
			t.Fatalf("recebi apenas %d de %d frames em 5 s", i, quantos)
		}
	}

	if err := c.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	// Parada pedida nao e erro, e o contrato diz isso explicitamente.
	if err := c.Err(); err != nil {
		t.Errorf("Err depois de parada normal deveria ser nil, got %v", err)
	}
}

func TestStopFechaOCanal(t *testing.T) {
	c := capturaDeTeste(t)
	frames, err := c.Start(context.Background(), cfgPadrao())
	if err != nil {
		t.Fatal(err)
	}
	// Espera o primeiro frame para garantir que o dispositivo arrancou.
	select {
	case <-frames:
	case <-time.After(5 * time.Second):
		t.Fatal("nenhum frame em 5 s")
	}

	if err := c.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	// Drena o que restou no buffer e exige o fechamento.
	prazo := time.After(3 * time.Second)
	for {
		select {
		case _, ok := <-frames:
			if !ok {
				return
			}
		case <-prazo:
			t.Fatal("o canal nao fechou depois do Stop")
		}
	}
}

func TestStopEhIdempotente(t *testing.T) {
	c := capturaDeTeste(t)
	if _, err := c.Start(context.Background(), cfgPadrao()); err != nil {
		t.Fatal(err)
	}
	if err := c.Stop(); err != nil {
		t.Fatalf("primeiro Stop: %v", err)
	}
	// O vigia de ctx e o usuario podem chamar Stop quase junto; o segundo nao
	// pode virar erro.
	if err := c.Stop(); err != nil {
		t.Errorf("segundo Stop deveria ser no-op, got %v", err)
	}
}

func TestStartComCapturaAtivaRecusa(t *testing.T) {
	c := capturaDeTeste(t)
	if _, err := c.Start(context.Background(), cfgPadrao()); err != nil {
		t.Fatal(err)
	}
	defer c.Stop()

	_, err := c.Start(context.Background(), cfgPadrao())
	if !errors.Is(err, domain.ErrDeviceUnavailable) {
		t.Fatalf("quer ErrDeviceUnavailable, got %v", err)
	}
}

// Cancelar o ctx tem de encerrar a captura: e por ai que o orquestrador
// desliga tudo no fim do ditado.
func TestCtxCanceladoEncerraACaptura(t *testing.T) {
	c := capturaDeTeste(t)
	ctx, cancel := context.WithCancel(context.Background())

	frames, err := c.Start(ctx, cfgPadrao())
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-frames:
	case <-time.After(5 * time.Second):
		cancel()
		t.Fatal("nenhum frame em 5 s")
	}

	cancel()
	prazo := time.After(3 * time.Second)
	for {
		select {
		case _, ok := <-frames:
			if !ok {
				return
			}
		case <-prazo:
			t.Fatal("o canal nao fechou depois do cancelamento do ctx")
		}
	}
}

// A politica de backpressure, que e o ponto mais delicado do adaptador: o
// thread de audio NUNCA pode bloquear. Com o consumidor parado, o canal enche
// e o adaptador tem de descartar o frame mais ANTIGO e seguir.
func TestConsumidorParadoGeraDescarteSemTravar(t *testing.T) {
	c := capturaDeTeste(t)
	frames, err := c.Start(context.Background(), cfgPadrao())
	if err != nil {
		t.Fatal(err)
	}

	// Deliberadamente nao consome: 1,5 s a 50 frames/s sao ~75 frames contra
	// um canal de 8.
	time.Sleep(1500 * time.Millisecond)

	descartes := c.Drops()
	if descartes == 0 {
		t.Fatal("esperava descarte com o consumidor parado: ou o canal e grande demais, ou o envio esta bloqueando")
	}
	t.Logf("descartes com consumidor parado por 1,5 s: %d", descartes)

	// E o mais importante: a captura continua VIVA depois do descarte. Se o
	// envio tivesse travado o thread de audio, nao viria mais nada.
	select {
	case f, ok := <-frames:
		if !ok {
			t.Fatalf("o canal fechou durante o descarte; Err = %v", c.Err())
		}
		if len(f.Samples) == 0 {
			t.Error("frame vazio depois do descarte")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("a captura morreu depois do descarte: o envio provavelmente travou o thread de audio")
	}

	if err := c.Stop(); err != nil {
		t.Fatal(err)
	}
}

// Seq existe para o consumidor detectar descarte sem comparar relogio.
//
// Onde o buraco aparece nao e obvio, e a primeira versao deste teste errou
// nisso. Como o descarte tira sempre o mais ANTIGO, o canal guarda em todo
// momento os N frames mais RECENTES -- que sao contiguos entre si. Ou seja:
// ler oito frames de uma vez depois de uma pausa nao mostra buraco nenhum.
//
// O buraco aparece na FRONTEIRA: entre o ultimo frame lido antes da pausa e o
// primeiro lido depois. E exatamente o que o consumidor real observa, e e
// isso que o teste tem de afirmar.
func TestSeqRevelaODescarteNaFronteira(t *testing.T) {
	c := capturaDeTeste(t)
	frames, err := c.Start(context.Background(), cfgPadrao())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Stop()

	var antesDaPausa uint64
	select {
	case f, ok := <-frames:
		if !ok {
			t.Fatal("canal fechou antes da pausa")
		}
		antesDaPausa = f.Seq
	case <-time.After(5 * time.Second):
		t.Fatal("nenhum frame em 5 s")
	}

	// Pausa longa o suficiente para encher o canal de 8 e descartar bastante.
	time.Sleep(time.Second)
	descartes := c.Drops()
	if descartes == 0 {
		t.Skip("nenhum descarte neste ambiente; o teste nao tem o que observar")
	}

	select {
	case f, ok := <-frames:
		if !ok {
			t.Fatalf("canal fechou durante a pausa; Err = %v", c.Err())
		}
		if f.Seq <= antesDaPausa+1 {
			t.Errorf("Seq foi de %d para %d apos %d descartes: o consumidor nao teria como detectar a perda",
				antesDaPausa, f.Seq, descartes)
		}
		t.Logf("Seq saltou de %d para %d (%d descartes contabilizados)", antesDaPausa, f.Seq, descartes)
	case <-time.After(3 * time.Second):
		t.Fatal("nenhum frame depois da pausa")
	}
}

func TestDeviceIDInvalidoFalhaClaro(t *testing.T) {
	c := capturaDeTeste(t)
	cfg := cfgPadrao()
	cfg.DeviceID = "isto-nao-e-um-id"

	_, err := c.Start(context.Background(), cfg)
	if !errors.Is(err, domain.ErrDeviceNotFound) {
		t.Fatalf("quer ErrDeviceNotFound, got %v", err)
	}
}

func TestCtxJaCanceladoNaoAbreODispositivo(t *testing.T) {
	c := capturaDeTeste(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := c.Start(ctx, cfgPadrao()); !errors.Is(err, context.Canceled) {
		t.Errorf("Start: quer context.Canceled, got %v", err)
	}
	if _, err := c.Devices(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("Devices: quer context.Canceled, got %v", err)
	}
}

// Fechar e reabrir tem de funcionar: o usuario troca de microfone nas
// configuracoes e o app reinicia a captura sem reiniciar o processo.
func TestReiniciarACapturaDepoisDoStop(t *testing.T) {
	c := capturaDeTeste(t)

	for volta := 1; volta <= 2; volta++ {
		frames, err := c.Start(context.Background(), cfgPadrao())
		if err != nil {
			t.Fatalf("volta %d, Start: %v", volta, err)
		}
		select {
		case f, ok := <-frames:
			if !ok {
				t.Fatalf("volta %d: canal fechou sem frame", volta)
			}
			if len(f.Samples) == 0 {
				t.Fatalf("volta %d: frame vazio", volta)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("volta %d: nenhum frame em 5 s", volta)
		}
		if err := c.Stop(); err != nil {
			t.Fatalf("volta %d, Stop: %v", volta, err)
		}
	}
}

// FrameMillis diferente do padrao tem de mudar o tamanho do frame, senao a
// configuracao e decorativa.
func TestFrameMillisMudaOTamanhoDoFrame(t *testing.T) {
	c := capturaDeTeste(t)
	cfg := cfgPadrao()
	cfg.FrameMillis = 40

	frames, err := c.Start(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Stop()

	quer := domain.CanonicalFormat().FrameSamples(40 * time.Millisecond)
	select {
	case f, ok := <-frames:
		if !ok {
			t.Fatal("canal fechou")
		}
		if len(f.Samples) != quer {
			t.Errorf("frame com %d amostras, quer %d", len(f.Samples), quer)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("nenhum frame em 5 s")
	}
}
