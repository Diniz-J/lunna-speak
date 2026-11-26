package config

import (
	"path/filepath"
	"testing"
)

// A ORDEM DE BUSCA DO MOTOR, testada controlando os dois diretorios.
//
// Por que um teste interno: so a funcao nao exportada aceita os dois
// diretorios e o teste de existencia. Pela API publica, o diretorio do
// executavel e o que `os.Executable` diz, e isso nao se finge -- foi
// exatamente o que fez a primeira versao desta regra passar nos testes e
// falhar na maquina do usuario, onde `go run ./cmd/lunnactl doctor` procurava
// o motor dentro do diretorio temporario do go-build.
//
// POR QUE OS DIRETORIOS VEM DE t.TempDir(), e nao de literais como "/app":
// no Windows, um caminho que comeca com "\" e nao traz letra de unidade NAO e
// absoluto, e filepath.Join("/app", ...) produz exatamente isso. A primeira
// versao deste arquivo usava literais, passou em Linux e reprovou no runner do
// Windows -- o mesmo ponto cego que o `GOOS=windows` no vet nao fecha, porque
// e diferenca de comportamento em execucao, nao de compilacao.

const bin = "whisper-server.exe"

// existeSo devolve um teste de existencia que diz "sim" apenas para os
// caminhos listados.
func existeSo(caminhos ...string) func(string) bool {
	set := make(map[string]bool, len(caminhos))
	for _, c := range caminhos {
		set[c] = true
	}
	return func(p string) bool { return set[p] }
}

func motorEm(dir string) string { return filepath.Join(dir, "engine", bin) }

// doisDirs devolve dois diretorios absolutos e distintos, validos na
// plataforma que esta rodando o teste.
func doisDirs(t *testing.T) (instalacao, atual string) {
	t.Helper()
	raiz := t.TempDir()
	return filepath.Join(raiz, "instalacao"), filepath.Join(raiz, "repo")
}

// O diretorio do executavel ganha mesmo quando o corrente tambem tem um
// motor. Sem isto, um app instalado aberto de dentro de um repositorio
// passaria a usar o binario do repositorio -- outra versao, com outras flags.
func TestEnginePathEmPrefereODiretorioDoExecutavel(t *testing.T) {
	dirExe, dirAtual := doisDirs(t)
	instalado, repo := motorEm(dirExe), motorEm(dirAtual)

	got := enginePathEm(dirExe, dirAtual, bin, existeSo(instalado, repo))

	if got != instalado {
		t.Errorf("deveria preferir o do executavel (%q), veio %q", instalado, got)
	}
}

// O diretorio corrente entra SO quando o do executavel nao tem o motor. E o
// caso do desenvolvimento: `go run` compila para um temporario, e o engine\
// esta na raiz do repositorio, que e o diretorio corrente.
func TestEnginePathEmCaiParaODiretorioCorrente(t *testing.T) {
	dirExe, dirAtual := doisDirs(t)
	repo := motorEm(dirAtual)

	got := enginePathEm(dirExe, dirAtual, bin, existeSo(repo))

	if got != repo {
		t.Errorf("deveria achar o motor do diretorio corrente (%q), veio %q", repo, got)
	}
}

// Sem motor em nenhum dos dois, devolve o caminho do diretorio do executavel.
// E o que o erro vai nomear, e ele tem de apontar para onde o motor deveria
// estar -- nao para o diretorio de onde alguem chamou o app.
func TestEnginePathEmSemMotorNomeiaOLugarDaInstalacao(t *testing.T) {
	dirExe, dirAtual := doisDirs(t)

	got := enginePathEm(dirExe, dirAtual, bin, existeSo())

	if quer := motorEm(dirExe); got != quer {
		t.Errorf("sem motor deveria nomear %q, veio %q", quer, got)
	}
}

// Diretorio corrente vazio (os.Getwd falhou) nao inventa caminho relativo: o
// filepath.Join de "" com "engine" daria "engine/whisper-server.exe", um
// caminho relativo que o exec resolveria contra o cwd do processo -- de novo
// dependendo de como o app foi aberto, que e o que esta regra evita.
func TestEnginePathEmSemDiretorioCorrenteNaoGeraCaminhoRelativo(t *testing.T) {
	dirExe, _ := doisDirs(t)

	// A montagem importa: o motor NAO existe no diretorio do executavel (senao
	// a funcao devolve ali e a guarda nunca e alcancada -- foi assim que a
	// primeira versao deste teste passou com a guarda removida), e existe no
	// caminho relativo que o filepath.Join do diretorio vazio produziria.
	relativo := filepath.Join("", "engine", bin)

	got := enginePathEm(dirExe, "", bin, existeSo(relativo))

	if !filepath.IsAbs(got) {
		t.Errorf("o caminho tem de ser absoluto, veio %q", got)
	}
	if quer := motorEm(dirExe); got != quer {
		t.Errorf("deveria ficar no diretorio do executavel (%q), veio %q", quer, got)
	}
}
