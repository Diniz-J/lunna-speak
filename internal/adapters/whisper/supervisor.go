package whisper

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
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
//     usuario. Cada (re)inicio escolhe uma porta nova, por isso OnEndpoint
//     existe: o cliente HTTP precisa saber para onde falar agora.
//   - MORTE JUNTO COM O PAI: no Windows o processo filho entra em um Job Object
//     com JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE. Sem isso, um crash do app
//     deixaria um whisper-server orfao consumindo RAM e segurando o modelo.
//   - SEM JANELA: CREATE_NO_WINDOW no SysProcAttr, senao um console preto pisca
//     a cada boot.
//   - WATCHDOG: se o processo morrer, reinicia com backoff exponencial ate
//     MaxRestarts. Esgotado o limite, para de tentar e deixa o motivo em
//     Status().LastError — tentar para sempre esconderia um modelo corrompido.
//   - TROCA DE MODELO: reinicia o processo. O whisper-server carrega um modelo
//     por instancia; manter dois vivos custaria 1-3 GB de RAM a mais.
//
// Concorrencia: dois mutexes, de proposito.
//
//	opMu serializa as OPERACOES (Start, Stop, SwitchModel): uma por vez, do
//	     comeco ao fim, inclusive durante a espera de saude, que leva segundos.
//	mu   protege os CAMPOS, e e solto durante qualquer espera longa.
//
// Um mutex unico travaria: Stop seguraria o lock esperando o processo sair,
// enquanto o watchdog precisaria do mesmo lock para anunciar que ele saiu. O
// watchdog usa opMu.TryLock: se outra operacao esta em curso, ela ja vai
// cuidar do estado e o watchdog se retira.
type Supervisor struct {
	// opMu serializa Start/Stop/SwitchModel.
	opMu sync.Mutex

	mu   sync.Mutex
	opts SupervisorOptions

	cmd *exec.Cmd
	// job e o handle do Job Object no Windows (uintptr para nao vazar tipos de
	// windows/sys para os builds de outras plataformas). Zero fora do Windows.
	job uintptr
	// exited e fechado pelo watchdog quando o processo corrente sai. O Stop
	// espera nele em vez de chamar Wait por conta propria: so um Wait por
	// processo e permitido.
	exited chan struct{}
	// stopping sinaliza ao watchdog que a saida foi pedida e nao deve reiniciar.
	stopping bool
	// gen invalida o watchdog de um processo que ja foi substituido.
	gen uint64
	// cancelReady interrompe a espera de saude em andamento quando chega um Stop.
	cancelReady context.CancelFunc

	tail   *tailBuffer
	status ports.EngineStatus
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
	// Port 0 = escolher porta livre a cada (re)inicio.
	Port int
	// Threads 0 = deixar o binario decidir.
	Threads int
	// BeamSize 0 = greedy, que e o padrao do binario e o de menor latencia.
	BeamSize int
	// GPU: "auto", "off", "cuda". So "off" vira flag (--no-gpu); o resto e
	// decidido pelo pacote do binario.
	GPU string
	// Language default do servidor.
	Language string
	// ExtraArgs sao argumentos extras passados ao binario, depois dos nossos.
	// Existem porque o conjunto exato de flags do whisper-server varia entre
	// releases (ver o comentario de buildArgs): dao uma saida sem recompilar.
	ExtraArgs []string
	// Env acrescenta variaveis ao ambiente herdado pelo processo filho. Util
	// para seleção de GPU (CUDA_VISIBLE_DEVICES e afins) e usado pelos testes
	// para transformar o proprio binario de teste em um whisper-server falso.
	Env []string
	// StartupTimeout e quanto esperar o /health responder.
	StartupTimeout time.Duration
	// MaxRestarts limita o watchdog. 0 desliga o reinicio automatico.
	MaxRestarts int
	// Health e injetado para que o supervisor nao dependa do Client concreto.
	Health func(ctx context.Context, endpoint string) error
	// OnReady e chamado sempre que o motor fica pronto, com o estado completo.
	// Sem isso o cliente HTTP continuaria falando com a porta do processo
	// morto, porque todo (re)inicio com Port 0 escolhe uma porta nova — e
	// ficaria com o rotulo do modelo antigo depois de um SwitchModel.
	// Chamado fora dos locks, entao pode consultar Status() sem travar.
	OnReady func(st ports.EngineStatus)
}

var _ ports.EngineSupervisor = (*Supervisor)(nil)

// stopGrace e quanto esperar a saida educada antes de forcar, e de novo depois
// de forcar. Tres segundos cobrem o whisper-server liberando um modelo grande.
const stopGrace = 3 * time.Second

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

// Start implementa ports.EngineSupervisor. Idempotente: com o motor de pe,
// devolve nil sem tocar no processo.
func (s *Supervisor) Start(ctx context.Context) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	return s.start(ctx)
}

func (s *Supervisor) start(ctx context.Context) error {
	s.mu.Lock()
	if s.cmd != nil {
		s.mu.Unlock()
		return nil
	}
	s.stopping = false
	gen, endpoint, err := s.spawnLocked()
	s.mu.Unlock()
	if err != nil {
		return err
	}
	return s.awaitReady(ctx, gen, endpoint)
}

// spawnLocked monta e inicia o processo. Pressupoe s.mu travado e NAO espera
// saude: quem chama faz isso com o lock solto.
func (s *Supervisor) spawnLocked() (gen uint64, endpoint string, err error) {
	if s.opts.BinaryPath == "" {
		return 0, "", domain.Wrap("whisper.Start",
			"caminho do whisper-server nao configurado", domain.ErrEngineUnavailable)
	}
	if s.opts.ModelPath == "" {
		return 0, "", domain.Wrap("whisper.Start",
			"nenhum modelo selecionado", domain.ErrModelMissing)
	}
	if s.opts.Health == nil {
		return 0, "", domain.Wrap("whisper.Start",
			"verificador de saude nao injetado", domain.ErrEngineUnavailable)
	}

	port := s.opts.Port
	if port == 0 {
		p, perr := freePort(s.opts.Host)
		if perr != nil {
			return 0, "", domain.Wrap("whisper.Start",
				"nao foi possivel reservar uma porta local", perr)
		}
		port = p
	}
	endpoint = fmt.Sprintf("http://%s:%d", s.opts.Host, port)

	tail := newTailBuffer(tailLines)
	cmd := exec.Command(s.opts.BinaryPath, s.buildArgs(port)...)
	cmd.Stdout = tail
	cmd.Stderr = tail
	if len(s.opts.Env) > 0 {
		cmd.Env = append(os.Environ(), s.opts.Env...)
	}
	configureProc(cmd)

	// O Job Object e criado ANTES do Start para encurtar a janela em que o
	// filho existe fora dele.
	job, err := createJob()
	if err != nil {
		return 0, "", domain.Wrap("whisper.Start",
			"nao foi possivel criar o Job Object do processo filho", err)
	}

	if err := cmd.Start(); err != nil {
		closeJob(job)
		return 0, "", domain.Wrap("whisper.Start",
			"nao foi possivel executar "+s.opts.BinaryPath,
			fmt.Errorf("%w: %v", domain.ErrEngineUnavailable, err))
	}

	// Se a adocao falhar, o filho morreria orfao em um crash nosso: melhor
	// derrubar agora e reportar que esconder um vazamento de 1-3 GB.
	if err := assignJob(job, cmd); err != nil {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
		closeJob(job)
		return 0, "", domain.Wrap("whisper.Start",
			"nao foi possivel colocar o processo filho no Job Object", err)
	}

	s.gen++
	gen = s.gen
	s.cmd, s.job, s.tail = cmd, job, tail
	s.exited = make(chan struct{})
	s.status.Running = false
	s.status.PID = cmd.Process.Pid
	s.status.Endpoint = endpoint
	s.status.ModelID = string(s.opts.ModelID)
	s.status.LastError = ""

	go s.watch(gen, cmd, s.exited)
	return gen, endpoint, nil
}

// awaitReady espera o /health responder e marca o motor como pronto. Roda com
// os locks soltos: a espera leva de 1 s (small em SSD) a ~10 s
// (large-v3-turbo em disco frio).
func (s *Supervisor) awaitReady(ctx context.Context, gen uint64, endpoint string) error {
	s.mu.Lock()
	if s.gen != gen {
		s.mu.Unlock()
		return domain.Wrap("whisper.Start",
			"o motor foi substituido durante o boot", domain.ErrEngineUnavailable)
	}
	wctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	s.cancelReady = cancel
	timeout := s.opts.StartupTimeout
	exited := s.exited
	s.mu.Unlock()
	defer cancel()

	healthErr := s.waitHealthy(wctx, endpoint, timeout, exited)

	s.mu.Lock()
	s.cancelReady = nil
	if s.gen != gen {
		// Outra operacao ja trocou o processo: o resultado desta espera nao
		// diz nada sobre o motor atual.
		s.mu.Unlock()
		return nil
	}
	if healthErr != nil {
		detail := s.tail.String()
		cmd, job, exited := s.cmd, s.job, s.exited
		s.stopping = true
		s.mu.Unlock()

		s.terminate(cmd, job, exited)

		s.mu.Lock()
		s.clearProcessLocked()
		hint := "o motor nao respondeu ao /health dentro de " + timeout.String()
		if errors.Is(healthErr, errProcessExited) {
			hint = "o processo do motor terminou antes de ficar pronto"
		}
		if detail != "" {
			hint += "; ultima saida do processo: " + detail
		}
		s.status.LastError = hint
		s.mu.Unlock()
		return domain.Wrap("whisper.Start", hint, domain.ErrEngineUnavailable)
	}

	s.status.Running = true
	onReady, st := s.opts.OnReady, s.status
	s.mu.Unlock()

	if onReady != nil {
		onReady(st)
	}
	return nil
}

// watch espera a saida do processo e decide se reinicia.
//
// Fecha s.exited ANTES de pegar qualquer lock: o Stop espera nesse canal
// segurando opMu, e inverter a ordem travaria os dois.
func (s *Supervisor) watch(gen uint64, cmd *exec.Cmd, exited chan struct{}) {
	waitErr := cmd.Wait()
	close(exited)

	s.mu.Lock()
	if s.gen != gen || s.stopping {
		// Substituido ou encerrado de proposito: nada a fazer.
		s.mu.Unlock()
		return
	}
	detail := s.tail.String()
	s.status.Running = false
	reason := "o processo do motor terminou"
	if waitErr != nil {
		reason = "o processo do motor terminou: " + waitErr.Error()
	}
	if detail != "" {
		reason += "; ultima saida: " + detail
	}
	s.status.LastError = reason
	s.mu.Unlock()

	// Se outra operacao esta em curso (Stop, SwitchModel), ela e a dona do
	// estado: nao concorrer com ela.
	if !s.opMu.TryLock() {
		return
	}
	defer s.opMu.Unlock()

	s.mu.Lock()
	if s.gen != gen || s.stopping {
		s.mu.Unlock()
		return
	}
	s.clearProcessLocked()
	s.mu.Unlock()

	s.restart(gen)
}

// restart tenta subir o motor de novo, com backoff exponencial, ate
// MaxRestarts. Pressupoe opMu travado.
func (s *Supervisor) restart(gen uint64) {
	backoff := 500 * time.Millisecond
	for {
		s.mu.Lock()
		if s.stopping || s.gen != gen {
			s.mu.Unlock()
			return
		}
		if s.status.Restarts >= s.opts.MaxRestarts {
			s.status.LastError += fmt.Sprintf(
				" (desisti depois de %d reinicios)", s.status.Restarts)
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()

		time.Sleep(backoff)
		if backoff < 10*time.Second {
			backoff *= 2
		}

		s.mu.Lock()
		if s.stopping {
			s.mu.Unlock()
			return
		}
		s.status.Restarts++
		newGen, endpoint, err := s.spawnLocked()
		s.mu.Unlock()
		if err != nil {
			s.mu.Lock()
			s.status.LastError = err.Error()
			s.mu.Unlock()
			continue
		}

		if err := s.awaitReady(context.Background(), newGen, endpoint); err == nil {
			return
		}
		gen = newGen
	}
}

// Stop implementa ports.EngineSupervisor. Idempotente.
func (s *Supervisor) Stop(ctx context.Context) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	return s.stop(ctx)
}

func (s *Supervisor) stop(context.Context) error {
	s.mu.Lock()
	s.stopping = true
	if s.cmd == nil {
		s.mu.Unlock()
		return nil
	}
	cmd, job, exited := s.cmd, s.job, s.exited
	if s.cancelReady != nil {
		s.cancelReady()
	}
	s.mu.Unlock()

	s.terminate(cmd, job, exited)

	s.mu.Lock()
	s.clearProcessLocked()
	s.mu.Unlock()
	return nil
}

// terminate derruba o processo e espera a saida com teto.
//
// No Windows, fechar o Job Object com KILL_ON_JOB_CLOSE mata a arvore inteira;
// o Kill em seguida e redundante e pode falhar com "process already finished",
// o que e esperado e ignorado.
func (s *Supervisor) terminate(cmd *exec.Cmd, job uintptr, exited <-chan struct{}) {
	closeJob(job)
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	select {
	case <-exited:
		return
	case <-time.After(stopGrace):
	}
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	select {
	case <-exited:
	case <-time.After(stopGrace):
		// Nao saiu. Seguir adiante e melhor que travar o app no encerramento;
		// no Windows o Job Object ja garantiu que ele morre com a gente.
	}
}

// clearProcessLocked zera o estado do processo. Pressupoe s.mu travado.
func (s *Supervisor) clearProcessLocked() {
	s.cmd = nil
	s.job = 0
	s.exited = nil
	s.status.Running = false
	s.status.PID = 0
}

// SwitchModel implementa ports.EngineSupervisor reiniciando o processo.
func (s *Supervisor) SwitchModel(ctx context.Context, id domain.ModelID) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()

	if err := s.stop(ctx); err != nil {
		return err
	}
	s.mu.Lock()
	s.opts.ModelID = id
	// Recalcula o caminho do .bin: sem isso o proximo Start subiria o --model do
	// modelo ANTERIOR.
	if s.opts.ResolveModelPath != nil {
		s.opts.ModelPath = s.opts.ResolveModelPath(id)
	}
	// Uma troca de modelo pedida pelo usuario zera o orcamento do watchdog: o
	// limite existe para nao insistir em um modelo quebrado, e este e outro.
	s.status.Restarts = 0
	s.mu.Unlock()

	return s.start(ctx)
}

// Status implementa ports.EngineSupervisor.
func (s *Supervisor) Status() ports.EngineStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

// buildArgs monta a linha de comando do whisper-server.
//
// Mantida separada e pura para ser testavel sem executar nada: e aqui que
// moram as decisoes de aceleracao e de idioma.
//
// ATENCAO: o conjunto exato de flags do whisper-server varia entre releases do
// whisper.cpp. Aqui ficam apenas as que sao estaveis ha varias versoes
// (--model, --host, --port, --threads, --language, --no-gpu). Qualquer outra
// deve ser verificada contra o binario distribuido antes de entrar, e o
// caminho sem recompilar e ExtraArgs. Ver docs/RISCOS.md, R-11.
func (s *Supervisor) buildArgs(port int) []string {
	args := []string{
		"--model", filepath.Clean(s.opts.ModelPath),
		"--host", s.opts.Host,
		"--port", fmt.Sprint(port),
	}
	if s.opts.Language != "" {
		args = append(args, "--language", s.opts.Language)
	}
	if s.opts.Threads > 0 {
		args = append(args, "--threads", fmt.Sprint(s.opts.Threads))
	}
	if s.opts.BeamSize > 0 {
		args = append(args, "--beam-size", fmt.Sprint(s.opts.BeamSize))
	}
	if s.opts.GPU == "off" {
		// As outras opcoes nao viram flag: o binario escolhe o backend
		// disponivel, e a escolha de GPU e feita pelo PACOTE baixado (ver
		// docs/RELEASE.md).
		args = append(args, "--no-gpu")
	}
	return append(args, s.opts.ExtraArgs...)
}

// errProcessExited marca a espera interrompida porque o processo filho morreu.
// Distinguir isso de "nao respondeu" importa para o usuario: um binario que
// nem sobe nao deve custar os 20 s do timeout de boot.
var errProcessExited = errors.New("o processo do motor terminou antes de ficar pronto")

// waitHealthy consulta /health em intervalos curtos ate passar, o processo
// morrer, ou estourar o timeout. O whisper-server carrega o modelo antes de
// abrir a porta, e isso leva de 1 s (small em SSD) a ~10 s (large-v3-turbo em
// disco frio) — por isso o timeout e generoso, e por isso vigiar a morte do
// processo e necessario para nao esperar tudo isso em vao.
func (s *Supervisor) waitHealthy(ctx context.Context, endpoint string, timeout time.Duration, exited <-chan struct{}) error {
	s.mu.Lock()
	health := s.opts.Health
	s.mu.Unlock()
	if health == nil {
		return domain.Wrap("whisper.waitHealthy",
			"verificador de saude nao injetado", domain.ErrEngineUnavailable)
	}

	deadline := time.Now().Add(timeout)
	backoff := 50 * time.Millisecond
	for {
		if err := health(ctx, endpoint); err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return domain.Wrap("whisper.waitHealthy",
				"o motor nao ficou pronto em "+timeout.String(), domain.ErrEngineUnavailable)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-exited:
			return errProcessExited
		case <-time.After(backoff):
		}
		if backoff < time.Second {
			backoff *= 2
		}
	}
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
