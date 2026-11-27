package config_test

import (
	"strings"
	"testing"

	"github.com/Diniz-J/lunna-speak/internal/config"
)

func TestModoDoAtalho(t *testing.T) {
	if got := config.Default().Hotkeys.Mode; got != config.HotkeyHold {
		t.Fatalf("padrao = %q, quer segurar", got)
	}
	for _, c := range []struct {
		nome, modo, cancelar, erro string
	}{
		{"segurar", config.HotkeyHold, "", ""},
		{"alternar", config.HotkeyToggle, "ctrl+alt+escape", ""},
		{"desconhecido", "outro", "ctrl+alt+escape", "hotkeys.mode"},
		// Sem cancelar nao haveria como descartar a gravacao no limite.
		{"alternar sem cancelar", config.HotkeyToggle, "", "hotkeys.cancel"},
	} {
		cfg := config.Default()
		cfg.Hotkeys.Mode, cfg.Hotkeys.Cancel = c.modo, c.cancelar
		err := cfg.Validate()
		switch {
		case c.erro == "" && err != nil:
			t.Errorf("%s: %v", c.nome, err)
		case c.erro != "" && (err == nil || !strings.Contains(err.Error(), c.erro)):
			t.Errorf("%s: quer erro em %s, got %v", c.nome, c.erro, err)
		}
	}
}
