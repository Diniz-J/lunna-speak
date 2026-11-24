package whisper

import (
	"context"
	"fmt"
	"net"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
)

// Supervisor sobe, vigia e derruba o processo filho whisper-server.
//
// Decisoes de ciclo de vida (ver docs/DECISOES.md, ADR-002):
//
//   - PORTA: por padrao a configuracao pede porta 0 e o supervisor reserva uma
//     porta livre em 127.0.0.1 antes de subir o processo, passando-a por
//     argumento. Isso elimina o conflito "porta 8080 ocupada" na maquina do
//     usuario.
//   - MORTE JUNTO COM O PAI: o processo filho entra em um Job Object do Windows
//     com JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE. Sem isso, um crash do app
//     deixaria um whisper-server orfao consumindo RAM e segurando o modelo.
//     Implementado em supervisor_windows.go.
//   - SEM JANELA: CREATE_NO_WINDOW no SysProcAttr, senao um console preto pisca
//     a cada boot.
//   - WATCHDOG: se o processo morrer, reinicia com backoff exponencial ate
//     MaxRestarts. Esgotado o limite, para de tentar e publica o erro — tentar
//     para sempre esconderia um modelo corrompido.
//   - TROCA DE MODELO: reinicia o processo. O whisper-server carrega um modelo
//     por instancia; manter dois vivos custaria 1-3 GB de RAM a mais.
type Supervisor struct {
	mu     sync.Mutex
	opts   SupervisorOptions
	cmd    *exec.Cmd
	status ports.EngineStatus
	// job guarda o handle do Job Object no Windows (uintptr para nao vazar
	// tipos de windows/sys para os builds de outras plataformas).
	job uintptr
	// stderrTail guarda as ultimas linhas do processo para o diagnostico; o
	// whisper-server reporta "failed to load model" por stderr.
	stderrTail []string

	stop chan struct{}
	done chan struct{}
}

// SupervisorOptions parametriza o supervisor.
type SupervisorOptions struct {
	// BinaryPath e o caminho do whisper-server.exe.
	BinaryPath string
	// ModelPath e o .bin ja verificado por ModelManager.
	ModelPath string
	// ModelID e o rotulo exibido.
	ModelID domain.ModelID
	// ResolveModelPath mapeia um ModelID para o caminho do .bin. Injetado
	// (tipicamente ModelManager.Path) para que SwitchModel recalcule ModelPath
	// ao trocar de modelo sem o supervisor depender do manager concreto.
	ResolveModelPath func(id domain.ModelID) string
	// Host sempre 127.0.0.1.
	Host string
	// Port 0 = escolher porta livre.
	Port int
	// Threads 0 = deixar o binario decidir.
	Threads int
	// GPU: "auto", "off", "cuda", "vulkan". Traduzido em flags do binario.
	GPU string
	// Language default do servidor.
	Language string
	// StartupTimeout e quanto esperar o /health responder.
	StartupTimeout time.Duration
	// MaxRestarts limita o watchdog.
	MaxRestarts int
	// Health e injetado para que o supervisor nao dependa do Client concreto.
	Health func(ctx context.Context, endpoint string) error
}

var _ ports.EngineSupervisor = (*Supervisor)(nil)

// NewSupervisor cria o supervisor.
func NewSupervisor(opts SupervisorOptions) *Supervisor {
	if opts.Host == "" {
		opts.Host = "127.0.0.1"
	}
	if opts.StartupTimeout <= 0 {
		opts.StartupTimeout = 20 * time.Second
	}
	return &Supervisor{opts: opts}
}

// Start implementa ports.EngineSupervisor.
//
// TODO(impl): montar o exec.Cmd com buildArgs, aplicar configureProc
// (Job Object + CREATE_NO_WINDOW), iniciar, aguardar waitHealthy e subir a
// goroutine do watchdog.
func (s *Supervisor) Start(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.cmd != nil {
		return nil // idempotente
	}
	if s.opts.BinaryPath == "" {
		return domain.Wrap("whisper.Start", "caminho do whisper-server nao configurado", domain.ErrEngineUnavailable)
	}
	if s.opts.ModelPath == "" {
		return domain.Wrap("whisper.Start", "nenhum modelo selecionado", domain.ErrModelMissing)
	}

	port := s.opts.Port
	if port == 0 {
		p, err := freePort(s.opts.Host)
		if err != nil {
			return domain.Wrap("whisper.Start", "nao foi possivel reservar uma porta local", err)
		}
		port = p
	}
	s.status.Endpoint = fmt.Sprintf("http://%s:%d", s.opts.Host, port)
	s.status.ModelID = string(s.opts.ModelID)

	_ = s.buildArgs(port)
	return domain.Wrap("whisper.Start",
		"supervisor do whisper-server ainda nao implementado", domain.ErrNotImplemented)
}

// buildArgs monta a linha de comando do whisper-server.
//
// Mantida separada e pura para ser testavel sem executar nada: e aqui que
// moram as decisoes de aceleracao e de idioma.
func (s *Supervisor) buildArgs(port int) []string {
	args := []string{
		"--model", filepath.Clean(s.opts.ModelPath),
		"--host", s.opts.Host,
		"--port", fmt.Sprint(port),
		// Sem conversao automatica: o app ja envia WAV 16 kHz mono.
		"--convert", "false",
	}
	if s.opts.Language != "" {
		args = append(args, "--language", s.opts.Language)
	}
	if s.opts.Threads > 0 {
		args = append(args, "--threads", fmt.Sprint(s.opts.Threads))
	}
	switch s.opts.GPU {
	case "off":
		args = append(args, "--no-gpu")
	case "cuda", "vulkan", "auto", "":
		// O binario escolhe o backend disponivel; nao ha flag por vendor.
		// A escolha de GPU e feita pelo PACOTE baixado (ver docs/RELEASE.md).
	}
	return args
}

// waitHealthy consulta /health em intervalos curtos ate passar ou estourar o
// timeout. O whisper-server carrega o modelo antes de abrir a porta, e isso
// leva de 1 s (small em SSD) a ~10 s (large-v3-turbo em disco frio).
func (s *Supervisor) waitHealthy(ctx context.Context, endpoint string, timeout time.Duration) error {
	if s.opts.Health == nil {
		return domain.Wrap("whisper.waitHealthy", "verificador de saude nao injetado", domain.ErrEngineUnavailable)
	}
	deadline := time.Now().Add(timeout)
	backoff := 100 * time.Millisecond
	for {
		if err := s.opts.Health(ctx, endpoint); err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return domain.Wrap("whisper.waitHealthy",
				"o motor nao ficou pronto em "+timeout.String(), domain.ErrEngineUnavailable)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
		}
		if backoff < time.Second {
			backoff *= 2
		}
	}
}

// Stop implementa ports.EngineSupervisor. Idempotente.
//
// TODO(impl): fechar o canal stop, encerrar o processo (fechar o Job Object ja
// mata a arvore no Windows) e aguardar a saida com teto de ~3 s.
func (s *Supervisor) Stop(context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cmd == nil {
		return nil
	}
	return domain.Wrap("whisper.Stop", "nao implementado", domain.ErrNotImplemented)
}

// SwitchModel implementa ports.EngineSupervisor reiniciando o processo.
func (s *Supervisor) SwitchModel(ctx context.Context, id domain.ModelID) error {
	if err := s.Stop(ctx); err != nil {
		return err
	}
	s.mu.Lock()
	s.opts.ModelID = id
	// Recalcula o caminho do .bin: sem isso o proximo Start subiria o --model do
	// modelo ANTERIOR.
	if s.opts.ResolveModelPath != nil {
		s.opts.ModelPath = s.opts.ResolveModelPath(id)
	}
	s.mu.Unlock()
	return s.Start(ctx)
}

// Status implementa ports.EngineSupervisor.
func (s *Supervisor) Status() ports.EngineStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

// freePort reserva uma porta efemera no host e a libera em seguida.
//
// Existe uma janela de corrida entre fechar o listener e o processo filho
// abrir a porta. Em loopback, com portas efemeras, a chance e desprezivel, e a
// alternativa (herdar o socket) exigiria suporte do whisper-server.
func freePort(host string) (int, error) {
	l, err := net.Listen("tcp", net.JoinHostPort(host, "0"))
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}
