package main

// Realocação (T27): quando o cais de uma atribuição ATIVA está ocupado por outra viatura perto da chegada, o C4
// avisa (CONFLITO, que o C6 transforma em alerta), propõe outro cais (PROPOSTA_REALOCACAO) e espera pela decisão
// do Gestor (comandos.go).
//
// Interface com o condutor (O2.1.2.i): não há código para isso no C4. A atribuição em vigor é publicada em
// alocacoes; o C0 projeta-a (ATRIBUICAO) e a página condutor.html?servico=<id> mostra o cais atual do serviço.
// Depois de o Gestor confirmar, a proposta passa a ATIVA, a original a REALOCADA, e o condutor vê o cais novo.

import (
	"context"
	"fmt"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/alocacao"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// janelaRejeicao: um cais rejeitado para uma atribuição não volta a ser proposto durante este tempo.
const janelaRejeicao = 10 * time.Minute

// motivoConflitoResolvido: a proposta deixou de ser precisa antes da decisão (o cais original ficou livre).
const motivoConflitoResolvido = "conflito resolvido"

// realocar deteta os conflitos e, para cada um sem proposta aberta, propõe outro cais. As propostas cujo conflito
// desapareceu antes da decisão passam a CANCELADA.
func (a *Alocador) realocar(ctx context.Context, agora time.Time) error {
	var primeiro error
	guardar := func(err error) {
		if err != nil && primeiro == nil {
			primeiro = err
		}
	}
	f := a.mem.Fotografar(agora, a.horizonte)
	conflitos := alocacao.DetetarConflitos(agora, a.horizonteConflito, f.Reservas, f.Ocupados)
	emConflito := map[string]bool{}
	for _, c := range conflitos {
		emConflito[c.Atribuicao.AtribuicaoID] = true
	}

	// Propostas abertas: canceladas se o conflito desapareceu.
	propostaDe := map[string]mensagens.Atribuicao{} // original → proposta aberta
	for _, at := range a.mem.EmVigor() {
		if at.Estado != mensagens.AtribuicaoProposta || at.SubstituiID == nil {
			continue
		}
		original := *at.SubstituiID
		if emConflito[original] {
			propostaDe[original] = at
			continue
		}
		motivo, por := motivoConflitoResolvido, decididoPorSistema
		depois, err := a.mudarEstado(ctx, acessobd.AtualizarAtribuicaoParams{AtribuicaoID: at.AtribuicaoID,
			Estado: mensagens.AtribuicaoCancelada, EstadoEsperado: mensagens.AtribuicaoProposta, Motivo: &motivo,
			DecididoPor: &por, DecididoEm: &agora, Agora: agora})
		if err != nil {
			guardar(err)
			continue
		}
		a.mem.EsquecerConflito(original)
		a.log.Info("proposta cancelada: o conflito resolveu-se", "servico", depois.ServicoID, "proposta", depois.EspacoID)
		guardar(a.publicarAtribuicao(ctx, mensagens.EventoAlocDecisao, depois,
			fmt.Sprintf("proposta de %s para %s cancelada: conflito resolvido", depois.ServicoID, depois.EspacoID), agora))
	}
	// Conflitos que desapareceram sem proposta (por exemplo, sem espaço): voltam a poder ser avisados.
	for _, at := range f.Reservas {
		if at.Estado == mensagens.AtribuicaoAtiva && !emConflito[at.AtribuicaoID] {
			a.mem.EsquecerConflito(at.AtribuicaoID)
		}
	}

	reservas := f.Reservas
	for _, c := range conflitos {
		original, ok := a.mem.Atribuicao(c.Atribuicao.AtribuicaoID)
		if !ok {
			continue
		}
		if a.mem.MarcarAvisado(original.AtribuicaoID) {
			a.log.Warn("conflito", "servico", original.ServicoID, "espaco", c.EspacoID, "chegada", original.InicioPrevisto)
			ev := mensagens.EventoAlocacao{Tipo: mensagens.EventoAlocConflito, EspacoID: c.EspacoID, ServicoID: original.ServicoID,
				Descricao: a.descricaoConflito(c.EspacoID, original), OcorridoEm: agora}
			guardar(a.publicar(ctx, c.EspacoID, ev))
		}
		if _, aberta := propostaDe[original.AtribuicaoID]; aberta {
			continue
		}
		escala, ok := a.mem.Escala(original.ServicoID)
		if !ok {
			a.log.Warn("conflito sem escala em memória; não há proposta", "servico", original.ServicoID)
			continue
		}
		p := alocacao.PedidoDe(escala)
		p.Inicio, p.Fim = original.InicioPrevisto, original.FimPrevisto
		excluir := a.mem.Rejeitados(original.AtribuicaoID, agora, janelaRejeicao)
		espaco, ok := alocacao.EscolherRealocacao(p, c.EspacoID, f.Espacos, reservas, f.Ocupados, agora, excluir)
		if !ok {
			if a.mem.MarcarSemEspaco(chaveSemEspacoRealocacao(original.AtribuicaoID)) {
				a.semEspaco.Inc()
				ev := mensagens.EventoAlocacao{Tipo: mensagens.EventoAlocSemEspaco, EspacoID: c.EspacoID, ServicoID: original.ServicoID,
					Descricao: fmt.Sprintf("sem cais alternativo para %s (conflito em %s)", original.ServicoID, c.EspacoID), OcorridoEm: agora}
				guardar(a.publicar(ctx, original.ServicoID, ev))
			}
			continue
		}
		substitui := original.AtribuicaoID
		prop := mensagens.Atribuicao{AtribuicaoID: mensagens.NovoID(agora), ServicoID: original.ServicoID, EspacoID: espaco,
			InicioPrevisto: original.InicioPrevisto, FimPrevisto: original.FimPrevisto, Estado: mensagens.AtribuicaoProposta,
			Motivo: "conflito em " + c.EspacoID, SubstituiID: &substitui, DecididoPor: decididoPorSistema, DecididoEm: agora}
		if err := a.bd.Executar(ctx, "alocacao.gravar_atribuicao", chaveBD, prop, nil); err != nil {
			a.falhasGravar.Inc()
			guardar(fmt.Errorf("gravar proposta para %s: %w", original.ServicoID, err))
			continue
		}
		a.mem.GuardarAtribuicao(prop)
		reservas = append(reservas, alocacao.ReservaDe(prop))
		a.log.Info("realocação proposta", "servico", prop.ServicoID, "de", c.EspacoID, "para", espaco)
		guardar(a.publicarAtribuicao(ctx, mensagens.EventoAlocPropostaRealocacao, prop,
			fmt.Sprintf("proposta: %s passa do %s para o %s", prop.ServicoID, c.EspacoID, espaco), agora))
	}
	return primeiro
}

// descricaoConflito: "CAIS03 ocupado para além do previsto; chegada de S011 às 10:42 UTC".
func (a *Alocador) descricaoConflito(espaco string, at mensagens.Atribuicao) string {
	porque := "ocupado sem reserva"
	if a.mem.AlemPrazo(espaco) {
		porque = "ocupado para além do previsto"
	}
	return fmt.Sprintf("%s %s; chegada de %s às %s UTC", espaco, porque, at.ServicoID, at.InicioPrevisto.UTC().Format("15:04"))
}
