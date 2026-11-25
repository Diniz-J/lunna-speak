// Icones em SVG inline.
//
// POR QUE NAO UMA FONTE DE ICONE NEM ARQUIVOS .svg: o app e offline e os
// assets vao embutidos no binario (frontend/embed.go). Uma fonte de icone
// seria mais um arquivo para faltar e mais um pedido para o servidor de
// assets, e um <img src="icone.svg"> nao herda a cor do texto -- o que
// importa aqui, porque o mesmo icone aparece apagado na barra lateral e
// colorido quando a aba esta ativa.
//
// POR QUE NAO innerHTML: a regra do frontend (ver frontend/README.md) e que
// nada entra no DOM por string. Vale tambem para o que e nosso: abrir essa
// excecao para icones e abrir o caminho para alguem passar um dado do backend
// por aqui depois. createElementNS custa tres linhas a mais e fecha a porta.

const NS = 'http://www.w3.org/2000/svg';

/**
 * Tracados dos icones, no formato `[tag, atributos]`.
 *
 * Desenhados numa grade de 24, com traco de 1.75 -- o mesmo peso do texto em
 * negrito da interface, para o icone nao parecer mais leve que o rotulo ao
 * lado dele.
 */
const TRACOS = {
  // Navegacao da janela principal.
  inicio: [['path', { d: 'M3 10.2 12 3l9 7.2' }], ['path', { d: 'M5.5 9.3V20h13V9.3' }]],
  historico: [
    ['path', { d: 'M3.1 10.5a9 9 0 1 0 2.2-5.4' }],
    ['path', { d: 'M3 3.5v4h4' }],
    ['path', { d: 'M12 7.5V12l3 1.8' }],
  ],
  dicionario: [
    ['path', { d: 'M4 4.5A1.5 1.5 0 0 1 5.5 3H19v15H5.5A1.5 1.5 0 0 0 4 19.5z' }],
    ['path', { d: 'M4 19.5A1.5 1.5 0 0 0 5.5 21H19v-3' }],
  ],
  modelos: [
    ['rect', { x: '7', y: '7', width: '10', height: '10', rx: '2' }],
    ['path', { d: 'M10 3v2M14 3v2M10 19v2M14 19v2M3 10h2M3 14h2M19 10h2M19 14h2' }],
  ],
  diagnostico: [['path', { d: 'M3 12h3.5l2.5 6 4-15 2.5 9H21' }]],
  configuracoes: [
    ['path', { d: 'M4 7h10M18 7h2M4 17h2M10 17h10' }],
    ['circle', { cx: '16', cy: '7', r: '2.2' }],
    ['circle', { cx: '8', cy: '17', r: '2.2' }],
  ],

  // Usados dentro das telas.
  microfone: [
    ['rect', { x: '9', y: '2.5', width: '6', height: '11', rx: '3' }],
    ['path', { d: 'M5.5 11a6.5 6.5 0 0 0 13 0' }],
    ['path', { d: 'M12 17.5V21' }],
  ],
  teclado: [
    ['rect', { x: '2.5', y: '6', width: '19', height: '12', rx: '2' }],
    ['path', { d: 'M6 10h.01M10 10h.01M14 10h.01M18 10h.01M8 14h8' }],
  ],
  colar: [
    ['path', { d: 'M9 4.5h6M8 6.5H6.5A1.5 1.5 0 0 0 5 8v11.5A1.5 1.5 0 0 0 6.5 21h11a1.5 1.5 0 0 0 1.5-1.5V8a1.5 1.5 0 0 0-1.5-1.5H16' }],
    ['rect', { x: '9', y: '2.5', width: '6', height: '4', rx: '1.2' }],
  ],
  excluir: [
    ['path', { d: 'M4 6.5h16M9.5 6.5V4.8A1.3 1.3 0 0 1 10.8 3.5h2.4a1.3 1.3 0 0 1 1.3 1.3v1.7' }],
    ['path', { d: 'M6.5 6.5 7.4 20a1.3 1.3 0 0 0 1.3 1.2h6.6a1.3 1.3 0 0 0 1.3-1.2l.9-13.5' }],
  ],
  busca: [['circle', { cx: '11', cy: '11', r: '6.5' }], ['path', { d: 'M16 16l4.5 4.5' }]],
  baixar: [['path', { d: 'M12 3.5v11M7.5 10.5 12 15l4.5-4.5' }], ['path', { d: 'M4.5 18.5v1A1.5 1.5 0 0 0 6 21h12a1.5 1.5 0 0 0 1.5-1.5v-1' }]],
  check: [['path', { d: 'M4.5 12.5 9.5 18 20 6.5' }]],
  pasta: [['path', { d: 'M3.5 7.5A1.5 1.5 0 0 1 5 6h4l2 2.5h8a1.5 1.5 0 0 1 1.5 1.5v8a1.5 1.5 0 0 1-1.5 1.5H5A1.5 1.5 0 0 1 3.5 18z' }]],
  motor: [
    ['circle', { cx: '12', cy: '12', r: '3' }],
    ['path', { d: 'M12 3v3M12 18v3M3 12h3M18 12h3M5.6 5.6l2.1 2.1M16.3 16.3l2.1 2.1M18.4 5.6l-2.1 2.1M7.7 16.3l-2.1 2.1' }],
  ],
};

/**
 * Cria um icone. `nome` tem de existir em TRACOS; um nome desconhecido
 * devolve um SVG vazio em vez de quebrar a tela -- um icone faltando e um
 * defeito visual, nao um motivo para a janela nao abrir.
 */
export function icone(nome, classe = 'icone') {
  const svg = document.createElementNS(NS, 'svg');
  svg.setAttribute('viewBox', '0 0 24 24');
  svg.setAttribute('class', classe);
  // aria-hidden + focusable="false": o icone sempre acompanha um rotulo em
  // texto, entao ele nao tem nada a dizer ao leitor de tela. O focusable e
  // para o pop-up: la, NADA pode ser focavel (R-01), e o IE/WebView2 ja tratou
  // SVG como focavel por padrao no passado.
  svg.setAttribute('aria-hidden', 'true');
  svg.setAttribute('focusable', 'false');
  for (const [tag, attrs] of TRACOS[nome] ?? []) {
    const n = document.createElementNS(NS, tag);
    for (const [k, v] of Object.entries(attrs)) n.setAttribute(k, v);
    svg.append(n);
  }
  return svg;
}

/**
 * A marca: um crescente com brilho.
 *
 * O crescente é feito por RECORTE -- um círculo cheio menos um círculo
 * deslocado -- e não por um `path` desenhado à mão, para a curva interna ficar
 * exatamente concêntrica. A máscara recebe um id único por chamada porque a
 * mesma página desenha a marca em mais de um tamanho (barra lateral, cartão
 * principal, pop-up), e dois ids iguais fariam uma apagar a outra.
 *
 * POR QUE RECORTE E NÃO FASE DE VERDADE. Uma fase lunar real tem o terminador
 * elíptico, e um protótipo chegou a desenhar a marca assim. A forma que sai é
 * outra: mais fina e com a curva interna assimétrica. Esta é mais encorpada e
 * lê melhor em 16px, que é o tamanho em que ela mais aparece. A decisão foi
 * tomada olhando as duas, e está registrada em docs/DECISOES.md, ADR-010.
 *
 * As estrelas são o que impede a marca de ser lida como uma "fatia" ou um
 * indicador de progresso.
 */
let marcas = 0;
export function marca(tamanho = 32) {
  const id = `luaMask${++marcas}`;
  const svg = document.createElementNS(NS, 'svg');
  svg.setAttribute('viewBox', '0 0 32 32');
  svg.setAttribute('class', 'marca-icone');
  svg.setAttribute('width', String(tamanho));
  svg.setAttribute('height', String(tamanho));
  svg.setAttribute('aria-hidden', 'true');
  svg.setAttribute('focusable', 'false');

  const defs = document.createElementNS(NS, 'defs');
  const mask = document.createElementNS(NS, 'mask');
  mask.setAttribute('id', id);
  const cheio = document.createElementNS(NS, 'circle');
  cheio.setAttribute('cx', '16'); cheio.setAttribute('cy', '16');
  cheio.setAttribute('r', '11'); cheio.setAttribute('fill', '#fff');
  const recorte = document.createElementNS(NS, 'circle');
  recorte.setAttribute('cx', '21.5'); recorte.setAttribute('cy', '12.5');
  recorte.setAttribute('r', '10'); recorte.setAttribute('fill', '#000');
  mask.append(cheio, recorte);
  defs.append(mask);

  const lua = document.createElementNS(NS, 'circle');
  lua.setAttribute('cx', '16'); lua.setAttribute('cy', '16'); lua.setAttribute('r', '11');
  lua.setAttribute('fill', 'currentColor');
  lua.setAttribute('mask', `url(#${id})`);

  // Duas estrelas pequenas. Sao o que impede a marca de ser lida como uma
  // "fatia" ou um indicador de progresso.
  const brilho = document.createElementNS(NS, 'path');
  brilho.setAttribute('d', 'M25 20.5l.8 2 2 .8-2 .8-.8 2-.8-2-2-.8 2-.8zM22.5 26.5l.5 1.2 1.2.5-1.2.5-.5 1.2-.5-1.2-1.2-.5 1.2-.5z');
  brilho.setAttribute('fill', 'currentColor');
  brilho.setAttribute('opacity', '.75');

  svg.append(defs, lua, brilho);
  return svg;
}
