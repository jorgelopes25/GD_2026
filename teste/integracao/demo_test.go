//go:build integracao

package integracao

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// TestDemo corre o cenário de demonstração (cenarios/demo.json) com o simulador do perfil teste, como o Gestor o
// vê: o S010 fica no CAIS03 para além da hora, o C6 alerta o conflito, o C4 propõe o CAIS04 para o S011, o Gestor
// confirma pela API e a decisão fica gravada com o seu nome.
//
// t.Parallel(): um teste paralelo só começa depois de todos os outros (sequenciais) acabarem. O simulador mexe em
// lugares e cais ao acaso; assim não interfere com os testes da Tabela 4.5 nem com os da recuperação.
func TestDemo(t *testing.T) {
	t.Parallel()
	inicio := time.Now()
	amb.compose(t, nil, "up", "-d", "--no-deps", "--force-recreate", "simulador")
	t.Cleanup(func() { amb.compose(t, nil, "stop", "simulador") })

	// Passo 4: o S010 chega ao 1.º minuto e devia partir ao 4.º; o S011 chega ao 8.º com o CAIS03 como preferido.
	// Com HORIZONTE_CONFLITO=5m, o conflito vê-se pouco depois do 4.º minuto.
	var alerta mensagens.Alerta
	esperarAte(t, 9*time.Minute, "alerta CONFLITO_CAIS no CAIS03", func() bool {
		for _, al := range amb.alertas(t) {
			if al.RegraID == "CONFLITO_CAIS" && al.Referencia == "ESPACO:CAIS03" && !al.EmitidoEm.Before(inicio) {
				alerta = al
				return true
			}
		}
		return false
	})
	t.Logf("alerta %s: %s (%s)", alerta.AlertaID, alerta.Titulo, alerta.Descricao)

	var proposta mensagens.Atribuicao
	esperarAte(t, time.Minute, "proposta de realocação do S011 para o CAIS04", func() bool {
		var ok bool
		proposta, ok = amb.atribuicaoEm(t, "S011", mensagens.AtribuicaoProposta)
		return ok && proposta.EspacoID == "CAIS04"
	})

	// Passo 5: o Gestor confirma na web (aqui, a mesma rota da API).
	estado, corpo, err := amb.pedir(http.MethodPost, "/api/alocacoes/"+proposta.AtribuicaoID+"/confirmar", nil)
	if err != nil || estado != http.StatusOK {
		t.Fatalf("confirmar %s: %d %s %v", proposta.AtribuicaoID, estado, corpo, err)
	}
	var confirmada mensagens.Atribuicao
	if err := json.Unmarshal(corpo, &confirmada); err == nil && confirmada.AtribuicaoID != "" {
		t.Logf("confirmada: %s %s %s por %s", confirmada.AtribuicaoID, confirmada.EspacoID, confirmada.Estado, confirmada.DecididoPor)
	}

	// O condutor do S011 passa a ver o CAIS04 (rota pública do ecrã do condutor).
	esperarAte(t, 30*time.Second, "o condutor do S011 vê o CAIS04", func() bool {
		var at mensagens.Atribuicao
		estado, b, err := amb.pedir(http.MethodGet, "/api/condutor/S011", nil)
		return err == nil && estado == http.StatusOK && json.Unmarshal(b, &at) == nil && at.EspacoID == "CAIS04" &&
			(at.Estado == mensagens.AtribuicaoAtiva || at.Estado == mensagens.AtribuicaoEmCurso)
	})
	esperarAte(t, 30*time.Second, "a atribuição original do S011 passou a REALOCADA", func() bool {
		_, ok := amb.atribuicaoEm(t, "S011", mensagens.AtribuicaoRealocada)
		return ok
	})
	esperarAte(t, time.Minute, "alerta do conflito resolvido", func() bool {
		for _, al := range amb.alertas(t) {
			if al.AlertaID == alerta.AlertaID {
				return al.Estado == mensagens.AlertaResolvido
			}
		}
		return false
	})

	// A decisão fica gravada com o utilizador: na atribuição (C4/C9) e na auditoria dos comandos (C0).
	if n := amb.contar(t, `SELECT COUNT(*) FROM alocacao.atribuicao
		WHERE atribuicao_id = ? AND espaco_id = 'CAIS04' AND estado IN ('ATIVA','EM_CURSO') AND decidido_por = ?`,
		proposta.AtribuicaoID, amb.utilizador); n != 1 {
		t.Errorf("alocacao.atribuicao: a decisão %s no CAIS04 por %s não está gravada", proposta.AtribuicaoID, amb.utilizador)
	}
	if n := amb.contar(t, `SELECT COUNT(*) FROM leitura.auditoria_comando
		WHERE comando = 'alocacao.confirmar_realocacao' AND utilizador = ? AND sucesso
		  AND JSON_UNQUOTE(JSON_EXTRACT(parametros, '$.atribuicao_id')) = ?`,
		amb.utilizador, proposta.AtribuicaoID); n != 1 {
		t.Errorf("leitura.auditoria_comando: %d registos da confirmação por %s, esperava 1", n, amb.utilizador)
	}
	t.Logf("cenário de demonstração em %.0f s", time.Since(inicio).Seconds())
}
