package dictionary

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/ports"
)

// repl monta o mapa de substituicoes dando um id a cada termo, para os testes
// nao repetirem a construcao do domain.Replacement em cada caso.
func repl(pares map[string]string) map[string]domain.Replacement {
	out := make(map[string]domain.Replacement, len(pares))
	var id int64
	for v, termo := range pares {
		id++
		out[v] = domain.Replacement{TermID: id, Term: termo}
	}
	return out
}

// texto roda aplicar e devolve so o texto, para os casos que nao olham ids.
func texto(ps []pattern, in string) string {
	out, _ := aplicar(ps, in)
	return out
}

func TestCompileOrdenaVariantesMaisLongasPrimeiro(t *testing.T) {
	ps := compile(repl(map[string]string{
		"cube":        "kube",
		"cube cuttle": "kubectl",
	}))
	if len(ps) != 2 {
		t.Fatalf("len = %d", len(ps))
	}
	// Se a ordem estiver errada, "cube" come o inicio de "cube cuttle".
	got := texto(ps, "rodar cube cuttle apply")
	if got != "rodar kubectl apply" {
		t.Fatalf("got %q", got)
	}
}

func TestApplyRespeitaFronteiraDePalavra(t *testing.T) {
	ps := compile(repl(map[string]string{"go": "Go"}))
	// "algo" nao deve virar "alGo".
	if got := texto(ps, "algo em go hoje"); got != "algo em Go hoje" {
		t.Fatalf("got %q", got)
	}
}

func TestApplyIgnoraCaixa(t *testing.T) {
	ps := compile(repl(map[string]string{"terra form": "Terraform"}))
	if got := texto(ps, "aplicar Terra Form agora"); got != "aplicar Terraform agora" {
		t.Fatalf("got %q", got)
	}
}

func TestApplyNoInicioEFimDaFrase(t *testing.T) {
	ps := compile(repl(map[string]string{"cube cuttle": "kubectl"}))
	if got := texto(ps, "cube cuttle"); got != "kubectl" {
		t.Fatalf("got %q", got)
	}
	if got := texto(ps, "usar cube cuttle."); got != "usar kubectl." {
		t.Fatalf("got %q", got)
	}
}

func TestCompileEhDeterministico(t *testing.T) {
	m := repl(map[string]string{"a a": "A", "b b": "B", "c": "C", "d": "D"})
	primeiro := compile(m)
	for i := 0; i < 20; i++ {
		got := compile(m)
		for j := range got {
			if got[j].re.String() != primeiro[j].re.String() {
				t.Fatalf("ordem variou na iteracao %d, posicao %d", i, j)
			}
		}
	}
}

// --- Process: o caminho completo, com repositorio ---

// repoFalso implementa ports.DictionaryRepository com o minimo que o
// processador usa, e registra o que recebeu no BumpUsage.
type repoFalso struct {
	subs      map[string]domain.Replacement
	bumpados  []int64
	erroBump  error
	erroSubst error
	chamadas  int
}

func (r *repoFalso) List(context.Context) ([]domain.Term, error) { return nil, nil }
func (r *repoFalso) Upsert(_ context.Context, t domain.Term) (domain.Term, error) {
	return t, nil
}
func (r *repoFalso) Delete(context.Context, int64) error            { return nil }
func (r *repoFalso) PromptFor(context.Context, int) (string, error) { return "", nil }
func (r *repoFalso) Replacements(context.Context) (map[string]domain.Replacement, error) {
	r.chamadas++
	if r.erroSubst != nil {
		return nil, r.erroSubst
	}
	return r.subs, nil
}
func (r *repoFalso) BumpUsage(_ context.Context, ids []int64) error {
	r.bumpados = append(r.bumpados, ids...)
	return r.erroBump
}

func novoProcessador(r *repoFalso) *Processor { return New(r, time.Minute) }

// O que a aba Dicionario promete ao usuario: o termo errado sai certo.
func TestProcessSubstituiOTermo(t *testing.T) {
	r := &repoFalso{subs: map[string]domain.Replacement{
		"cube cuttle": {TermID: 7, Term: "kubectl"},
	}}
	out, err := novoProcessador(r).Process(context.Background(),
		domain.Transcript{Text: "rodar cube cuttle apply"}, ports.FocusTarget{})
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if out.Text != "rodar kubectl apply" {
		t.Errorf("texto = %q", out.Text)
	}
}

// O contador alimenta a prioridade do initial_prompt: so pode subir para os
// termos que REALMENTE entraram no texto.
func TestProcessContaSoOsTermosUsados(t *testing.T) {
	r := &repoFalso{subs: map[string]domain.Replacement{
		"cube cuttle": {TermID: 7, Term: "kubectl"},
		"terra form":  {TermID: 9, Term: "Terraform"},
	}}
	_, err := novoProcessador(r).Process(context.Background(),
		domain.Transcript{Text: "rodar cube cuttle apply"}, ports.FocusTarget{})
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if len(r.bumpados) != 1 || r.bumpados[0] != 7 {
		t.Errorf("deveria contar so o termo usado, contou %v", r.bumpados)
	}
}

// Texto sem nenhum termo do dicionario nao deve gerar escrita no banco.
func TestProcessSemAcertoNaoEscreveNoBanco(t *testing.T) {
	r := &repoFalso{subs: map[string]domain.Replacement{
		"cube cuttle": {TermID: 7, Term: "kubectl"},
	}}
	in := domain.Transcript{Text: "subir o ambiente de homologacao"}
	out, err := novoProcessador(r).Process(context.Background(), in, ports.FocusTarget{})
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if out.Text != in.Text {
		t.Errorf("texto nao deveria mudar: %q", out.Text)
	}
	if len(r.bumpados) != 0 {
		t.Errorf("nao deveria ter contado nada: %v", r.bumpados)
	}
}

// O MAIS IMPORTANTE DESTE ARQUIVO.
//
// O orquestrador DESCARTA o texto devolvido quando ha erro (app/cycle.go: o
// `continue` mantem o texto anterior). Entao reportar falha do contador de uso
// jogaria fora uma substituicao que deu certo, e o usuario receberia
// "cube cuttle" no editor por causa de um UPDATE que falhou.
func TestProcessNaoPerdeASubstituicaoSeOContadorFalhar(t *testing.T) {
	r := &repoFalso{
		subs:     map[string]domain.Replacement{"cube cuttle": {TermID: 7, Term: "kubectl"}},
		erroBump: errors.New("banco ocupado"),
	}
	p := novoProcessador(r)
	out, err := p.Process(context.Background(),
		domain.Transcript{Text: "rodar cube cuttle apply"}, ports.FocusTarget{})
	if err != nil {
		t.Fatalf("falha no contador nao pode virar erro de Process: %v", err)
	}
	if out.Text != "rodar kubectl apply" {
		t.Errorf("a substituicao deveria sobreviver: %q", out.Text)
	}
	// Engolida, mas nao invisivel.
	if p.erroDeContador == nil {
		t.Error("a falha deveria ficar registrada")
	}
}

// Ja ler o dicionario e outra historia: sem ele nao ha o que substituir, e o
// contrato manda devolver a entrada com o erro.
func TestProcessDevolveEntradaSeNaoConseguirLerODicionario(t *testing.T) {
	r := &repoFalso{erroSubst: errors.New("banco indisponivel")}
	in := domain.Transcript{Text: "rodar cube cuttle apply"}
	out, err := novoProcessador(r).Process(context.Background(), in, ports.FocusTarget{})
	if err == nil {
		t.Fatal("esperava erro")
	}
	if out.Text != in.Text {
		t.Errorf("deveria devolver a entrada intacta: %q", out.Text)
	}
}

// O cache existe para nao bater no banco a cada ditado; Invalidate e o que a
// UI chama ao salvar um termo.
func TestCacheEvitaConsultaERespeitaInvalidate(t *testing.T) {
	r := &repoFalso{subs: map[string]domain.Replacement{
		"cube cuttle": {TermID: 7, Term: "kubectl"},
	}}
	p := novoProcessador(r)
	in := domain.Transcript{Text: "rodar cube cuttle"}
	for i := 0; i < 3; i++ {
		if _, err := p.Process(context.Background(), in, ports.FocusTarget{}); err != nil {
			t.Fatal(err)
		}
	}
	if r.chamadas != 1 {
		t.Errorf("tres ditados deveriam ler o dicionario uma vez, leram %d", r.chamadas)
	}
	p.Invalidate()
	if _, err := p.Process(context.Background(), in, ports.FocusTarget{}); err != nil {
		t.Fatal(err)
	}
	if r.chamadas != 2 {
		t.Errorf("Invalidate deveria forcar releitura, chamadas = %d", r.chamadas)
	}
}

// Duas ocorrencias coladas compartilham o separador do meio: a fronteira de
// palavra consome o espaco, e a segunda nao casaria numa passada so.
func TestAplicarPegaOcorrenciasVizinhas(t *testing.T) {
	ps := compile(repl(map[string]string{"cube cuttle": "kubectl"}))
	got, usados := aplicar(ps, "cube cuttle cube cuttle apply")
	if got != "kubectl kubectl apply" {
		t.Errorf("got %q", got)
	}
	if len(usados) != 1 {
		t.Errorf("o termo deveria ser contado uma vez por ditado: %v", usados)
	}
}

// Um termo cuja grafia correta contem a propria variante faria o laco girar
// para sempre sem o teto de passadas.
func TestAplicarNaoEntraEmLacoInfinito(t *testing.T) {
	ps := compile(repl(map[string]string{"go": "go lang"}))
	feito := make(chan string, 1)
	go func() {
		out, _ := aplicar(ps, "escrever em go hoje")
		feito <- out
	}()
	select {
	case <-feito:
	case <-time.After(2 * time.Second):
		t.Fatal("aplicar nao terminou: laco infinito")
	}
}
