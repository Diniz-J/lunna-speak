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
	}
}

// Catalog implementa ports.ModelManager.
func (m *Manager) Catalog() []domain.ModelInfo { return Catalog() }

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
	out := make([]domain.ModelState, 0, len(Catalog()))
	m.mu.Lock()
	downloading := make(map[domain.ModelID]bool, len(m.downloading))
	for k, v := range m.downloading {
		downloading[k] = v
	}
	m.mu.Unlock()

	for _, info := range Catalog() {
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
//
// TODO(impl): o download HTTP com Range e o reporte de progresso. A
// verificacao (verify) e a estrutura de retomada ja estao implementadas.
func (m *Manager) Ensure(ctx context.Context, id domain.ModelID, progress func(domain.DownloadProgress)) (string, error) {
	info, ok := Lookup(id)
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

	_ = m.partPath(id)
	return "", domain.Wrap("models.Ensure",
		"download de modelos ainda nao implementado", domain.ErrNotImplemented)
}

// Verify implementa ports.ModelManager: recalcula o SHA-256 do arquivo.
func (m *Manager) Verify(ctx context.Context, id domain.ModelID) error {
	info, ok := Lookup(id)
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
	lastReport := time.Now()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, rerr := f.Read(buf)
		if n > 0 {
			h.Write(buf[:n])
			done += int64(n)
			if progress != nil && time.Since(lastReport) > 250*time.Millisecond {
				progress(domain.DownloadProgress{ID: id, BytesDone: done, BytesTotal: total, Verifying: true})
				lastReport = time.Now()
			}
		}
		if rerr == io.EOF {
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
