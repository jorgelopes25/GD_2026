package main

import (
	"fmt"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Topologia regista os espaços e suas capacidades, carregada do tópico configuracao.
type Topologia struct {
	parqueCapacidade int                                   // capacidade total do parque
	espacos          map[string]mensagens.TipoEspaco      // espaco_id → tipo
	capacidades      map[string]int                        // espaco_id → capacidade (ou 0 se não aplicável)
	fontes           map[string]FonteTopologia             // fonte_id → informações da fonte
}

// FonteTopologia armazena informações sobre uma fonte de dados.
type FonteTopologia struct {
	TipoFonte mensagens.TipoFonte
	Ativa     bool
	EspacoID  string
}

// NovaTopologia cria uma nova topologia vazia.
func NovaTopologia() *Topologia {
	return &Topologia{
		espacos:     make(map[string]mensagens.TipoEspaco),
		capacidades: make(map[string]int),
		fontes:      make(map[string]FonteTopologia),
	}
}

// AplicarEspaco regista um espaço da topologia.
func (t *Topologia) AplicarEspaco(e mensagens.Espaco) error {
	t.espacos[e.EspacoID] = e.Tipo

	// Registar a capacidade se aplicável.
	switch e.Tipo {
	case mensagens.EspacoCais, mensagens.EspacoLugar:
		if e.Capacidade > 0 {
			t.capacidades[e.EspacoID] = e.Capacidade
		}
	}

	return nil
}

// AplicarParque regista a capacidade do parque.
func (t *Topologia) AplicarParque(p mensagens.Parque) error {
	t.parqueCapacidade = p.CapacidadeViaturas
	return nil
}

// AplicarFonte regista uma fonte da topologia.
func (t *Topologia) AplicarFonte(f mensagens.Fonte) error {
	t.fontes[f.FonteID] = FonteTopologia{
		TipoFonte: f.TipoFonte,
		Ativa:     f.Ativa,
		EspacoID:  f.EspacoID,
	}
	return nil
}

// ObterTipo devolve o tipo de um espaço, ou false se desconhecido.
func (t *Topologia) ObterTipo(espacoID string) (mensagens.TipoEspaco, bool) {
	tipo, existe := t.espacos[espacoID]
	return tipo, existe
}

// ObterCapacidade devolve a capacidade de um espaço (0 se não aplicável ou desconhecido).
func (t *Topologia) ObterCapacidade(espacoID string) int {
	return t.capacidades[espacoID]
}

// ObterTipoFonte devolve o tipo de uma fonte, ou "" se desconhecida.
func (t *Topologia) ObterTipoFonte(fonteID string) mensagens.TipoFonte {
	if f, existe := t.fontes[fonteID]; existe {
		return f.TipoFonte
	}
	return ""
}

// ObterFonte devolve as informações de uma fonte, ou false se desconhecida.
func (t *Topologia) ObterFonte(fonteID string) (FonteTopologia, bool) {
	f, existe := t.fontes[fonteID]
	return f, existe
}

// ParqueCapacidade devolve a capacidade total do parque.
func (t *Topologia) ParqueCapacidade() int {
	return t.parqueCapacidade
}

// Validar verifica se a topologia é válida.
func (t *Topologia) Validar() error {
	if t.parqueCapacidade <= 0 {
		return fmt.Errorf("capacidade do parque não inicializada ou inválida: %d", t.parqueCapacidade)
	}
	if len(t.espacos) == 0 {
		return fmt.Errorf("topologia vazia (nenhum espaço registado)")
	}
	return nil
}

// Estado de um espaço em memória.
type EstadoEspaco struct {
	ID             string
	Estado         mensagens.EstadoEspaco
	UltimoEventoID *string
	UltimoEventoEm *int64 // Unix nanoseconds
}

// Estado do parque em memória.
type EstadoParque struct {
	ID         string
	Ocupados   int
	Capacidade int
}

// Cache em memória do estado do parque e dos espaços.
type Cache struct {
	parque  EstadoParque
	espacos map[string]EstadoEspaco
}

// NovoCache cria um novo cache de estado.
func NovoCache() *Cache {
	return &Cache{
		espacos: make(map[string]EstadoEspaco),
	}
}

// ObterEspaco devolve o estado de um espaço, ou false se desconhecido.
func (c *Cache) ObterEspaco(espacoID string) (EstadoEspaco, bool) {
	estado, existe := c.espacos[espacoID]
	return estado, existe
}

// AtualizarEspaco atualiza o estado de um espaço em cache.
func (c *Cache) AtualizarEspaco(e EstadoEspaco) {
	c.espacos[e.ID] = e
}

// ObterParque devolve o estado do parque.
func (c *Cache) ObterParque() EstadoParque {
	return c.parque
}

// AtualizarParque atualiza o estado do parque em cache.
func (c *Cache) AtualizarParque(p EstadoParque) {
	c.parque = p
}
