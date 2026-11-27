// Arcabouço compartilhado dos scripts de interface.
//
// Mora num módulo próprio porque DOIS scripts precisam exatamente da mesma
// montagem — `test-ui.mjs`, que afirma comportamento, e `screenshot-ui.mjs`,
// que gera as imagens das telas. Duplicar o backend falso entre os dois faria
// as imagens saírem de um app diferente do que os testes verificam, que é o
// pior dos dois mundos: a revisão visual deixaria de valer como revisão.

import { createServer } from 'node:http';
import { readFile } from 'node:fs/promises';
import { extname, join, normalize } from 'node:path';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';

// createRequire em vez de `import { chromium } from 'playwright'`: a resolucao
// de modulos ES nao honra NODE_PATH, entao um playwright instalado
// globalmente (o caso em varios ambientes de CI e container) nao seria
// encontrado por um import estatico. A resolucao do require acha tanto o
// global quanto um node_modules local.
const requireCJS = createRequire(import.meta.url);
const { chromium } = requireCJS('playwright');

export const raiz = join(fileURLToPath(new URL('.', import.meta.url)), '..', 'frontend');

const TIPOS = {
  '.html': 'text/html; charset=utf-8',
  '.js': 'text/javascript; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
};

/** Servidor estático mínimo. Módulos ES não carregam de file:// (CORS). */
export function servir() {
  return new Promise((resolve) => {
    const srv = createServer(async (req, res) => {
      try {
        // normalize + prefixo conferido: impede que "..%2f" saia da pasta.
        const rel = normalize(decodeURIComponent(req.url.split('?')[0])).replace(/^(\.\.[/\\])+/, '');
        const caminho = join(raiz, rel);
        if (!caminho.startsWith(raiz)) { res.writeHead(403).end(); return; }
        const corpo = await readFile(caminho);
        res.writeHead(200, { 'content-type': TIPOS[extname(caminho)] ?? 'application/octet-stream' });
        res.end(corpo);
      } catch {
        res.writeHead(404).end();
      }
    });
    srv.listen(0, '127.0.0.1', () => resolve({ srv, porta: srv.address().port }));
  });
}

let paginaAtual = null;

// --- backend falso, espelhando uibridge.API ---
//
// Mora numa string porque roda DENTRO da página, via addInitScript. As chamadas
// ficam registradas em window.__chamadas para o teste afirmar o que a UI pediu.
export const STUB = `
window.__LUNNA_NO_AUTOBOOT = true;
window.__chamadas = [];
window.__ouvintes = {};

const registrar = (nome, args) => { window.__chamadas.push({ nome, args }); };

window.__estado = {
  protocolVersion: 1,
  historico: [
    { id: 1, createdAt: '2026-11-24T10:00:00Z', text: 'subir o cluster com kubectl apply',
      modelId: 'ggml-small', mode: 'prose', audioMs: 2500, latencyMs: 900,
      appName: 'WindowsTerminal.exe', injected: true },
    { id: 2, createdAt: '2026-11-24T10:05:00Z', text: 'texto com <script> e & para provar escape',
      modelId: 'ggml-small', mode: 'prompt', audioMs: 1200, latencyMs: 700,
      appName: 'code.exe', injected: false },
  ],
  config: {
    version: 1,
    hotkeys: { dictate: 'ctrl+alt+space', cancel: 'ctrl+alt+x', togglePromptMode: '', releasePollMs: 15, mode: 'hold' },
    audio: { deviceId: '', frameMs: 20, minSegmentMs: 300, maxSegmentSeconds: 120,
      vad: { enabled: false, trimSilence: true } },
    whisper: { binaryPath: '', host: '127.0.0.1', port: 0, threads: 0, gpu: 'auto',
               temperature: 0, beamSize: 0, startupTimeoutMs: 20000, requestTimeoutMs: 120000,
               maxRestarts: 3, initialPromptBudget: 700, extraArgs: [] },
    model: { active: 'ggml-small', language: 'pt', allowDownload: true },
    output: { method: 'paste', restoreClipboard: true, restoreDelayMs: 150, typeIntervalMs: 0 },
    history: { enabled: true, retentionDays: 0 },
    // O stub espelha a Config de verdade: um campo que o formulario conhece e
    // que falta aqui vira "mudanca" no primeiro Salvar, e o teste de patch
    // parcial reprova por culpa do stub, nao do codigo.
    ui: {
      startMinimized: false,
      theme: 'system',
      overlay: {
        position: 'bottom-center', opacity: 0.95, showWaveform: true,
        showText: true, hideDelayMs: 1500, fps: 30,
      },
    },
  },
  dispositivos: [
    { id: 'mic-1', name: 'Microfone do headset', isDefault: true },
    { id: 'mic-2', name: 'Webcam', isDefault: false },
  ],
  modelos: [
    { id: 'ggml-small', displayName: 'Small (padrao)', status: 'ready', sizeBytes: 487601967, active: true },
    { id: 'ggml-large-v3-turbo', displayName: 'Large v3 Turbo', status: 'absent', sizeBytes: 1624555275, active: false },
  ],
  termos: [
    { id: 1, term: 'Kubernetes', variants: ['cubernetes', 'kubernets'], weight: 1, enabled: true },
  ],
  // Erros a injetar: nome do método -> mensagem.
  falhas: {},
};

const talvezFalhar = (nome) => {
  const msg = window.__estado.falhas[nome];
  if (msg) return Promise.reject(new Error(msg));
  return null;
};

window.runtime = {
  EventsOn: (nome, h) => {
    (window.__ouvintes[nome] ||= []).push(h);
    return () => {};
  },
};

// Dispara um evento do backend, como o Wails faria.
window.__emitir = (nome, payload) => {
  for (const h of window.__ouvintes[nome] ?? []) h(payload);
};

window.go = { app: { Service: {
  Handshake: () => Promise.resolve({
    protocolVersion: window.__estado.protocolVersion, appVersion: '1.2.3', commit: 'abc1234' }),

  ListHistory: (busca, limite, offset) => {
    registrar('ListHistory', [busca, limite, offset]);
    const f = talvezFalhar('ListHistory'); if (f) return f;
    const itens = busca
      ? window.__estado.historico.filter((h) => h.text.includes(busca))
      : window.__estado.historico;
    return Promise.resolve(itens);
  },
  DeleteHistory: (id) => {
    registrar('DeleteHistory', [id]);
    window.__estado.historico = window.__estado.historico.filter((h) => h.id !== id);
    return Promise.resolve();
  },
  PasteAgain: (id) => { registrar('PasteAgain', [id]);
    const f = talvezFalhar('PasteAgain'); if (f) return f;
    return Promise.resolve(); },

  GetConfig: () => { registrar('GetConfig', []);
    const f = talvezFalhar('GetConfig'); if (f) return f;
    return Promise.resolve(structuredClone(window.__estado.config)); },
  SetConfig: (patch) => {
    registrar('SetConfig', [structuredClone(patch)]);
    const f = talvezFalhar('SetConfig'); if (f) return f;
    return Promise.resolve();
  },
  ListDevices: () => { registrar('ListDevices', []); return Promise.resolve(window.__estado.dispositivos); },
  PauseHotkeys: () => { registrar('PauseHotkeys', []); return Promise.resolve(); },
  ResumeHotkeys: () => { registrar('ResumeHotkeys', []); return Promise.resolve(); },
  TestHotkey: (combo) => { registrar('TestHotkey', [combo]);
    const f = talvezFalhar('TestHotkey'); if (f) return f;
    return Promise.resolve(window.__estado.atalhoAtivo === combo); },

  ListModels: () => { registrar('ListModels', []); return Promise.resolve(window.__estado.modelos); },
  DownloadModel: (id) => { registrar('DownloadModel', [id]); return Promise.resolve(); },
  SelectModel: (id) => { registrar('SelectModel', [id]);
    const f = talvezFalhar('SelectModel'); if (f) return f;
    return Promise.resolve(); },
  RemoveModel: (id) => { registrar('RemoveModel', [id]); return Promise.resolve(); },

  ListTerms: () => { registrar('ListTerms', []); return Promise.resolve(window.__estado.termos); },
  UpsertTerm: (t) => {
    registrar('UpsertTerm', [structuredClone(t)]);
    const f = talvezFalhar('UpsertTerm'); if (f) return f;
    if (!t.id) { t = { ...t, id: window.__estado.termos.length + 1 }; window.__estado.termos.push(t); }
    return Promise.resolve(t);
  },
  DeleteTerm: (id) => {
    registrar('DeleteTerm', [id]);
    window.__estado.termos = window.__estado.termos.filter((x) => x.id !== id);
    return Promise.resolve();
  },

  Diagnostics: () => { registrar('Diagnostics', []);
    return Promise.resolve({ versao: '1.2.3', dataDir: 'C:/Users/x/AppData/Roaming/lunna-speak',
      motor: { running: true, modelId: 'ggml-small' } }); },
}}};
`;

/**
 * Abre o pop-up com o shim do runtime instalado.
 *
 * Espelha o que o host Go faz em internal/adapters/overlay: injeta
 * webview2-shim.js ANTES de qualquer script da página (lá é
 * AddScriptToExecuteOnDocumentCreated, aqui é addInitScript) e depois entrega
 * eventos chamando window.__lunnaOverlayPost.
 *
 * Nenhum WebView2 envolvido: é o mesmo código rodando num Chromium comum, que
 * é o que a separação do bridge.js torna possível.
 */
export async function abrirPopup(browser, base) {
  const shim = await readFile(new URL('../frontend/overlay/webview2-shim.js', import.meta.url), 'utf8');
  const pagina = await browser.newPage();
  paginaAtual = pagina;
  const erros = [];
  pagina.on('pageerror', (e) => erros.push(e.message));
  pagina.on('console', (m) => { if (m.type() === 'error') erros.push(m.text()); });

  await pagina.addInitScript(shim);
  await pagina.goto(`${base}/overlay/index.html`);
  pagina.__erros = erros;
  // Entrega um evento como o host entregaria.
  pagina.emitir = (type, payload) =>
    pagina.evaluate(({ t, p }) => window.__lunnaOverlayPost({ type: t, payload: p }), { t: type, p: payload });
  return pagina;
}

/**
 * Abre a janela principal com o stub instalado, o boot concluído e a aba
 * pedida visível.
 *
 * O `aba` existe porque a janela abre no Início, e a maioria dos testes é
 * sobre outra tela. Deixar cada teste clicar na aba espalharia a mesma linha
 * por trinta lugares; e confiar na aba padrão faria todos eles quebrarem no
 * dia em que o padrão mudasse -- que foi justamente o que aconteceu quando o
 * Início entrou.
 */
export async function abrirJanela(browser, base, prepararEstado = null, aba = 'history') {
  const pagina = await browser.newPage();
  paginaAtual = pagina;
  const errosDeConsole = [];
  pagina.on('pageerror', (e) => errosDeConsole.push(e.message));
  pagina.on('console', (m) => { if (m.type() === 'error') errosDeConsole.push(m.text()); });

  await pagina.addInitScript(STUB);
  await pagina.goto(`${base}/main/index.html`);
  if (prepararEstado) await pagina.evaluate(prepararEstado);
  await pagina.evaluate(async () => {
    const m = await import('./main.js');
    await m.iniciar();
  });
  if (aba && aba !== 'home') await pagina.locator(`.tabs button[data-tab="${aba}"]`).click();
  pagina.__erros = errosDeConsole;
  return pagina;
}


/** Última página aberta, para o relato de erro do runner. */
export function ultimaPagina() { return paginaAtual; }
