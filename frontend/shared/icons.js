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
 * Desenha a Lua com uma fração de iluminação qualquer, de 0 (nova) a 1 (cheia).
 *
 * POR QUE UMA FUNÇÃO DE FASE, e não alguns desenhos prontos: a fase é o
 * vocabulário visual deste app. A marca é uma fase (0,30), e durante a fala a
 * Lua pode crescer com a voz — valores contínuos que nenhum conjunto de
 * arquivos prontos cobriria.
 *
 * A GEOMETRIA. O contorno iluminado são dois arcos: o limbo (meia circunferência
 * à direita, raio R) e o terminador — a linha que separa luz de sombra, que de
 * frente é uma semi-elipse de raio horizontal `R·|1−2f|`.
 *
 *   f = 0,5  →  rx = 0     → terminador reto: quarto, metade acesa
 *   f = 1    →  rx = R     → terminador fecha pela esquerda: cheia
 *   f = 0    →  rx = R     → terminador volta pela direita: nova, nada aceso
 *
 * O sentido do segundo arco (`sweep`) é o que decide se ele fecha pela esquerda
 * ou pela direita, e por isso vira em f = 0,5. É o detalhe que faz a função
 * valer para o intervalo inteiro, e não só para os casos bonitos.
 */
export function fase(iluminacao = 0.3, tamanho = 32, classe = 'marca-icone', comDisco = true) {
  const f = Math.min(1, Math.max(0, iluminacao));
  const R = 11;
  const rx = (R * Math.abs(1 - 2 * f)).toFixed(3);
  // Abaixo de meia-lua o terminador fecha pela direita; acima, pela esquerda.
  const sweep = f < 0.5 ? 0 : 1;

  const svg = document.createElementNS(NS, 'svg');
  svg.setAttribute('viewBox', '0 0 32 32');
  svg.setAttribute('class', classe);
  svg.setAttribute('width', String(tamanho));
  svg.setAttribute('height', String(tamanho));
  svg.setAttribute('aria-hidden', 'true');
  svg.setAttribute('focusable', 'false');

  // O disco inteiro, apagado, para o lado escuro ficar visível.
  //
  // Serve a um INDICADOR, onde a fração acesa é o dado e o disco é a régua
  // contra a qual se lê: sem ele, "nada aceso" seria um buraco no lugar do
  // indicador. Atrapalha uma MARCA, onde o crescente é a forma e um disco
  // cinza em volta só a transforma numa bola com um gomo claro.
  if (comDisco) {
    const disco = document.createElementNS(NS, 'circle');
    disco.setAttribute('cx', '16');
    disco.setAttribute('cy', '16');
    disco.setAttribute('r', String(R));
    disco.setAttribute('fill', 'currentColor');
    disco.setAttribute('opacity', '.17');
    svg.append(disco);
  }

  const aceso = document.createElementNS(NS, 'path');
  aceso.setAttribute('d',
    `M 16,${16 - R} A ${R},${R} 0 0,1 16,${16 + R} A ${rx},${R} 0 0,${sweep} 16,${16 - R} Z`);
  aceso.setAttribute('fill', 'currentColor');

  svg.append(aceso);
  return svg;
}

/**
 * A marca: a Lua a 30% com duas estrelas.
 *
 * Construída pela MESMA função de fase acima, e não por um desenho separado:
 * assim a marca e qualquer indicador de fase são literalmente o mesmo objeto
 * em momentos diferentes, e um ajuste no traçado não deixa os dois diferentes.
 *
 * As estrelas são o que impede a marca de ser lida como uma "fatia" ou um
 * indicador de progresso.
 */
export function marca(tamanho = 32) {
  const svg = fase(0.3, tamanho, 'marca-icone', false);

  const estrelas = document.createElementNS(NS, 'path');
  estrelas.setAttribute('d',
    'M25 20.5l.8 2 2 .8-2 .8-.8 2-.8-2-2-.8 2-.8zM22.5 26.5l.5 1.2 1.2.5-1.2.5-.5 1.2-.5-1.2-1.2-.5 1.2-.5z');
  estrelas.setAttribute('fill', 'currentColor');
  estrelas.setAttribute('opacity', '.75');
  svg.append(estrelas);
  return svg;
}
