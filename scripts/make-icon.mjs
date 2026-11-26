// Gera assets/windows/lunna-speak.ico a partir da marca do app.
//
// POR QUE UM SCRIPT, E NAO UM .ICO DESENHADO A MAO. A marca mora em
// `frontend/shared/icons.js`, na funcao `marca()`, construida com
// createElementNS (ADR-010). Um .ico desenhado a parte seria uma SEGUNDA
// copia da geometria, e as duas sairiam de sincronia no primeiro ajuste --
// com o agravante de que ninguem percebe: o icone do executavel e a ultima
// coisa que alguem olha. Este script importa a funcao de verdade, no mesmo
// Chromium que os testes de interface ja exigem, e fotografa o resultado.
// Entao o icone nao PODE divergir da marca: ele e a marca.
//
// A cor tambem nao e um literal aqui: sai do token `--accent` de
// shared/base.css, com o tema escuro fixado. Mesma razao -- uma unica fonte
// para a paleta.
//
// POR QUE O .ICO E COMMITADO. O app com janela sai por `go build` puro
// (ADR-013), e o recurso de icone precisa estar em disco na hora da
// compilacao. Ver ADR-015.
//
// USO:
//   node scripts/make-icon.mjs
//   node scripts/make-icon.mjs --headed   # para olhar o que foi desenhado

import { writeFile, mkdir } from 'node:fs/promises';
import { join } from 'node:path';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';

import { servir } from './ui-harness.mjs';

const requireCJS = createRequire(import.meta.url);
const { chromium } = requireCJS('playwright');

const repo = join(fileURLToPath(new URL('.', import.meta.url)), '..');
const destino = join(repo, 'assets', 'windows', 'lunna-speak.ico');

// Os tamanhos que o Windows pede, do menor ao maior.
//
// 16 e o da barra de titulo e da lista de tarefas; 32 vai no Alt+Tab e no
// atalho; 48 e o da area de trabalho em "icones grandes"; 256 e o que a
// pagina de Programas e Recursos e o Explorer em modo Extra Grande usam. Os
// intermediarios (20, 24, 40) existem porque em 125% e 150% de escala o
// Windows pede justamente esses, e sem eles ele reamostra o 16 ou o 32 --
// que e exatamente como se consegue um icone borrado numa tela boa.
const TAMANHOS = [16, 20, 24, 32, 40, 48, 64, 128, 256];

// A pagina que desenha. Serve-se por interceptacao, na MESMA origem do
// servidor estatico, porque modulos ES nao carregam de file:// nem de
// about:blank -- o import de /shared/icons.js precisa de uma origem http.
const PAGINA = `<!doctype html>
<html lang="pt-BR" data-theme="dark">
<head>
  <meta charset="utf-8">
  <link rel="stylesheet" href="/shared/base.css">
  <style>
    html, body { margin: 0; background: transparent; }
    /* O alvo da foto. display:block tira o espaco de linha que um SVG
       inline carrega, e filter:none desliga o drop-shadow que .marca-icone
       aplica na interface -- halo faz sentido numa janela, nao num .ico. */
    #alvo { display: block; filter: none; }
  </style>
</head>
<body><div id="caixa"></div>
<script type="module">
  import { marca } from '/shared/icons.js';
  window.__desenhar = (tamanho) => {
    const caixa = document.getElementById('caixa');
    caixa.textContent = '';
    const svg = marca(tamanho);
    svg.id = 'alvo';
    svg.style.width = tamanho + 'px';
    svg.style.height = tamanho + 'px';
    caixa.append(svg);
  };
  window.__pronto = true;
</script>
</body></html>`;

/**
 * Monta o container .ico com os PNGs dentro.
 *
 * Formato: ICONDIR de 6 bytes, uma ICONDIRENTRY de 16 bytes por imagem, e os
 * dados em seguida. PNG embutido (em vez de BMP) e aceito desde o Windows
 * Vista e dispensa a mascara de transparencia AND que o BMP exigiria.
 *
 * A pegadinha do formato: 256 nao cabe no byte de largura, e o valor 0
 * significa 256. Um 256 escrito ali viraria 0 por truncamento e daria no
 * mesmo por acidente -- aqui e explicito.
 */
function montarIco(imagens) {
  const cabecalho = Buffer.alloc(6);
  cabecalho.writeUInt16LE(0, 0); // reservado
  cabecalho.writeUInt16LE(1, 2); // tipo 1 = icone
  cabecalho.writeUInt16LE(imagens.length, 4);

  const diretorio = Buffer.alloc(16 * imagens.length);
  let deslocamento = cabecalho.length + diretorio.length;
  imagens.forEach(({ tamanho, png }, i) => {
    const o = i * 16;
    const lado = tamanho >= 256 ? 0 : tamanho;
    diretorio.writeUInt8(lado, o + 0); // largura
    diretorio.writeUInt8(lado, o + 1); // altura
    diretorio.writeUInt8(0, o + 2); // cores na paleta: 0 = sem paleta
    diretorio.writeUInt8(0, o + 3); // reservado
    diretorio.writeUInt16LE(1, o + 4); // planos de cor
    diretorio.writeUInt16LE(32, o + 6); // bits por pixel
    diretorio.writeUInt32LE(png.length, o + 8);
    diretorio.writeUInt32LE(deslocamento, o + 12);
    deslocamento += png.length;
  });

  return Buffer.concat([cabecalho, diretorio, ...imagens.map((i) => i.png)]);
}

/** Largura e altura lidas do IHDR do PNG, para conferir o que foi fotografado. */
function dimensoesDoPng(png) {
  return { largura: png.readUInt32BE(16), altura: png.readUInt32BE(20) };
}

async function main() {
  const { srv, porta } = await servir();
  const base = `http://127.0.0.1:${porta}`;
  const browser = await chromium.launch({ headless: !process.argv.includes('--headed') });

  // deviceScaleFactor 1: a foto tem de ter o tamanho em pixels que o nome
  // dela promete. Qualquer outro valor entregaria 32px de CSS como 64px de
  // imagem, e o .ico ficaria mentindo sobre cada entrada.
  const pagina = await browser.newPage({
    viewport: { width: 320, height: 320 },
    deviceScaleFactor: 1,
    colorScheme: 'dark',
  });
  const erros = [];
  pagina.on('pageerror', (e) => erros.push(e.message));
  pagina.on('console', (m) => { if (m.type() === 'error') erros.push(m.text()); });

  await pagina.route(`${base}/__icone`, (rota) =>
    rota.fulfill({ contentType: 'text/html; charset=utf-8', body: PAGINA }));
  await pagina.goto(`${base}/__icone`);
  await pagina.waitForFunction(() => window.__pronto === true);

  const acento = await pagina.evaluate(() =>
    getComputedStyle(document.documentElement).getPropertyValue('--accent').trim());
  if (!acento) throw new Error('nao consegui ler --accent de shared/base.css');

  const imagens = [];
  for (const tamanho of TAMANHOS) {
    await pagina.evaluate((t) => window.__desenhar(t), tamanho);
    const png = await pagina.locator('#alvo').screenshot({ omitBackground: true });
    const { largura, altura } = dimensoesDoPng(png);
    if (largura !== tamanho || altura !== tamanho) {
      throw new Error(`a foto de ${tamanho}px saiu ${largura}x${altura}`);
    }
    imagens.push({ tamanho, png });
  }

  if (erros.length > 0) throw new Error(`erros no console: ${erros.join('; ')}`);

  const ico = montarIco(imagens);
  await mkdir(join(repo, 'assets', 'windows'), { recursive: true });
  await writeFile(destino, ico);

  await browser.close();
  srv.close();

  console.log(`marca em ${acento}, ${TAMANHOS.join('/')} px`);
  console.log(`${destino} (${ico.length} bytes)`);
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
