package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
)

// GestorAuditoria registra ações de utilizadores.
type GestorAuditoria struct {
	comandos Comandos
	log      *slog.Logger
}

// NovoGestorAuditoria cria um novo gestor de auditoria.
func NovoGestorAuditoria(comandos Comandos, log *slog.Logger) *GestorAuditoria {
	return &GestorAuditoria{
		comandos: comandos,
		log:      log,
	}
}

// RegistarComando registra um comando antes de ser executado.
func (ga *GestorAuditoria) RegistarComando(ctx context.Context, correlacaoID, utilizador, comando string, params any) error {
	paramBytes, err := json.Marshal(params)
	if err != nil {
		return fmt.Errorf("serializar parâmetros: %w", err)
	}

	auditParams := acessobd.RegistarAuditoriaParams{
		CorrelacaoID: correlacaoID,
		Utilizador:   utilizador,
		Comando:      comando,
		Parametros:   paramBytes,
	}

	_, err = ga.comandos.Enviar(ctx, "leitura.registar_auditoria", "", auditParams)
	if err != nil {
		ga.log.Error("registar auditoria falhou", "erro", err, "comando", comando)
		return nil
	}

	return nil
}

// ConcluirComando completa o registro de um comando após execução.
func (ga *GestorAuditoria) ConcluirComando(ctx context.Context, correlacaoID string, sucesso bool, resultado any) error {
	var resultadoJSON json.RawMessage
	if resultado != nil {
		b, err := json.Marshal(resultado)
		if err != nil {
			return fmt.Errorf("serializar resultado: %w", err)
		}
		resultadoJSON = b
	}

	params := map[string]any{
		"correlacao_id": correlacaoID,
		"sucesso":       sucesso,
		"resultado":     resultadoJSON,
	}

	_, err := ga.comandos.Enviar(ctx, "leitura.concluir_auditoria", "", params)
	if err != nil {
		ga.log.Error("concluir auditoria falhou", "erro", err, "correlacao_id", correlacaoID)
		return nil
	}

	return nil
}

// RemoverSenhas remove palavras-passe dos parâmetros para não as registar em auditoria.
func RemoverSenhas(params any) any {
	mapa, ok := params.(map[string]any)
	if !ok {
		return params
	}

	copia := make(map[string]any)
	for k, v := range mapa {
		if k == "palavra_passe" || k == "senha" || k == "senha_hash" {
			copia[k] = "***"
		} else {
			copia[k] = v
		}
	}
	return copia
}
