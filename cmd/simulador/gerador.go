package main

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"sort"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/dadosref"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Acessos e cancelas do terminal. A entrada é a norte e a saída a sul.
const (
	acessoEntrada = "ACESSO-N"
	acessoSaida   = "ACESSO-S"
	// intervaloEspera é o tempo entre tentativas de um serviço sem espaço livre.
	intervaloEspera = 30 * time.Second
	// atrasoCancela é o tempo entre a cancela e a chegada ao espaço (e a saída depois da libertação).
	atrasoCancela = 30 * time.Second
)

// Mensagem é um evento que o simulador vai enviar ao C1, já com o corpo em bytes.
// Antes de envio, falhas podem mudar o Envio, o Corpo ou removê-la.
type Mensagem struct {
	Seq       int
	Evento    mensagens.EventoFisico
	Heartbeat bool
	Envio     time.Time // instante previsto de envio (T0 + offset)
	Corpo     []byte    // JSON enviado ao C1 (pode ser inválido, se for uma falha)
	Falhas    []string  // falhas injetadas nesta mensagem, por ordem de aplicação
}

// ServicoAgendado é um serviço da escala, com os instantes previstos (o atraso não aparece na partida prevista).
type ServicoAgendado struct {
	ServicoID       string
	TipoViatura     mensagens.TipoViatura
	ComprimentoM    float64
	EspacoPreferido string
	ChegadaPrevista time.Time
	PartidaPrevista time.Time
	AtrasoPartida   time.Duration
}

// Plano é o resultado da geração: o modelo do mundo, as mensagens e o que é preciso para o resumo.
type Plano struct {
	T0         time.Time
	Fim        time.Time
	Mundo      *Mundo
	Mensagens  []Mensagem
	Servicos   []ServicoAgendado
	SemEspaco  []string       // serviços que nunca encontraram espaço antes da partida
	Falhas     map[string]int // falhas injetadas, por tipo (preenchido por aplicarFalhas)
	Heartbeat  time.Duration
	Cenario    string
	fonteDeEsp map[string]mensagens.Fonte
}

// Entradas são os dados que a geração lê.
type Entradas struct {
	Topologia dadosref.Topologia
	Cenario   dadosref.Cenario
	Escala    []dadosref.LinhaEscala // se não for nil, substitui os serviços do cenário
	T0        time.Time
	Log       *slog.Logger
}

// gerarPlano produz o plano de eventos. Todas as escolhas aleatórias usam rng, pela ordem fixa das fases
// (ocupação inicial, serviços, lugares aleatórios, heartbeats); com a mesma semente sai exatamente o mesmo plano.
func gerarPlano(e Entradas, rng *rand.Rand) (*Plano, error) {
	topo, cen := e.Topologia, e.Cenario
	fim := e.T0.Add(cen.Duracao.T())
	mundo := NovoMundo(topo)

	p := &Plano{T0: e.T0, Fim: fim, Mundo: mundo, Falhas: map[string]int{}, Heartbeat: cen.Heartbeat.T(),
		Cenario: cen.Nome, fonteDeEsp: map[string]mensagens.Fonte{}}
	var sensores []mensagens.Fonte
	for _, f := range topo.Fontes {
		if _, ok := p.fonteDeEsp[f.EspacoID]; !ok {
			p.fonteDeEsp[f.EspacoID] = f
		}
		if f.TipoFonte == mensagens.FonteSensorVaga {
			sensores = append(sensores, f)
		}
	}
	for _, a := range []string{acessoEntrada, acessoSaida} {
		if _, ok := p.fonteDeEsp[a]; !ok {
			return nil, fmt.Errorf("topologia sem a cancela do espaço %s", a)
		}
	}

	// 1. Ocupação inicial, em T0, por ordem de ID.
	for _, id := range slices.Sorted(maps.Keys(cen.OcupacaoInicial)) {
		f, ok := p.fonteDeEsp[id]
		if !ok {
			return nil, fmt.Errorf("ocupacao_inicial: o espaço %s não tem fonte na topologia", id)
		}
		switch mensagens.EstadoEspaco(cen.OcupacaoInicial[id]) {
		case mensagens.EspacoOcupado:
			mundo.Reservar(id, e.T0, e.T0.Add(paraSempre), "")
			p.adicionar(f.FonteID, id, mensagens.EventoOcupacao, mensagens.EspacoOcupado, "", e.T0, false)
		case mensagens.EspacoLivre:
			p.adicionar(f.FonteID, id, mensagens.EventoLibertacao, mensagens.EspacoLivre, "", e.T0, false)
		}
	}

	// 2. Serviços: a escala do CSV, ou os serviços do cenário.
	agenda := servicosAgendados(e)
	p.Servicos = agenda
	for _, s := range agenda {
		p.agendarServico(s, e.Log)
	}

	// 3. Lugares aleatórios: chegadas de Poisson, permanência uniforme, lugar livre escolhido ao acaso.
	if la := cen.LugaresAleatorios; la != nil && la.ChegadasPorHora > 0 {
		taxa := float64(la.ChegadasPorHora) / 3600 // por segundo
		decorrido := 0.0
		for {
			decorrido += -math.Log(1-rng.Float64()) / taxa
			chegada := e.T0.Add(time.Duration(decorrido * float64(time.Second))).Truncate(time.Millisecond)
			if !chegada.Before(fim) {
				break
			}
			permanencia := la.PermanenciaMin.T() + time.Duration(rng.Int64N(int64(la.PermanenciaMax.T()-la.PermanenciaMin.T())+1))
			saida := chegada.Add(permanencia)
			var livres []string
			for _, id := range mundo.IDsEspacos() {
				if esp, _ := mundo.Espaco(id); esp.Tipo == mensagens.EspacoLugar && esp.EstadoOperacional == mensagens.OperacionalAtivo && mundo.Livre(id, chegada, saida) {
					livres = append(livres, id)
				}
			}
			if len(livres) == 0 {
				e.Log.Info("chegada de lugar sem lugar livre; ignorada", "instante", chegada)
				continue
			}
			id := livres[rng.IntN(len(livres))]
			f := p.fonteDeEsp[id]
			mundo.Reservar(id, chegada, saida, "")
			p.adicionar(f.FonteID, id, mensagens.EventoOcupacao, mensagens.EspacoOcupado, "", chegada, false)
			p.adicionar(f.FonteID, id, mensagens.EventoLibertacao, mensagens.EspacoLivre, "", saida, false)
		}
	}

	// 4. Heartbeats: cada sensor de vaga reenvia o estado atual a cada intervalo, com desfasamento aleatório.
	hb := p.Heartbeat
	for _, s := range sensores {
		inicio := e.T0.Add(time.Duration(rng.Int64N(int64(hb))).Truncate(time.Millisecond))
		for t := inicio; !t.After(fim); t = t.Add(hb) {
			if r, ocupado := mundo.EstadoEm(s.EspacoID, t); ocupado {
				p.adicionar(s.FonteID, s.EspacoID, mensagens.EventoOcupacao, mensagens.EspacoOcupado, r.ViaturaID, t, true)
			} else {
				p.adicionar(s.FonteID, s.EspacoID, mensagens.EventoLibertacao, mensagens.EspacoLivre, "", t, true)
			}
		}
	}

	// 5. Sensores que não existem na topologia (a falha é injetada aqui porque também é um evento "físico").
	for _, sd := range cen.Falhas.SensorDesconhecido {
		i := p.adicionar(sd.FonteID, sd.EspacoID, mensagens.EventoOcupacao, mensagens.EspacoOcupado, "", e.T0.Add(sd.Em.T()), false)
		p.Mensagens[i].Falhas = append(p.Mensagens[i].Falhas, falhaSensorDesconhecido)
	}

	p.finalizar()
	return p, nil
}

// servicosAgendados junta os serviços por ordem de chegada e ID, a partir da escala ou do cenário.
func servicosAgendados(e Entradas) []ServicoAgendado {
	var agenda []ServicoAgendado
	if e.Escala != nil {
		for _, l := range e.Escala {
			s := ServicoAgendado{ServicoID: l.ServicoID, TipoViatura: l.TipoViatura, ComprimentoM: l.ComprimentoM,
				ChegadaPrevista: e.T0.Add(l.ChegadaOffset), PartidaPrevista: e.T0.Add(l.PartidaOffset)}
			if l.EspacoPreferido != nil {
				s.EspacoPreferido = *l.EspacoPreferido
			}
			agenda = append(agenda, s)
		}
	} else {
		for _, c := range e.Cenario.Servicos {
			s := ServicoAgendado{ServicoID: c.ServicoID, TipoViatura: c.TipoViatura, ComprimentoM: c.ComprimentoM,
				EspacoPreferido: c.EspacoPreferido, ChegadaPrevista: e.T0.Add(c.ChegadaOffset.T()),
				PartidaPrevista: e.T0.Add(c.PartidaOffset.T())}
			if c.AtrasoPartida != nil {
				s.AtrasoPartida = c.AtrasoPartida.T()
			}
			agenda = append(agenda, s)
		}
	}
	sort.SliceStable(agenda, func(i, j int) bool {
		if !agenda[i].ChegadaPrevista.Equal(agenda[j].ChegadaPrevista) {
			return agenda[i].ChegadaPrevista.Before(agenda[j].ChegadaPrevista)
		}
		return agenda[i].ServicoID < agenda[j].ServicoID
	})
	return agenda
}

// agendarServico põe as mensagens de um serviço: ENTRADA na cancela, OCUPACAO e LIBERTACAO no espaço, SAIDA na cancela.
// Sem espaço livre à chegada, tenta de 30 em 30 s até à partida; se nunca encontrar, só há ENTRADA e SAIDA.
func (p *Plano) agendarServico(s ServicoAgendado, log *slog.Logger) {
	viatura := "V-" + s.ServicoID
	saida := s.PartidaPrevista.Add(s.AtrasoPartida)
	inicio := s.ChegadaPrevista

	espaco, ok := p.escolher(s, inicio, saida)
	if !ok {
		log.Info("serviço sem espaço livre à chegada; à espera", "servico_id", s.ServicoID, "chegada", inicio)
		for t := inicio.Add(intervaloEspera); t.Before(saida); t = t.Add(intervaloEspera) {
			if espaco, ok = p.escolher(s, t, saida); ok {
				inicio = t
				break
			}
		}
		if !ok {
			p.SemEspaco = append(p.SemEspaco, s.ServicoID)
			log.Warn("serviço sem espaço até à partida", "servico_id", s.ServicoID)
		} else {
			log.Info("serviço atribuído depois de esperar", "servico_id", s.ServicoID, "espaco_id", espaco, "instante", inicio)
		}
	}

	entrada := p.fonteDeEsp[acessoEntrada]
	p.adicionar(entrada.FonteID, acessoEntrada, mensagens.EventoEntrada, "", viatura, inicio.Add(-atrasoCancela), false)
	if ok {
		p.Mundo.Reservar(espaco, inicio, saida, viatura)
		f := p.fonteDeEsp[espaco]
		p.adicionar(f.FonteID, espaco, mensagens.EventoOcupacao, mensagens.EspacoOcupado, viatura, inicio, false)
		p.adicionar(f.FonteID, espaco, mensagens.EventoLibertacao, mensagens.EspacoLivre, viatura, saida, false)
	}
	fonteSaida := p.fonteDeEsp[acessoSaida]
	p.adicionar(fonteSaida.FonteID, acessoSaida, mensagens.EventoSaida, "", viatura, saida.Add(atrasoCancela), false)
}

// escolher: o cais preferido se estiver livre; senão um cais equivalente que nenhum outro serviço da escala tenha
// planeado (EscolherAlternativa); senão o primeiro compatível livre.
func (p *Plano) escolher(s ServicoAgendado, inicio, fim time.Time) (string, bool) {
	if s.EspacoPreferido != "" && p.Mundo.Compativel(s.EspacoPreferido, s.TipoViatura, s.ComprimentoM) && p.Mundo.Livre(s.EspacoPreferido, inicio, fim) {
		return s.EspacoPreferido, true
	}
	if s.EspacoPreferido != "" {
		var planeados []Planeado
		for _, o := range p.Servicos {
			if o.EspacoPreferido != "" {
				planeados = append(planeados, Planeado{ServicoID: o.ServicoID, EspacoID: o.EspacoPreferido,
					Inicio: o.ChegadaPrevista, Fim: o.PartidaPrevista})
			}
		}
		if id, ok := p.Mundo.EscolherAlternativa(s.EspacoPreferido, s.ServicoID, s.TipoViatura, s.ComprimentoM, inicio, fim, planeados); ok {
			return id, true
		}
	}
	return p.Mundo.Escolher(s.EspacoPreferido, s.TipoViatura, s.ComprimentoM, inicio, fim)
}

// adicionar acrescenta uma mensagem e devolve o índice. viatura vazia significa viatura_id null.
func (p *Plano) adicionar(fonte, espaco string, tipo mensagens.TipoEvento, estado mensagens.EstadoEspaco, viatura string, instante time.Time, heartbeat bool) int {
	ev := mensagens.EventoFisico{FonteID: fonte, EspacoID: espaco, TipoEvento: tipo, Estado: estado, Timestamp: instante}
	if viatura != "" {
		v := viatura
		ev.ViaturaID = &v
	}
	p.Mensagens = append(p.Mensagens, Mensagem{Seq: len(p.Mensagens), Evento: ev, Heartbeat: heartbeat, Envio: instante})
	return len(p.Mensagens) - 1
}

// finalizar descarta o que passa do fim do cenário, ordena por instante, atribui evento_id
// (<fonte>-<T0 em segundos Unix>-<n>, n por fonte) e fixa o corpo JSON de cada mensagem. O T0 no identificador
// faz com que duas corridas não repitam identificadores (o C9 recusaria a segunda como DUPLICADO); com o mesmo T0
// (--inicio ou --sem-espera) os identificadores são os mesmos, para os testes serem reprodutíveis.
func (p *Plano) finalizar() {
	var ficam []Mensagem
	for _, m := range p.Mensagens {
		if !m.Evento.Timestamp.After(p.Fim) {
			ficam = append(ficam, m)
		}
	}
	sort.SliceStable(ficam, func(i, j int) bool {
		a, b := ficam[i], ficam[j]
		if !a.Evento.Timestamp.Equal(b.Evento.Timestamp) {
			return a.Evento.Timestamp.Before(b.Evento.Timestamp)
		}
		return a.Seq < b.Seq
	})
	contagem := map[string]int{}
	for i := range ficam {
		m := &ficam[i]
		contagem[m.Evento.FonteID]++
		m.Evento.EventoID = fmt.Sprintf("%s-%d-%d", m.Evento.FonteID, p.T0.Unix(), contagem[m.Evento.FonteID])
		corpo, err := json.Marshal(m.Evento)
		if err != nil {
			panic(fmt.Sprintf("evento %s não serializa: %v", m.Evento.EventoID, err)) // só há tipos simples
		}
		m.Corpo = corpo
		m.Envio = m.Evento.Timestamp
	}
	p.Mensagens = ficam
}

// EstadoFinal devolve o estado de cada espaço no fim do cenário, segundo o modelo do mundo (a verdade física).
func (p *Plano) EstadoFinal() []EstadoEspacoFinal {
	var out []EstadoEspacoFinal
	for _, id := range p.Mundo.IDsEspacos() {
		esp, _ := p.Mundo.Espaco(id)
		r, ocupado := p.Mundo.EstadoEm(id, p.Fim)
		e := EstadoEspacoFinal{EspacoID: id, Tipo: string(esp.Tipo), Estado: string(mensagens.EspacoLivre)}
		if ocupado {
			e.Estado = string(mensagens.EspacoOcupado)
			if r.ViaturaID != "" {
				v := r.ViaturaID
				e.ViaturaID = &v
			}
		}
		out = append(out, e)
	}
	return out
}

// EstadoEspacoFinal é uma linha do resumo: estado esperado de um espaço no fim.
type EstadoEspacoFinal struct {
	EspacoID  string  `json:"espaco_id"`
	Tipo      string  `json:"tipo"`
	Estado    string  `json:"estado"`
	ViaturaID *string `json:"viatura_id"`
}
