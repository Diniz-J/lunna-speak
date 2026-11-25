// Teste da janela principal num navegador de verdade.
//
// POR QUE ISTO EXISTE. O frontend é HTML/CSS/JS puros, sem framework e sem
// build step (ADR-001), e `bridge.js` é a única camada que conhece o objeto
// global do Wails. Isso foi escrito assim de propósito: com um stub da ponte, o
// resto da UI roda em qualquer navegador. Então a janela principal não precisa
// de Wails, nem de WebView2, nem de Windows para ser verificada — só de um
// Chromium e de um backend falso.
//
// O QUE ELE NÃO COBRE. A aparência (não há comparação de screenshot), o
// comportamento dentro do WebView2 (que é Chromium, mas não este), e o pop-up
// flutuante, que depende de janela Win32 e está bloqueado no R-01.
//
// USO:
//   node scripts/test-ui.mjs            # modo normal
//   node scripts/test-ui.mjs --headed   # abre o navegador (depuração local)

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

const raiz = join(fileURLToPath(new URL('.', import.meta.url)), '..', 'frontend');

const TIPOS = {
  '.html': 'text/html; charset=utf-8',
  '.js': 'text/javascript; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
};

/** Servidor estático mínimo. Módulos ES não carregam de file:// (CORS). */
function servir() {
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

// --- backend falso, espelhando uibridge.API ---
//
// Mora numa string porque roda DENTRO da página, via addInitScript. As chamadas
// ficam registradas em window.__chamadas para o teste afirmar o que a UI pediu.
const STUB = `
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
    hotkeys: { dictate: 'ctrl+alt+space', cancel: 'ctrl+alt+x', togglePromptMode: '', releasePollMillis: 15 },
    audio: { deviceId: '', frameMillis: 20, minSegmentMillis: 300, maxSegmentSeconds: 120 },
    whisper: { binaryPath: '', host: '127.0.0.1', port: 0, threads: 0, gpu: 'auto',
               temperature: 0, beamSize: 0, startupTimeoutMs: 20000, requestTimeoutMs: 120000,
               maxRestarts: 3, initialPromptBudget: 700, extraArgs: [] },
    model: { active: 'ggml-small', language: 'pt', allowDownload: true },
    output: { method: 'paste', restoreClipboard: true, restoreDelayMillis: 150, typeIntervalMillis: 0 },
    history: { enabled: true, retentionDays: 0 },
    ui: { startMinimized: false },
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
  TestHotkey: (combo) => { registrar('TestHotkey', [combo]);
    const f = talvezFalhar('TestHotkey'); if (f) return f;
    return Promise.resolve(); },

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
async function abrirPopup(browser, base) {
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

// --- arcabouço de teste ---

let passou = 0;
const falhas = [];
let paginaAtual = null;

async function teste(nome, fn) {
  try {
    await fn();
    passou++;
    console.log(`  ok   ${nome}`);
  } catch (err) {
    falhas.push({ nome, err });
    console.log(`  FALHA ${nome}`);
    console.log(`       ${err.message.split('\n')[0]}`);
  }
}

function conferir(cond, msg) {
  if (!cond) throw new Error(msg);
}

function conferirIgual(obtido, querido, msg) {
  const a = JSON.stringify(obtido);
  const b = JSON.stringify(querido);
  if (a !== b) throw new Error(`${msg}: obtido ${a}, quer ${b}`);
}

/** Abre a janela principal com o stub instalado e o boot já concluído. */
async function abrirJanela(browser, base, prepararEstado = null) {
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
  pagina.__erros = errosDeConsole;
  return pagina;
}

async function main() {
  const { srv, porta } = await servir();
  const base = `http://127.0.0.1:${porta}`;
  const browser = await chromium.launch({ headless: !process.argv.includes('--headed') });

  console.log('janela principal:');

  await teste('o boot mostra o histórico e a versão do app', async () => {
    const p = await abrirJanela(browser, base);
    await p.waitForSelector('#history-list .item');
    const n = await p.locator('#history-list .item').count();
    conferirIgual(n, 2, 'itens no histórico');
    conferirIgual(await p.locator('#app-version').textContent(), '1.2.3 (abc1234)', 'versão');
    conferir(p.__erros.length === 0, `erros no console: ${p.__erros.join('; ')}`);
    await p.close();
  });

  // O ponto que mais importa num frontend sem framework: texto do usuário
  // nunca é interpretado como HTML.
  await teste('transcrição com < e & entra como texto, não como HTML', async () => {
    const p = await abrirJanela(browser, base);
    await p.waitForSelector('#history-list .item');
    const item = p.locator('#history-list .item').nth(1);
    const txt = await item.locator('.texto').textContent();
    conferir(txt.includes('<script>'), `o texto literal deveria aparecer, veio: ${txt}`);
    // Nenhum <script> real foi criado a partir do dado.
    const scripts = await p.locator('#history-list script').count();
    conferirIgual(scripts, 0, 'scripts injetados pelo dado');
    await p.close();
  });

  await teste('a busca do histórico filtra e manda o termo ao backend', async () => {
    const p = await abrirJanela(browser, base);
    await p.waitForSelector('#history-list .item');
    await p.fill('#history-search', 'kubectl');
    await p.waitForFunction(() => document.querySelectorAll('#history-list .item').length === 1);
    const chamadas = await p.evaluate(() => window.__chamadas.filter((c) => c.nome === 'ListHistory'));
    conferir(chamadas.some((c) => c.args[0] === 'kubectl'), 'o termo buscado deveria chegar ao ListHistory');
    await p.close();
  });

  await teste('excluir uma entrada chama o backend e some da lista', async () => {
    const p = await abrirJanela(browser, base);
    await p.waitForSelector('#history-list .item');
    await p.locator('#history-list .item').first().getByText('excluir').click();
    await p.waitForFunction(() => document.querySelectorAll('#history-list .item').length === 1);
    const c = await p.evaluate(() => window.__chamadas.find((x) => x.nome === 'DeleteHistory'));
    conferirIgual(c.args, [1], 'id excluído');
    await p.close();
  });

  await teste('"colar de novo" reporta o erro do backend na barra de status', async () => {
    const p = await abrirJanela(browser, base, () => {
      window.__estado.falhas.PasteAgain = 'o clipboard está bloqueado por outro programa';
    });
    await p.waitForSelector('#history-list .item');
    await p.locator('#history-list .item').first().getByText('colar de novo').click();
    await p.waitForSelector('#status-bar[data-tipo="erro"]');
    const msg = await p.locator('#status-bar').textContent();
    conferir(msg.includes('clipboard'), `a mensagem do backend deveria aparecer, veio: ${msg}`);
    await p.close();
  });

  await teste('as abas trocam e cada uma busca seus dados', async () => {
    const p = await abrirJanela(browser, base);
    for (const [aba, seletor, metodo] of [
      ['settings', '#settings-form', 'GetConfig'],
      ['dictionary', '#terms-list', 'ListTerms'],
      ['models', '#models-list', 'ListModels'],
      ['diagnostics', '#diag-list', 'Diagnostics'],
    ]) {
      await p.locator(`.tabs button[data-tab="${aba}"]`).click();
      await p.waitForSelector(seletor);
      conferir(
        await p.evaluate((m) => window.__chamadas.some((c) => c.nome === m), metodo),
        `a aba ${aba} deveria chamar ${metodo}`,
      );
      conferirIgual(await p.locator(`#tab-${aba}`).isVisible(), true, `aba ${aba} visível`);
    }
    await p.close();
  });

  await teste('configurações carregam os valores atuais', async () => {
    const p = await abrirJanela(browser, base);
    await p.locator('.tabs button[data-tab="settings"]').click();
    await p.waitForSelector('#settings-form');
    conferirIgual(await p.inputValue('#cfg-hotkeys-dictate'), 'ctrl+alt+space', 'atalho de ditado');
    conferirIgual(await p.inputValue('#cfg-whisper-gpu'), 'auto', 'gpu');
    conferirIgual(await p.isChecked('#cfg-output-restoreClipboard'), true, 'restaurar clipboard');
    conferirIgual(await p.inputValue('#cfg-audio-minSegmentMillis'), '300', 'fala mínima');
    await p.close();
  });

  // O microfone vira uma lista a partir do ListDevices; texto livre só quando
  // a enumeração não está disponível.
  await teste('o microfone aparece como lista de dispositivos', async () => {
    const p = await abrirJanela(browser, base);
    await p.locator('.tabs button[data-tab="settings"]').click();
    await p.waitForSelector('#cfg-audio-deviceId');
    const tag = await p.evaluate(() => document.getElementById('cfg-audio-deviceId').tagName);
    conferirIgual(tag, 'SELECT', 'controle do microfone');
    const opcoes = await p.locator('#cfg-audio-deviceId option').allTextContents();
    conferir(opcoes.some((o) => o.includes('headset')), `faltou o dispositivo na lista: ${opcoes}`);
    await p.close();
  });

  // O comportamento central do formulário: patch PARCIAL. Mandar a config
  // inteira sobrescreveria o que outra janela mudou enquanto esta estava aberta.
  await teste('Salvar envia só o campo alterado, como patch aninhado', async () => {
    const p = await abrirJanela(browser, base);
    await p.locator('.tabs button[data-tab="settings"]').click();
    await p.waitForSelector('#settings-form');
    await p.fill('#cfg-hotkeys-dictate', 'ctrl+shift+d');
    await p.locator('#settings-save').click();
    await p.waitForFunction(() => window.__chamadas.some((c) => c.nome === 'SetConfig'));

    const patch = await p.evaluate(() => window.__chamadas.find((c) => c.nome === 'SetConfig').args[0]);
    conferirIgual(patch, { hotkeys: { dictate: 'ctrl+shift+d' } }, 'patch enviado');
    await p.close();
  });

  await teste('Salvar sem mudar nada não chama o backend', async () => {
    const p = await abrirJanela(browser, base);
    await p.locator('.tabs button[data-tab="settings"]').click();
    await p.waitForSelector('#settings-form');
    await p.locator('#settings-save').click();
    await p.waitForSelector('#status-bar:not([hidden])');
    conferirIgual(
      await p.evaluate(() => window.__chamadas.filter((c) => c.nome === 'SetConfig').length),
      0, 'chamadas a SetConfig',
    );
    await p.close();
  });

  await teste('erro de validação do backend aparece na barra de status', async () => {
    const p = await abrirJanela(browser, base, () => {
      window.__estado.falhas.SetConfig = 'configuracao invalida: hotkeys.dictate: tecla desconhecida';
    });
    await p.locator('.tabs button[data-tab="settings"]').click();
    await p.waitForSelector('#settings-form');
    await p.fill('#cfg-hotkeys-dictate', 'ctrl+xyz');
    await p.locator('#settings-save').click();
    await p.waitForSelector('#status-bar[data-tipo="erro"]');
    const msg = await p.locator('#status-bar').textContent();
    conferir(msg.includes('tecla desconhecida'), `mensagem do backend: ${msg}`);
    await p.close();
  });

  // Testar o atalho antes de salvar é o que evita o usuário gravar um combo
  // que outro programa já tem.
  await teste('"testar" manda o combo ao TestHotkey e mostra conflito', async () => {
    const p = await abrirJanela(browser, base, () => {
      window.__estado.falhas.TestHotkey = 'o atalho ctrl+alt+space já está em uso por outro programa';
    });
    await p.locator('.tabs button[data-tab="settings"]').click();
    await p.waitForSelector('#settings-form');
    await p.locator('[data-test-hotkey="hotkeys.dictate"]').click();
    await p.waitForSelector('#status-bar[data-tipo="erro"]');
    const c = await p.evaluate(() => window.__chamadas.find((x) => x.nome === 'TestHotkey'));
    conferirIgual(c.args, ['ctrl+alt+space'], 'combo testado');
    conferir((await p.locator('#status-bar').textContent()).includes('em uso'), 'conflito deveria aparecer');
    await p.close();
  });

  await teste('adicionar um termo manda termo e variantes separadas', async () => {
    const p = await abrirJanela(browser, base);
    await p.locator('.tabs button[data-tab="dictionary"]').click();
    await p.waitForSelector('#term-form');
    await p.fill('#term-input', 'goroutine');
    await p.fill('#term-variants', 'go rotina, gorotina');
    await p.locator('#term-form button[type="submit"]').click();
    await p.waitForFunction(() => window.__chamadas.some((c) => c.nome === 'UpsertTerm'));

    const t = await p.evaluate(() => window.__chamadas.find((c) => c.nome === 'UpsertTerm').args[0]);
    conferirIgual(t.term, 'goroutine', 'termo');
    conferirIgual(t.variants, ['go rotina', 'gorotina'], 'variantes');
    conferirIgual(t.enabled, true, 'habilitado');
    await p.close();
  });

  await teste('o modelo em uso não oferece remover, e o ausente oferece baixar', async () => {
    const p = await abrirJanela(browser, base);
    await p.locator('.tabs button[data-tab="models"]').click();
    await p.waitForSelector('#models-list .item');

    const ativo = p.locator('#models-list .item[data-id="ggml-small"]');
    conferir(await ativo.getByText('em uso').count() > 0, 'o modelo ativo deveria estar marcado');
    conferirIgual(await ativo.getByText('remover').count(), 0, 'remover no modelo em uso');

    const ausente = p.locator('#models-list .item[data-id="ggml-large-v3-turbo"]');
    conferir(await ausente.getByText('baixar e usar').count() > 0, 'o ausente deveria oferecer download');
    await p.close();
  });

  await teste('selecionar um modelo chama SelectModel com o id', async () => {
    const p = await abrirJanela(browser, base);
    await p.locator('.tabs button[data-tab="models"]').click();
    await p.waitForSelector('#models-list .item');
    await p.locator('#models-list .item[data-id="ggml-large-v3-turbo"]').getByText('baixar e usar').click();
    await p.waitForFunction(() => window.__chamadas.some((c) => c.nome === 'SelectModel'));
    const c = await p.evaluate(() => window.__chamadas.find((x) => x.nome === 'SelectModel'));
    conferirIgual(c.args, ['ggml-large-v3-turbo'], 'modelo selecionado');
    await p.close();
  });

  // model.progress chega ~4x por segundo durante um download de 1,5 GB: tem de
  // atualizar a barra sem recriar a lista a cada evento.
  await teste('model.progress preenche a barra do modelo certo', async () => {
    const p = await abrirJanela(browser, base);
    await p.locator('.tabs button[data-tab="models"]').click();
    await p.waitForSelector('#models-list .item');

    await p.evaluate(() => window.__emitir('model.progress', {
      modelId: 'ggml-large-v3-turbo', bytesDone: 500, bytesTotal: 1000, verifying: false, done: false,
    }));
    await p.waitForFunction(() => {
      const b = document.getElementById('progress-ggml-large-v3-turbo');
      return b && !b.hidden && b.value === 50;
    });
    conferirIgual(await p.locator('#progress-ggml-large-v3-turbo').getAttribute('title'), 'baixando', 'título');

    await p.evaluate(() => window.__emitir('model.progress', {
      modelId: 'ggml-large-v3-turbo', bytesDone: 1000, bytesTotal: 1000, verifying: true, done: false,
    }));
    await p.waitForFunction(() =>
      document.getElementById('progress-ggml-large-v3-turbo').title === 'verificando integridade');
    await p.close();
  });

  await teste('state.changed e engine.status atualizam o cabeçalho', async () => {
    const p = await abrirJanela(browser, base);
    await p.evaluate(() => {
      window.__emitir('state.changed', { from: 'idle', to: 'recording', cycleId: 'c1', mode: 'prose' });
      window.__emitir('engine.status', { running: true, modelId: 'ggml-small', endpoint: '', restarts: 0 });
    });
    await p.waitForFunction(() => document.getElementById('state').dataset.state === 'recording');
    conferir((await p.locator('#engine-status').textContent()).includes('ggml-small'), 'motor no cabeçalho');

    await p.evaluate(() => window.__emitir('engine.status',
      { running: false, modelId: '', endpoint: '', restarts: 3, lastError: 'o motor nao subiu' }));
    await p.waitForFunction(() => document.getElementById('engine-status').dataset.state === 'error');
    await p.close();
  });

  await teste('session.error mostra a mensagem que o backend mandou', async () => {
    const p = await abrirJanela(browser, base);
    await p.evaluate(() => window.__emitir('session.error', {
      code: 'device_unavailable', message: 'o microfone está em uso por outro programa',
      cycleId: 'c1', recoverable: true,
    }));
    await p.waitForSelector('#status-bar[data-tipo="erro"]');
    const msg = await p.locator('#status-bar').textContent();
    conferirIgual(msg, 'o microfone está em uso por outro programa', 'mensagem exibida');
    await p.close();
  });

  await teste('transcript.final recarrega o histórico quando a aba está visível', async () => {
    const p = await abrirJanela(browser, base);
    await p.waitForSelector('#history-list .item');
    const antes = await p.evaluate(() => window.__chamadas.filter((c) => c.nome === 'ListHistory').length);
    await p.evaluate(() => window.__emitir('transcript.final',
      { text: 'novo ditado', partial: false, language: 'pt', cycleId: 'c2', historyId: 3 }));
    await p.waitForFunction(
      (n) => window.__chamadas.filter((c) => c.nome === 'ListHistory').length > n, antes);
    await p.close();
  });

  // E não recarrega quando a aba está oculta: seria uma consulta ao banco por
  // ditado, sem ninguém ver o resultado.
  await teste('transcript.final não recarrega o histórico oculto', async () => {
    const p = await abrirJanela(browser, base);
    await p.locator('.tabs button[data-tab="models"]').click();
    await p.waitForSelector('#models-list .item');
    const antes = await p.evaluate(() => window.__chamadas.filter((c) => c.nome === 'ListHistory').length);
    await p.evaluate(() => window.__emitir('transcript.final',
      { text: 'x', partial: false, language: 'pt', cycleId: 'c3', historyId: 4 }));
    await p.waitForTimeout(150);
    conferirIgual(
      await p.evaluate(() => window.__chamadas.filter((c) => c.nome === 'ListHistory').length),
      antes, 'consultas ao histórico com a aba oculta',
    );
    await p.close();
  });

  // Divergência de protocolo é erro, não aviso: a UI para em vez de desenhar
  // telas com payloads que não entende (regra 3 do frontend/README.md).
  await teste('protocolo incompatível para a UI com erro', async () => {
    const p = await abrirJanela(browser, base, () => { window.__estado.protocolVersion = 999; });
    await p.waitForSelector('#status-bar[data-tipo="erro"]');
    const msg = await p.locator('#status-bar').textContent();
    conferir(msg.includes('protocolo'), `deveria citar o protocolo: ${msg}`);
    // E não deve ter montado nenhuma aba.
    conferirIgual(await p.locator('#history-list').count(), 0, 'abas montadas apesar da divergência');
    await p.close();
  });

  await teste('falha no ListHistory mostra o erro em vez de tela vazia', async () => {
    const p = await abrirJanela(browser, base, () => {
      window.__estado.falhas.ListHistory = 'banco de dados indisponível';
    });
    await p.waitForSelector('#history-list .erro');
    conferir(
      (await p.locator('#history-list .erro').textContent()).includes('banco de dados'),
      'a mensagem do backend deveria aparecer',
    );
    await p.close();
  });

  console.log('\npop-up do atalho:');

  // O TESTE MAIS IMPORTANTE DESTE ARQUIVO.
  //
  // O R-01 foi medido (ver docs/RISCOS.md): clicar em conteúdo focável dentro
  // do pop-up o ativa apesar do MA_NOACTIVATE, e a partir dali o ditado é
  // colado no nosso próprio app em vez de no editor do usuário. A regra está
  // escrita em comentário no index.html, mas comentário não impede ninguém de
  // adicionar um botão de fechar. Este teste impede.
  await teste('o pop-up NÃO contém nada focável (restrição do R-01)', async () => {
    const p = await abrirPopup(browser, base);
    const focaveis = await p.evaluate(() => {
      const seletor = 'a[href], button, input, select, textarea, [tabindex], [contenteditable]';
      return [...document.querySelectorAll(seletor)].map((el) => el.outerHTML.slice(0, 80));
    });
    conferirIgual(focaveis, [], 'elementos focáveis encontrados no pop-up');

    // E nenhum elemento consegue receber foco por programa, o que cobre
    // também um elemento focável por um caminho que o seletor não preveja.
    const focou = await p.evaluate(() => {
      for (const el of document.body.querySelectorAll('*')) {
        el.focus?.();
        if (document.activeElement === el) return el.tagName;
      }
      return null;
    });
    conferirIgual(focou, null, 'elemento que aceitou foco');
    await p.close();
  });

  await teste('o shim instala runtime.EventsOn e a porta do host', async () => {
    const p = await abrirPopup(browser, base);
    const tem = await p.evaluate(() => ({
      eventsOn: typeof window.runtime?.EventsOn,
      porta: typeof window.__lunnaOverlayPost,
    }));
    conferirIgual(tem, { eventsOn: 'function', porta: 'function' }, 'API do shim');
    await p.close();
  });

  await teste('state.changed atualiza indicador e texto', async () => {
    const p = await abrirPopup(browser, base);
    await p.emitir('state.changed', { from: 'idle', to: 'recording', cycleId: 'c1', mode: 'prose' });
    await p.waitForFunction(() => document.getElementById('indicator').dataset.state === 'recording');
    conferirIgual(await p.locator('#overlay-text').textContent(), 'Ouvindo...', 'texto em recording');

    await p.emitir('state.changed', { from: 'recording', to: 'transcribing', cycleId: 'c1', mode: 'prose' });
    await p.waitForFunction(() => document.getElementById('overlay-text').textContent === 'Transcrevendo...');
    await p.close();
  });

  await teste('transcript.final mostra o texto ditado, como texto', async () => {
    const p = await abrirPopup(browser, base);
    const ditado = 'kubectl apply -f <deployment> & espera';
    await p.emitir('transcript.final', { text: ditado, partial: false, language: 'pt', cycleId: 'c1', historyId: 1 });
    await p.waitForFunction((t) => document.getElementById('overlay-text').textContent === t, ditado);
    // O texto veio do que a pessoa falou: não pode virar marcação.
    conferirIgual(await p.locator('#overlay-text').evaluate((el) => el.children.length), 0,
      'filhos criados a partir do texto ditado');
    await p.close();
  });

  await teste('session.error mostra a mensagem do backend', async () => {
    const p = await abrirPopup(browser, base);
    await p.emitir('session.error', {
      code: 'engine_unavailable', message: 'o motor nao respondeu', cycleId: 'c1', recoverable: true,
    });
    await p.waitForFunction(() => document.getElementById('overlay-text').textContent === 'o motor nao respondeu');
    await p.close();
  });

  // Fora de recording não chegam mais níveis. Sem limpar, o último quadro
  // ficaria congelado na tela e o cronômetro mentindo.
  await teste('sair de recording limpa onda e cronômetro', async () => {
    const p = await abrirPopup(browser, base);
    await p.emitir('state.changed', { from: 'idle', to: 'recording', cycleId: 'c1', mode: 'prose' });
    await p.emitir('audio.levels', {
      rms: 0.5, peak: 0.8, bands: Array(24).fill(0.6), clipping: false, elapsedMs: 2500,
    });
    await p.waitForFunction(() => document.getElementById('overlay-timer').textContent === '2.5 s');

    await p.emitir('state.changed', { from: 'recording', to: 'transcribing', cycleId: 'c1', mode: 'prose' });
    await p.waitForFunction(() => document.getElementById('overlay-timer').textContent === '');
    await p.close();
  });

  // Um handler que explode não pode derrubar os outros: estado, onda e texto
  // são handlers diferentes do mesmo evento.
  await teste('um handler com erro não impede os outros', async () => {
    const p = await abrirPopup(browser, base);
    await p.evaluate(() => {
      window.__ok = false;
      window.runtime.EventsOn('state.changed', () => { throw new Error('proposital'); });
      window.runtime.EventsOn('state.changed', () => { window.__ok = true; });
    });
    await p.emitir('state.changed', { from: 'idle', to: 'recording', cycleId: 'c1', mode: 'prose' });
    await p.waitForFunction(() => window.__ok === true);
    // E o handler original do overlay continuou funcionando.
    await p.waitForFunction(() => document.getElementById('indicator').dataset.state === 'recording');
    await p.close();
  });

  await teste('mensagem malformada do host é ignorada sem quebrar o pop-up', async () => {
    const p = await abrirPopup(browser, base);
    await p.evaluate(() => {
      window.__lunnaOverlayPost(null);
      window.__lunnaOverlayPost({});
      window.__lunnaOverlayPost({ type: 42 });
      window.__lunnaOverlayPost({ type: 'evento.inexistente', payload: {} });
    });
    // Continua vivo e respondendo.
    await p.emitir('state.changed', { from: 'idle', to: 'recording', cycleId: 'c1', mode: 'prose' });
    await p.waitForFunction(() => document.getElementById('indicator').dataset.state === 'recording');
    conferir(p.__erros.length === 0, `erros no console: ${p.__erros.join('; ')}`);
    await p.close();
  });

  await browser.close();
  srv.close();

  console.log(`\n${passou} ok, ${falhas.length} falha(s)`);
  if (falhas.length > 0) {
    console.log('\ndetalhe das falhas:');
    for (const f of falhas) console.log(`\n${f.nome}:\n${f.err.stack}`);
    process.exit(1);
  }
}

main().catch((err) => {
  console.error(err);
  if (paginaAtual) console.error('erros da página:', paginaAtual.__erros);
  process.exit(1);
});
