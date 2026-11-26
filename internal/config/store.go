package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/Diniz-J/lunna-speak/internal/domain"
)

// FileName e o nome do arquivo dentro do diretorio de dados.
const FileName = "config.json"

// EnvPrefix e o prefixo dos overrides por variavel de ambiente.
// O caminho da chave usa "_" como separador e maiusculas:
//
//	LUNNA_HOTKEYS_DICTATE=ctrl+shift+d
//	LUNNA_MODEL_ACTIVE=ggml-large-v3-turbo
//	LUNNA_LOG_LEVEL=debug
const EnvPrefix = "LUNNA_"

// Store carrega e salva a configuracao de forma atomica e thread-safe.
//
// Contrato:
//   - Load nunca falha por arquivo ausente: devolve Default() e marca
//     Created = true, para que o app suba na primeira execucao.
//   - Arquivo corrompido NAO e sobrescrito automaticamente: o erro e
//     retornado, o app sobe com os padroes e a UI oferece "restaurar padroes".
//     Apagar a configuracao do usuario em silencio seria perda de dado.
//   - Save escreve em um temporario de nome unico e renomeia (os.Rename e
//     atomico no mesmo volume, inclusive no NTFS), de modo que uma queda no
//     meio da escrita nunca deixa um JSON truncado. Escritas concorrentes sao
//     serializadas por saveMu.
type Store struct {
	mu   sync.RWMutex
	path string
	cur  Config
	// saveMu serializa as escritas de Save ponta a ponta: duas chamadas
	// concorrentes nunca disputam o mesmo arquivo temporario nem deixam cur
	// inconsistente com o disco. Separado de mu para nao bloquear Current()
	// durante a escrita.
	saveMu sync.Mutex
}

// NewStore cria o Store apontando para dir/config.json.
func NewStore(dir string) *Store {
	return &Store{path: filepath.Join(dir, FileName), cur: Default()}
}

// Path devolve o caminho do arquivo em uso.
func (s *Store) Path() string { return s.path }

// LoadResult descreve o que aconteceu no Load.
type LoadResult struct {
	Config Config
	// UsedDefaults indica que o arquivo NAO EXISTIA e os padroes foram
	// usados. Nao significa que algo foi gravado: Load nunca escreve.
	//
	// O nome antigo era `Created`, e os dois lugares que o reportavam viraram
	// mentira por causa dele -- o log do boot dizia `config_criada=true` e o
	// `lunnactl config` dizia `criado agora: true`, sobre um arquivo que nunca
	// foi criado. Quem fosse procurar o arquivo nao o acharia e duvidaria do
	// disco. O arquivo passa a existir quando alguem salva (pela tela de
	// configuracoes ou por Store.Save), e nao por ter aberto o app.
	UsedDefaults bool
	// Migrated indica que o arquivo tinha versao antiga e foi migrado.
	Migrated bool
}

// Load le o arquivo, aplica os overrides de ambiente e valida.
func (s *Store) Load() (LoadResult, error) {
	cfg := Default()
	// res.Config comeca com padroes independentes: qualquer retorno por erro
	// entrega uma config valida, para um caller que ignore o err nao rodar com
	// zero-value (SampleRate=0 etc.). O sucesso sobrescreve com a config lida.
	res := LoadResult{Config: Default()}

	data, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		res.UsedDefaults = true
	case err != nil:
		return res, domain.Wrap("config.Load", "nao foi possivel ler o arquivo de configuracao", err)
	default:
		// Decodifica sobre os padroes: chaves ausentes no arquivo mantem o
		// valor de fabrica, o que torna o arquivo compativel para frente.
		if err := json.Unmarshal(data, &cfg); err != nil {
			return res, domain.Wrap("config.Load", "configuracao corrompida; usando padroes", err)
		}
		if cfg.Version < Version {
			cfg = migrate(cfg)
			res.Migrated = true
		}
	}

	ApplyEnv(&cfg, os.Environ())
	if err := cfg.Validate(); err != nil {
		return res, err
	}

	s.mu.Lock()
	s.cur = cfg
	s.mu.Unlock()

	res.Config = cfg
	return res, nil
}

// Current devolve a ultima configuracao valida carregada.
func (s *Store) Current() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cur
}

// Save valida e grava atomicamente.
func (s *Store) Save(cfg Config) error {
	cfg.Version = Version
	if err := cfg.Validate(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return domain.Wrap("config.Save", "nao foi possivel serializar a configuracao", err)
	}
	data = append(data, '\n')

	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return domain.Wrap("config.Save", "nao foi possivel criar o diretorio de dados", err)
	}

	// Serializa as escritas concorrentes: cada Save grava em um temporario
	// proprio (nome unico via CreateTemp) e o rename, atomico no mesmo volume,
	// promove o arquivo inteiro de uma vez. Sem isso, duas escritas no mesmo
	// ".tmp" fixo poderiam se intercalar e um rename promoveria lixo truncado.
	s.saveMu.Lock()
	defer s.saveMu.Unlock()

	tmp, err := os.CreateTemp(dir, FileName+".*.tmp")
	if err != nil {
		return domain.Wrap("config.Save", "nao foi possivel criar o arquivo temporario", err)
	}
	tmpName := tmp.Name()
	// Em qualquer saida por erro, remove o temporario (apos um rename bem
	// sucedido o arquivo ja nao existe e o Remove e um no-op ignorado).
	defer func() { _ = os.Remove(tmpName) }()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return domain.Wrap("config.Save", "nao foi possivel gravar o arquivo temporario", err)
	}
	if err := tmp.Close(); err != nil {
		return domain.Wrap("config.Save", "nao foi possivel finalizar o arquivo temporario", err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return domain.Wrap("config.Save", "nao foi possivel substituir o arquivo de configuracao", err)
	}

	s.mu.Lock()
	s.cur = cfg
	s.mu.Unlock()
	return nil
}

// migrate converte configuracoes de versoes anteriores. Hoje so existe a
// versao 1; a funcao existe para que o primeiro bump tenha onde morar.
func migrate(c Config) Config {
	c.Version = Version
	return c
}

// ApplyEnv aplica overrides de ambiente sobre cfg.
//
// Mapeamento: LUNNA_<SECAO>_<CAMPO>. Apenas os campos abaixo sao expostos; a
// lista e explicita de proposito, para que uma variavel com nome errado seja
// ignorada em vez de alterar algo inesperado. Valores invalidos sao ignorados
// aqui e pegos depois por Validate (que reporta o campo).
func ApplyEnv(cfg *Config, environ []string) {
	get := func(key string) (string, bool) {
		pref := EnvPrefix + key + "="
		for _, kv := range environ {
			if strings.HasPrefix(kv, pref) {
				return strings.TrimPrefix(kv, pref), true
			}
		}
		return "", false
	}
	setStr := func(key string, dst *string) {
		if v, ok := get(key); ok {
			*dst = v
		}
	}
	setInt := func(key string, dst *int) {
		if v, ok := get(key); ok {
			if n, err := strconv.Atoi(v); err == nil {
				*dst = n
			}
		}
	}
	setBool := func(key string, dst *bool) {
		if v, ok := get(key); ok {
			if b, err := strconv.ParseBool(v); err == nil {
				*dst = b
			}
		}
	}

	setStr("HOTKEYS_DICTATE", &cfg.Hotkeys.Dictate)
	setStr("HOTKEYS_CANCEL", &cfg.Hotkeys.Cancel)
	setStr("AUDIO_DEVICE_ID", &cfg.Audio.DeviceID)
	setStr("MODEL_ACTIVE", &cfg.Model.Active)
	setStr("MODEL_DIR", &cfg.Model.Dir)
	setStr("MODEL_LANGUAGE", &cfg.Model.Language)
	setBool("MODEL_ALLOW_DOWNLOAD", &cfg.Model.AllowDownload)
	setStr("WHISPER_BINARY_PATH", &cfg.Whisper.BinaryPath)
	setInt("WHISPER_PORT", &cfg.Whisper.Port)
	setInt("WHISPER_THREADS", &cfg.Whisper.Threads)
	setStr("WHISPER_GPU", &cfg.Whisper.GPU)
	setStr("OUTPUT_METHOD", &cfg.Output.Method)
	setStr("OUTPUT_MODE", &cfg.Output.Mode)
	setBool("HISTORY_ENABLED", &cfg.History.Enabled)
	setStr("LOG_LEVEL", &cfg.Log.Level)
	setBool("LOG_JSON", &cfg.Log.JSON)
	setStr("PATHS_DATA_DIR", &cfg.Paths.DataDir)
	setStr("PATHS_DATABASE_URL", &cfg.Paths.DatabaseURL)
}

// DataDir resolve o diretorio de dados do app.
//
// Windows: %LOCALAPPDATA%\lunna-speak (os.UserConfigDir devolve o Roaming;
// banco e modelos nao devem ir para perfil roaming, por tamanho). Em outras
// plataformas (apenas desenvolvimento e CI) usa os.UserConfigDir.
func DataDir(override string) (string, error) {
	if override != "" {
		return override, nil
	}
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		return filepath.Join(local, "lunna-speak"), nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", domain.Wrap("config.DataDir", "nao foi possivel determinar o diretorio de dados", err)
	}
	return filepath.Join(base, "lunna-speak"), nil
}

// DatabasePath resolve o caminho do SQLite dentro do diretorio de dados.
func DatabasePath(cfg Config, dataDir string) string {
	if cfg.Paths.DatabaseURL != "" {
		return cfg.Paths.DatabaseURL
	}
	return filepath.Join(dataDir, "lunna.db")
}

// ModelsDir resolve o diretorio dos modelos.
func ModelsDir(cfg Config, dataDir string) string {
	if cfg.Model.Dir != "" {
		return cfg.Model.Dir
	}
	return filepath.Join(dataDir, "models")
}

// EnginePath resolve o caminho do executavel do whisper-server.
//
// Vazio em whisper.binaryPath significa "o que veio com a instalacao":
// <diretorio do executavel>/engine/whisper-server[.exe]. O padrao nao e um
// palpite, e o layout que o proprio projeto produz -- o instalador embarca o
// motor em engine\, e e para la que scripts/fetch-whisper-server.ps1 extrai.
//
// RELATIVO AO EXECUTAVEL, NAO AO DIRETORIO CORRENTE. Um padrao dependente do
// cwd daria um app que acha o motor quando aberto de um jeito e nao acha
// quando aberto de outro -- atalho do menu iniciar, autostart no login,
// duplo clique no explorador. `go build` no repositorio deixa o exe na raiz,
// onde engine\ tambem fica, entao o desenvolvimento normal continua
// funcionando; `go run` compila para um diretorio temporario e ai e preciso
// LUNNA_WHISPER_BINARY_PATH.
//
// O diretorio de DADOS nao serve para isto, e e por isso que esta funcao nao
// recebe dataDir como as vizinhas: banco e modelos sao do usuario e crescem,
// e vao para %LOCALAPPDATA%; o motor e parte do programa instalado, tem a
// versao casada com o codigo e e substituido junto com ele.
func EnginePath(cfg Config) (string, error) {
	if cfg.Whisper.BinaryPath != "" {
		return cfg.Whisper.BinaryPath, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", domain.Wrap("config.EnginePath",
			"nao foi possivel localizar o proprio executavel para derivar o caminho do motor", err)
	}
	// os.Getwd falhando nao e motivo para falhar aqui: so desliga o segundo
	// lugar de busca, e o primeiro e o que vale em producao.
	atual, _ := os.Getwd()
	return enginePathEm(filepath.Dir(exe), atual, EngineBinaryName(), existeArquivo), nil
}

// enginePathEm e a parte decidivel de EnginePath: dois diretorios candidatos e
// um jeito de perguntar se o arquivo esta la. Separada do sistema operacional
// porque as tres regras abaixo so sao testaveis de verdade controlando os dois
// diretorios, e os.Executable nao se finge.
//
// A ORDEM NAO E ARBITRARIA:
//
//  1. o diretorio do executavel ganha sempre. E onde o instalador coloca o
//     motor, e e a unica resposta que nao depende de como o app foi aberto;
//  2. o diretorio corrente e consultado SO se o primeiro nao tem o motor.
//     Existe para o desenvolvimento: `go run` compila para um diretorio
//     temporario, e sem isto `go run ./cmd/lunnactl doctor` -- o comando que a
//     propria documentacao manda rodar -- procurava o motor dentro do
//     go-build e falhava;
//  3. nao achando em nenhum, devolve o caminho do PRIMEIRO. O erro de quem
//     tentar executa-lo nomeia o lugar onde o motor deveria estar, e nao o
//     diretorio de onde alguem por acaso chamou o app.
//
// O risco que a regra 2 carrega, e por que ele e aceitavel: numa instalacao
// com o motor no lugar, ela nunca e alcancada. Ela so entra quando a
// instalacao esta sem motor -- e ai usar um `engine\` do diretorio corrente e
// melhor que nao ditar, desde que fique visivel. Fica: o caminho devolvido e
// absoluto, e e ele que o `doctor` imprime e o log do boot registra. Quem vir
// um caminho de repositorio num app instalado sabe na hora o que aconteceu.
func enginePathEm(dirExe, dirAtual, binario string, existe func(string) bool) string {
	instalado := filepath.Join(dirExe, "engine", binario)
	if existe(instalado) {
		return instalado
	}
	// A guarda e so do vazio. "dirAtual == dirExe" nao precisa de guarda: o
	// caminho calculado seria o mesmo que existe() acabou de recusar, e um
	// os.Stat repetido nao justifica um ramo que nenhum teste consegue
	// alcancar.
	if dirAtual != "" {
		if aqui := filepath.Join(dirAtual, "engine", binario); existe(aqui) {
			return aqui
		}
	}
	return instalado
}

func existeArquivo(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// EngineBinaryName e o nome do executavel do whisper-server na plataforma
// atual.
//
// O alvo do produto e Windows. O nome sem extensao existe porque o projeto
// compila e roda os testes em Linux (ver docs/TESTES.md), e porque o
// whisper.cpp nomeia o alvo `whisper-server` em todas as plataformas.
func EngineBinaryName() string {
	if runtime.GOOS == "windows" {
		return "whisper-server.exe"
	}
	return "whisper-server"
}

// String devolve a configuracao como JSON indentado, util no diagnostico.
func (c Config) String() string {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return fmt.Sprintf("<config nao serializavel: %v>", err)
	}
	return string(b)
}
