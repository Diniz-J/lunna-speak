// Shim do runtime para o pop-up.
//
// POR QUE ELE EXISTE. O pop-up roda num WebView2 que NÃO é gerenciado pelo
// Wails: o Wails v2 cuida de uma janela só, e a segunda é uma janela Win32
// nossa (ADR-001). Logo não existem ali os globais `runtime` e `go.app.Service`
// que o `bridge.js` procura, e sem eles o `overlay.js` não receberia evento
// nenhum.
//
// Este arquivo cria `window.runtime.EventsOn` e a porta de entrada
// `window.__lunnaOverlayPost`, que o host Go chama. O resto da interface — o
// `bridge.js` e o `overlay.js` — não sabe da diferença e não muda.
//
// É injetado com AddScriptToExecuteOnDocumentCreated, ou seja ANTES de
// qualquer script da página, porque o `bridge.js` lê `globalThis.runtime` no
// instante em que assina um evento.
//
// COMO O HOST ENTREGA. Por `Chromium.Eval`, que é o que a biblioteca
// `go-webview2` expõe — ela não tem um wrapper para `PostWebMessageAsJSON`. O
// Go monta `window.__lunnaOverlayPost({...})` com o payload serializado por
// `json.Marshal`, que escapa `<`, `>`, `&` e também U+2028/U+2029 — os
// caracteres que são válidos em JSON mas quebram um literal de string em JS.
// Sem esse escape, uma transcrição seria um vetor de injeção, porque o texto
// vem do que o usuário falou.
//
// O pop-up só RECEBE. Não há `go.app.Service` aqui de propósito: ele é não
// interativo (ver docs/RISCOS.md, R-01) e não tem o que pedir ao backend.

(() => {
  /** @type {Map<string, Set<Function>>} */
  const ouvintes = new Map();

  /**
   * Porta de entrada do host Go.
   * @param {{type: string, payload: unknown}} msg
   */
  globalThis.__lunnaOverlayPost = (msg) => {
    // Mensagem fora do formato é descartada em silêncio: o pop-up não tem UI
    // de erro, e deixar uma exceção escapar daqui abortaria o Eval do host.
    if (!msg || typeof msg.type !== 'string') return;

    const inscritos = ouvintes.get(msg.type);
    if (!inscritos) return;
    for (const h of [...inscritos]) {
      try {
        h(msg.payload);
      } catch (err) {
        // Um handler que explode não pode impedir os outros. O pop-up desenha
        // estado, onda e texto em handlers diferentes; perder os três porque
        // um falhou seria pior que perder um.
        console.error('[shim] handler de', msg.type, 'falhou:', err);
      }
    }
  };

  globalThis.runtime = {
    /**
     * Assina um evento do backend.
     * @param {string} nome
     * @param {(payload: unknown) => void} handler
     * @returns {() => void} cancela a assinatura
     */
    EventsOn(nome, handler) {
      let inscritos = ouvintes.get(nome);
      if (!inscritos) {
        inscritos = new Set();
        ouvintes.set(nome, inscritos);
      }
      inscritos.add(handler);
      return () => inscritos.delete(handler);
    },
  };
})();
