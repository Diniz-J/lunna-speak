// Pop-up do atalho. Desenha estado, texto e onda de frequência.
import { Events, on, levelsBuffer } from '../shared/bridge.js';
import { marca } from '../shared/icons.js';

const cartao = document.querySelector('.overlay-card');
const arte = document.getElementById('overlay-arte');
const indicator = document.getElementById('indicator');
const textEl = document.getElementById('overlay-text');
const timerEl = document.getElementById('overlay-timer');
const canvas = document.getElementById('waveform');
const ctx = canvas?.getContext('2d');

// A marca entra por JS e não no HTML por um motivo do R-01: assim o mesmo
// desenho (shared/icons.js) serve as duas janelas, e o `focusable="false"` que
// ele aplica vale aqui também — no pop-up, NADA pode ser focável.
if (arte) arte.append(marca(46));

/*
  APARENCIA, empurrada pelo host.

  O pop-up nao fala com o backend -- nao ha `go.app.Service` aqui, de
  proposito (R-01: ele e nao interativo). Entao quem le ui.theme e
  ui.overlay.* e o Go, que empurra por esta mensagem: na montagem e de novo a
  cada vez que a configuracao muda.

  O nome do tipo e `ui.settings`, e NAO um evento de uibridge: e conversa
  interna entre o host do pop-up e o seu documento. Publicar aparencia no
  barramento faria parecer que o backend tem opiniao sobre cor.
*/
globalThis.runtime?.EventsOn?.('ui.settings', (ui) => {
  if (!ui || typeof ui !== 'object') return;

  // "system" REMOVE o atributo: sem ele quem decide e prefers-color-scheme,
  // que e o que a palavra promete. Escrever um valor desconhecido faria o CSS
  // cair no caminho escuro e "system" passaria a significar "escuro".
  const raiz = document.documentElement;
  if (ui.theme === 'light' || ui.theme === 'dark') {
    raiz.dataset.theme = ui.theme;
  } else {
    delete raiz.dataset.theme;
  }

  // Esconder por atributo no cartao, e nao removendo o elemento: overlay.js
  // guarda referencias para canvas e texto desde a montagem, e remove-los
  // obrigaria a reconstruir tudo a cada mudanca de configuracao.
  cartao?.toggleAttribute('data-sem-onda', ui.showWaveform === false);
  cartao?.toggleAttribute('data-sem-texto', ui.showText === false);
});

const levels = levelsBuffer();

/*
  ANIMAÇÃO DA LUA.

  `--voz` vai de 0 a 1 e é escrita a cada quadro em .overlay-arte; o CSS a usa
  para a escala e o brilho da lua. Duas decisões aqui:

  1. SUAVIZAÇÃO EXPONENCIAL. O rms cru a 30/s faz a lua tremer -- a voz tem
     pausas entre sílabas que o olho lê como falha de desenho, não como fala.
     Perseguir o alvo por uma fração a cada quadro transforma isso em
     respiração. O ataque é mais rápido que a queda (0,35 contra 0,12) porque
     começar a falar tem de ser imediato e parar pode ser macio;
  2. ESCRITA NO rAF, não no evento. Os níveis chegam a ~30/s e o monitor
     desenha a 60; escrever a propriedade no handler do evento faria o
     navegador recalcular estilo fora do quadro, por nada.
*/
const SUBIDA = 0.35;
const DESCIDA = 0.12;

let alvoVoz = 0;
let voz = 0;

/*
  Quem pediu menos movimento no sistema não recebe nenhum.

  A regra de prefers-reduced-motion em base.css cobre as animações CSS, mas
  NÃO cobre uma propriedade que o JS escreve 60 vezes por segundo -- e é
  justamente essa que move a lua durante a fala. Sem esta verificação, o
  ajuste de acessibilidade silenciaria tudo menos a animação mais insistente
  do app.
*/
const menosMovimento = globalThis.matchMedia?.('(prefers-reduced-motion: reduce)');

/**
 * Converte o nível de áudio em quanto a lua se move.
 *
 * O rms de fala normal fica bem abaixo de 1 (grita-se pouco ditando), então o
 * valor cru mal sairia do lugar. A raiz abre a parte de baixo da escala, que é
 * onde a fala vive, e o mínimo com 1 impede que um grito estoure o desenho.
 */
function nivelDaVoz(l) {
  const rms = Number.isFinite(l?.rms) ? l.rms : 0;
  return Math.min(1, Math.sqrt(Math.max(0, rms)) * 1.45);
}

/** Rótulo curto na pílula. O texto grande fica para a frase de estado. */
const ROTULO_PILL = {
  idle: 'pronto',
  recording: 'ouvindo',
  awaiting: 'aguardando',
  transcribing: 'transcrevendo',
  injecting: 'colando',
  error: 'erro',
};

/** Frase grande, que vira a transcrição assim que ela chega. */
const FRASE = {
  idle: 'Pronto',
  recording: 'Ouvindo...',
  awaiting: 'Limite atingido',
  transcribing: 'Transcrevendo...',
  injecting: 'Colando...',
  error: 'Falhou',
};

/**
 * Cores da onda, lidas dos tokens de shared/base.css.
 *
 * O canvas não entende `var(--accent)`: ele precisa de um valor. Em vez de
 * repetir o hexadecimal aqui — que sairia de sincronia na primeira troca de
 * paleta — o valor é lido do CSS uma vez, no primeiro quadro.
 */
let cores = null;
function coresDaOnda() {
  if (cores) return cores;
  const estilo = getComputedStyle(document.documentElement);
  const ler = (nome, recuo) => estilo.getPropertyValue(nome).trim() || recuo;
  cores = {
    normal: ler('--accent', '#7c9cff'),
    clipping: ler('--danger', '#f87171'),
  };
  return cores;
}

on(Events.StateChanged, ({ to, prompt }) => {
  if (indicator) {
    indicator.dataset.state = to;
    indicator.textContent = ROTULO_PILL[to] ?? to;
  }
  if (cartao) {
    cartao.dataset.state = to;
    cartao.toggleAttribute('data-com-dica', Boolean(prompt));
    cartao.classList.remove('tem-texto');
  }
  // Fora de 'recording' a lua para de seguir a voz. O alvo vai a zero e a
  // suavização leva o movimento de volta ao repouso, em vez de congelar a
  // escala no último valor recebido.
  if (to !== 'recording') alvoVoz = 0;

  // Entrar em 'recording' é o instante em que a janela Win32 aparece: é a
  // ENTRADA do pop-up, e o cartão chega com a animação elástica em vez de
  // surgir pronto do nada por cima do trabalho do usuário.
  if (to === 'recording') animar(cartao, 'entrando', 'pop');
  // Fora de 'recording' não chegam mais níveis: zera o buffer e limpa a onda e
  // o cronômetro, senão o último quadro fica congelado desenhado.
  if (to !== 'recording') {
    levels.clear();
    if (ctx && canvas) ctx.clearRect(0, 0, canvas.width, canvas.height);
    if (timerEl) timerEl.textContent = '';
  }
  if (textEl) textEl.textContent = prompt || FRASE[to] || to;
});

on(Events.TranscriptFinal, ({ text }) => {
  if (textEl) textEl.textContent = text;
  cartao?.classList.add('tem-texto');
  pop();
});

/**
 * O "pop": a transcrição chegou.
 *
 * É o aviso para quem NÃO está olhando o pop-up -- o ditado acontece com o
 * usuário trabalhando em outra janela, e um gesto no canto do olho diz
 * "terminou" sem ele precisar ler.
 *
 * A classe sai no fim da animação, e não por timer: um timer que não casasse
 * com a duração do CSS deixaria a classe grudada (a animação não repetiria na
 * próxima vez) ou a cortaria no meio.
 *
 * DUAS ANIMAÇÕES VIVEM SOB ESTA CLASSE -- a da lua e a do anel -- e a classe
 * só pode sair quando a MAIS LONGA terminar, senão a outra é cortada no meio.
 * Daí esperar pelo nome `anel` e remover o ouvinte à mão. A primeira versão
 * usava `{ once: true }` junto com o filtro por nome, o que é contraditório: o
 * `pop` termina antes e consome o ouvinte, e a classe ficava grudada para
 * sempre. Foi o teste que apontou.
 */
function pop() {
  animar(cartao, 'pop', 'anel');
}

/**
 * Liga uma animação de uso único por classe, e a desliga quando termina.
 *
 * `ateTerminar` é o NOME DA ANIMAÇÃO que decide a hora de soltar a classe.
 * Importa quando há mais de uma animação sob a mesma classe -- no `pop` há
 * duas, a da lua e a do anel -- porque a classe só pode sair depois da mais
 * longa, senão a outra é cortada no meio.
 *
 * A primeira versão disto usava `{ once: true }` junto com o filtro por nome,
 * o que é contraditório: a animação mais curta termina antes, consome o
 * ouvinte, o filtro rejeita, e a classe fica grudada para sempre -- o segundo
 * ditado não animaria. Foi um teste que apontou.
 */
function animar(alvo, classe, ateTerminar) {
  if (!alvo || menosMovimento?.matches) return;
  alvo.classList.remove(classe);
  // Forçar o reflow reinicia a animação quando dois ciclos chegam seguidos;
  // sem isso o navegador vê a mesma classe e não reanima.
  void alvo.offsetWidth;
  alvo.classList.add(classe);

  const aoTerminar = (ev) => {
    if (ev.animationName !== ateTerminar) return;
    alvo.classList.remove(classe);
    alvo.removeEventListener('animationend', aoTerminar);
  };
  alvo.addEventListener('animationend', aoTerminar);
}

on(Events.SessionError, ({ message }) => {
  if (textEl) textEl.textContent = message;
  cartao?.classList.add('tem-texto');
});

// Um único requestAnimationFrame para toda a animação: os eventos de nível são
// ~30/s e descartáveis; o desenho acompanha o monitor, não a rede de eventos.
function frame() {
  const l = levels.take();
  if (l) alvoVoz = nivelDaVoz(l);
  moverLua();
  if (l && ctx && canvas) {
    const { width, height } = canvas;
    ctx.clearRect(0, 0, width, height);
    const bands = l.bands ?? [];
    const w = width / Math.max(bands.length, 1);
    const paleta = coresDaOnda();
    ctx.fillStyle = l.clipping ? paleta.clipping : paleta.normal;
    for (let i = 0; i < bands.length; i += 1) {
      const h = Math.max(2, bands[i] * height);
      // Cantos arredondados: com barras de 2 a 4 px de largura a diferença é
      // sutil, mas é o que separa a onda de um gráfico de barras.
      const x = i * w + 1;
      const y = (height - h) / 2;
      const lw = Math.max(1, w - 2);
      ctx.beginPath();
      ctx.roundRect(x, y, lw, h, Math.min(lw / 2, 2));
      ctx.fill();
    }
    // Number.isFinite antes de formatar: um quadro sem elapsedMs escreveria
    // "NaN s" no pop-up -- a superfície mais visível do app, aberta por cima
    // do trabalho do usuário. Melhor cronômetro vazio que lixo na tela.
    if (timerEl) {
      timerEl.textContent = Number.isFinite(l.elapsedMs)
        ? `${(l.elapsedMs / 1000).toFixed(1)} s`
        : '';
    }
  }
  requestAnimationFrame(frame);
}

/** Persegue o alvo e escreve `--voz`. Roda a cada quadro, com ou sem nível. */
function moverLua() {
  if (!arte) return;
  if (menosMovimento?.matches) {
    if (voz !== 0) { voz = 0; arte.style.setProperty('--voz', '0'); }
    return;
  }
  const taxa = alvoVoz > voz ? SUBIDA : DESCIDA;
  voz += (alvoVoz - voz) * taxa;
  // Abaixo de meio por cento o movimento é invisível: encosta em zero e para
  // de escrever, para não manter o estilo sendo recalculado em silêncio.
  if (Math.abs(voz) < 0.005) voz = 0;
  arte.style.setProperty('--voz', voz.toFixed(3));
}
requestAnimationFrame(frame);
