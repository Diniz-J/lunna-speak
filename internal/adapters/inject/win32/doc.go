// Package win32 entrega o texto transcrito na janela em foco.
//
// Estrategia (ver docs/DECISOES.md, ADR-004): copiar para o clipboard,
// simular Ctrl+V com SendInput e restaurar o conteudo anterior.
//
// Por que nao digitar tecla a tecla por padrao:
//   - SendInput com KEYEVENTF_UNICODE funciona, mas custa ~1-2 ms por
//     caractere; um paragrafo de 400 caracteres levaria quase 1 s, visivel;
//   - terminais e IDEs com autocomplete reagem a cada tecla (sugestoes,
//     abbreviations, auto-indent), corrompendo o texto;
//   - qualquer tecla do usuario no meio da digitacao se intercala.
//
// Riscos aceitos do caminho via clipboard, e o que o adaptador faz com eles:
//   - o clipboard e um recurso global: OpenClipboard pode falhar porque outro
//     processo o tem aberto => retry com backoff e, no limite,
//     domain.ErrClipboardLocked;
//   - Ctrl+V e assincrono: o app de destino le o clipboard DEPOIS de receber a
//     tecla, por isso a restauracao espera RestoreDelay (padrao 150 ms);
//   - conteudo rico (imagem, HTML) pode nao ser restauravel por completo => o
//     Snapshot marca Lossy e a UI avisa uma unica vez;
//   - alguns apps nao aceitam Ctrl+V (Shift+Insert, ou nada) => a configuracao
//     permite trocar para o metodo "type" por app.
//
// UIPI: SendInput de um processo nao elevado e descartado em silencio quando a
// janela em foco pertence a um processo elevado. FocusInfo detecta isso ANTES
// de colar (abrindo o processo e comparando o nivel de integridade) para que o
// erro seja explicado em vez de o app parecer quebrado.
package win32
