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

const levels = levelsBuffer();

/** Rótulo curto na pílula. O texto grande fica para a frase de estado. */
const ROTULO_PILL = {
  idle: 'pronto',
  recording: 'ouvindo',
  transcribing: 'transcrevendo',
  injecting: 'colando',
  error: 'erro',
};

/** Frase grande, que vira a transcrição assim que ela chega. */
const FRASE = {
  idle: 'Fale...',
  recording: 'Ouvindo...',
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

on(Events.StateChanged, ({ to }) => {
  if (indicator) {
    indicator.dataset.state = to;
    indicator.textContent = ROTULO_PILL[to] ?? to;
  }
  if (cartao) {
    cartao.dataset.state = to;
    cartao.classList.remove('tem-texto');
  }
  // Fora de 'recording' não chegam mais níveis: zera o buffer e limpa a onda e
  // o cronômetro, senão o último quadro fica congelado desenhado.
  if (to !== 'recording') {
    levels.clear();
    if (ctx && canvas) ctx.clearRect(0, 0, canvas.width, canvas.height);
    if (timerEl) timerEl.textContent = '';
  }
  if (textEl) textEl.textContent = FRASE[to] ?? to;
});

on(Events.TranscriptFinal, ({ text }) => {
  if (textEl) textEl.textContent = text;
  cartao?.classList.add('tem-texto');
});

on(Events.SessionError, ({ message }) => {
  if (textEl) textEl.textContent = message;
  cartao?.classList.add('tem-texto');
});

// Um único requestAnimationFrame para toda a animação: os eventos de nível são
// ~30/s e descartáveis; o desenho acompanha o monitor, não a rede de eventos.
function frame() {
  const l = levels.take();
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
requestAnimationFrame(frame);
