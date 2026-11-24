// Package win32 registra atalhos globais com RegisterHotKey do Win32.
//
// Restricoes do Windows que moldam este adaptador (ver ports.HotkeyListener):
//
//  1. RegisterHotKey vincula o atalho ao THREAD que chamou e entrega WM_HOTKEY
//     na fila de mensagens DESSE thread. Em Go, isso obriga a usar
//     runtime.LockOSThread em Run e a fazer todo registro/desregistro de
//     dentro dela (pedidos de outras goroutines chegam por canal).
//
//  2. NAO existe "WM_HOTKEY de soltar". Para push-to-talk, o adaptador recebe
//     o press via WM_HOTKEY e, a partir dai, consulta GetAsyncKeyState em um
//     timer de ~15 ms ate a tecla principal subir. A alternativa seria um
//     low-level keyboard hook (WH_KEYBOARD_LL), que da o release exato mas
//     coloca o processo no caminho de TODA tecla do sistema — risco de
//     travamento global e de ser sinalizado por antivirus. O polling foi
//     escolhido por isolamento; o custo e ~15 ms de latencia de deteccao, que
//     entra no orcamento documentado em docs/BENCHMARK.md.
//
//  3. RegisterHotKey falha com ERROR_HOTKEY_ALREADY_REGISTERED se outro
//     processo tiver a combinacao. O erro e traduzido para
//     domain.ErrHotkeyConflict e a UI oferece escolher outro atalho.
//
//  4. Um processo nao elevado nao recebe atalhos quando a janela em foco e de
//     um processo elevado (UIPI). Isso nao e contornavel sem rodar elevado, e
//     esta documentado em docs/RISCOS.md.
package win32
