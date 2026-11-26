// Ponte com o backend Go. Espelha internal/uibridge/contract.go.
//
// Única camada do frontend que conhece o objeto global do Wails. Isso mantém o
// resto da UI testável em um navegador comum, com um stub desta ponte.

/** Nomes dos eventos. Mantenha em sincronia com uibridge/contract.go. */
export const Events = Object.freeze({
  StateChanged:      'state.changed',
  AudioLevels:       'audio.levels',
  TranscriptPartial: 'transcript.partial',
  TranscriptFinal:   'transcript.final',
  SessionError:      'session.error',
  EngineStatus:      'engine.status',
  ModelProgress:     'model.progress',
  ConfigChanged:     'config.changed',
  Metrics:           'metrics.cycle',
});

/** Versão do protocolo esperada. Divergência é erro, não aviso. */
export const PROTOCOL_VERSION = 1;

const wails = () => globalThis.runtime ?? null;
const api = () => globalThis.go?.app?.Service ?? null;

/**
 * Assina um evento do backend.
 * @param {string} name um valor de Events
 * @param {(payload: unknown) => void} handler
 * @returns {() => void} função para cancelar a assinatura
 */
export function on(name, handler) {
  const rt = wails();
  if (!rt) {
    console.warn(`[bridge] runtime do Wails ausente; evento ${name} ignorado`);
    return () => {};
  }
  return rt.EventsOn(name, handler);
}

/**
 * Confere o handshake antes de a UI assinar qualquer evento.
 * @returns {Promise<{protocolVersion:number, appVersion:string, commit:string}>}
 */
export async function handshake() {
  const svc = api();
  if (!svc) throw new Error('bindings do Wails ausentes');
  const hs = await svc.Handshake();
  if (hs.protocolVersion !== PROTOCOL_VERSION) {
    throw new Error(
      `incompatibilidade de protocolo: backend v${hs.protocolVersion}, frontend v${PROTOCOL_VERSION}`,
    );
  }
  return hs;
}

/**
 * Acumulador de níveis de áudio.
 *
 * Os quadros são DESCARTÁVEIS por contrato: guardamos apenas o último e
 * desenhamos no requestAnimationFrame. Enfileirar 30 quadros/s para desenhar
 * todos só geraria atraso visível entre a voz e a onda.
 */
export function levelsBuffer() {
  let latest = null;
  on(Events.AudioLevels, (p) => { latest = p; });
  return {
    take: () => latest,
    // clear zera o último quadro. Fora da gravação não chegam mais níveis, e
    // sem isso o take() devolveria para sempre o quadro congelado.
    clear: () => { latest = null; },
  };
}

/** Chamadas UI -> backend. Cada função é um método de uibridge.API. */
export const call = {
  startDictation: () => api()?.StartDictation(),
  stopDictation:  () => api()?.StopDictation(),
  cancel:         () => api()?.CancelDictation(),
  setMode:        (m) => api()?.SetMode(m),

  getConfig:   () => api()?.GetConfig(),
  setConfig:   (patch) => api()?.SetConfig(patch),
  listDevices: () => api()?.ListDevices(),
  testHotkey:  (combo) => api()?.TestHotkey(combo),
  pauseHotkeys:  () => api()?.PauseHotkeys(),
  resumeHotkeys: () => api()?.ResumeHotkeys(),

  listModels:   () => api()?.ListModels(),
  downloadModel: (id) => api()?.DownloadModel(id),
  selectModel:  (id) => api()?.SelectModel(id),
  removeModel:  (id) => api()?.RemoveModel(id),

  listHistory:   (search, limit, offset) => api()?.ListHistory(search, limit, offset),
  deleteHistory: (id) => api()?.DeleteHistory(id),
  pasteAgain:    (id) => api()?.PasteAgain(id),

  listTerms:  () => api()?.ListTerms(),
  upsertTerm: (t) => api()?.UpsertTerm(t),
  deleteTerm: (id) => api()?.DeleteTerm(id),

  diagnostics: () => api()?.Diagnostics(),
};
