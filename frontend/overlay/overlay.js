// Pop-up do atalho. Desenha estado, texto e onda de frequência.
import { Events, on, levelsBuffer } from '../shared/bridge.js';

const indicator = document.getElementById('indicator');
const textEl = document.getElementById('overlay-text');
const timerEl = document.getElementById('overlay-timer');
const canvas = document.getElementById('waveform');
const ctx = canvas?.getContext('2d');

const levels = levelsBuffer();

on(Events.StateChanged, ({ to }) => {
  if (indicator) indicator.dataset.state = to;
  // Fora de 'recording' não chegam mais níveis: zera o buffer e limpa a onda e
  // o cronômetro, senão o último quadro fica congelado desenhado.
  if (to !== 'recording') {
    levels.clear();
    if (ctx && canvas) ctx.clearRect(0, 0, canvas.width, canvas.height);
    if (timerEl) timerEl.textContent = '';
  }
  if (textEl) {
    textEl.textContent = {
      idle: 'Fale...',
      recording: 'Ouvindo...',
      transcribing: 'Transcrevendo...',
      injecting: 'Colando...',
      error: 'Falhou',
    }[to] ?? to;
  }
});

on(Events.TranscriptFinal, ({ text }) => { if (textEl) textEl.textContent = text; });
on(Events.SessionError, ({ message }) => { if (textEl) textEl.textContent = message; });

// Um único requestAnimationFrame para toda a animação: os eventos de nível são
// ~30/s e descartáveis; o desenho acompanha o monitor, não a rede de eventos.
function frame() {
  const l = levels.take();
  if (l && ctx && canvas) {
    const { width, height } = canvas;
    ctx.clearRect(0, 0, width, height);
    const bands = l.bands ?? [];
    const w = width / Math.max(bands.length, 1);
    ctx.fillStyle = l.clipping ? '#ff6b6b' : '#6ea8fe';
    for (let i = 0; i < bands.length; i += 1) {
      const h = Math.max(2, bands[i] * height);
      ctx.fillRect(i * w + 1, (height - h) / 2, w - 2, h);
    }
    if (timerEl) timerEl.textContent = `${(l.elapsedMs / 1000).toFixed(1)} s`;
  }
  requestAnimationFrame(frame);
}
requestAnimationFrame(frame);
