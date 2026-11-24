package win32_test

import (
	"errors"
	"testing"

	"github.com/Diniz-J/lunna-speak/internal/adapters/hotkey/win32"
	"github.com/Diniz-J/lunna-speak/internal/domain"
)

func TestParseComboValido(t *testing.T) {
	casos := map[string]uint32{
		"ctrl+alt+space": 0x20,
		"ctrl+shift+d":   'D',
		"win+alt+v":      'V',
		"ctrl+alt+f9":    0x78,
		"ctrl+shift+7":   '7',
	}
	for combo, vk := range casos {
		got, err := win32.ParseCombo(combo)
		if err != nil {
			t.Errorf("%q: %v", combo, err)
			continue
		}
		if got.VK != vk {
			t.Errorf("%q: VK = %#x, quer %#x", combo, got.VK, vk)
		}
		if got.Modifiers == 0 {
			t.Errorf("%q: sem modificadores", combo)
		}
	}
}

func TestParseComboInvalido(t *testing.T) {
	for _, combo := range []string{
		"", "space", "ctrl", "ctrl+alt", "ctrl+ctrl+a", "hyper+a", "ctrl+alt+tecla-inexistente",
	} {
		_, err := win32.ParseCombo(combo)
		if err == nil {
			t.Errorf("%q deveria falhar", combo)
			continue
		}
		if !errors.Is(err, domain.ErrInvalidConfig) {
			t.Errorf("%q: quer ErrInvalidConfig, got %v", combo, err)
		}
	}
}

func TestDescribeVoltaParaFormaLegivel(t *testing.T) {
	c, err := win32.ParseCombo("ctrl+alt+space")
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Describe(); got != "Ctrl+Alt+Space" {
		t.Errorf("Describe = %q", got)
	}
}

func TestNoRepeatSempreLigado(t *testing.T) {
	// Sem MOD_NOREPEAT o push-to-talk receberia um WM_HOTKEY por repeticao de
	// tecla, disparando varios ciclos.
	c, _ := win32.ParseCombo("ctrl+alt+space")
	const modNoRepeat = 0x4000
	if c.Modifiers&modNoRepeat == 0 {
		t.Error("MOD_NOREPEAT deveria estar sempre presente")
	}
}
