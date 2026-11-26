package app

import (
	"context"
	"errors"
	"time"

	"github.com/Diniz-J/lunna-speak/internal/domain"
	"github.com/Diniz-J/lunna-speak/internal/uibridge"
)

// limitePadraoDaPausa e maior que o prazo de captura da tela (10 s): quem
// encerra e a tela, e este e o seguro caso ela nao consiga. Ver ADR-019.
const limitePadraoDaPausa = 15 * time.Second

// PauseHotkeys implementa uibridge.API.
//
// Solta os atalhos globais para a janela capturar uma combinacao: enquanto
// registrados, o Windows os consome e a janela nao recebe as teclas.
func (s *Service) PauseHotkeys() error {
	if s.hotkeys == nil {
		return domain.Wrap("Service.PauseHotkeys",
			"a captura de atalho exige o adaptador de atalhos", domain.ErrNotImplemented)
	}
	s.muPausa.Lock()
	defer s.muPausa.Unlock()

	if s.pausa != nil {
		s.pausa.Stop()
	}
	// O prazo e armado antes de soltar: mesmo uma falha no meio volta sozinha.
	s.numeroDaPausa++
	numero := s.numeroDaPausa
	s.pausa = time.AfterFunc(s.limiteDaPausa, func() { s.expirarPausa(numero) })

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for _, b := range HotkeyBindings(s.store.Current().Hotkeys) {
		if err := s.hotkeys.Unregister(ctx, b.Action); err != nil {
			return err
		}
	}
	return nil
}

// ResumeHotkeys implementa uibridge.API. Sem pausa em curso, nao faz nada.
func (s *Service) ResumeHotkeys() error {
	s.muPausa.Lock()
	defer s.muPausa.Unlock()
	return s.retomarAtalhos()
}

// expirarPausa roda quando o prazo vence.
func (s *Service) expirarPausa(numero uint64) {
	s.muPausa.Lock()
	defer s.muPausa.Unlock()
	// Um prazo substituido pode disparar enquanto o novo e armado.
	if numero != s.numeroDaPausa {
		return
	}
	if err := s.retomarAtalhos(); err != nil {
		s.events.Publish(uibridge.EventSessionError, uibridge.SessionError{
			Code:        "hotkey_conflict",
			Message:     "um atalho nao pode ser reativado; escolha outro em Configuracoes",
			Detail:      err.Error(),
			Recoverable: true,
		})
	}
}

// retomarAtalhos registra os atalhos da config. Exige muPausa travado.
func (s *Service) retomarAtalhos() error {
	if s.pausa == nil {
		return nil
	}
	s.pausa.Stop()
	s.pausa = nil

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var falhas []error
	for _, b := range HotkeyBindings(s.store.Current().Hotkeys) {
		if err := s.hotkeys.Register(ctx, b); err != nil {
			falhas = append(falhas, err)
		}
	}
	return errors.Join(falhas...)
}
