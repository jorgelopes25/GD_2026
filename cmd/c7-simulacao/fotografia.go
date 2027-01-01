package main

import (
	"fmt"
	"sort"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// horizonteFotografia: a fotografia guarda as escalas com chegada até este tempo depois do instante.
const horizonteFotografia = 24 * time.Hour

// Fotografia é o ponto de partida das simulações (O4.1.2.c): a topologia, o último estado de cada espaço e as
// escalas. Não leva identificadores de viatura: o motor não precisa deles e o prazo de conservação (RNF05) não
// chega à base de dados de simulação.
type Fotografia struct {
	Instante time.Time                         `json:"instante"`
	Espacos  []mensagens.Espaco                `json:"espacos"` // por espaco_id
	Estados  map[string]mensagens.EstadoEspaco `json:"estados"`
	Escalas  []mensagens.Escala                `json:"escalas"` // por chegada prevista e servico_id
}

// Fotografo junta as mensagens dos tópicos configuracao, estado e escalas, lidos desde o início.
type Fotografo struct {
	espacos map[string]mensagens.Espaco
	versoes map[string]int
	estados map[string]mensagens.EstadoEspaco
	escalas map[string]mensagens.Escala // servico_id → última versão
}

// NovoFotografo cria um fotógrafo vazio.
func NovoFotografo() *Fotografo {
	return &Fotografo{espacos: map[string]mensagens.Espaco{}, versoes: map[string]int{},
		estados: map[string]mensagens.EstadoEspaco{}, escalas: map[string]mensagens.Escala{}}
}

// Aplicar acrescenta uma mensagem. Os tipos que não interessam (parques, fontes, atuadores) são ignorados.
func (f *Fotografo) Aplicar(env mensagens.Envelope) error {
	switch env.Tipo {
	case mensagens.TipoElementoConfiguracao:
		var e mensagens.ElementoConfiguracao
		if err := mensagens.Desembrulhar(env, env.Tipo, &e); err != nil {
			return err
		}
		if e.Tipo != mensagens.ElementoEspaco || e.Versao <= f.versoes[e.ID] {
			return nil
		}
		if e.Removido {
			f.versoes[e.ID] = e.Versao
			delete(f.espacos, e.ID)
			return nil
		}
		esp, err := e.Espaco()
		if err != nil {
			return err
		}
		f.versoes[e.ID] = e.Versao
		f.espacos[e.ID] = esp
	case mensagens.TipoEstadoEspaco:
		var e mensagens.EstadoEspacoMsg
		if err := mensagens.Desembrulhar(env, env.Tipo, &e); err != nil {
			return err
		}
		f.estados[e.EspacoID] = e.Estado
	case mensagens.TipoEscala:
		var e mensagens.Escala
		if err := mensagens.Desembrulhar(env, env.Tipo, &e); err != nil {
			return err
		}
		if err := e.Validar(); err != nil {
			return err
		}
		f.escalas[e.ServicoID] = e
	}
	return nil
}

// Fotografar devolve a fotografia no instante dado. Ficam as escalas que ainda contam: as chegadas das próximas
// 24 h e os serviços que já deviam estar no cais (chegada antes do instante, partida depois).
func (f *Fotografo) Fotografar(instante time.Time) (Fotografia, error) {
	instante = instante.UTC().Truncate(time.Millisecond)
	r := Fotografia{Instante: instante, Espacos: []mensagens.Espaco{}, Estados: map[string]mensagens.EstadoEspaco{}, Escalas: []mensagens.Escala{}}
	cais := 0
	for id, e := range f.espacos {
		r.Espacos = append(r.Espacos, e)
		if e.Tipo == mensagens.EspacoCais {
			cais++
		}
		if s, ok := f.estados[id]; ok {
			r.Estados[id] = s
		}
	}
	if cais == 0 {
		return Fotografia{}, fmt.Errorf("a topologia não tem cais")
	}
	sort.Slice(r.Espacos, func(i, j int) bool { return r.Espacos[i].EspacoID < r.Espacos[j].EspacoID })
	for _, e := range f.escalas {
		if e.PartidaPrevista.After(instante) && e.ChegadaPrevista.Before(instante.Add(horizonteFotografia)) {
			e.ViaturaID = nil
			r.Escalas = append(r.Escalas, e)
		}
	}
	ordenarEscalas(r.Escalas)
	return r, nil
}

func ordenarEscalas(s []mensagens.Escala) {
	sort.Slice(s, func(i, j int) bool {
		if !s[i].ChegadaPrevista.Equal(s[j].ChegadaPrevista) {
			return s[i].ChegadaPrevista.Before(s[j].ChegadaPrevista)
		}
		return s[i].ServicoID < s[j].ServicoID
	})
}
