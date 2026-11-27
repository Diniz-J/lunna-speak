// Janela principal: início, histórico, dicionário, modelos, configurações e
// diagnóstico. Seis abas, uma por grupo de métodos de uibridge.API.
//
// Sem framework e sem build step, por decisão de projeto (ADR-001). O que isso
// exige em troca: nada de innerHTML com dado vindo do backend. Uma transcrição
// é texto que o usuário ditou, e pode conter `<` ou `&`; tudo entra por
// textContent ou por createElement. As funções `el` e `texto` abaixo existem
// para que o caminho seguro seja também o mais curto.
import { Events, on, handshake, call } from '../shared/bridge.js';
import { icone, marca } from '../shared/icons.js';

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
function avisar(texto, tipo = 'info', { fixo = false } = {}) {
  const barra = $('#status-bar');
  if (!barra) return;
  barra.dataset.tipo = tipo;
  barra.textContent = texto;
  barra.hidden = !texto;

  clearTimeout(relogioDoAviso);
  // Erro não some sozinho, para ninguém perder o motivo; sai ao trocar de aba.
  // `fixo` é para andamento, que quem anunciou encerra. O resto é passageiro e
  // não deve ficar parado no rodapé.
  if (texto && tipo !== 'erro' && !fixo) {
    relogioDoAviso = setTimeout(() => avisar(''), AVISO_SOME_EM_MS);
  }
}

const AVISO_SOME_EM_MS = 5000;
let relogioDoAviso;
/** Id do modelo cuja troca o rodapé está acompanhando, ou null. */
let trocaDeModelo = null;

/** Extrai a mensagem exibível de um erro vindo da ponte. */
function mensagemDeErro(err) {
  if (!err) return 'operação falhou';
  if (typeof err === 'string') return err;
  return err.message || String(err);
}

// --- abas ---

const abas = ['home', 'history', 'dictionary', 'models', 'settings', 'diagnostics'];

/**
 * Subtítulo do cabeçalho, por aba.
 *
 * Existe porque a frase fixa que estava ali ("aperte o atalho em qualquer
 * janela...") repetia palavra por palavra o texto do cartão do Início, e nas
 * outras abas não dizia nada sobre a tela que o usuário estava vendo.
 */
const SUBTITULO_DA_ABA = {
  // O Início não entra aqui: o subtítulo dele é o ESTADO, montado em
  // render.home a partir do que está pronto ou faltando.
  history: 'Tudo o que passou pelo atalho. Nada saiu desta máquina.',
  dictionary: 'Palavras que a transcrição erra, e a grafia que você quer no lugar.',
  models: 'O que faz a transcrição. Baixa uma vez, roda daqui em diante sem rede.',
  settings: 'Atalho, microfone, motor e a forma como o texto chega ao cursor.',
  diagnostics: 'O estado interno, pronto para colar num relato de problema.',
};

/**
 * Título do cabeçalho, por aba.
 *
 * O Início é o único com saudação: ela é um cumprimento de chegada, e repetida
 * acima de um formulário de configurações vira ruído.
 */
const TITULO_DA_ABA = {
  // O Início tem um título próprio, abaixo: o produto em três palavras. Antes
  // era uma saudação por hora do dia, que era ideia emprestada e não dizia
  // nada sobre o app.
  home: 'Segure, fale, solte.',
  history: 'Histórico',
  dictionary: 'Dicionário',
  models: 'Modelos de voz',
  settings: 'Configurações',
  diagnostics: 'Diagnóstico',
};

/** Ícone de cada aba na barra lateral. */
const ICONE_DA_ABA = {
  home: 'inicio',
  history: 'historico',
  dictionary: 'dicionario',
  models: 'modelos',
  settings: 'configuracoes',
  diagnostics: 'diagnostico',
};

/** Renderizadores por aba, preenchidos abaixo. */
const render = {};

/**
 * Trava da navegação.
 *
 * Ligada quando o handshake reprova (versão de protocolo divergente). Sem ela
 * a UI só deixava de desenhar a PRIMEIRA aba: os botões continuavam ligados, e
 * um clique montava exatamente as telas que a janela acabou de declarar que
 * não entende. Descoberta por um teste que clicava numa aba depois da
 * divergência.
 */
let navegacaoBloqueada = false;

function bloquearNavegacao() {
  navegacaoBloqueada = true;
  for (const b of document.querySelectorAll('.tabs button')) b.disabled = true;
}

function mostrarAba(nome) {
  if (navegacaoBloqueada) return;
  // O erro era da tela que ficou para trás.
  if ($('#status-bar')?.dataset.tipo === 'erro') avisar('');
  for (const a of abas) {
    const painel = document.getElementById(`tab-${a}`);
    const botao = document.querySelector(`.tabs button[data-tab="${a}"]`);
    if (painel) painel.hidden = a !== nome;
    if (botao) botao.setAttribute('aria-selected', String(a === nome));
  }
  const titulo = $('#titulo-tela');
  if (titulo) titulo.textContent = TITULO_DA_ABA[nome] ?? '';

  const sub = $('.subtitulo');
  if (sub) sub.textContent = SUBTITULO_DA_ABA[nome] ?? '';

  // Recarrega ao entrar, em vez de manter cache: estas telas são pequenas e
  // dado velho aqui (um modelo que terminou de baixar, um termo que outra
  // janela salvou) é pior que uma consulta a mais.
  render[nome]?.();
}

function ligarAbas() {
  for (const b of document.querySelectorAll('.tabs button')) {
    // O rótulo vem do HTML e é envolvido num <span> para que a lateral
    // estreita possa escondê-lo sem esconder o ícone (ver main.css).
    const rotulo = el('span', { text: b.textContent.trim() });
    b.replaceChildren(icone(ICONE_DA_ABA[b.dataset.tab] ?? 'inicio'), rotulo);
    b.addEventListener('click', () => mostrarAba(b.dataset.tab));
  }
}

/**
 * Aplica `ui.theme` ao documento.
 *
 * "system" REMOVE o atributo em vez de escrever "system": sem atributo, quem
 * decide e a media query `prefers-color-scheme`, que e o comportamento que a
 * palavra promete. Escrever um valor desconhecido no data-theme faria o CSS
 * cair no caminho escuro e "system" passaria a significar "escuro".
 */
function aplicarTema(tema) {
  const raiz = document.documentElement;
  if (tema === 'light' || tema === 'dark') {
    raiz.dataset.theme = tema;
  } else {
    delete raiz.dataset.theme;
  }
}

/** Desenha a marca na barra lateral. */
function ligarMarca() {
  const alvo = $('#marca');
  if (alvo) alvo.prepend(marca(30));
}


// --- aba: início ---

/** Nomes legíveis das teclas, para o atalho não aparecer como "ctrl+alt+space". */
const NOME_DA_TECLA = {
  ctrl: 'Ctrl', control: 'Ctrl', alt: 'Alt', shift: 'Shift',
  win: 'Win', super: 'Win', meta: 'Win',
  space: 'Espaço', enter: 'Enter', tab: 'Tab', esc: 'Esc', escape: 'Esc',
};

/** Nome legível de uma combinação: "ctrl+alt+space" vira "Ctrl + Alt + Espaço". */
function atalhoLegivel(combo) {
  return String(combo || '')
    .split('+')
    .map((x) => x.trim())
    .filter(Boolean)
    .map((parte) => NOME_DA_TECLA[parte.toLowerCase()] ?? parte.toUpperCase())
    .join(' + ');
}

/**
 * Desenha um atalho como teclas.
 *
 * A combinação vem da config no formato do backend ("ctrl+alt+space"). Mostrar
 * isso cru obrigaria o usuário a traduzir; aqui vira Ctrl + Alt + Espaço, com
 * cada tecla desenhada como tecla.
 */
function comboDeTeclas(combo, classe = 'combo') {
  const partes = String(combo || '').split('+').map((x) => x.trim()).filter(Boolean);
  if (partes.length === 0) return el('span', { class: classe }, el('em', { text: 'nenhum atalho definido' }));

  const nos = [];
  partes.forEach((parte, i) => {
    if (i > 0) nos.push(el('span', { class: 'mais', text: '+' }));
    const chave = parte.toLowerCase();
    nos.push(el('kbd', { class: 'tecla', text: NOME_DA_TECLA[chave] ?? parte.toUpperCase() }));
  });
  return el('span', { class: classe }, nos);
}


/**
 * Um item da grade de prontidão.
 *
 * A ANATOMIA É DELIBERADA, e diferente do cartão de status comum (caixinha de
 * ícone à esquerda, pílula à direita). Aqui:
 *
 *   - um trilho colorido na borda esquerda carrega o estado. É a primeira
 *     coisa que o olho pega ao varrer a coluna, e funciona mesmo para quem
 *     está lendo só com a visão periférica;
 *   - o RÓTULO é pequeno e fica em cima; o VALOR é grande e fica embaixo. O
 *     usuário não vem aqui perguntar "o que é microfone" -- ele vem saber
 *     QUAL microfone. A hierarquia segue a pergunta, não a gramática;
 *   - a palavra do estado fica ao lado do rótulo, em caixa alta pequena, para
 *     quem precisa da palavra e não só da cor.
 */
function itemDeProntidao(nomeIcone, rotulo, valor, situacao, nivel) {
  return el('article', { class: 'prontidao-item', 'data-nivel': nivel },
    el('div', { class: 'prontidao-topo' },
      icone(nomeIcone),
      el('span', { class: 'prontidao-rotulo', text: rotulo }),
      el('span', { class: 'prontidao-situacao', text: situacao }),
    ),
    el('p', { class: 'prontidao-valor', text: valor, title: valor }),
  );
}

/** Campo de estrelas do cartão principal, em CSS. Não carrega informação. */
function ceu() {
  return el('div', { class: 'ceu', 'aria-hidden': 'true' });
}

/**
 * Tela inicial.
 *
 * O ATALHO É A PEÇA CENTRAL, e isso não é escolha de layout: a interface deste
 * app é o atalho. A janela é onde se confere o que saiu. Pôr a combinação em
 * teclas grandes no meio da tela diz, sem texto explicativo, o que o usuário
 * precisa fazer -- e é o oposto de escondê-la num rótulo pequeno ao lado de um
 * desenho decorativo.
 *
 * Não há método novo no backend para esta tela: tudo sai de GetConfig,
 * ListModels, ListDevices e Diagnostics, que já existiam. Uma tela de resumo
 * que exigisse um endpoint próprio seria a tela ditando a API.
 */
render.home = async () => {
  const painel = $('#tab-home');
  trocar(painel, el('p', { class: 'vazio', text: 'carregando…' }));

  let cfg, modelos, dispositivos, diag;
  try {
    // Em paralelo: quatro chamadas independentes. Em série, o usuário esperaria
    // a soma das quatro toda vez que voltasse para esta aba.
    [cfg, modelos, dispositivos, diag] = await Promise.all([
      call.getConfig(),
      call.listModels().catch(() => []),
      call.listDevices().catch(() => []),
      call.diagnostics().catch(() => null),
    ]);
  } catch (err) {
    trocar(painel, el('p', { class: 'erro', text: mensagemDeErro(err) }));
    return;
  }

  const ativo = (modelos ?? []).find((m) => m.active) ?? null;
  const dispositivo = (dispositivos ?? []).find((d) => d.id === (cfg?.audio?.deviceId || ''));
  const modeloPronto = ativo?.status === 'ready';
  const atalho = cfg?.hotkeys?.dictate || '';
  const motorNoAr = diag?.motor?.running === true;
  const historicoLigado = cfg?.history?.enabled !== false;

  const alternado = cfg?.hotkeys?.mode === 'toggle';
  // O título descreve o gesto, que depende do modo. Só se o Início ainda for a
  // aba aberta: esta função terminou de carregar depois de um await.
  const titulo = $('#titulo-tela');
  if (titulo && !$('#tab-home')?.hidden) {
    titulo.textContent = alternado ? 'Aperte, fale, aperte.' : TITULO_DA_ABA.home;
  }

  // O subtítulo do cabeçalho é o estado, e não uma frase fixa: é a resposta à
  // única pergunta que esta tela existe para responder.
  const sub = $('.subtitulo');
  if (sub) {
    sub.textContent = modeloPronto && atalho
      ? 'Está tudo pronto. Experimente em qualquer janela — o texto aparece onde o cursor estiver.'
      : (!atalho
        ? 'Sem atalho registrado, o ditado não tem como começar. Defina um em Configurações.'
        : 'Falta um modelo de voz. Baixe um em Modelos e o ditado passa a funcionar sem rede.');
  }

  const hero = el('div', { class: 'cartao hero' },
    ceu(),
    el('div', { class: 'hero-lua' }, marca(58)),
    atalho
      ? comboDeTeclas(atalho, 'combo grande')
      : el('p', { class: 'hero-sem-atalho', text: 'nenhum atalho registrado' }),
    el('p', { class: 'hero-instrucao', text: !atalho
      ? 'Defina uma combinação para começar a ditar.'
      : (alternado
        ? 'Aperte em qualquer janela, fale, e aperte de novo.'
        : 'Segure em qualquer janela, fale, e solte.') }),
    el('div', { class: 'hero-acoes' },
      el('button', {
        class: 'btn primario',
        type: 'button',
        disabled: !atalho,
        onclick: async () => {
          try {
            const ativo = await call.testHotkey(atalho);
            avisar(ativo ? 'o atalho já está ativo no app' : 'o atalho está livre', 'ok');
          } catch (err) {
            avisar(mensagemDeErro(err), 'erro');
          }
        },
      }, icone('teclado'), 'Testar atalho'),
      el('button', {
        class: 'btn',
        type: 'button',
        onclick: () => mostrarAba(modeloPronto ? 'settings' : 'models'),
      }, icone(modeloPronto ? 'configuracoes' : 'baixar'),
         modeloPronto ? 'Trocar combinação' : 'Baixar um modelo'),
    ),
  );

  const grade = el('div', { class: 'grade-prontidao' },
    itemDeProntidao('modelos', 'Modelo',
      ativo ? `${ativo.displayName || ativo.id} · ${formatarBytes(ativo.sizeBytes)}` : 'nenhum baixado',
      modeloPronto ? 'pronto' : (ROTULO_STATUS[ativo?.status] ?? 'ausente'),
      modeloPronto ? 'ok' : 'atencao'),

    itemDeProntidao('microfone', 'Microfone',
      dispositivo?.name || 'Padrão do sistema',
      'em uso', 'ok'),

    // O motor é o whisper-server rodando como processo filho (ADR-002). Não é
    // um detalhe de implementação escondido: quando ele cai, o ditado para, e
    // o usuário precisa ver isso aqui e não numa aba de diagnóstico.
    itemDeProntidao('motor', 'Motor',
      motorNoAr
        ? `whisper-server no ar${diag?.motor?.modelId ? ` · ${diag.motor.modelId}` : ''}`
        : 'parado — sobe no primeiro ditado',
      motorNoAr ? 'no ar' : 'em espera',
      motorNoAr ? 'ok' : 'neutro'),

    itemDeProntidao('historico', 'Histórico',
      historicoLigado
        ? (cfg?.history?.retentionDays > 0
          ? `guardado por ${cfg.history.retentionDays} dias nesta máquina`
          : 'guardado nesta máquina, sem prazo')
        : 'não está sendo guardado',
      historicoLigado ? 'ligado' : 'desligado',
      historicoLigado ? 'ok' : 'neutro'),
  );

  trocar(painel,
    hero,
    el('h2', { class: 'titulo-secao', text: 'Prontidão' }),
    grade,
  );
};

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
  trocar(painel,
    el('div', { class: 'barra-filtro' },
      el('div', { class: 'campo-busca' }, icone('busca'), busca)),
    lista);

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
          class: 'acao',
          type: 'button',
          title: 'colar de novo',
          'aria-label': 'colar de novo',
          onclick: async () => {
            try {
              await call.pasteAgain(h.id);
              avisar('texto colado na janela em foco', 'ok');
            } catch (err) {
              avisar(mensagemDeErro(err), 'erro');
            }
          },
        }, icone('colar')),
        el('button', {
          class: 'acao perigo',
          type: 'button',
          title: 'excluir',
          'aria-label': 'excluir',
          onclick: async () => {
            try {
              await call.deleteHistory(h.id);
              render.history();
            } catch (err) {
              avisar(mensagemDeErro(err), 'erro');
            }
          },
        }, icone('excluir')),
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
  { secao: 'Atalhos', path: 'hotkeys.dictate', rotulo: 'Ditar', tipo: 'hotkey' },
  { secao: 'Atalhos', path: 'hotkeys.cancel', rotulo: 'Cancelar', tipo: 'hotkey' },
  { secao: 'Atalhos', path: 'hotkeys.mode', rotulo: 'Como acionar o ditado', tipo: 'modo',
    opcoes: [
      { valor: 'hold', nome: 'Segurar para falar', ajuda: 'Grava enquanto o atalho está pressionado.' },
      { valor: 'toggle', nome: 'Tocar para ligar e desligar',
        ajuda: 'Um toque começa, outro transcreve.' },
    ] },
  { secao: 'Áudio', path: 'audio.deviceId', rotulo: 'Microfone', tipo: 'device' },
  { secao: 'Áudio', path: 'audio.minSegmentMs', rotulo: 'Fala mínima (ms)', tipo: 'number' },
  { secao: 'Áudio', path: 'audio.maxSegmentSeconds', rotulo: 'Fala máxima (s)', tipo: 'number' },
  { secao: 'Áudio', path: 'audio.vad.enabled', rotulo: 'Cortar silêncio nas pontas do áudio',
    tipo: 'bool' },
  { secao: 'Transcrição', path: 'model.language', rotulo: 'Idioma', tipo: 'text' },
  { secao: 'Transcrição', path: 'whisper.threads', rotulo: 'Threads (0 = automático)', tipo: 'number' },
  { secao: 'Transcrição', path: 'whisper.beamSize', rotulo: 'Beam size (0 = greedy)', tipo: 'number' },
  { secao: 'Transcrição', path: 'whisper.gpu', rotulo: 'GPU', tipo: 'select', opcoes: ['auto', 'off', 'cuda'] },
  { secao: 'Saída', path: 'output.method', rotulo: 'Entrega', tipo: 'select', opcoes: ['paste', 'type'] },
  { secao: 'Saída', path: 'output.restoreClipboard', rotulo: 'Restaurar o clipboard depois de colar', tipo: 'bool' },
  { secao: 'Saída', path: 'output.restoreDelayMs', rotulo: 'Espera antes de restaurar (ms)', tipo: 'number' },
  { secao: 'Histórico', path: 'history.enabled', rotulo: 'Guardar histórico', tipo: 'bool' },
  { secao: 'Histórico', path: 'history.retentionDays', rotulo: 'Retenção (dias, 0 = para sempre)', tipo: 'number' },
  { secao: 'Janela', path: 'ui.theme', rotulo: 'Tema', tipo: 'select', opcoes: ['system', 'light', 'dark'] },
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

// --- captura de atalho ---

/**
 * Nome de cada tecla nomeada, pelo virtual-key code. São os nomes que o
 * adaptador Win32 entende (hotkey/win32/parse.go); um teste confere os dois.
 */
const TECLA_POR_CODIGO = {
  8: 'backspace', 9: 'tab', 13: 'enter', 19: 'pause', 20: 'capslock', 27: 'escape',
  32: 'space', 33: 'pageup', 34: 'pagedown', 35: 'end', 36: 'home', 37: 'left',
  38: 'up', 39: 'right', 40: 'down', 44: 'printscreen', 45: 'insert', 46: 'delete',
  106: 'multiply', 107: 'add', 109: 'subtract', 110: 'decimal', 111: 'divide',
};

/** Shift, Ctrl, Alt, as duas teclas Windows e o AltGr. */
const CODIGOS_DE_MODIFICADOR = new Set([16, 17, 18, 91, 92, 93, 225]);

/**
 * `keyCode` está obsoleto no padrão, mas no WebView2 é o virtual-key do
 * Windows, que é o que o RegisterHotKey recebe. `code` descreve a posição
 * física e `key` muda com o AltGr (Ctrl+Alt).
 */
function nomeDaTecla(codigo) {
  if (codigo >= 65 && codigo <= 90) return String.fromCharCode(codigo).toLowerCase();
  if (codigo >= 48 && codigo <= 57) return String.fromCharCode(codigo);
  if (codigo >= 96 && codigo <= 105) return `numpad${codigo - 96}`;
  if (codigo >= 112 && codigo <= 127) return `f${codigo - 111}`;
  return TECLA_POR_CODIGO[codigo] ?? null;
}

const CAPTURA_EXPIRA_EM_MS = 10000;

/**
 * Pausar, retomar e salvar saem em ordem: passar de um campo ao outro não pode
 * deixar o "retomar" do primeiro chegar depois do "pausar" do segundo.
 */
let filaDeAtalhos = Promise.resolve();
function naFila(acao) {
  filaDeAtalhos = filaDeAtalhos
    .then(acao)
    .catch((err) => avisar(mensagemDeErro(err), 'erro'));
}

/**
 * Transforma o campo em captura: clicar (ou Enter) e apertar a combinação.
 * `salvar` recebe o combo; vazio desativa, e só vale para campo `opcional`.
 */
function ligarCaptura(campo, { opcional, salvar }) {
  let encerrar = null; // preenchido enquanto captura
  const dica = opcional ? 'Esc desiste; Delete desativa' : 'Esc desiste';
  const orientar = (texto) => avisar(texto, 'info', { fixo: true });

  const comecar = () => {
    if (encerrar) return;
    const anterior = campo.value;
    const prazo = setTimeout(() => encerrar?.(), CAPTURA_EXPIRA_EM_MS);
    encerrar = (combo) => {
      encerrar = null;
      clearTimeout(prazo);
      campo.classList.remove('capturando');
      campo.placeholder = '';
      campo.value = anterior;
      avisar('');
      naFila(() => call.resumeHotkeys());
      if (combo !== undefined && combo !== anterior) naFila(() => salvar(combo));
    };
    campo.classList.add('capturando');
    campo.value = '';
    campo.placeholder = 'pressione a combinação…';
    campo.focus();
    orientar(dica);
    naFila(() => call.pauseHotkeys());
  };

  campo.addEventListener('click', comecar);
  campo.addEventListener('blur', () => encerrar?.());
  campo.addEventListener('keydown', (ev) => {
    if (!encerrar) {
      if (ev.key === 'Enter') { ev.preventDefault(); comecar(); }
      return;
    }
    // Durante a captura nenhuma tecla age na janela.
    ev.preventDefault();
    ev.stopPropagation();
    if (ev.repeat) return;

    const modificadores = [
      ev.ctrlKey && 'ctrl', ev.altKey && 'alt', ev.shiftKey && 'shift', ev.metaKey && 'win',
    ].filter(Boolean);
    if (CODIGOS_DE_MODIFICADOR.has(ev.keyCode)) {
      campo.placeholder = `${modificadores.join('+')}+…`;
      return;
    }
    if (modificadores.length === 0) {
      if (ev.key === 'Escape') encerrar();
      else if (opcional && (ev.key === 'Delete' || ev.key === 'Backspace')) encerrar('');
      else orientar(`inclua Ctrl, Alt, Shift ou Win. ${dica}`);
      return;
    }
    const tecla = nomeDaTecla(ev.keyCode);
    if (!tecla) { orientar(`essa tecla não pode ser usada em um atalho. ${dica}`); return; }
    encerrar([...modificadores, tecla].join('+'));
  });
}

function marcarOpcao(grupo, valor) {
  for (const r of grupo.querySelectorAll('input')) r.checked = r.value === valor;
}

/** Diz se o formulário aberto tem algo que um recarregamento apagaria. */
let edicaoPendente = () => false;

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

    if (campo.tipo === 'hotkey') {
      const [secao, chave] = campo.path.split('.');
      ligarCaptura(controle, {
        // Sem atalho de ditado não há como ditar.
        opcional: chave !== 'dictate',
        // Salva na hora, só este campo: o resto do formulário continua pendente.
        salvar: async (combo) => {
          await call.setConfig(patchDeCaminho(campo.path, combo));
          cfg[secao][chave] = combo;
          controle.value = combo;
          avisar(combo ? `atalho salvo: ${combo}` : 'atalho desativado', 'ok');
        },
      });
    }

    if (campo.tipo === 'modo') {
      const [secao, chave] = campo.path.split('.');
      // Salva ao escolher: o que está marcado é sempre o que está valendo.
      controle.addEventListener('change', (ev) => {
        const escolhido = ev.target.value;
        naFila(async () => {
          try {
            await call.setConfig(patchDeCaminho(campo.path, escolhido));
          } catch (err) {
            marcarOpcao(controle, cfg[secao][chave]);
            throw err;
          }
          cfg[secao][chave] = escolhido;
          avisar(`modo salvo: ${campo.opcoes.find((o) => o.valor === escolhido).nome}`, 'ok');
        });
      });
      grupo.append(el('div', { class: 'linha-modo' },
        el('span', { text: campo.rotulo }), controle));
    } else if (campo.tipo === 'bool') {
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
              const ativo = await call.testHotkey(combo);
              avisar(ativo ? `${combo} já está ativo no app` : `${combo} está livre`, 'ok');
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
    el('button', { class: 'btn primario', type: 'submit', id: 'settings-save' },
      icone('check'), 'Salvar'),
    el('button', { class: 'btn', type: 'button', text: 'Descartar', onclick: () => render.settings() }),
  ));

  // Só o que mudou: o backend aplica patch parcial, e mandar a config inteira
  // sobrescreveria mudanças que outra janela fez enquanto esta tela estava
  // aberta.
  const mudancas = () => {
    const patches = [];
    for (const [path, { campo, controle }] of controles) {
      const antes = lerCaminho(cfg, path);
      const agora = valorDoControle(campo, controle);
      if (agora !== antes) patches.push(patchDeCaminho(path, agora));
    }
    return patches;
  };
  edicaoPendente = () => mudancas().length > 0;

  form.addEventListener('submit', async (ev) => {
    ev.preventDefault();
    const patches = mudancas();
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
    case 'modo':
      return el('div', { id, class: 'opcoes-modo', role: 'radiogroup', 'aria-label': campo.rotulo },
        campo.opcoes.map((o) => el('label', { class: 'opcao-modo' },
          el('input', { type: 'radio', name: id, value: o.valor, checked: valor === o.valor }),
          el('span', { class: 'nome', text: o.nome }),
          el('span', { class: 'selo', text: 'ativo' }),
          el('span', { class: 'ajuda', text: o.ajuda }))));
    case 'hotkey':
      return el('input', { type: 'text', id, value: valor ?? '', readonly: true,
        class: 'captura', title: 'clique e pressione a combinação' });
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
  if (campo.tipo === 'modo') return controle.querySelector('input:checked')?.value;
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
    el('button', { class: 'btn primario', type: 'submit' }, icone('check'), 'Adicionar'));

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
          class: 'acao perigo',
          type: 'button',
          title: 'excluir',
          'aria-label': 'excluir',
          onclick: async () => {
            try {
              await call.deleteTerm(t.id);
              render.dictionary();
            } catch (err) {
              avisar(mensagemDeErro(err), 'erro');
            }
          },
        }, icone('excluir')),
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
      class: 'btn',
      type: 'button',
      onclick: async () => {
        try {
          trocaDeModelo = m.id;
          avisar(m.status === 'ready' ? 'trocando de modelo…' : 'baixando o modelo…', 'info',
            { fixo: true });
          await call.selectModel(m.id);
        } catch (err) {
          trocaDeModelo = null;
          avisar(mensagemDeErro(err), 'erro');
        }
      },
    }, icone(m.status === 'ready' ? 'check' : 'baixar'),
       m.status === 'ready' ? 'usar' : 'baixar e usar'));
  }
  if (m.status !== 'absent' && !m.active) {
    acoes.append(el('button', {
      class: 'acao perigo',
      type: 'button',
      title: 'remover',
      'aria-label': 'remover',
      onclick: async () => {
        try {
          await call.removeModel(m.id);
          render.models();
        } catch (err) {
          avisar(mensagemDeErro(err), 'erro');
        }
      },
    }, icone('excluir')));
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
    // A hora e o sinal de que o botao agiu: quase sempre os valores voltam
    // iguais, e sem ela a tela parece nao ter respondido.
    trocar(painel, el('div', { class: 'cartao' }, tabela), el('div', { class: 'acoes-form' },
      el('button', { class: 'btn', type: 'button', onclick: () => render.diagnostics() },
        icone('motor'), 'Atualizar'),
      el('span', { id: 'diag-hora',
        text: `atualizado às ${new Date().toLocaleTimeString('pt-BR')}` }),
    ));
  } catch (err) {
    trocar(painel, el('p', { class: 'erro', text: mensagemDeErro(err) }));
  }
};

// --- eventos do backend ---

/**
 * Rótulos dos estados do ciclo de ditado.
 *
 * O backend manda o identificador em inglês (é o contrato de uibridge), e a
 * tradução mora aqui: a regra do frontend é que texto de ERRO vem pronto do
 * backend em pt-BR, mas um identificador de máquina não é texto de erro.
 */
const ROTULO_ESTADO = {
  idle: 'ocioso',
  recording: 'gravando',
  awaiting: 'aguardando',
  transcribing: 'transcrevendo',
  injecting: 'colando',
  error: 'erro',
};

/**
 * O "pop" da lua do Início quando a transcrição chega.
 *
 * O mesmo gesto do pop-up, pelo mesmo motivo: avisar que terminou. Aqui ele
 * importa menos -- quem dita normalmente está em outra janela -- mas ter dois
 * comportamentos diferentes para o mesmo evento seria pior que não ter
 * nenhum.
 *
 * A classe sai no `animationend` e não por timer: um timer que não casasse com
 * a duração do CSS deixaria a classe grudada, e o segundo ditado não animaria.
 */
function popDaLua() {
  const lua = $('.hero-lua');
  if (!lua || globalThis.matchMedia?.('(prefers-reduced-motion: reduce)').matches) return;
  lua.classList.remove('pop');
  // Reflow forçado: sem isso o navegador vê a mesma classe e não reanima.
  void lua.offsetWidth;
  lua.classList.add('pop');
  lua.addEventListener('animationend', () => lua.classList.remove('pop'), { once: true });
}

function ligarEventos() {
  on(Events.StateChanged, ({ to }) => {
    const elState = $('#state');
    if (elState) { elState.dataset.state = to; elState.textContent = ROTULO_ESTADO[to] ?? to; }
    // Na <body> também: é o que permite ao CSS animar a onda do Início sem
    // que o JS precise tocar em cada barra.
    document.body.dataset.state = to;
  });

  on(Events.EngineStatus, ({ running, modelId, lastError }) => {
    // Só o motor com o modelo pedido (ou um erro) encerra a troca.
    if (trocaDeModelo && running && modelId === trocaDeModelo) {
      trocaDeModelo = null;
      avisar('modelo trocado', 'ok');
    } else if (trocaDeModelo && lastError) {
      trocaDeModelo = null;
      avisar(lastError, 'erro');
    }
    const e = $('#engine-status');
    if (!e) return;
    e.dataset.state = running ? 'idle' : 'error';
    e.textContent = running ? `motor: ${modelId}` : `motor: ${lastError || 'parado'}`;
    // O Início mostra o modelo ativo; se o motor trocou, ele está velho.
    if (!$('#tab-home')?.hidden) render.home();
  });

  on(Events.TranscriptFinal, () => {
    popDaLua();
    // Só recarrega se a aba estiver visível: recarregar uma aba oculta
    // gastaria uma consulta ao banco a cada ditado sem ninguém ver.
    if (!$('#tab-history')?.hidden) render.history();
  });

  on(Events.SessionError, ({ message }) => avisar(message, 'erro'));

  on(Events.ConfigChanged, () => {
    // O tema vem da config e pode ter mudado nesta janela ou em outra.
    call.getConfig().then((c) => aplicarTema(c?.ui?.theme)).catch(() => {});
    // Outra janela salvou. Recarrega a aba aberta, não todas.
    const visivel = abas.find((a) => !document.getElementById(`tab-${a}`)?.hidden);
    // Configurações com edição pendente (ou captura em curso) não recarrega.
    if (visivel === 'settings' && edicaoPendente()) return;
    if (visivel) render[visivel]?.();
  });

  on(Events.ModelProgress, (p) => {
    const barra = document.getElementById(`progress-${p.modelId}`);
    if (!barra) return;
    if (p.done || p.error) {
      barra.hidden = true;
      if (p.error) {
        trocaDeModelo = null;
        avisar(p.error, 'erro');
      }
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
  ligarMarca();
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
    bloquearNavegacao();
    return;
  }

  try {
    aplicarTema((await call.getConfig())?.ui?.theme);
  } catch {
    // Tema e enfeite: se a config nao carregar, o erro aparece na aba de
    // configuracoes, e abrir a janela no tema do sistema e melhor que nao
    // abrir.
  }

  mostrarAba('home');
}

// Em produção o módulo é carregado pelo index.html e sobe sozinho. No teste, o
// stub define window.__LUNNA_NO_AUTOBOOT para chamar iniciar() na mão.
if (!globalThis.__LUNNA_NO_AUTOBOOT) {
  iniciar();
}
