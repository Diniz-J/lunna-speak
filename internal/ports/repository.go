package ports

import (
	"context"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/domain"
)

// HistoryQuery filtra o historico. Limit 0 usa o padrao do adaptador (50).
type HistoryQuery struct {
	Search string // substring case-insensitive no texto final
	Since  time.Time
	Limit  int
	Offset int
}

// HistoryRepository persiste as transcricoes.
//
// Contrato:
//   - Toda query e parametrizada (sem concatenacao de SQL).
//   - Append atribui o ID e devolve a entrada completa; falha de escrita NAO
//     deve impedir a colagem (o orquestrador registra em log e segue).
//   - PurgeOlderThan implementa a retencao configurada e devolve quantas
//     linhas apagou.
type HistoryRepository interface {
	Append(ctx context.Context, e domain.HistoryEntry) (domain.HistoryEntry, error)
	List(ctx context.Context, q HistoryQuery) ([]domain.HistoryEntry, error)
	Get(ctx context.Context, id int64) (domain.HistoryEntry, error)
	Delete(ctx context.Context, id int64) error
	PurgeOlderThan(ctx context.Context, cutoff time.Time) (int64, error)
}

// DictionaryRepository guarda o dicionario de termos tecnicos.
//
// Contrato:
//   - PromptFor monta o initial_prompt do whisper respeitando um orcamento de
//     caracteres (o whisper.cpp trunca em 224 tokens). Ordena por Weight
//     desc, depois UsageCount desc, e para quando o orcamento acaba. Deve ser
//     deterministico para o mesmo conjunto de termos: o benchmark depende disso.
//   - Replacements devolve as substituicoes usadas pelo pos-processamento
//     textual, indexadas pela VARIANTE em minusculas. So termos habilitados.
//     Cada valor carrega o id do termo, porque quem aplica a substituicao
//     precisa reportar depois quais foram usados (BumpUsage) -- sem o id, isso
//     exigiria uma segunda consulta para redescobrir o que a primeira ja
//     tinha.
type DictionaryRepository interface {
	List(ctx context.Context) ([]domain.Term, error)
	Upsert(ctx context.Context, t domain.Term) (domain.Term, error)
	Delete(ctx context.Context, id int64) error
	PromptFor(ctx context.Context, budgetChars int) (string, error)
	Replacements(ctx context.Context) (map[string]domain.Replacement, error)
	// BumpUsage incrementa o contador dos termos efetivamente aplicados,
	// para que o initial_prompt priorize o vocabulario real do usuario.
	BumpUsage(ctx context.Context, ids []int64) error
}
