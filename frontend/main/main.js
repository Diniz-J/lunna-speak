// Janela principal: histórico, configurações, dicionário, modelos e
// diagnóstico. Cinco abas, uma por grupo de métodos de uibridge.API.
//
// Sem framework e sem build step, por decisão de projeto (ADR-001). O que isso
// exige em troca: nada de innerHTML com dado vindo do backend. Uma transcrição
// é texto que o usuário ditou, e pode conter `<` ou `&`; tudo entra por
// textContent ou por createElement. As funções `el` e `texto` abaixo existem
// para que o caminho seguro seja também o mais curto.
import { Events, on, handshake, call } from '../shared/bridge.js';

// --- utilidades de DOM ---

/**
 * Cria um elemento. attrs aceita `class`, `text`, `data-*` e qualquer
 * atributo; filhos podem ser nós ou strings.
 */
function el(tag, attrs = {}, ...filhos) {
  const node = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (v === null || v === undefined || v === false) continue;
    if (k === 'text') { node.textContent = String(v); continue; }
    if (k === 'class') { node.className = v; continue; }
    if (k === 'onclick') { node.addEventListener('click', v); continue; }
    if (k === 'oninput') { node.addEventListener('input', v); continue; }
    if (k === 'onchange') { node.addEventListener('change', v); continue; }
    if (v === true) { node.setAttribute(k, ''); continue; }
    node.setAttribute(k, String(v));
  }
  for (const f of filhos.flat()) {
    if (f === null || f === undefined || f === false) continue;
    node.append(typeof f === 'string' ? document.createTextNode(f) : f);
  }
  return node;
}

const $ = (sel) => document.querySelector(sel);

/** Substitui o conteúdo de um nó. */
function trocar(node, ...filhos) {
  node.replaceChildren(...filhos.flat().filter(Boolean));
}

/** Formata bytes para leitura humana. */
function formatarBytes(n) {
  if (!n || n < 0) return '—';
  const u = ['B', 'KB', 'MB', 'GB'];
  let i = 0;
  let v = n;
  while (v >= 1024 && i < u.length - 1) { v /= 1024; i++; }
  return `${v.toFixed(i === 0 ? 0 : 1)} ${u[i]}`;
}

/** Formata um RFC3339 no fuso local, curto. */
function formatarData(iso) {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso ?? '—';
  return d.toLocaleString('pt-BR', { dateStyle: 'short', timeStyle: 'short' });
}

/**
 * Mostra uma mensagem na barra de status.
 *
 * O texto vem do backend quando é erro: por contrato, `SessionError.message`
 * já chega em pt-BR pronto para exibir, e o frontend não escreve texto de erro
 * próprio (ver frontend/README.md).
 */
function avisar(texto, tipo = 'info') {
  const barra = $('#status-bar');
  if (!barra) return;
  barra.dataset.tipo = tipo;
  barra.textContent = texto;
  barra.hidden = !texto;
}

/** Extrai a mensagem exibível de um erro vindo da ponte. */
function mensagemDeErro(err) {
  if (!err) return 'operação falhou';
  if (typeof err === 'string') return err;
  return err.message || String(err);
}

// --- abas ---

const abas = ['history', 'settings', 'dictionary', 'models', 'diagnostics'];

/** Renderizadores por aba, preenchidos abaixo. */
const render = {};

function mostrarAba(nome) {
  for (const a of abas) {
    const painel = document.getElementById(`tab-${a}`);
    const botao = document.querySelector(`.tabs button[data-tab="${a}"]`);
    if (painel) painel.hidden = a !== nome;
    if (botao) botao.setAttribute('aria-selected', String(a === nome));
  }
  // Recarrega ao entrar, em vez de manter cache: estas telas são pequenas e
  // dado velho aqui (um modelo que terminou de baixar, um termo que outra
  // janela salvou) é pior que uma consulta a mais.
  render[nome]?.();
}

function ligarAbas() {
  for (const b of document.querySelectorAll('.tabs button')) {
    b.addEventListener('click', () => mostrarAba(b.dataset.tab));
  }
}

// --- aba: histórico ---

let buscaHistorico = '';
let paginaHistorico = 0;
const PAGINA = 50;

render.history = async () => {
  const painel = $('#tab-history');
  const busca = el('input', {
    type: 'search',
    id: 'history-search',
    placeholder: 'buscar no histórico',
    value: buscaHistorico,
    'aria-label': 'buscar no histórico',
  });
  // Debounce: cada tecla dispara uma consulta ao SQLite, e com LIKE em
  // histórico grande isso aparece.
  let timer;
  busca.addEventListener('input', () => {
    clearTimeout(timer);
    timer = setTimeout(() => {
      buscaHistorico = busca.value;
      paginaHistorico = 0;
      render.history();
    }, 200);
  });

  const lista = el('div', { id: 'history-list', class: 'lista' });
  trocar(painel, el('div', { class: 'barra-filtro' }, busca), lista);

  try {
    const itens = (await call.listHistory(buscaHistorico, PAGINA, paginaHistorico * PAGINA)) ?? [];
    if (itens.length === 0) {
      trocar(lista, el('p', { class: 'vazio', text: buscaHistorico ? 'nada encontrado' : 'nenhum ditado ainda' }));
      return;
    }
    trocar(lista, itens.map(linhaHistorico));
  } catch (err) {
    trocar(lista, el('p', { class: 'erro', text: mensagemDeErro(err) }));
  }
};

function linhaHistorico(h) {
  const meta = [
    formatarData(h.createdAt),
    h.modelId,
    h.mode === 'prompt' ? 'prompt' : null,
    h.appName || null,
    h.latencyMs ? `${h.latencyMs} ms` : null,
    h.injected === false ? 'não colado' : null,
  ].filter(Boolean).join(' · ');

  return el('article', { class: 'item', 'data-id': h.id },
    // textContent: a transcrição é texto do usuário e pode conter < ou &.
    el('p', { class: 'texto', text: h.text }),
    el('div', { class: 'meta' },
      el('span', { text: meta }),
      el('span', { class: 'acoes' },
        el('button', {
          class: 'link',
          text: 'colar de novo',
          onclick: async () => {
            try {
              await call.pasteAgain(h.id);
              avisar('texto colado na janela em foco', 'ok');
            } catch (err) {
              avisar(mensagemDeErro(err), 'erro');
            }
          },
        }),
        el('button', {
          class: 'link perigo',
          text: 'excluir',
          onclick: async () => {
            try {
              await call.deleteHistory(h.id);
              render.history();
            } catch (err) {
              avisar(mensagemDeErro(err), 'erro');
            }
          },
        }),
      ),
    ),
  );
}

// --- aba: configurações ---

/**
 * Campos da tela de configurações.
 *
 * Declarativo de propósito: o caminho (`path`) é o mesmo da config em
 * docs/CONFIG.md, e é dele que sai o patch parcial enviado ao SetConfig. Um
 * formulário escrito à mão exigiria manter dois mapeamentos em sincronia.
 */
const CAMPOS = [
  { secao: 'Atalhos', path: 'hotkeys.dictate', rotulo: 'Ditar (push-to-talk)', tipo: 'hotkey' },
  { secao: 'Atalhos', path: 'hotkeys.cancel', rotulo: 'Cancelar', tipo: 'hotkey' },
  { secao: 'Áudio', path: 'audio.deviceId', rotulo: 'Microfone', tipo: 'device' },
  { secao: 'Áudio', path: 'audio.minSegmentMillis', rotulo: 'Fala mínima (ms)', tipo: 'number' },
  { secao: 'Áudio', path: 'audio.maxSegmentSeconds', rotulo: 'Fala máxima (s)', tipo: 'number' },
  { secao: 'Transcrição', path: 'model.language', rotulo: 'Idioma', tipo: 'text' },
  { secao: 'Transcrição', path: 'whisper.threads', rotulo: 'Threads (0 = automático)', tipo: 'number' },
  { secao: 'Transcrição', path: 'whisper.beamSize', rotulo: 'Beam size (0 = greedy)', tipo: 'number' },
  { secao: 'Transcrição', path: 'whisper.gpu', rotulo: 'GPU', tipo: 'select', opcoes: ['auto', 'off', 'cuda', 'vulkan'] },
  { secao: 'Saída', path: 'output.method', rotulo: 'Entrega', tipo: 'select', opcoes: ['paste', 'type'] },
  { secao: 'Saída', path: 'output.restoreClipboard', rotulo: 'Restaurar o clipboard depois de colar', tipo: 'bool' },
  { secao: 'Saída', path: 'output.restoreDelayMillis', rotulo: 'Espera antes de restaurar (ms)', tipo: 'number' },
  { secao: 'Histórico', path: 'history.enabled', rotulo: 'Guardar histórico', tipo: 'bool' },
  { secao: 'Histórico', path: 'history.retentionDays', rotulo: 'Retenção (dias, 0 = para sempre)', tipo: 'number' },
  { secao: 'Janela', path: 'ui.startMinimized', rotulo: 'Iniciar minimizado', tipo: 'bool' },
];

function lerCaminho(obj, path) {
  return path.split('.').reduce((o, k) => (o == null ? undefined : o[k]), obj);
}

/** Monta o objeto aninhado de um caminho: "a.b" + v => {a:{b:v}}. */
function patchDeCaminho(path, valor) {
  const partes = path.split('.');
  const raiz = {};
  let no = raiz;
  partes.forEach((p, i) => {
    if (i === partes.length - 1) no[p] = valor;
    else { no[p] = {}; no = no[p]; }
  });
  return raiz;
}

/** Mescla patches de caminhos diferentes em um só objeto. */
function fundirPatches(patches) {
  const out = {};
  const fundir = (base, extra) => {
    for (const [k, v] of Object.entries(extra)) {
      if (v && typeof v === 'object' && !Array.isArray(v) && base[k] && typeof base[k] === 'object') {
        fundir(base[k], v);
      } else {
        base[k] = v;
      }
    }
  };
  for (const p of patches) fundir(out, p);
  return out;
}

render.settings = async () => {
  const painel = $('#tab-settings');
  trocar(painel, el('p', { class: 'vazio', text: 'carregando…' }));

  let cfg;
  let dispositivos = [];
  try {
    cfg = await call.getConfig();
  } catch (err) {
    trocar(painel, el('p', { class: 'erro', text: mensagemDeErro(err) }));
    return;
  }
  try {
    dispositivos = (await call.listDevices()) ?? [];
  } catch {
    // Enumeração falha em build sem a tag malgo, e isso não deve impedir
    // editar o resto. O campo cai para texto livre.
    dispositivos = [];
  }

  const form = el('form', { id: 'settings-form' });
  const controles = new Map();
  let secaoAtual = null;
  let grupo = null;

  for (const campo of CAMPOS) {
    if (campo.secao !== secaoAtual) {
      secaoAtual = campo.secao;
      grupo = el('fieldset', {}, el('legend', { text: secaoAtual }));
      form.append(grupo);
    }
    const valor = lerCaminho(cfg, campo.path);
    const id = `cfg-${campo.path.replace(/\./g, '-')}`;
    const controle = controleDeCampo(campo, valor, id, dispositivos);
    controles.set(campo.path, { campo, controle });

    if (campo.tipo === 'bool') {
      grupo.append(el('label', { class: 'linha-bool', for: id }, controle, campo.rotulo));
    } else {
      const linha = el('label', { class: 'linha', for: id },
        el('span', { text: campo.rotulo }), controle);
      if (campo.tipo === 'hotkey') {
        linha.append(el('button', {
          type: 'button',
          class: 'link',
          text: 'testar',
          'data-test-hotkey': campo.path,
          onclick: async () => {
            const combo = controle.value.trim();
            if (!combo) { avisar('informe um atalho antes de testar', 'erro'); return; }
            try {
              await call.testHotkey(combo);
              avisar(`${combo} está livre`, 'ok');
            } catch (err) {
              avisar(mensagemDeErro(err), 'erro');
            }
          },
        }));
      }
      grupo.append(linha);
    }
  }

  form.append(el('div', { class: 'acoes-form' },
    el('button', { type: 'submit', id: 'settings-save', text: 'Salvar' }),
    el('button', { type: 'button', class: 'link', text: 'Descartar', onclick: () => render.settings() }),
  ));

  form.addEventListener('submit', async (ev) => {
    ev.preventDefault();
    // Envia só o que mudou: o backend aplica patch parcial, e mandar a config
    // inteira sobrescreveria mudanças que outra janela fez enquanto esta tela
    // estava aberta.
    const patches = [];
    for (const [path, { campo, controle }] of controles) {
      const antes = lerCaminho(cfg, path);
      const agora = valorDoControle(campo, controle);
      if (agora !== antes) patches.push(patchDeCaminho(path, agora));
    }
    if (patches.length === 0) { avisar('nada mudou', 'info'); return; }

    try {
      await call.setConfig(fundirPatches(patches));
      avisar('configuração salva', 'ok');
      render.settings();
    } catch (err) {
      avisar(mensagemDeErro(err), 'erro');
    }
  });

  trocar(painel, form);
};

function controleDeCampo(campo, valor, id, dispositivos) {
  switch (campo.tipo) {
    case 'bool':
      return el('input', { type: 'checkbox', id, checked: valor === true });
    case 'number':
      return el('input', { type: 'number', id, value: valor ?? 0, step: 1 });
    case 'select':
      return el('select', { id },
        campo.opcoes.map((o) => el('option', { value: o, text: o, selected: o === valor })));
    case 'device': {
      if (dispositivos.length === 0) {
        return el('input', { type: 'text', id, value: valor ?? '', placeholder: 'padrão do sistema' });
      }
      return el('select', { id },
        el('option', { value: '', text: 'padrão do sistema', selected: !valor }),
        dispositivos.map((d) => el('option', {
          value: d.id,
          text: d.isDefault ? `${d.name} (padrão)` : d.name,
          selected: d.id === valor,
        })));
    }
    default:
      return el('input', { type: 'text', id, value: valor ?? '' });
  }
}

function valorDoControle(campo, controle) {
  if (campo.tipo === 'bool') return controle.checked;
  if (campo.tipo === 'number') return Number(controle.value);
  return controle.value;
}

// --- aba: dicionário ---

render.dictionary = async () => {
  const painel = $('#tab-dictionary');
  const lista = el('div', { id: 'terms-list', class: 'lista' });
  trocar(painel, formularioDeTermo(), lista);

  try {
    const termos = (await call.listTerms()) ?? [];
    if (termos.length === 0) {
      trocar(lista, el('p', { class: 'vazio', text: 'nenhum termo cadastrado' }));
      return;
    }
    trocar(lista, termos.map(linhaTermo));
  } catch (err) {
    trocar(lista, el('p', { class: 'erro', text: mensagemDeErro(err) }));
  }
};

function formularioDeTermo() {
  const termo = el('input', { type: 'text', id: 'term-input', placeholder: 'termo (ex.: Kubernetes)', 'aria-label': 'termo' });
  const variantes = el('input', {
    type: 'text',
    id: 'term-variants',
    placeholder: 'variantes separadas por vírgula (ex.: cubernetes, kubernets)',
    'aria-label': 'variantes',
  });
  const form = el('form', { id: 'term-form', class: 'barra-filtro' }, termo, variantes,
    el('button', { type: 'submit', text: 'Adicionar' }));

  form.addEventListener('submit', async (ev) => {
    ev.preventDefault();
    const t = termo.value.trim();
    if (!t) return;
    try {
      await call.upsertTerm({
        id: 0,
        term: t,
        variants: variantes.value.split(',').map((v) => v.trim()).filter(Boolean),
        weight: 1,
        enabled: true,
      });
      termo.value = '';
      variantes.value = '';
      render.dictionary();
    } catch (err) {
      avisar(mensagemDeErro(err), 'erro');
    }
  });
  return form;
}

function linhaTermo(t) {
  return el('article', { class: 'item', 'data-id': t.id },
    el('p', { class: 'texto', text: t.term }),
    el('div', { class: 'meta' },
      el('span', { text: t.variants?.length ? `variantes: ${t.variants.join(', ')}` : 'sem variantes' }),
      el('span', { class: 'acoes' },
        el('label', { class: 'linha-bool' },
          el('input', {
            type: 'checkbox',
            checked: t.enabled !== false,
            onchange: async (ev) => {
              try {
                await call.upsertTerm({ ...t, enabled: ev.target.checked });
              } catch (err) {
                avisar(mensagemDeErro(err), 'erro');
                ev.target.checked = !ev.target.checked;
              }
            },
          }),
          'ativo'),
        el('button', {
          class: 'link perigo',
          text: 'excluir',
          onclick: async () => {
            try {
              await call.deleteTerm(t.id);
              render.dictionary();
            } catch (err) {
              avisar(mensagemDeErro(err), 'erro');
            }
          },
        }),
      ),
    ),
  );
}

// --- aba: modelos ---

render.models = async () => {
  const painel = $('#tab-models');
  const lista = el('div', { id: 'models-list', class: 'lista' });
  trocar(painel, lista);

  try {
    const modelos = (await call.listModels()) ?? [];
    trocar(lista, modelos.map(linhaModelo));
  } catch (err) {
    trocar(lista, el('p', { class: 'erro', text: mensagemDeErro(err) }));
  }
};

const ROTULO_STATUS = {
  ready: 'pronto',
  absent: 'não baixado',
  downloading: 'baixando',
  corrupt: 'corrompido',
};

function linhaModelo(m) {
  const acoes = el('span', { class: 'acoes' });

  if (m.active) {
    acoes.append(el('span', { class: 'pill', 'data-state': 'idle', text: 'em uso' }));
  } else {
    acoes.append(el('button', {
      class: 'link',
      text: m.status === 'ready' ? 'usar' : 'baixar e usar',
      onclick: async () => {
        try {
          await call.selectModel(m.id);
          avisar(m.status === 'ready' ? 'trocando de modelo…' : 'baixando o modelo…', 'info');
        } catch (err) {
          avisar(mensagemDeErro(err), 'erro');
        }
      },
    }));
  }
  if (m.status !== 'absent' && !m.active) {
    acoes.append(el('button', {
      class: 'link perigo',
      text: 'remover',
      onclick: async () => {
        try {
          await call.removeModel(m.id);
          render.models();
        } catch (err) {
          avisar(mensagemDeErro(err), 'erro');
        }
      },
    }));
  }

  return el('article', { class: 'item', 'data-id': m.id, 'data-status': m.status },
    el('p', { class: 'texto', text: m.displayName || m.id }),
    el('div', { class: 'meta' },
      el('span', { text: `${ROTULO_STATUS[m.status] ?? m.status} · ${formatarBytes(m.sizeBytes)}` }),
      acoes,
    ),
    // Barra preenchida pelo evento model.progress. Fica no DOM desde já para
    // que o evento não precise recriar a linha inteira a cada 250 ms.
    el('progress', { class: 'progresso', id: `progress-${m.id}`, max: 100, value: 0, hidden: true }),
  );
}

// --- aba: diagnóstico ---

render.diagnostics = async () => {
  const painel = $('#tab-diagnostics');
  trocar(painel, el('p', { class: 'vazio', text: 'carregando…' }));
  try {
    const d = (await call.diagnostics()) ?? {};
    const tabela = el('dl', { id: 'diag-list', class: 'diag' });
    for (const [k, v] of Object.entries(d)) {
      tabela.append(
        el('dt', { text: k }),
        // JSON.stringify para objetos: o diagnóstico é um mapa aberto, e
        // inventar uma renderização por chave aqui só sairia de sincronia com
        // o backend. Legibilidade o bastante para colar num relato de bug.
        el('dd', { text: typeof v === 'object' && v !== null ? JSON.stringify(v) : String(v) }),
      );
    }
    trocar(painel, tabela, el('div', { class: 'acoes-form' },
      el('button', { type: 'button', text: 'Atualizar', onclick: () => render.diagnostics() }),
    ));
  } catch (err) {
    trocar(painel, el('p', { class: 'erro', text: mensagemDeErro(err) }));
  }
};

// --- eventos do backend ---

function ligarEventos() {
  on(Events.StateChanged, ({ to }) => {
    const elState = $('#state');
    if (elState) { elState.dataset.state = to; elState.textContent = to; }
  });

  on(Events.EngineStatus, ({ running, modelId, lastError }) => {
    const e = $('#engine-status');
    if (!e) return;
    e.dataset.state = running ? 'idle' : 'error';
    e.textContent = running ? `motor: ${modelId}` : `motor: ${lastError || 'parado'}`;
  });

  on(Events.TranscriptFinal, () => {
    // Só recarrega se a aba estiver visível: recarregar uma aba oculta
    // gastaria uma consulta ao banco a cada ditado sem ninguém ver.
    if (!$('#tab-history')?.hidden) render.history();
  });

  on(Events.SessionError, ({ message }) => avisar(message, 'erro'));

  on(Events.ConfigChanged, () => {
    // Outra janela salvou. Recarrega a aba aberta, não todas.
    const visivel = abas.find((a) => !document.getElementById(`tab-${a}`)?.hidden);
    if (visivel) render[visivel]?.();
  });

  on(Events.ModelProgress, (p) => {
    const barra = document.getElementById(`progress-${p.modelId}`);
    if (!barra) return;
    if (p.done || p.error) {
      barra.hidden = true;
      if (p.error) avisar(p.error, 'erro');
      if (!$('#tab-models')?.hidden) render.models();
      return;
    }
    barra.hidden = false;
    barra.value = p.bytesTotal > 0 ? Math.round((p.bytesDone / p.bytesTotal) * 100) : 0;
    barra.title = p.verifying ? 'verificando integridade' : 'baixando';
  });
}

// --- boot ---

/**
 * Inicializa a janela. Exportada para que o teste a chame depois de instalar o
 * stub da ponte, em vez de depender da ordem de carregamento do módulo.
 */
export async function iniciar() {
  ligarAbas();
  ligarEventos();

  try {
    const hs = await handshake();
    const v = $('#app-version');
    if (v) v.textContent = `${hs.appVersion} (${hs.commit})`;
  } catch (err) {
    // Divergência de protocolo é erro, não aviso: a UI mostra e para, em vez
    // de desenhar telas com payloads que não entende.
    avisar(mensagemDeErro(err), 'erro');
    return;
  }

  mostrarAba('history');
}

// Em produção o módulo é carregado pelo index.html e sobe sozinho. No teste, o
// stub define window.__LUNNA_NO_AUTOBOOT para chamar iniciar() na mão.
if (!globalThis.__LUNNA_NO_AUTOBOOT) {
  iniciar();
}
