package win32

import (
	"strings"

	"github.com/Diniz-J/lunna-speak/internal/domain"
)

// Modificadores aceitos por RegisterHotKey (fsModifiers).
const (
	modAlt     uint32 = 0x0001
	modControl uint32 = 0x0002
	modShift   uint32 = 0x0004
	modWin     uint32 = 0x0008
	// modNoRepeat evita uma enxurrada de WM_HOTKEY enquanto a tecla esta
	// segurada — essencial no push-to-talk.
	modNoRepeat uint32 = 0x4000
)

// Combo e um atalho ja traduzido para os parametros do Win32.
type Combo struct {
	Modifiers uint32
	// VK e o virtual-key code da tecla principal.
	VK uint32
	// Raw e a forma textual original, para mensagens de erro.
	Raw string
}

// modifierNames mapeia o texto da configuracao para os bits do Win32.
var modifierNames = map[string]uint32{
	"ctrl":  modControl,
	"alt":   modAlt,
	"shift": modShift,
	"win":   modWin,
}

// keyNames mapeia nomes de tecla para virtual-key codes.
//
// Lista deliberadamente curta: cobre o que faz sentido como atalho global de
// ditado. Teclas de letra e digito sao resolvidas pelo codigo ASCII
// (VK_A == 'A'), que e como o Win32 define esses virtual-keys.
var keyNames = map[string]uint32{
	"space": 0x20, "escape": 0x1B, "esc": 0x1B, "enter": 0x0D, "tab": 0x09,
	"backspace": 0x08, "insert": 0x2D, "delete": 0x2E, "home": 0x24, "end": 0x23,
	"pageup": 0x21, "pagedown": 0x22, "left": 0x25, "up": 0x26, "right": 0x27, "down": 0x28,
	"capslock": 0x14, "printscreen": 0x2C, "pause": 0x13,
	"f1": 0x70, "f2": 0x71, "f3": 0x72, "f4": 0x73, "f5": 0x74, "f6": 0x75,
	"f7": 0x76, "f8": 0x77, "f9": 0x78, "f10": 0x79, "f11": 0x7A, "f12": 0x7B,
	"f13": 0x7C, "f14": 0x7D, "f15": 0x7E, "f16": 0x7F,
	"numpad0": 0x60, "numpad1": 0x61, "numpad2": 0x62, "numpad3": 0x63, "numpad4": 0x64,
	"numpad5": 0x65, "numpad6": 0x66, "numpad7": 0x67, "numpad8": 0x68, "numpad9": 0x69,
	"multiply": 0x6A, "add": 0x6B, "subtract": 0x6D, "decimal": 0x6E, "divide": 0x6F,
}

// ParseCombo traduz "ctrl+alt+space" nos parametros de RegisterHotKey.
//
// Pura e sem dependencia de Windows, portanto testavel em qualquer plataforma
// — e e justamente aqui que moram os erros de digitacao do usuario.
func ParseCombo(combo string) (Combo, error) {
	raw := strings.TrimSpace(combo)
	if raw == "" {
		return Combo{}, domain.Wrap("win32.ParseCombo", "atalho vazio", domain.ErrInvalidConfig)
	}
	parts := strings.Split(strings.ToLower(raw), "+")
	if len(parts) < 2 {
		return Combo{}, domain.Wrap("win32.ParseCombo",
			"o atalho precisa de ao menos um modificador, ex.: ctrl+alt+space", domain.ErrInvalidConfig)
	}

	out := Combo{Raw: raw, Modifiers: modNoRepeat}
	for i, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			return Combo{}, domain.Wrap("win32.ParseCombo", "parte vazia em "+raw, domain.ErrInvalidConfig)
		}
		if i < len(parts)-1 {
			m, ok := modifierNames[p]
			if !ok {
				return Combo{}, domain.Wrap("win32.ParseCombo",
					"modificador desconhecido: "+p, domain.ErrInvalidConfig)
			}
			if out.Modifiers&m != 0 {
				return Combo{}, domain.Wrap("win32.ParseCombo",
					"modificador repetido: "+p, domain.ErrInvalidConfig)
			}
			out.Modifiers |= m
			continue
		}
		vk, err := keyToVK(p)
		if err != nil {
			return Combo{}, err
		}
		out.VK = vk
	}
	if out.Modifiers == modNoRepeat {
		return Combo{}, domain.Wrap("win32.ParseCombo",
			"atalho global sem modificador roubaria a tecla de todos os programas", domain.ErrInvalidConfig)
	}
	return out, nil
}

func keyToVK(k string) (uint32, error) {
	if vk, ok := keyNames[k]; ok {
		return vk, nil
	}
	if len(k) == 1 {
		c := k[0]
		switch {
		case c >= 'a' && c <= 'z':
			return uint32(c - 'a' + 'A'), nil // VK_A..VK_Z == 'A'..'Z'
		case c >= '0' && c <= '9':
			return uint32(c), nil // VK_0..VK_9 == '0'..'9'
		}
	}
	return 0, domain.Wrap("win32.keyToVK", "tecla desconhecida: "+k, domain.ErrInvalidConfig)
}

// Describe devolve a forma canonica de um combo, para exibir na UI.
func (c Combo) Describe() string {
	var parts []string
	if c.Modifiers&modControl != 0 {
		parts = append(parts, "Ctrl")
	}
	if c.Modifiers&modAlt != 0 {
		parts = append(parts, "Alt")
	}
	if c.Modifiers&modShift != 0 {
		parts = append(parts, "Shift")
	}
	if c.Modifiers&modWin != 0 {
		parts = append(parts, "Win")
	}
	for name, vk := range keyNames {
		if vk == c.VK {
			parts = append(parts, strings.ToUpper(name[:1])+name[1:])
			return strings.Join(parts, "+")
		}
	}
	if c.VK >= 'A' && c.VK <= 'Z' || c.VK >= '0' && c.VK <= '9' {
		parts = append(parts, string(rune(c.VK)))
	}
	return strings.Join(parts, "+")
}
