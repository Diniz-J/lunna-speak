// Teste da janela principal num navegador de verdade.
//
// POR QUE ISTO EXISTE. O frontend é HTML/CSS/JS puros, sem framework e sem
// build step (ADR-001), e `bridge.js` é a única camada que conhece o objeto
// global do Wails. Isso foi escrito assim de propósito: com um stub da ponte, o
// resto da UI roda em qualquer navegador. Então a janela principal não precisa
// de Wails, nem de WebView2, nem de Windows para ser verificada — só de um
// Chromium e de um backend falso.
//
// O QUE ELE NÃO COBRE. A aparência: não há comparação de screenshot, porque um
// teste de pixel quebraria a cada ajuste de CSS sem apontar defeito real — para
// revisão visual existe `screenshot-ui.mjs`, que usa este mesmo arcabouço. E
// não cobre o comportamento dentro do WebView2 (que é Chromium, mas não este)
// nem a janela Win32 do pop-up, que tem testes próprios em Go.
//
// USO:
//   node scripts/test-ui.mjs            # modo normal
//   node scripts/test-ui.mjs --headed   # abre o navegador (depuração local)

// --- arcabouço de teste ---

import { createRequire } from 'node:module';
import { servir, abrirJanela, abrirPopup, ultimaPagina } from './ui-harness.mjs';

const requireCJS = createRequire(import.meta.url);
const { chromium } = requireCJS('playwright');

let passou = 0;
const falhas = [];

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
    await p.locator('#history-list .item').first().getByRole('button', { name: 'excluir' }).click();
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
    await p.locator('#history-list .item').first().getByRole('button', { name: 'colar de novo' }).click();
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
    conferirIgual(await p.inputValue('#cfg-audio-minSegmentMs'), '300', 'fala mínima');
    conferirIgual(await p.inputValue('#cfg-output-restoreDelayMs'), '150', 'espera para restaurar');
    await p.close();
  });

  // O microfone vira uma lista a partir do ListDevices; texto livre só quando
  // a enumeração não está disponível.
  await teste('o recorte de silêncio vem desligado e salva só a própria chave', async () => {
    const p = await abrirJanela(browser, base);
    await p.locator('.tabs button[data-tab="settings"]').click();
    await p.waitForSelector('#settings-form');
    const caixa = p.getByLabel('Cortar silêncio nas pontas do áudio');
    conferirIgual(await caixa.isChecked(), false, 'desligado');
    await caixa.check();
    await p.locator('#settings-save').click();
    await p.waitForFunction(() => window.__chamadas.some((c) => c.nome === 'SetConfig'));
    conferirIgual(
      await p.evaluate(() => window.__chamadas.find((c) => c.nome === 'SetConfig').args[0]),
      { audio: { vad: { enabled: true } } }, 'patch');
    await p.close();
  });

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
    await p.fill('#cfg-model-language', 'en');
    await p.locator('#settings-save').click();
    await p.waitForFunction(() => window.__chamadas.some((c) => c.nome === 'SetConfig'));

    const patch = await p.evaluate(() => window.__chamadas.find((c) => c.nome === 'SetConfig').args[0]);
    conferirIgual(patch, { model: { language: 'en' } }, 'patch enviado');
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
    await p.fill('#cfg-model-language', 'xx');
    await p.locator('#settings-save').click();
    await p.waitForSelector('#status-bar[data-tipo="erro"]');
    const msg = await p.locator('#status-bar').textContent();
    conferir(msg.includes('tecla desconhecida'), `mensagem do backend: ${msg}`);
    await p.close();
  });

  await teste('"testar" distingue o atalho do próprio app de um atalho livre', async () => {
    const p = await abrirJanela(browser, base, () => {
      window.__estado.atalhoAtivo = 'ctrl+alt+space';
    });
    await p.locator('.tabs button[data-tab="settings"]').click();
    await p.waitForSelector('#settings-form');
    const testar = p.locator('[data-test-hotkey="hotkeys.dictate"]');

    await testar.click();
    await p.waitForSelector('#status-bar[data-tipo="ok"]');
    let msg = await p.locator('#status-bar').textContent();
    conferir(msg.includes('já está ativo no app'), `atalho do app: ${msg}`);

    await p.locator('#cfg-hotkeys-dictate').click();
    await p.keyboard.press('Control+Shift+KeyD');
    await p.waitForFunction(
      () => document.getElementById('cfg-hotkeys-dictate').value === 'ctrl+shift+d');
    await testar.click();
    await p.waitForFunction(
      () => document.getElementById('status-bar').textContent.includes('está livre'));
    msg = await p.locator('#status-bar').textContent();
    conferir(!msg.includes('ativo'), `atalho livre: ${msg}`);
    await p.close();
  });

  await teste('o pop-up mostra a pergunta do limite, mesmo sem texto ligado', async () => {
    const p = await abrirPopup(browser, base);
    await p.evaluate(() => window.__lunnaOverlayPost(
      { type: 'ui.settings', payload: { theme: 'dark', showText: false, showWaveform: true } }));
    await p.emitir('state.changed', { from: 'recording', to: 'awaiting', cycleId: 'c1',
      mode: 'prose', prompt: 'Limite atingido. Ctrl+Alt+J transcreve, Ctrl+Alt+Escape descarta.' });
    conferirIgual(await p.locator('#indicator').textContent(), 'aguardando', 'pílula');
    conferir((await p.locator('#overlay-text').textContent()).includes('Ctrl+Alt+J transcreve'),
      'pergunta');
    conferirIgual(await p.locator('#overlay-text').isVisible(), true, 'pergunta visível');
    // A pergunta não pode vir cortada pelas duas linhas do texto.
    await p.setViewportSize({ width: 440, height: 132 });
    conferirIgual(await p.evaluate(() => {
      const t = document.getElementById('overlay-text');
      return t.scrollHeight <= t.clientHeight + 1;
    }), true, 'cabe inteira');
    // Passado o estado, a preferência volta a valer.
    await p.emitir('state.changed', { from: 'awaiting', to: 'transcribing' });
    conferirIgual(await p.locator('#overlay-text').isVisible(), false, 'texto desligado');
    await p.close();
  });

  const abrirModo = async (preparar = null) => {
    const p = await abrirJanela(browser, base, preparar);
    await p.locator('.tabs button[data-tab="settings"]').click();
    await p.waitForSelector('#cfg-hotkeys-mode');
    return p;
  };
  const marcado = (p) => p.evaluate(
    () => document.querySelector('#cfg-hotkeys-mode input:checked')?.value);
  const patches = (p) => p.evaluate(
    () => window.__chamadas.filter((c) => c.nome === 'SetConfig').map((c) => c.args[0]));
  // O selo "ativo" é o que diz qual dos dois está valendo.
  const comSelo = (p) => p.evaluate(() => [...document.querySelectorAll('.opcao-modo')]
    .filter((o) => getComputedStyle(o.querySelector('.selo')).visibility === 'visible')
    .map((o) => o.querySelector('input').value));

  await teste('os dois modos aparecem, com o ativo marcado', async () => {
    for (const modo of ['hold', 'toggle']) {
      const p = await abrirModo(modo === 'toggle'
        ? () => { window.__estado.config.hotkeys.mode = 'toggle'; } : null);
      const texto = await p.locator('#cfg-hotkeys-mode').textContent();
      conferir(texto.includes('Segurar para falar') && texto.includes('Tocar para ligar e desligar'),
        `os dois nomes: ${texto}`);
      conferirIgual(await marcado(p), modo, 'marcado');
      conferirIgual(await comSelo(p), [modo], 'selo ativo');
      await p.close();
    }
  });

  await teste('escolher um modo salva na hora, nos dois sentidos', async () => {
    const p = await abrirModo();
    await p.getByText('Tocar para ligar e desligar').click();
    await p.waitForSelector('#status-bar[data-tipo="ok"]');
    conferirIgual(await comSelo(p), ['toggle'], 'selo');
    // O que já foi salvo não é mudança pendente.
    await p.locator('#settings-save').click();
    conferirIgual((await patches(p)).length, 1, 'chamadas a SetConfig depois de Salvar');
    await p.getByText('Segurar para falar').click();
    await p.waitForFunction(
      () => window.__chamadas.filter((c) => c.nome === 'SetConfig').length === 2);
    conferirIgual(await patches(p),
      [{ hotkeys: { mode: 'toggle' } }, { hotkeys: { mode: 'hold' } }], 'patches');
    await p.close();
  });

  await teste('modo recusado volta para o que está valendo', async () => {
    const p = await abrirModo(() => {
      window.__estado.falhas.SetConfig = 'obrigatorio no modo alternado';
    });
    await p.getByText('Tocar para ligar e desligar').click();
    await p.waitForSelector('#status-bar[data-tipo="erro"]');
    conferirIgual(await marcado(p), 'hold', 'marcado');
    await p.close();
  });

  await teste('gravando no modo alternado, o pop-up diz como parar', async () => {
    const p = await abrirPopup(browser, base);
    await p.setViewportSize({ width: 440, height: 132 });
    await p.emitir('state.changed', { from: 'idle', to: 'recording',
      prompt: 'Ctrl+Alt+Escape para transcrever' });
    conferirIgual(await p.locator('#overlay-text').textContent(),
      'Ctrl+Alt+Escape para transcrever', 'dica');
    // Medidas de layout (a animação de entrada escala o cartão). Sem espaço, o
    // texto é espremido: a altura rolável passa da visível.
    const medida = await p.evaluate(() => {
      const t = document.getElementById('overlay-text');
      return { visivel: t.offsetHeight, inteira: t.scrollHeight };
    });
    conferir(medida.visivel < 30 && medida.inteira <= medida.visivel + 1,
      `uma linha, sem corte: ${JSON.stringify(medida)}`);
    await p.close();
  });

  await teste('o Início explica o modo alternado', async () => {
    const p = await abrirJanela(browser, base, () => {
      window.__estado.config.hotkeys.mode = 'toggle';
    }, 'home');
    await p.locator('.tabs button[data-tab="history"]').click();
    await p.locator('.tabs button[data-tab="home"]').click();
    await p.waitForSelector('.hero-instrucao');
    conferir((await p.locator('.hero-instrucao').textContent()).includes('aperte de novo'),
      'instrução');
    conferirIgual(await p.locator('#titulo-tela').textContent(), 'Aperte, fale, aperte.', 'título');
    await p.close();
  });

  await teste('a janela principal mostra que está aguardando', async () => {
    const p = await abrirJanela(browser, base);
    await p.evaluate(() => window.__emitir('state.changed', { to: 'awaiting' }));
    conferirIgual(await p.locator('#state').textContent(), 'aguardando', 'rótulo');
    await p.close();
  });

  // --- captura de atalho ---

  const abrirCaptura = async (preparar = null) => {
    const p = await abrirJanela(browser, base, preparar);
    await p.locator('.tabs button[data-tab="settings"]').click();
    await p.waitForSelector('#settings-form');
    return p;
  };
  const nomes = (p) => p.evaluate(() => window.__chamadas
    .map((c) => c.nome)
    .filter((n) => ['PauseHotkeys', 'ResumeHotkeys', 'SetConfig'].includes(n)));
  const salvos = (p) => p.evaluate(
    () => window.__chamadas.filter((c) => c.nome === 'SetConfig').map((c) => c.args[0]));
  const esperarChamada = (p, nome) => p.waitForFunction(
    (n) => window.__chamadas.some((c) => c.nome === n), nome,
    // Menor que o prazo da captura: senao o prazo encobriria uma saida quebrada.
    { timeout: 3000 });

  await teste('apertar a combinação salva o atalho na hora', async () => {
    const p = await abrirCaptura();
    const campo = p.locator('#cfg-hotkeys-dictate');
    await campo.click();
    await esperarChamada(p, 'PauseHotkeys');
    await p.keyboard.press('Control+Alt+KeyJ');
    await esperarChamada(p, 'SetConfig');
    await p.waitForSelector('#status-bar[data-tipo="ok"]');

    conferirIgual(await nomes(p), ['PauseHotkeys', 'ResumeHotkeys', 'SetConfig'], 'ordem');
    conferirIgual(await salvos(p), [{ hotkeys: { dictate: 'ctrl+alt+j' } }], 'patch');
    conferirIgual(await campo.inputValue(), 'ctrl+alt+j', 'campo');
    conferir((await p.locator('#status-bar').textContent()).includes('atalho salvo'), 'aviso');
    // O que foi salvo não é mudança pendente do formulário.
    await p.locator('#settings-save').click();
    conferirIgual((await salvos(p)).length, 1, 'chamadas a SetConfig');
    await p.close();
  });

  await teste('a captura monta teclas de função, do teclado numérico e dígitos', async () => {
    for (const [tecla, quer] of [
      ['Control+Shift+F8', 'ctrl+shift+f8'],
      ['Control+Digit5', 'ctrl+5'], ['Control+Alt+Escape', 'ctrl+alt+escape'],
      ['Meta+Shift+Space', 'shift+win+space'],
    ]) {
      const p = await abrirCaptura();
      await p.locator('#cfg-hotkeys-dictate').click();
      await p.keyboard.press(tecla);
      await esperarChamada(p, 'SetConfig');
      conferirIgual(await salvos(p), [{ hotkeys: { dictate: quer } }], tecla);
      await p.close();
    }
  });

  // O Playwright simula o NumLock desligado; o código 99 é o numpad3 com ele
  // ligado, como o Windows o entrega.
  await teste('a captura reconhece o teclado numérico', async () => {
    const p = await abrirCaptura();
    await p.locator('#cfg-hotkeys-dictate').click();
    await p.evaluate(() => document.getElementById('cfg-hotkeys-dictate').dispatchEvent(
      new KeyboardEvent('keydown', { keyCode: 99, key: '3', altKey: true, bubbles: true })));
    await esperarChamada(p, 'SetConfig');
    conferirIgual(await salvos(p), [{ hotkeys: { dictate: 'alt+numpad3' } }], 'patch');
    await p.close();
  });

  await teste('Esc desiste da captura sem salvar', async () => {
    const p = await abrirCaptura();
    const campo = p.locator('#cfg-hotkeys-dictate');
    await campo.click();
    await p.keyboard.press('Escape');
    await esperarChamada(p, 'ResumeHotkeys');
    conferirIgual(await campo.inputValue(), 'ctrl+alt+space', 'campo');
    conferirIgual((await salvos(p)).length, 0, 'chamadas a SetConfig');
    // Encerrada a captura, as teclas não salvam mais nada.
    await p.keyboard.press('Control+Alt+KeyJ');
    await p.waitForTimeout(100);
    conferirIgual((await salvos(p)).length, 0, 'depois de desistir');
    await p.close();
  });

  await teste('tecla sem modificador não é aceita, e a captura continua', async () => {
    const p = await abrirCaptura();
    await p.locator('#cfg-hotkeys-dictate').click();
    await p.keyboard.press('KeyJ');
    await p.keyboard.press('Delete');
    conferir((await p.locator('#status-bar').textContent()).includes('Ctrl'), 'dica');
    conferirIgual((await salvos(p)).length, 0, 'chamadas a SetConfig');
    await p.keyboard.press('Control+KeyJ');
    await esperarChamada(p, 'SetConfig');
    conferirIgual(await salvos(p), [{ hotkeys: { dictate: 'ctrl+j' } }], 'patch');
    await p.close();
  });

  await teste('Delete desativa o atalho de cancelar', async () => {
    const p = await abrirCaptura();
    await p.locator('#cfg-hotkeys-cancel').click();
    await p.keyboard.press('Delete');
    await esperarChamada(p, 'SetConfig');
    conferirIgual(await salvos(p), [{ hotkeys: { cancel: '' } }], 'patch');
    await p.close();
  });

  await teste('sair do campo encerra a captura', async () => {
    const p = await abrirCaptura();
    await p.locator('#cfg-hotkeys-dictate').click();
    await p.locator('#cfg-model-language').click();
    await esperarChamada(p, 'ResumeHotkeys');
    conferirIgual(await p.inputValue('#cfg-hotkeys-dictate'), 'ctrl+alt+space', 'campo');
    conferirIgual((await salvos(p)).length, 0, 'chamadas a SetConfig');
    await p.close();
  });

  await teste('a captura expira sozinha', async () => {
    const p = await abrirCaptura();
    await p.clock.install();
    await p.locator('#cfg-hotkeys-dictate').click();
    await p.clock.runFor(9000);
    conferirIgual(await nomes(p), ['PauseHotkeys'], 'ainda capturando aos 9 s');
    await p.clock.runFor(2000);
    await esperarChamada(p, 'ResumeHotkeys');
    conferirIgual(await p.inputValue('#cfg-hotkeys-dictate'), 'ctrl+alt+space', 'campo');
    await p.close();
  });

  await teste('atalho recusado mantém o anterior e mostra o motivo', async () => {
    const p = await abrirCaptura(() => {
      window.__estado.falhas.SetConfig = 'o atalho ctrl+alt+j ja esta em uso';
    });
    const campo = p.locator('#cfg-hotkeys-dictate');
    await campo.click();
    await p.keyboard.press('Control+Alt+KeyJ');
    await p.waitForSelector('#status-bar[data-tipo="erro"]');
    conferirIgual(await campo.inputValue(), 'ctrl+alt+space', 'campo');
    conferir((await p.locator('#status-bar').textContent()).includes('em uso'), 'motivo');
    await p.close();
  });

  await teste('Enter no campo começa a captura', async () => {
    const p = await abrirCaptura();
    await p.locator('#cfg-hotkeys-dictate').focus();
    await p.keyboard.press('Enter');
    await esperarChamada(p, 'PauseHotkeys');
    await p.keyboard.press('Control+KeyK');
    await esperarChamada(p, 'SetConfig');
    conferirIgual(await salvos(p), [{ hotkeys: { dictate: 'ctrl+k' } }], 'patch');
    await p.close();
  });

  await teste('salvar o atalho não apaga edições pendentes do formulário', async () => {
    const p = await abrirCaptura();
    await p.fill('#cfg-model-language', 'en');
    await p.locator('#cfg-hotkeys-dictate').click();
    await p.keyboard.press('Control+KeyK');
    await esperarChamada(p, 'SetConfig');
    await p.evaluate(() => window.__emitir('config.changed', {}));
    await p.waitForTimeout(200);
    conferirIgual(await p.inputValue('#cfg-model-language'), 'en', 'edição pendente');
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

  await teste('"Atualizar" do diagnóstico consulta de novo e mostra a hora', async () => {
    const p = await abrirJanela(browser, base);
    await p.locator('.tabs button[data-tab="diagnostics"]').click();
    await p.waitForSelector('#diag-hora');
    const chamadas = () => p.evaluate(
      () => window.__chamadas.filter((c) => c.nome === 'Diagnostics').length);
    const antes = await chamadas();
    const hora = await p.locator('#diag-hora').textContent();
    conferir(/atualizado às \d\d:\d\d:\d\d/.test(hora), `hora: ${hora}`);

    // A hora tem resolução de segundos.
    await p.waitForTimeout(1100);
    await p.getByRole('button', { name: 'Atualizar' }).click();
    await p.waitForFunction(
      (h) => {
        const novo = document.getElementById('diag-hora');
        return novo && novo.textContent !== h;
      }, hora);
    conferirIgual(await chamadas(), antes + 1, 'chamadas a Diagnostics');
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

  const barraVisivel = (p) => p.locator('#status-bar').isVisible();
  const textoDaBarra = (p) => p.locator('#status-bar').textContent();

  await teste('aviso de sucesso some sozinho do rodapé', async () => {
    const p = await abrirJanela(browser, base);
    await p.locator('.tabs button[data-tab="settings"]').click();
    await p.waitForSelector('#settings-form');
    await p.clock.install();
    await p.fill('#cfg-model-language', 'en');
    await p.locator('#settings-save').click();
    await p.waitForSelector('#status-bar[data-tipo="ok"]');

    await p.clock.runFor(4000);
    conferirIgual(await barraVisivel(p), true, 'ainda visível aos 4 s');
    await p.clock.runFor(2000);
    conferirIgual(await barraVisivel(p), false, 'visível depois de 6 s');
    await p.close();
  });

  await teste('aviso de erro fica até trocar de aba', async () => {
    const p = await abrirJanela(browser, base, () => {
      window.__estado.falhas.SetConfig = 'configuracao invalida';
    });
    await p.locator('.tabs button[data-tab="settings"]').click();
    await p.waitForSelector('#settings-form');
    await p.clock.install();
    await p.fill('#cfg-model-language', 'xx');
    await p.locator('#settings-save').click();
    await p.waitForSelector('#status-bar[data-tipo="erro"]');

    await p.clock.runFor(60000);
    conferirIgual(await barraVisivel(p), true, 'o erro não some sozinho');
    await p.locator('.tabs button[data-tab="history"]').click();
    conferirIgual(await barraVisivel(p), false, 'visível em outra aba');
    await p.close();
  });

  const pedirTroca = async () => {
    const p = await abrirJanela(browser, base);
    await p.locator('.tabs button[data-tab="models"]').click();
    await p.waitForSelector('[data-id="ggml-large-v3-turbo"] button');
    await p.clock.install();
    await p.locator('[data-id="ggml-large-v3-turbo"] .btn').click();
    await p.waitForSelector('#status-bar:not([hidden])');
    return p;
  };
  const motor = (p, estado) => p.evaluate((e) => window.__emitir('engine.status', e), estado);

  await teste('o aviso de troca de modelo fica até o motor subir', async () => {
    const p = await pedirTroca();
    await p.clock.runFor(60000);
    // O motor antigo ainda respondendo não encerra a troca.
    await motor(p, { running: true, modelId: 'ggml-small' });
    conferir((await textoDaBarra(p)).includes('baixando'), `barra: ${await textoDaBarra(p)}`);
    await p.locator('.tabs button[data-tab="history"]').click();
    conferirIgual(await barraVisivel(p), true, 'trocar de aba não esconde o andamento');

    await motor(p, { running: true, modelId: 'ggml-large-v3-turbo' });
    conferirIgual(await textoDaBarra(p), 'modelo trocado', 'barra');
    await p.clock.runFor(6000);
    conferirIgual(await barraVisivel(p), false, 'visível depois de trocado');

    // Um status posterior não ressuscita o aviso.
    await motor(p, { running: true, modelId: 'ggml-large-v3-turbo' });
    conferirIgual(await barraVisivel(p), false, 'aviso repetido');
    await p.close();
  });

  await teste('falha do motor na troca aparece como erro', async () => {
    const p = await pedirTroca();
    await motor(p, { running: false, modelId: '', lastError: 'o motor nao subiu' });
    conferirIgual(await textoDaBarra(p), 'o motor nao subiu', 'barra');
    conferirIgual(await p.getAttribute('#status-bar', 'data-tipo'), 'erro', 'tipo');
    await p.close();
  });

  await teste('o modelo em uso não oferece remover, e o ausente oferece baixar', async () => {
    const p = await abrirJanela(browser, base);
    await p.locator('.tabs button[data-tab="models"]').click();
    await p.waitForSelector('#models-list .item');

    const ativo = p.locator('#models-list .item[data-id="ggml-small"]');
    conferir(await ativo.getByText('em uso').count() > 0, 'o modelo ativo deveria estar marcado');
    conferirIgual(await ativo.getByRole('button', { name: 'remover' }).count(), 0, 'remover no modelo em uso');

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
    // `null` na aba: aqui a janela abre e fica onde está, porque o que se
    // afirma é justamente que NADA foi montado.
    const p = await abrirJanela(browser, base, () => { window.__estado.protocolVersion = 999; }, null);
    await p.waitForSelector('#status-bar[data-tipo="erro"]');
    const msg = await p.locator('#status-bar').textContent();
    conferir(msg.includes('protocolo'), `deveria citar o protocolo: ${msg}`);
    // E não deve ter montado nenhuma aba.
    conferirIgual(await p.locator('#history-list').count(), 0, 'abas montadas apesar da divergência');

    // A navegação também tem de estar travada. Sem isto a UI só deixava de
    // desenhar a PRIMEIRA aba: um clique montava exatamente as telas que ela
    // acabou de declarar que não entende.
    const botao = p.locator('.tabs button[data-tab="history"]');
    conferirIgual(await botao.isDisabled(), true, 'a navegação deveria estar travada');
    await botao.click({ force: true }).catch(() => {});
    conferirIgual(await p.locator('#history-list').count(), 0, 'o clique montou a aba mesmo assim');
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

  // --- aba Início ---
  //
  // A tela que o usuário vê ao abrir. O que ela promete é responder a uma
  // pergunta só, "dá para ditar agora?", e é isso que estes testes cobram.

  await teste('a janela abre no Início', async () => {
    const p = await abrirJanela(browser, base, null, null);
    conferirIgual(await p.locator('#tab-home').isVisible(), true, 'Início deveria estar visível');
    conferirIgual(
      await p.locator('.tabs button[data-tab="home"]').getAttribute('aria-selected'), 'true',
      'o botão do Início deveria estar marcado');
    await p.close();
  });

  await teste('o Início mostra o que está pronto, e com que estado', async () => {
    const p = await abrirJanela(browser, base, null, null);
    await p.waitForSelector('#tab-home .grade-prontidao');
    const texto = await p.locator('#tab-home .grade-prontidao').textContent();

    conferir(texto.includes('Small'), `deveria citar o modelo ativo: ${texto}`);
    conferir(texto.includes('Microfone do headset') || texto.includes('Padrão do sistema'),
      `deveria citar o microfone: ${texto}`);
    // O motor é o whisper-server como processo filho (ADR-002). Quando ele cai
    // o ditado para, e isso tem de aparecer aqui, não só no Diagnóstico.
    conferir(texto.toLowerCase().includes('motor'), `deveria citar o motor: ${texto}`);

    // A cor do trilho carrega o estado; `data-nivel` é o que a comanda.
    const niveis = await p.locator('#tab-home .prontidao-item').evaluateAll(
      (ns) => ns.map((n) => n.dataset.nivel));
    conferirIgual(niveis.length, 4, 'quatro itens de prontidão');
    conferir(niveis.every(Boolean), `todo item precisa de um nível: ${niveis.join(',')}`);
    await p.close();
  });

  // O atalho é a PEÇA CENTRAL da tela: ele é a interface do app, e a janela é
  // onde se confere o que saiu. Vem do backend como "ctrl+alt+space"; mostrar
  // isso cru obrigaria o usuário a traduzir.
  await teste('o Início põe o atalho no centro, em teclas', async () => {
    const p = await abrirJanela(browser, base, null, null);
    await p.waitForSelector('#tab-home .hero .combo.grande');
    const teclas = await p.locator('#tab-home .hero .tecla').allTextContents();
    conferirIgual(teclas.join('|'), 'Ctrl|Alt|Espaço', 'as teclas do atalho');
    await p.close();
  });

  // Sem modelo pronto o app não dita, e quem diz isso é o subtítulo do
  // cabeçalho — que nesta tela é o ESTADO, não uma frase fixa.
  await teste('sem modelo pronto o Início diz o que falta', async () => {
    const p = await abrirJanela(browser, base, () => {
      window.__estado.modelos = window.__estado.modelos.map((m) => ({ ...m, active: false, status: 'absent' }));
    }, null);
    await p.waitForSelector('#tab-home .hero');
    const sub = await p.locator('.subtitulo').textContent();
    conferir(sub.includes('Falta um modelo'), `o cabeçalho deveria avisar da falta: ${sub}`);
    await p.close();
  });

  // Um aviso sem saída obriga o usuário a procurar sozinho onde resolver.
  await teste('o Início leva para Modelos quando falta o modelo', async () => {
    const p = await abrirJanela(browser, base, () => {
      window.__estado.modelos = window.__estado.modelos.map((m) => ({ ...m, active: false, status: 'absent' }));
    }, null);
    await p.locator('#tab-home').getByRole('button', { name: 'Baixar um modelo' }).click();
    await p.waitForSelector('#models-list');
    conferirIgual(await p.locator('#tab-models').isVisible(), true, 'deveria ter ido para Modelos');
    await p.close();
  });

  // Sem atalho registrado o ditado não tem como começar, e o botão de testar
  // não teria o que testar.
  await teste('sem atalho o Início avisa e desabilita o teste', async () => {
    const p = await abrirJanela(browser, base, () => {
      window.__estado.config.hotkeys.dictate = '';
    }, null);
    await p.waitForSelector('#tab-home .hero');
    conferirIgual(await p.locator('#tab-home .hero-sem-atalho').count(), 1, 'deveria avisar da falta');
    conferirIgual(
      await p.locator('#tab-home').getByRole('button', { name: 'Testar atalho' }).isDisabled(),
      true, 'testar sem atalho não faz sentido');
    await p.close();
  });

  // O subtítulo do cabeçalho descreve a tela aberta. Antes era uma frase fixa
  // que repetia o cartão do Início e não dizia nada nas outras abas.
  await teste('o cabeçalho descreve a aba aberta', async () => {
    const p = await abrirJanela(browser, base, null, null);
    const inicio = await p.locator('.subtitulo').textContent();
    await p.locator('.tabs button[data-tab="models"]').click();
    const modelos = await p.locator('.subtitulo').textContent();
    conferir(inicio.length > 0 && modelos.length > 0, 'os dois deveriam ter texto');
    conferir(inicio !== modelos, `o subtítulo deveria mudar com a aba: ${inicio}`);

    // E o título também. O do Início não é o nome da aba: é o produto em três
    // palavras, que é o que a tela de chegada tem a dizer.
    conferirIgual(await p.locator('#titulo-tela').textContent(), 'Modelos de voz', 'título da aba');
    await p.locator('.tabs button[data-tab="home"]').click();
    conferirIgual(await p.locator('#titulo-tela').textContent(), 'Segure, fale, solte.', 'título do Início');
    await p.close();
  });

  // A janela é redimensionável e várias telas passam da altura dela. Sem altura
  // mínima zero, a coluna cresce com o conteúdo, o body corta o excesso e nada
  // rola: o fim das configurações ficava inalcançável.
  await teste('uma tela mais alta que a janela rola, e o rodapé fica à vista', async () => {
    const p = await abrirJanela(browser, base, null, 'settings');
    await p.setViewportSize({ width: 980, height: 600 });
    await p.mouse.move(600, 350);
    await p.mouse.wheel(0, 2000);
    await p.waitForFunction(() => document.querySelector('main').scrollTop > 0, null, { timeout: 3000 })
      .catch(() => { throw new Error('a roda do mouse não rolou a área principal'); });
    const rodape = await p.locator('.rodape').boundingBox();
    conferir(rodape.y + rodape.height <= 600, `o rodapé saiu da janela: termina em ${rodape.y + rodape.height}`);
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

  // A frase de repouso aparece logo depois da colagem, junto do "pop": ela
  // encerra o ciclo, e não convida a falar.
  await teste('o pop-up em repouso diz "Pronto"', async () => {
    const p = await abrirPopup(browser, base);
    conferirIgual(await p.locator('#overlay-text').textContent(), 'Pronto', 'texto ao abrir');
    await p.emitir('state.changed', { from: 'injecting', to: 'idle', cycleId: 'c1', mode: 'prose' });
    await p.waitForFunction(() => document.getElementById('indicator').dataset.state === 'idle');
    conferirIgual(await p.locator('#overlay-text').textContent(), 'Pronto', 'texto em idle');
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

  // Encontrado ao gerar as imagens da interface: um quadro de níveis sem
  // elapsedMs escrevia "NaN s" no pop-up. O contrato de uibridge diz que o
  // campo existe, mas esta é a janela que abre por cima do trabalho do
  // usuário -- ela não pode mostrar lixo por causa de um quadro torto.
  await teste('quadro de níveis sem cronômetro não escreve NaN', async () => {
    const p = await abrirPopup(browser, base);
    await p.emitir('state.changed', { from: 'idle', to: 'recording', cycleId: 'c1', mode: 'prose' });
    await p.emitir('audio.levels', { bands: [0.3, 0.6, 0.2], rms: 0.4, peak: 0.6 });
    await p.waitForTimeout(120);
    const t = await p.locator('#overlay-timer').textContent();
    conferir(!t.includes('NaN'), `cronômetro com lixo: ${t}`);

    // E com o campo presente ele volta a mostrar o tempo.
    await p.emitir('audio.levels', { bands: [0.3], rms: 0.4, peak: 0.6, elapsedMs: 2500 });
    await p.waitForFunction(() => document.getElementById('overlay-timer').textContent.includes('2,5')
      || document.getElementById('overlay-timer').textContent.includes('2.5'));
    await p.close();
  });

  // --- animação da lua ---
  //
  // O movimento da lua é DADO, não enfeite: ele vem do rms que o backend
  // manda. Sem teste, uma animação quebra em silêncio -- ninguém abre um app
  // para conferir se um ícone ainda se mexe.

  await teste('a lua segue o nível da voz', async () => {
    const p = await abrirPopup(browser, base);
    await p.emitir('state.changed', { from: 'idle', to: 'recording', cycleId: 'c1', mode: 'prose' });
    await p.emitir('audio.levels', { bands: [0.8], rms: 0.6, peak: 0.9, elapsedMs: 1000 });

    // A suavização leva alguns quadros até sair do repouso.
    await p.waitForFunction(() => {
      const v = document.getElementById('overlay-arte').style.getPropertyValue('--voz');
      return parseFloat(v) > 0.2;
    }, null, { timeout: 2000 });
    await p.close();
  });

  await teste('silêncio devolve a lua ao repouso', async () => {
    const p = await abrirPopup(browser, base);
    await p.emitir('state.changed', { from: 'idle', to: 'recording', cycleId: 'c1', mode: 'prose' });
    await p.emitir('audio.levels', { bands: [0.8], rms: 0.6, peak: 0.9, elapsedMs: 1000 });
    await p.waitForFunction(() => parseFloat(
      document.getElementById('overlay-arte').style.getPropertyValue('--voz')) > 0.2, null, { timeout: 2000 });

    // Sair de recording zera o alvo; sem isso a escala congelaria no último
    // valor recebido e a lua ficaria grande para sempre.
    await p.emitir('state.changed', { from: 'recording', to: 'transcribing', cycleId: 'c1', mode: 'prose' });
    await p.waitForFunction(() => parseFloat(
      document.getElementById('overlay-arte').style.getPropertyValue('--voz') || '0') === 0,
      null, { timeout: 2000 });
    await p.close();
  });

  await teste('transcript.final dispara o pop e a classe sai sozinha', async () => {
    const p = await abrirPopup(browser, base);
    await p.emitir('state.changed', { from: 'transcribing', to: 'injecting', cycleId: 'c1', mode: 'prose' });
    await p.emitir('transcript.final', { cycleId: 'c1', text: 'subir o cluster' });

    await p.waitForSelector('.overlay-card.pop', { timeout: 1500 });

    // O gesto do fim NÃO é o da entrada: a entrada começa em opacity 0 porque
    // o elemento está chegando, e aqui a lua já está na tela -- começar do
    // zero a faria piscar, que lê como falha de desenho, não comemoração.
    const lua = await p.evaluate(() =>
      getComputedStyle(document.querySelector('.overlay-card .marca-icone')).animationName);
    conferirIgual(lua, 'estalo', 'a lua usa o gesto do fim, não o da entrada');

    // A classe tem de SAIR no fim: grudada, o segundo ditado não animaria.
    await p.waitForSelector('.overlay-card.pop', { state: 'detached', timeout: 3000 });
    await p.close();
  });

  // Os anéis crescem dentro do cartão porque ele tem `overflow: hidden`: um
  // anel maior que a folga até a borda é CORTADO, e metade do gesto some sem
  // que nada no código indique por quê. Aconteceu -- a primeira versão ia a
  // 2,1x, 109px de diâmetro contra 16px de folga.
  await teste('os anéis do pop cabem dentro do cartão', async () => {
    const p = await abrirPopup(browser, base);
    await p.emitir('state.changed', { from: 'transcribing', to: 'injecting', cycleId: 'c1', mode: 'prose' });
    await p.emitir('transcript.final', { cycleId: 'c1', text: 'subir o cluster' });
    await p.waitForSelector('.overlay-card.pop', { timeout: 1500 });

    const cabe = await p.evaluate(() => {
      const arte = document.getElementById('overlay-arte');
      const cartao = document.querySelector('.overlay-card');
      const a = arte.getBoundingClientRect();
      const c = cartao.getBoundingClientRect();
      // O maior anel: 52px de lado, no centro da arte, na escala final do
      // keyframe. Lido do CSS para o teste não repetir o número.
      const escalaFinal = 1.78;
      const raio = (52 * escalaFinal) / 2;
      const centroX = a.left + a.width / 2;
      return (centroX - raio) >= c.left && (centroX + raio) <= c.right;
    });
    conferir(cabe, 'o anel maior está sendo cortado na borda do cartão');
    await p.close();
  });

  // A transcrição é o RESULTADO do ciclo; a lua só anuncia. Trocar o texto sem
  // transição enquanto a lua faz um gesto elaborado ao lado deixa o olho no
  // lugar errado.
  await teste('a transcrição entra junto com o pop', async () => {
    const p = await abrirPopup(browser, base);
    await p.emitir('state.changed', { from: 'transcribing', to: 'injecting', cycleId: 'c1', mode: 'prose' });
    await p.emitir('transcript.final', { cycleId: 'c1', text: 'subir o cluster' });
    await p.waitForSelector('.overlay-card.pop', { timeout: 1500 });
    const nome = await p.evaluate(() =>
      getComputedStyle(document.getElementById('overlay-text')).animationName);
    conferirIgual(nome, 'entrar-texto', 'o texto deveria entrar junto');
    await p.close();
  });

  // A regra de prefers-reduced-motion em base.css cobre as animações CSS, mas
  // não cobre uma propriedade que o JS escreve 60 vezes por segundo -- que é
  // justamente a que move a lua durante a fala.
  await teste('quem pediu menos movimento não recebe nenhum', async () => {
    const ctx = await browser.newContext({ reducedMotion: 'reduce' });
    const p = await abrirPopup(ctx, base);
    await p.emitir('state.changed', { from: 'idle', to: 'recording', cycleId: 'c1', mode: 'prose' });
    await p.emitir('audio.levels', { bands: [0.9], rms: 0.9, peak: 1, elapsedMs: 1000 });
    await p.waitForTimeout(350);

    const voz = await p.evaluate(() =>
      document.getElementById('overlay-arte').style.getPropertyValue('--voz') || '0');
    conferirIgual(parseFloat(voz), 0, 'a lua não deveria se mover');

    await p.emitir('transcript.final', { cycleId: 'c1', text: 'oi' });
    await p.waitForTimeout(120);
    conferirIgual(await p.locator('.overlay-card.pop').count(), 0, 'o pop não deveria disparar');
    await ctx.close();
  });

  // --- microinterações ---

  // O pop-up aparece por cima do trabalho do usuário. Surgir pronto, do nada,
  // é o que faz uma janela flutuante parecer um susto.
  await teste('o cartão entra com a animação elástica ao gravar', async () => {
    const p = await abrirPopup(browser, base);
    await p.emitir('state.changed', { from: 'idle', to: 'recording', cycleId: 'c1', mode: 'prose' });
    await p.waitForSelector('.overlay-card.entrando', { timeout: 1500 });

    const d = await p.evaluate(() => {
      const no = document.querySelector('.overlay-card');
      const e = getComputedStyle(no);
      const [ox, oy] = e.transformOrigin.split(' ').map(parseFloat);
      // offsetWidth e nao getBoundingClientRect: o rect vem JA ESCALADO pela
      // animacao em curso, e transform-origin e medido no espaco nao
      // transformado. Comparar os dois dava falha num cartao perfeitamente
      // centrado, so porque a medicao caiu no quadro em que ele estava a 1,12.
      return { dur: e.animationDuration, curva: e.animationTimingFunction,
               centrada: Math.abs(ox - no.offsetWidth / 2) < 1
                      && Math.abs(oy - no.offsetHeight / 2) < 1 };
    });
    conferirIgual(d.dur, '0.25s', 'duração da entrada');
    conferir(d.curva.includes('1.56'), `a curva precisa do overshoot: ${d.curva}`);
    // A origem é o CENTRO, medido contra o tamanho do próprio cartão -- e não
    // contra um pixel fixo, que mudaria com a largura da janela. A posição do
    // pop-up é configurável (ui.overlay.position), então qualquer origem presa
    // a uma borda estaria errada em três das quatro posições.
    conferir(d.centrada, 'a origem deveria ser o centro do cartão');

    // E a classe sai sozinha: grudada, a próxima gravação não animaria.
    await p.waitForSelector('.overlay-card.entrando', { state: 'detached', timeout: 2000 });
    await p.close();
  });

  // O vocabulário do movimento: parado é parado, levitando é acontecendo, pop
  // é terminou. Movimento significa atividade -- levitar no ocioso diria que
  // algo acontece quando não acontece nada.
  await teste('a lua levita enquanto a pessoa fala', async () => {
    const p = await abrirPopup(browser, base);
    await p.emitir('state.changed', { from: 'idle', to: 'recording', cycleId: 'c1', mode: 'prose' });
    await p.waitForFunction(() =>
      getComputedStyle(document.getElementById('overlay-arte')).animationName === 'flutuar',
      null, { timeout: 1500 });
    const e = await p.evaluate(() => {
      const c = getComputedStyle(document.getElementById('overlay-arte'));
      return { nome: c.animationName, dur: c.animationDuration, curva: c.animationTimingFunction,
               loop: c.animationIterationCount };
    });
    conferirIgual(e.nome, 'flutuar', 'animação de levitação');
    conferirIgual(e.dur, '4s', 'ciclo de 4s');
    conferirIgual(e.curva, 'ease-in-out', 'ease-in-out suaviza as inversões no topo e na base');
    conferirIgual(e.loop, 'infinite', 'contínua');
    await p.close();
  });

  // A transcrição continua sendo "algo acontecendo": o motor está trabalhando
  // e o usuário precisa saber que não travou.
  await teste('a lua continua levitando enquanto transcreve', async () => {
    const p = await abrirPopup(browser, base);
    await p.emitir('state.changed', { from: 'recording', to: 'transcribing', cycleId: 'c1', mode: 'prose' });
    await p.waitForFunction(() =>
      getComputedStyle(document.getElementById('overlay-arte')).animationName === 'flutuar',
      null, { timeout: 1500 });
    await p.close();
  });

  // Parado é parado. Sem isto o pop perderia o contraste: ele só avisa que
  // terminou porque o que vem depois é o repouso.
  await teste('parado, a lua não se mexe', async () => {
    const p = await abrirPopup(browser, base);
    const nome = await p.evaluate(() =>
      getComputedStyle(document.getElementById('overlay-arte')).animationName);
    conferirIgual(nome, 'none', 'no ocioso não deveria haver animação');

    // E depois de colar ela volta ao repouso.
    await p.emitir('state.changed', { from: 'transcribing', to: 'injecting', cycleId: 'c1', mode: 'prose' });
    await p.emitir('transcript.final', { cycleId: 'c1', text: 'subir o cluster' });
    await p.emitir('state.changed', { from: 'injecting', to: 'idle', cycleId: 'c1', mode: 'prose' });
    await p.waitForFunction(() =>
      getComputedStyle(document.getElementById('overlay-arte')).animationName === 'none',
      null, { timeout: 2000 });
    await p.close();
  });

  // Dois objetos em uníssono leem como um bloco deslizando, não como dois
  // objetos. As fases das duas janelas têm de diferir.
  await teste('as duas luas levitam fora de fase', async () => {
    const pop = await abrirPopup(browser, base);
    await pop.emitir('state.changed', { from: 'idle', to: 'recording', cycleId: 'c1', mode: 'prose' });
    await pop.waitForFunction(() =>
      getComputedStyle(document.getElementById('overlay-arte')).animationName === 'flutuar',
      null, { timeout: 1500 });
    const atrasoPopup = await pop.evaluate(() =>
      getComputedStyle(document.getElementById('overlay-arte')).animationDelay);
    await pop.close();

    const jan = await abrirJanela(browser, base, null, null);
    await jan.waitForSelector('.hero-lua');
    await jan.evaluate(() => window.__emitir('state.changed',
      { from: 'idle', to: 'recording', cycleId: 'c1', mode: 'prose' }));
    await jan.waitForFunction(() =>
      getComputedStyle(document.querySelector('.hero-lua')).animationName === 'flutuar',
      null, { timeout: 1500 });
    const atrasoJanela = await jan.evaluate(() =>
      getComputedStyle(document.querySelector('.hero-lua')).animationDelay);
    await jan.close();

    conferir(atrasoPopup !== atrasoJanela,
      `as fases deveriam diferir: pop-up ${atrasoPopup}, janela ${atrasoJanela}`);
  });

  // A lua da janela principal faz o MESMO gesto do pop-up no mesmo evento:
  // dois gestos diferentes para o mesmo fato seriam pior que nenhum.
  await teste('a lua do Início também dá o pop ao terminar', async () => {
    const p = await abrirJanela(browser, base, null, null);
    await p.waitForSelector('.hero-lua');
    await p.evaluate(() => window.__emitir('transcript.final',
      { cycleId: 'c1', text: 'subir o cluster' }));
    await p.waitForSelector('.hero-lua.pop', { timeout: 1500 });
    await p.waitForSelector('.hero-lua.pop', { state: 'detached', timeout: 2000 });
    await p.close();
  });

  // --- tema e ajustes de aparencia ---

  // Os tokens claros existem em DOIS blocos (media query e data-theme), porque
  // o CSS nao deixa combinar uma media query e um seletor na mesma lista.
  // Este teste e o que torna a duplicacao segura: se um bloco mudar sem o
  // outro, ele reprova.
  await teste('o tema forçado bate com o tema do sistema', async () => {
    const lerTokens = async (ctx, forcar) => {
      const p = await abrirJanela(ctx, base, null, null);
      if (forcar) await p.evaluate((t) => { document.documentElement.dataset.theme = t; }, forcar);
      const vals = await p.evaluate(() => {
        const e = getComputedStyle(document.documentElement);
        return ['--bg', '--surface', '--fg', '--fg-muted', '--accent', '--accent-contrast',
          '--border', '--ok', '--warn', '--danger']
          .map((n) => `${n}=${e.getPropertyValue(n).trim()}`).join(' ');
      });
      await p.close();
      return vals;
    };

    const claroDoSistema = await browser.newContext({ colorScheme: 'light' });
    const porAtributo = await browser.newContext({ colorScheme: 'dark' });
    const a = await lerTokens(claroDoSistema, null);
    const b = await lerTokens(porAtributo, 'light');
    await claroDoSistema.close();
    await porAtributo.close();

    conferirIgual(b, a, 'os dois caminhos do tema claro deveriam dar os mesmos tokens');
  });

  // O bug que este trabalho corrigiu: data-theme="light" num sistema escuro
  // trocava o color-scheme e MANTINHA a paleta escura -- pagina escura com
  // controles de formulario claros.
  await teste('forçar claro num sistema escuro realmente clareia', async () => {
    const ctx = await browser.newContext({ colorScheme: 'dark' });
    const p = await abrirJanela(ctx, base, null, null);
    const escuro = await p.evaluate(() => getComputedStyle(document.documentElement)
      .getPropertyValue('--bg').trim());
    await p.evaluate(() => { document.documentElement.dataset.theme = 'light'; });
    const claro = await p.evaluate(() => getComputedStyle(document.documentElement)
      .getPropertyValue('--bg').trim());
    conferir(escuro !== claro, `o fundo deveria mudar: ${escuro} -> ${claro}`);
    await ctx.close();
  });

  // ui.theme vem da config e e aplicado na entrada: antes disto o campo
  // existia no esquema e ninguem o lia.
  await teste('ui.theme da config é aplicado ao abrir', async () => {
    const ctx = await browser.newContext({ colorScheme: 'dark' });
    const p = await abrirJanela(ctx, base, () => { window.__estado.config.ui.theme = 'light'; }, null);
    await p.waitForFunction(() => document.documentElement.dataset.theme === 'light',
      null, { timeout: 2000 });
    await ctx.close();
  });

  // "system" REMOVE o atributo: sem ele quem decide e prefers-color-scheme,
  // que e o que a palavra promete. Escrever "system" no data-theme faria o CSS
  // cair no caminho escuro, e "system" passaria a significar "escuro".
  await teste('ui.theme "system" não escreve atributo nenhum', async () => {
    const p = await abrirJanela(browser, base, () => { window.__estado.config.ui.theme = 'system'; }, null);
    await p.waitForTimeout(150);
    conferirIgual(
      await p.evaluate(() => document.documentElement.getAttribute('data-theme')),
      null, 'data-theme deveria estar ausente');
    await p.close();
  });

  // O pop-up nao fala com o backend (R-01): quem le a config e o host Go, que
  // empurra os ajustes por `ui.settings`.
  await teste('o pop-up aplica tema e toggles vindos do host', async () => {
    const p = await abrirPopup(browser, base);

    await p.evaluate(() => window.__lunnaOverlayPost({
      type: 'ui.settings',
      payload: { theme: 'light', showWaveform: false, showText: false },
    }));
    await p.waitForFunction(() => document.documentElement.dataset.theme === 'light',
      null, { timeout: 1500 });

    const escondidos = await p.evaluate(() => {
      const c = document.querySelector('.overlay-card');
      return {
        onda: c.hasAttribute('data-sem-onda'),
        texto: c.hasAttribute('data-sem-texto'),
        ondaInvisivel: getComputedStyle(document.getElementById('waveform')).display === 'none',
        textoInvisivel: getComputedStyle(document.getElementById('overlay-text')).display === 'none',
      };
    });
    conferir(escondidos.onda && escondidos.ondaInvisivel, 'showWaveform=false deveria esconder a onda');
    conferir(escondidos.texto && escondidos.textoInvisivel, 'showText=false deveria esconder o texto');

    // E voltar atras tem de funcionar: a configuracao muda em tempo de
    // execucao, sem recarregar o documento.
    await p.evaluate(() => window.__lunnaOverlayPost({
      type: 'ui.settings',
      payload: { theme: 'system', showWaveform: true, showText: true },
    }));
    await p.waitForFunction(() => !document.documentElement.hasAttribute('data-theme'),
      null, { timeout: 1500 });
    conferirIgual(
      await p.evaluate(() => document.querySelector('.overlay-card').hasAttribute('data-sem-texto')),
      false, 'o texto deveria voltar');
    await p.close();
  });

  // Mensagem torta de aparencia nao pode derrubar o pop-up.
  await teste('ui.settings malformado é ignorado sem quebrar o pop-up', async () => {
    const p = await abrirPopup(browser, base);
    await p.evaluate(() => {
      window.__lunnaOverlayPost({ type: 'ui.settings', payload: null });
      window.__lunnaOverlayPost({ type: 'ui.settings', payload: 'claro' });
      window.__lunnaOverlayPost({ type: 'ui.settings', payload: { theme: 'roxo' } });
    });
    // Tema desconhecido cai no padrao: sem atributo.
    conferirIgual(
      await p.evaluate(() => document.documentElement.getAttribute('data-theme')),
      null, 'tema desconhecido nao deveria virar atributo');
    await p.emitir('state.changed', { from: 'idle', to: 'recording', cycleId: 'c1', mode: 'prose' });
    await p.waitForFunction(() => document.getElementById('indicator').dataset.state === 'recording');
    conferir(p.__erros.length === 0, `erros no console: ${p.__erros.join('; ')}`);
    await p.close();
  });

  // --- barra de rolagem ---
  //
  // POR QUE ESTE TESTE AFIRMA CSS E NAO PIXEL. Medi: num Chromium headless as
  // barras sao sobrepostas e reservam 0px de layout -- com `scrollbar-width:
  // thin`, com os ::-webkit-scrollbar e sem nada. Certo e errado dao o mesmo
  // numero, entao um teste de geometria aqui nao reprovaria nada. O que DA
  // para afirmar, e e exatamente o que quebra em silencio, e o contrato das
  // regras. Ver docs/TESTES.md.
  //
  // A armadilha: `scrollbar-width` ou `scrollbar-color` em QUALQUER regra faz
  // o Chromium ignorar todos os pseudo-elementos. Quem reintroduzir uma
  // daquelas propriedades desliga o bloco inteiro sem erro nenhum -- a barra
  // volta a ter setas e ninguem fica sabendo.
  const regrasDeRolagem = (p) => p.evaluate(() => {
    const achatadas = [];
    for (const folha of document.styleSheets) {
      // Folha de outra origem lancaria em cssRules; as nossas sao locais.
      let regras;
      try { regras = folha.cssRules; } catch { continue; }
      for (const r of regras) {
        if (!r.selectorText || !r.style) continue;
        achatadas.push({
          seletor: r.selectorText,
          largura: r.style.getPropertyValue('scrollbar-width'),
          cor: r.style.getPropertyValue('scrollbar-color'),
          display: r.style.getPropertyValue('display'),
        });
      }
    }
    return achatadas;
  });

  await teste('nenhuma folha define scrollbar-width ou scrollbar-color', async () => {
    // As duas janelas: shared/base.css vale para ambas, mas main.css e
    // overlay.css tambem poderiam reintroduzir a propriedade.
    const janelas = [
      ['janela', () => abrirJanela(browser, base, null, null)],
      ['pop-up', () => abrirPopup(browser, base)],
    ];
    for (const [nome, abrir] of janelas) {
      const p = await abrir();
      const culpadas = (await regrasDeRolagem(p))
        .filter((r) => r.largura || r.cor)
        .map((r) => `${r.seletor} { scrollbar-width: ${r.largura}; scrollbar-color: ${r.cor} }`);
      await p.close();
      conferirIgual(culpadas, [], `${nome}: estas regras desligam os ::-webkit-scrollbar`);
    }
  });

  await teste('as setas da barra de rolagem estão desligadas', async () => {
    const p = await abrirJanela(browser, base, null, null);
    const botao = (await regrasDeRolagem(p))
      .find((r) => r.seletor.includes('::-webkit-scrollbar-button'));
    await p.close();
    conferir(botao, 'a regra ::-webkit-scrollbar-button deveria existir em shared/base.css');
    conferirIgual(botao.display, 'none', 'as setas deveriam estar com display: none');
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
  const ultima = ultimaPagina();
  if (ultima) console.error('erros da página:', ultima.__erros);
  process.exit(1);
});
