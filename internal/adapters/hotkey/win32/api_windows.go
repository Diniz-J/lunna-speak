//go:build windows

package win32

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// Ligacoes Win32 do listener de atalhos. Sem cgo: LazyDLL/LazyProc, para que o
// projeto continue compilando em Linux (ADR-009).

var (
	user32 = windows.NewLazySystemDLL("user32.dll")

	procRegisterHotKey   = user32.NewProc("RegisterHotKey")
	procUnregisterHotKey = user32.NewProc("UnregisterHotKey")
	procPeekMessageW     = user32.NewProc("PeekMessageW")
	procGetAsyncKeyState = user32.NewProc("GetAsyncKeyState")

	procMsgWaitForMultipleObjectsEx = user32.NewProc("MsgWaitForMultipleObjectsEx")
)

const (
	wmHotkey   uint32  = 0x0312
	wmQuit     uint32  = 0x0012
	pmRemove   uintptr = 0x0001
	qsAllInput uintptr = 0x04FF

	// mwmoInputAvailable faz a espera acordar com mensagem JA na fila, e nao
	// so com mensagem nova. Sem isso, uma mensagem que chegou entre o
	// PeekMessage e a espera ficaria parada ate o proximo timeout — no
	// push-to-talk isso vira atraso visivel no inicio da gravacao.
	mwmoInputAvailable uintptr = 0x0004

	// keyDownBit e o bit alto de GetAsyncKeyState: 1 = tecla pressionada agora.
	keyDownBit = 0x8000
)

// msgBuf e o buffer de uma MSG.
//
// MSG tem 48 bytes no amd64 e nenhum campo dela e lido aqui a nao ser o
// `message` e o `wParam`, entao um array de uintptr evita declarar um struct
// com campos que ninguem usa — e evita uma assercao de ABI a mais para manter.
//
// Layout da MSG no amd64:
//
//	[0] hwnd      (8 bytes)
//	[1] message   (4 bytes + 4 de padding)
//	[2] wParam    (8 bytes)
//	[3] lParam    (8 bytes)
//	[4] time + pt (8 + 8)
//	[5]
type msgBuf [6]uintptr

func (m *msgBuf) message() uint32 { return uint32(m[1]) }
func (m *msgBuf) wParam() uintptr { return m[2] }

// peekMessage retira uma mensagem da fila DO THREAD (hwnd nulo), que e onde
// RegisterHotKey com hwnd nulo entrega os WM_HOTKEY.
func peekMessage(m *msgBuf) bool {
	r, _, _ := procPeekMessageW.Call(uintptr(unsafe.Pointer(&m[0])), 0, 0, 0, pmRemove)
	return r != 0
}

// esperarMensagem bloqueia o thread por ate millis, acordando antes se chegar
// mensagem. Devolve o controle tambem no timeout, que e o que permite o
// polling do release conviver com o bombeamento de mensagens.
//
// MsgWaitForMultipleObjectsEx e nao a versao sem Ex porque so a Ex aceita
// MWMO_INPUTAVAILABLE.
func esperarMensagem(millis uint32) {
	procMsgWaitForMultipleObjectsEx.Call(0, 0, uintptr(millis), qsAllInput, mwmoInputAvailable)
}

// registerHotKey registra o atalho no THREAD atual (hwnd nulo).
func registerHotKey(id int, modificadores, vk uint32) error {
	r, _, errno := procRegisterHotKey.Call(0, uintptr(id), uintptr(modificadores), uintptr(vk))
	if r == 0 {
		return errno
	}
	return nil
}

func unregisterHotKey(id int) {
	procUnregisterHotKey.Call(0, uintptr(id))
}

// teclaPressionada consulta o estado FISICO da tecla.
//
// E assim que o release do push-to-talk e detectado: RegisterHotKey nao gera
// evento de "soltou" (ver o contrato em ports.HotkeyListener).
func teclaPressionada(vk uint32) bool {
	r, _, _ := procGetAsyncKeyState.Call(uintptr(vk))
	return r&keyDownBit != 0
}
