// Janela principal. Esqueleto: assina os eventos e registra o que falta.
import { Events, on, handshake, call } from '../shared/bridge.js';

handshake()
  .then((hs) => console.info('[main] backend', hs.appVersion, hs.commit))
  .catch((err) => console.error('[main]', err.message));

on(Events.StateChanged, ({ to }) => {
  const el = document.getElementById('state');
  if (el) { el.dataset.state = to; el.textContent = to; }
});

on(Events.EngineStatus, ({ running, modelId, lastError }) => {
  const el = document.getElementById('engine-status');
  if (!el) return;
  el.dataset.state = running ? 'idle' : 'error';
  el.textContent = running ? `motor: ${modelId}` : `motor: ${lastError || 'parado'}`;
});

// TODO(impl): renderizar as abas usando call.listHistory, call.getConfig,
// call.listTerms, call.listModels e call.diagnostics.
void call;
