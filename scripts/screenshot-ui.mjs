// Gera as imagens das telas, para revisão humana e para o README.
//
// POR QUE ISTO EXISTE. A aparência não tem teste automatizado, e é uma decisão
// (ADR-010): um teste de pixel quebraria a cada ajuste de CSS sem apontar
// defeito real. O que falta quando não há teste de pixel não é a comparação —
// é OLHAR. Este script tira essa fricção: um comando e as nove telas aparecem
// em disco, nos dois temas, prontas para revisão.
//
// Ele usa o MESMO arcabouço de `test-ui.mjs` (`ui-harness.mjs`): o mesmo
// backend falso, os mesmos dados. Se as imagens saíssem de uma montagem
// própria, elas mostrariam um app diferente do que os testes verificam, e a
// revisão visual deixaria de valer como revisão.
//
// USO:
//   node scripts/screenshot-ui.mjs [pasta]      # padrão: docs/telas
//
// As imagens saem em escala 2 porque é assim que o app aparece num monitor
// moderno; em escala 1 o texto fica com serrilhado que não existe na tela real.

import { mkdir, readFile } from 'node:fs/promises';
import { join } from 'node:path';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';

import { servir, abrirJanela, abrirPopup, raiz } from './ui-harness.mjs';

const requireCJS = createRequire(import.meta.url);
const { chromium } = requireCJS('playwright');

const saida = process.argv[2]
  ?? join(fileURLToPath(new URL('.', import.meta.url)), '..', 'docs', 'telas');

// A janela principal: o tamanho padrão de `main_wails.go`. Tirar a imagem em
// outro tamanho esconderia justamente os problemas de layout que ela deveria
// revelar.
const JANELA = { width: 980, height: 640 };

// O pop-up: o tamanho de `overlay.tamanhoPadrao`, pelo mesmo motivo.
const POPUP = { width: 440, height: 132 };

/** Níveis de áudio plausíveis, para a onda não sair reta nas imagens. */
const NIVEIS = {
  bands: Array.from({ length: 30 }, (_, i) => 0.25 + 0.65 * Math.abs(Math.sin(i * 1.7))),
  rms: 0.6,
  peak: 0.85,
  clipping: false,
  elapsedMs: 3400,
};

async function main() {
  await mkdir(saida, { recursive: true });
  const { srv, porta } = await servir();
  const base = `http://127.0.0.1:${porta}`;
  const browser = await chromium.launch();
  const feitas = [];

  /** Uma tela da janela principal. */
  async function janela(nome, aba, { tema = 'dark', preparar = null } = {}) {
    const p = await abrirJanela(
      await browser.newContext({ viewport: JANELA, deviceScaleFactor: 2, colorScheme: tema }),
      base, preparar, aba,
    );
    await p.waitForTimeout(250);
    await p.screenshot({ path: join(saida, `${nome}.png`) });
    await p.context().close();
    feitas.push(nome);
  }

  /** Uma tela do pop-up. O fundo sai transparente, como na janela sem borda. */
  async function popup(nome, eventos, { tema = 'dark' } = {}) {
    const p = await abrirPopup(
      await browser.newContext({ viewport: POPUP, deviceScaleFactor: 2, colorScheme: tema }),
      base,
    );
    for (const [tipo, carga] of eventos) await p.emitir(tipo, carga);
    await p.waitForTimeout(250);
    await p.screenshot({ path: join(saida, `${nome}.png`), omitBackground: true });
    await p.context().close();
    feitas.push(nome);
  }

  const gravando = { from: 'idle', to: 'recording', cycleId: 'c1', mode: 'prose' };

  await janela('01-inicio', null);
  await janela('02-inicio-claro', null, { tema: 'light' });
  await janela('03-historico', 'history');
  await janela('04-configuracoes', 'settings');
  await janela('05-modelos', 'models');
  await janela('06-dicionario', 'dictionary');
  await janela('07-diagnostico', 'diagnostics');

  // O Início quando falta o modelo: é o primeiro estado de quem acabou de
  // instalar, e o que mais precisa ser olhado por um humano.
  await janela('08-inicio-sem-modelo', null, {
    preparar: () => {
      window.__estado.modelos = window.__estado.modelos
        .map((m) => ({ ...m, active: false, status: 'absent' }));
    },
  });

  await popup('09-popup-ouvindo', [['state.changed', gravando], ['audio.levels', NIVEIS]]);
  await popup('10-popup-colado', [
    ['state.changed', { from: 'transcribing', to: 'injecting', cycleId: 'c1', mode: 'prose' }],
    ['transcript.final', { cycleId: 'c1', text: 'subir o cluster com kubectl apply' }],
  ]);

  await browser.close();
  srv.close();

  console.log(`${feitas.length} imagens em ${saida}`);
  for (const f of feitas) console.log(`  ${f}.png`);
}

// `raiz` e `readFile` entram no escopo para o erro abaixo conseguir dizer se o
// que faltou foi o frontend, e não o Playwright.
main().catch(async (err) => {
  await readFile(join(raiz, 'main', 'index.html')).catch(() => {
    console.error('frontend/main/index.html não encontrado — rode a partir da raiz do repositório');
  });
  console.error(err);
  process.exit(1);
});
