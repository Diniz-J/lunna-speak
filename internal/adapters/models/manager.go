package models

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
)

// Manager implementa ports.ModelManager sobre o sistema de arquivos local.
type Manager struct {
	dir           string
	allowDownload bool
	http          *http.Client

	// catalog e sempre Catalog em producao. E um campo, e nao a funcao
	// direta, porque os hashes do catalogo real sao preenchidos so no release
	// (ver catalog.go) e os testes do download precisam de um modelo com
	// SHA-256 conhecido. Trocado apenas por export_test.go.
	catalog func() []domain.ModelInfo

	mu          sync.Mutex
	downloading map[domain.ModelID]bool
}

var _ ports.ModelManager = (*Manager)(nil)

// NewManager cria o gerenciador. dir e criado sob demanda.
func NewManager(dir string, allowDownload bool) *Manager {
	return &Manager{
		dir:           dir,
		allowDownload: allowDownload,
		// Sem Timeout global: um modelo de 1,5 GB em conexao lenta levaria
		// mais que qualquer timeout razoavel. O controle e por ctx e por
		// ResponseHeaderTimeout, que pega o caso real de servidor travado.
		http: &http.Client{
			Transport: &http.Transport{
				ResponseHeaderTimeout: 30 * time.Second,
				IdleConnTimeout:       90 * time.Second,
			},
		},
		downloading: map[domain.ModelID]bool{},
		catalog:     Catalog,
	}
}

// lookup busca no catalogo efetivo deste Manager.
func (m *Manager) lookup(id domain.ModelID) (domain.ModelInfo, bool) {
	for _, info := range m.catalog() {
		if info.ID == id {
			return info, true
		}
	}
	return domain.ModelInfo{}, false
}

// Catalog implementa ports.ModelManager.
func (m *Manager) Catalog() []domain.ModelInfo { return m.catalog() }

// Path devolve o caminho final do arquivo de um modelo.
func (m *Manager) Path(id domain.ModelID) string {
	return filepath.Join(m.dir, string(id)+".bin")
}

func (m *Manager) partPath(id domain.ModelID) string { return m.Path(id) + ".part" }

// States implementa ports.ModelManager.
//
// Nao calcula SHA-256 aqui: hashear 1,5 GB a cada abertura da tela de
// configuracoes seria inaceitavel. O status "ready" significa "arquivo
// presente com o tamanho esperado"; a verificacao completa acontece no Ensure
// e no Verify explicito.
func (m *Manager) States(_ context.Context) ([]domain.ModelState, error) {
	out := make([]domain.ModelState, 0, len(m.catalog()))
	m.mu.Lock()
	downloading := make(map[domain.ModelID]bool, len(m.downloading))
	for k, v := range m.downloading {
		downloading[k] = v
	}
	m.mu.Unlock()

	for _, info := range m.catalog() {
		st := domain.ModelState{Info: info, Path: m.Path(info.ID), Status: domain.ModelStatusAbsent}
		switch {
		case downloading[info.ID]:
			st.Status = domain.ModelStatusDownloading
		default:
			fi, err := os.Stat(st.Path)
			switch {
			case err == nil && info.SizeBytes > 0 && fi.Size() != info.SizeBytes:
				st.Status = domain.ModelStatusCorrupt
			case err == nil:
				st.Status = domain.ModelStatusReady
			}
		}
		out = append(out, st)
	}
	return out, nil
}

// Ensure implementa ports.ModelManager.
//
// Fluxo: catalogo -> arquivo presente e verificado? devolve. Senao, baixa com
// retomada para ".part", verifica o SHA-256 e so entao renomeia. Nunca existe
// um arquivo com nome definitivo e conteudo nao verificado.
func (m *Manager) Ensure(ctx context.Context, id domain.ModelID, progress func(domain.DownloadProgress)) (string, error) {
	info, ok := m.lookup(id)
	if !ok {
		return "", domain.Wrap("models.Ensure", "modelo fora do catalogo: "+string(id), domain.ErrModelUnknown)
	}
	if info.SHA256 == "" {
		return "", domain.Wrap("models.Ensure",
			"o catalogo nao tem o SHA-256 deste modelo; o download seria inverificavel", domain.ErrModelUnknown)
	}

	final := m.Path(id)
	if _, err := os.Stat(final); err == nil {
		switch err := m.verifyFile(ctx, final, info.SHA256, progress, id); {
		case err == nil:
			return final, nil
		case errors.Is(err, domain.ErrChecksumMismatch):
			// Arquivo corrompido (download interrompido antes do .part, disco
			// com erro): apaga e baixa de novo.
			if rmErr := os.Remove(final); rmErr != nil {
				return "", domain.Wrap("models.Ensure", "nao foi possivel remover o modelo corrompido", rmErr)
			}
		default:
			return "", err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", domain.Wrap("models.Ensure", "nao foi possivel inspecionar o modelo", err)
	}

	if !m.allowDownload {
		return "", domain.Wrap("models.Ensure",
			"o download de modelos esta desabilitado na configuracao", domain.ErrDownloadForbidden)
	}
	if err := os.MkdirAll(m.dir, 0o755); err != nil {
		return "", domain.Wrap("models.Ensure", "nao foi possivel criar o diretorio de modelos", err)
	}

	m.mu.Lock()
	if m.downloading[id] {
		m.mu.Unlock()
		return "", domain.Wrap("models.Ensure", "este modelo ja esta sendo baixado", domain.ErrEngineBusy)
	}
	m.downloading[id] = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.downloading, id)
		m.mu.Unlock()
	}()

	part := m.partPath(id)

	// Retentativa com retomada: um modelo de 1,5 GB que cai em 90% nao deve
	// custar o download inteiro de novo, nem falhar o primeiro ditado do
	// usuario por um soluco de rede. Como o .part fica no disco, cada
	// tentativa continua de onde parou, e o custo de tentar e baixo.
	var ultimo error
	for tentativa := 1; tentativa <= downloadAttempts; tentativa++ {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		ultimo = m.download(ctx, info, part, progress)
		if ultimo == nil {
			break
		}
		// Erro definitivo (URL errada, 404, disco cheio, cancelamento): nao
		// adianta insistir.
		if !retryable(ultimo) {
			return "", ultimo
		}
		if tentativa < downloadAttempts {
			espera := time.Duration(tentativa) * downloadBackoff
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(espera):
			}
		}
	}
	if ultimo != nil {
		return "", ultimo
	}

	// Verifica o .part ANTES de dar a ele o nome definitivo: em nenhum
	// instante existe no disco um arquivo com nome final e conteudo nao
	// verificado, nem se o processo morrer aqui.
	if err := m.verifyFile(ctx, part, info.SHA256, progress, id); err != nil {
		if errors.Is(err, domain.ErrChecksumMismatch) {
			// O arquivo baixou inteiro e o hash nao bate: insistir baixaria o
			// mesmo conteudo errado. Apaga para a proxima tentativa comecar
			// limpa, e devolve o erro.
			_ = os.Remove(part)
		}
		return "", err
	}

	if err := os.Rename(part, final); err != nil {
		return "", domain.Wrap("models.Ensure", "nao foi possivel concluir o download", err)
	}
	return final, nil
}

// downloadAttempts e quantas vezes tentar antes de desistir. Cada tentativa
// retoma do .part, entao tres sao baratas e cobrem quedas transitorias.
const downloadAttempts = 3

// downloadBackoff e a base da espera entre tentativas (multiplicada pelo
// numero da tentativa). E var, e nao const, apenas para os testes encurtarem
// a espera: esperar 6 s de verdade triplicaria o tempo do pacote sem provar
// mais nada. Ver export_test.go.
var downloadBackoff = 2 * time.Second

// downloadBufBytes e o bloco de copia. 1 MB e grande o bastante para o custo
// por syscall desaparecer e pequeno o bastante para o ctx ser checado com
// frequencia util (o usuario cancela e a barra para na hora).
const downloadBufBytes = 1 << 20

// retryable separa falha transitoria de falha definitiva. Cancelamento e
// prazo do ctx nunca sao retentados: foi o usuario (ou o app) que desistiu.
func retryable(err error) bool {
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return false
	case errors.Is(err, domain.ErrModelUnknown), errors.Is(err, domain.ErrChecksumMismatch):
		return false
	case errors.Is(err, errPermanentHTTP):
		return false
	default:
		// Erros de rede e de I/O caem aqui.
		return true
	}
}

// errPermanentHTTP marca respostas que nao melhoram com nova tentativa
// (404, 403, URL errada no catalogo).
var errPermanentHTTP = errors.New("resposta definitiva do servidor")

// download baixa info.URL para part, retomando se o arquivo ja existir.
//
// Trata os quatro comportamentos de servidor que importam com Range:
//
//	206  retomou: continua escrevendo no fim do .part
//	200  ignorou o Range: o .part tem de ser descartado, senao o arquivo
//	     final viraria "pedaco antigo + arquivo inteiro"
//	416  o .part e maior ou igual ao arquivo remoto: descarta e recomeca
//	4xx  URL errada ou arquivo removido do servidor: erro definitivo
func (m *Manager) download(ctx context.Context, info domain.ModelInfo, part string, progress func(domain.DownloadProgress)) error {
	var retomarDe int64
	if fi, err := os.Stat(part); err == nil {
		retomarDe = fi.Size()
	} else if !errors.Is(err, fs.ErrNotExist) {
		return domain.Wrap("models.download", "nao foi possivel inspecionar o download parcial", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, info.URL, nil)
	if err != nil {
		return domain.Wrap("models.download", "URL do modelo invalida", fmt.Errorf("%w: %v", errPermanentHTTP, err))
	}
	if retomarDe > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", retomarDe))
	}

	resp, err := m.http.Do(req)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		return domain.Wrap("models.download", "nao foi possivel contatar o servidor do modelo", err)
	}
	defer func() {
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}()

	flags := os.O_CREATE | os.O_WRONLY
	switch resp.StatusCode {
	case http.StatusOK:
		if retomarDe > 0 {
			// O servidor ignorou o Range e vai mandar tudo de novo. Zerar o
			// .part e obrigatorio: sem isso o resultado seria o pedaco antigo
			// seguido do arquivo completo, com hash divergente e 500 MB de
			// trafego desperdicados para descobrir isso.
			flags |= os.O_TRUNC
			retomarDe = 0
		}
	case http.StatusPartialContent:
		flags |= os.O_APPEND
	case http.StatusRequestedRangeNotSatisfiable:
		// O .part esta do tamanho do arquivo remoto, ou maior. Nao da para
		// saber se esta correto sem hashear, e hashear aqui duplicaria o
		// trabalho de Ensure: descarta e sinaliza para tentar de novo limpo.
		if err := os.Remove(part); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return domain.Wrap("models.download", "nao foi possivel descartar o download parcial", err)
		}
		return domain.Wrap("models.download",
			"o download parcial estava invalido e foi descartado; tentando de novo", errors.New("range recusado"))
	case http.StatusNotFound, http.StatusForbidden, http.StatusUnauthorized, http.StatusGone:
		return domain.Wrap("models.download",
			"o servidor respondeu "+resp.Status+" para a URL do modelo",
			fmt.Errorf("%w: %s", errPermanentHTTP, resp.Status))
	default:
		if resp.StatusCode >= 400 {
			return domain.Wrap("models.download", "o servidor respondeu "+resp.Status, errors.New(resp.Status))
		}
	}

	// O tamanho real da transferencia manda na barra de progresso; o do
	// catalogo e so o palpite inicial, para quando o servidor nao informa
	// Content-Length. Divergencia entre os dois nao e tratada como erro aqui:
	// quem decide se o arquivo e o certo e o SHA-256, no Ensure.
	total := info.SizeBytes
	if cl := resp.ContentLength; cl > 0 {
		total = retomarDe + cl
	}

	f, err := os.OpenFile(part, flags, 0o644)
	if err != nil {
		return domain.Wrap("models.download", "nao foi possivel abrir o arquivo de download", err)
	}

	escrito, copyErr := copiarComContexto(ctx, f, resp.Body, retomarDe, total, info.ID, progress)

	// Sync antes de fechar: o Ensure renomeia logo depois, e um rename de
	// arquivo com dados ainda em cache deixaria, apos uma queda de energia, um
	// modelo com nome definitivo e conteudo truncado -- exatamente o que o
	// esquema de .part existe para impedir.
	if copyErr == nil {
		if err := f.Sync(); err != nil {
			_ = f.Close()
			return domain.Wrap("models.download", "nao foi possivel gravar o modelo em disco", err)
		}
	}
	if err := f.Close(); err != nil && copyErr == nil {
		return domain.Wrap("models.download", "nao foi possivel fechar o arquivo do modelo", err)
	}
	if copyErr != nil {
		return copyErr
	}

	if total > 0 && escrito != total {
		// Conexao cortada no meio: o .part fica, e a proxima tentativa retoma.
		return domain.Wrap("models.download",
			fmt.Sprintf("download incompleto (%d de %d bytes)", escrito, total),
			errors.New("conexao interrompida"))
	}
	return nil
}

// copiarComContexto copia src->dst reportando progresso e respeitando ctx.
// io.Copy nao serve: nao da para cancelar no meio de 1,5 GB.
func copiarComContexto(ctx context.Context, dst io.Writer, src io.Reader, jaFeito, total int64, id domain.ModelID, progress func(domain.DownloadProgress)) (int64, error) {
	buf := make([]byte, downloadBufBytes)
	feito := jaFeito
	ultimoReporte := time.Now()
	if progress != nil {
		progress(domain.DownloadProgress{ID: id, BytesDone: feito, BytesTotal: total})
	}
	for {
		if err := ctx.Err(); err != nil {
			return feito, err
		}
		n, rerr := src.Read(buf)
		if n > 0 {
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return feito, domain.Wrap("models.download", "nao foi possivel gravar o modelo", werr)
			}
			feito += int64(n)
			// 250 ms: a UI atualiza a barra sem receber 500 eventos por
			// segundo (ver a politica de backpressure em events).
			if progress != nil && time.Since(ultimoReporte) > 250*time.Millisecond {
				progress(domain.DownloadProgress{ID: id, BytesDone: feito, BytesTotal: total})
				ultimoReporte = time.Now()
			}
		}
		if rerr == io.EOF {
			if progress != nil {
				progress(domain.DownloadProgress{ID: id, BytesDone: feito, BytesTotal: total})
			}
			return feito, nil
		}
		if rerr != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return feito, ctxErr
			}
			return feito, domain.Wrap("models.download", "a transferencia foi interrompida", rerr)
		}
	}
}

// Verify implementa ports.ModelManager: recalcula o SHA-256 do arquivo.
func (m *Manager) Verify(ctx context.Context, id domain.ModelID) error {
	info, ok := m.lookup(id)
	if !ok {
		return domain.Wrap("models.Verify", "modelo fora do catalogo", domain.ErrModelUnknown)
	}
	if info.SHA256 == "" {
		return domain.Wrap("models.Verify", "SHA-256 esperado desconhecido", domain.ErrModelUnknown)
	}
	return m.verifyFile(ctx, m.Path(id), info.SHA256, nil, id)
}

// Remove implementa ports.ModelManager. Apaga tambem um ".part" pendente.
func (m *Manager) Remove(_ context.Context, id domain.ModelID) error {
	var errs []error
	for _, p := range []string{m.Path(id), m.partPath(id)} {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		return domain.Wrap("models.Remove", "nao foi possivel apagar o modelo", errors.Join(errs...))
	}
	return nil
}

// verifyFile calcula o SHA-256 de path e compara com want.
//
// Le em blocos de 4 MB e respeita ctx a cada bloco: hashear 1,5 GB leva alguns
// segundos e o usuario precisa poder cancelar.
func (m *Manager) verifyFile(ctx context.Context, path, want string, progress func(domain.DownloadProgress), id domain.ModelID) error {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return domain.Wrap("models.verify", "arquivo do modelo ausente", domain.ErrModelMissing)
		}
		return domain.Wrap("models.verify", "nao foi possivel abrir o modelo", err)
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil {
		return domain.Wrap("models.verify", "nao foi possivel medir o modelo", err)
	}
	total := fi.Size()

	h := sha256.New()
	buf := make([]byte, 4<<20)
	var done int64
	// Um evento no inicio e outro no fim, independentes do intervalo de 250
	// ms: a UI precisa saber que a fase mudou para "verificando" na hora, e
	// nao depende de o arquivo ser grande o bastante para o laco reportar.
	// Sem isto, um modelo pequeno (ou um disco rapido) terminaria a
	// verificacao sem que a tela jamais saisse de "baixando".
	report := func() {
		if progress != nil {
			progress(domain.DownloadProgress{ID: id, BytesDone: done, BytesTotal: total, Verifying: true})
		}
	}
	report()
	lastReport := time.Now()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, rerr := f.Read(buf)
		if n > 0 {
			h.Write(buf[:n])
			done += int64(n)
			if time.Since(lastReport) > 250*time.Millisecond {
				report()
				lastReport = time.Now()
			}
		}
		if rerr == io.EOF {
			report()
			break
		}
		if rerr != nil {
			return domain.Wrap("models.verify", "erro de leitura ao verificar o modelo", rerr)
		}
	}

	got := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(got, want) {
		return domain.Wrap("models.verify",
			fmt.Sprintf("SHA-256 divergente (esperado %s..., obtido %s...)", want[:min(8, len(want))], got[:8]),
			domain.ErrChecksumMismatch)
	}
	return nil
}
