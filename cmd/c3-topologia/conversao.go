package main

import (
	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/dadosref"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Conversões entre os tipos da base de dados (acessobd), os da mensagem de configuração (mensagens) e o da
// topologia completa (dadosref). Os campos JSON coincidem; o que muda é a versão, que só existe na base de dados.

func espacoParaMensagem(e acessobd.EspacoTopologia) mensagens.Espaco {
	return mensagens.Espaco{EspacoID: e.EspacoID, Tipo: e.Tipo, Designacao: e.Designacao, Zona: e.Zona,
		Capacidade: e.Capacidade, ComprimentoMaxM: e.ComprimentoMaxM, TiposViatura: e.TiposViatura,
		EstadoOperacional: e.EstadoOperacional}
}

func fonteParaMensagem(f acessobd.FonteTopologia) mensagens.Fonte {
	return mensagens.Fonte{FonteID: f.FonteID, TipoFonte: f.TipoFonte, EspacoID: f.EspacoID, Ativa: f.Ativa,
		IdentificadorExterno: f.IdentificadorExterno}
}

func atuadorParaMensagem(a acessobd.AtuadorTopologia) mensagens.Atuador {
	return mensagens.Atuador{AtuadorID: a.AtuadorID, Tipo: a.Tipo, EspacoID: a.EspacoID, Ativo: a.Ativo}
}

func parqueParaMensagem(p acessobd.ParqueTopologia) mensagens.Parque {
	return mensagens.Parque{ParqueID: p.ParqueID, Designacao: p.Designacao, CapacidadeViaturas: p.CapacidadeViaturas}
}

func espacoDaBase(m mensagens.Espaco) acessobd.EspacoTopologia {
	return acessobd.EspacoTopologia{EspacoID: m.EspacoID, Tipo: m.Tipo, Designacao: m.Designacao, Zona: m.Zona,
		Capacidade: m.Capacidade, ComprimentoMaxM: m.ComprimentoMaxM, TiposViatura: m.TiposViatura,
		EstadoOperacional: m.EstadoOperacional}
}

func fonteDaBase(m mensagens.Fonte) acessobd.FonteTopologia {
	return acessobd.FonteTopologia{FonteID: m.FonteID, TipoFonte: m.TipoFonte, EspacoID: m.EspacoID, Ativa: m.Ativa,
		IdentificadorExterno: m.IdentificadorExterno}
}

func atuadorDaBase(m mensagens.Atuador) acessobd.AtuadorTopologia {
	return acessobd.AtuadorTopologia{AtuadorID: m.AtuadorID, Tipo: m.Tipo, EspacoID: m.EspacoID, Ativo: m.Ativo}
}

func parqueDaBase(m mensagens.Parque) acessobd.ParqueTopologia {
	return acessobd.ParqueTopologia{ParqueID: m.ParqueID, Designacao: m.Designacao, CapacidadeViaturas: m.CapacidadeViaturas}
}

// paraDominio junta a topologia da base de dados na forma que a validação usa.
func paraDominio(tc acessobd.TopologiaCompleta) dadosref.Topologia {
	var t dadosref.Topologia
	if tc.Parque != nil {
		t.Parque = parqueParaMensagem(*tc.Parque)
	}
	for _, e := range tc.Espacos {
		t.Espacos = append(t.Espacos, espacoParaMensagem(e))
	}
	for _, f := range tc.Fontes {
		t.Fontes = append(t.Fontes, fonteParaMensagem(f))
	}
	for _, a := range tc.Atuadores {
		t.Atuadores = append(t.Atuadores, atuadorParaMensagem(a))
	}
	for _, v := range tc.Vias {
		t.Vias = append(t.Vias, dadosref.Via{ViaID: v.ViaID, OrigemEspacoID: v.OrigemEspacoID,
			DestinoEspacoID: v.DestinoEspacoID, ComprimentoM: v.ComprimentoM, Sentido: v.Sentido})
	}
	return t
}
