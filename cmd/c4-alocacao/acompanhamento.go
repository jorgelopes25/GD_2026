package main

import (
	"context"
	"fmt"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// toleranciaChegada: uma ocupação conta como a chegada de uma atribuição ATIVA a partir de tanto tempo antes do
// início previsto.
const toleranciaChegada = 15 * time.Minute

// motivoFimComPresenca: a reserva acabou mas a viatura continua no cais (Tabela 4.5). O C4 nunca altera o estado
// físico: o espaço continua OCUPADO.
const motivoFimComPresenca = "FIM_RESERVA_COM_PRESENCA"

// motivoSemChegada: a reserva acabou sem a viatura ter chegado. A atribuição passa a CANCELADA (decidida pelo
// sistema) e deixa de prender o serviço e o cais.
const motivoSemChegada = "SEM_CHEGADA"

// ReagirEstado acompanha as atribuições com as mudanças de estado físico:
//   - o espaço passa a OCUPADO e há uma atribuição ATIVA nesse espaço com início-15m <= agora <= fim → EM_CURSO
//     (a de início mais próximo de agora, se houver várias), publica INICIO;
//   - o espaço passa a LIVRE e há uma atribuição EM_CURSO nesse espaço → TERMINADA, publica TERMINO.
//
// O estado só fica em memória depois de a reação correr bem: se o C9 falhar, o erro volta ao consumidor, que
// repete a mesma mensagem e a transição volta a ser vista. Estados mais antigos do que o já aplicado são ignorados.
func (a *Alocador) ReagirEstado(ctx context.Context, env mensagens.Envelope) error {
	e, ok, err := estadoDe(env)
	if err != nil || !ok {
		return err
	}
	a.op.Lock()
	defer a.op.Unlock()
	antes, depois, aceite := a.mem.Transicao(e)
	if !aceite {
		return nil
	}
	if antes != depois {
		agora := a.rel.Agora()
		var err error
		if depois {
			err = a.iniciar(ctx, e.EspacoID, agora)
		} else {
			err = a.terminarNoEspaco(ctx, e.EspacoID, agora)
		}
		if err != nil {
			return err
		}
	}
	a.mem.CarregarEstados([]mensagens.EstadoEspacoMsg{e})
	if antes != depois {
		a.sinalizarDepois(ctx)
	}
	return nil
}

// iniciar passa a EM_CURSO a atribuição ATIVA do espaço cuja janela inclui agora.
func (a *Alocador) iniciar(ctx context.Context, espaco string, agora time.Time) error {
	var escolhida *mensagens.Atribuicao
	for _, at := range a.mem.EmVigor() {
		if at.EspacoID != espaco || at.Estado != mensagens.AtribuicaoAtiva ||
			agora.Before(at.InicioPrevisto.Add(-toleranciaChegada)) || agora.After(at.FimPrevisto) {
			continue
		}
		if escolhida == nil || distancia(at.InicioPrevisto, agora) < distancia(escolhida.InicioPrevisto, agora) {
			c := at
			escolhida = &c
		}
	}
	if escolhida == nil {
		return nil // ocupação sem reserva: se houver uma chegada para breve, o ciclo vê o conflito
	}
	depois, err := a.mudarEstado(ctx, acessobd.AtualizarAtribuicaoParams{AtribuicaoID: escolhida.AtribuicaoID,
		Estado: mensagens.AtribuicaoEmCurso, EstadoEsperado: mensagens.AtribuicaoAtiva, OcupadoDesde: &agora, Agora: agora})
	if err != nil {
		return err
	}
	a.log.Info("serviço no cais", "servico", depois.ServicoID, "espaco", espaco)
	return a.publicarAtribuicao(ctx, mensagens.EventoAlocInicio, depois, fmt.Sprintf("%s chegou ao %s", depois.ServicoID, espaco), agora)
}

func distancia(t, agora time.Time) time.Duration {
	d := t.Sub(agora)
	if d < 0 {
		return -d
	}
	return d
}

// terminarNoEspaco passa a TERMINADA a atribuição EM_CURSO do espaço que ficou livre.
func (a *Alocador) terminarNoEspaco(ctx context.Context, espaco string, agora time.Time) error {
	for _, at := range a.mem.EmVigor() {
		if at.EspacoID != espaco || at.Estado != mensagens.AtribuicaoEmCurso {
			continue
		}
		depois, err := a.mudarEstado(ctx, acessobd.AtualizarAtribuicaoParams{AtribuicaoID: at.AtribuicaoID,
			Estado: mensagens.AtribuicaoTerminada, EstadoEsperado: mensagens.AtribuicaoEmCurso, Agora: agora})
		if err != nil {
			return err
		}
		a.log.Info("serviço saiu do cais", "servico", depois.ServicoID, "espaco", espaco)
		if err := a.publicarAtribuicao(ctx, mensagens.EventoAlocTermino, depois, fmt.Sprintf("%s saiu do %s", depois.ServicoID, espaco), agora); err != nil {
			return err
		}
	}
	return nil
}

// terminarPorPrazo: atribuição EM_CURSO com fim previsto já passado → TERMINADA com FIM_RESERVA_COM_PRESENCA.
// O espaço continua ocupado; se outra atribuição ATIVA estiver para chegar a esse cais, isso é um conflito.
func (a *Alocador) terminarPorPrazo(ctx context.Context, agora time.Time) error {
	var primeiro error
	for _, at := range a.mem.EmVigor() {
		if at.Estado != mensagens.AtribuicaoEmCurso || !at.FimPrevisto.Before(agora) {
			continue
		}
		motivo := motivoFimComPresenca
		depois, err := a.mudarEstado(ctx, acessobd.AtualizarAtribuicaoParams{AtribuicaoID: at.AtribuicaoID,
			Estado: mensagens.AtribuicaoTerminada, EstadoEsperado: mensagens.AtribuicaoEmCurso, Motivo: &motivo, Agora: agora})
		if err != nil {
			if primeiro == nil {
				primeiro = err
			}
			continue
		}
		a.mem.MarcarAlemPrazo(at.EspacoID)
		a.log.Info("reserva terminada com a viatura ainda no cais", "servico", depois.ServicoID, "espaco", depois.EspacoID)
		if err := a.publicarAtribuicao(ctx, mensagens.EventoAlocTermino, depois,
			fmt.Sprintf("fim da reserva de %s no %s; a viatura continua no cais", depois.ServicoID, depois.EspacoID), agora); err != nil && primeiro == nil {
			primeiro = err
		}
	}
	return primeiro
}

// cancelarSemChegada: atribuição ATIVA com fim previsto já passado (a viatura nunca chegou) → CANCELADA com
// SEM_CHEGADA, publica DECISAO. Sem isto, uma atribuição de um serviço que não apareceu ficava ATIVA para sempre
// e o serviço não voltava a receber cais se a escala mudasse.
func (a *Alocador) cancelarSemChegada(ctx context.Context, agora time.Time) error {
	var primeiro error
	for _, at := range a.mem.EmVigor() {
		if at.Estado != mensagens.AtribuicaoAtiva || !at.FimPrevisto.Before(agora) {
			continue
		}
		motivo, por := motivoSemChegada, decididoPorSistema
		depois, err := a.mudarEstado(ctx, acessobd.AtualizarAtribuicaoParams{AtribuicaoID: at.AtribuicaoID,
			Estado: mensagens.AtribuicaoCancelada, EstadoEsperado: mensagens.AtribuicaoAtiva, Motivo: &motivo,
			DecididoPor: &por, DecididoEm: &agora, Agora: agora})
		if err != nil {
			if primeiro == nil {
				primeiro = err
			}
			continue
		}
		a.mem.EsquecerConflito(at.AtribuicaoID)
		a.log.Info("reserva cancelada: a viatura não chegou", "servico", depois.ServicoID, "espaco", depois.EspacoID)
		if err := a.publicarAtribuicao(ctx, mensagens.EventoAlocDecisao, depois,
			fmt.Sprintf("%s não chegou ao %s até ao fim da reserva; reserva cancelada", depois.ServicoID, depois.EspacoID), agora); err != nil && primeiro == nil {
			primeiro = err
		}
	}
	return primeiro
}
