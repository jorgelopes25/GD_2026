package main

import (
	"fmt"
	"sync"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Inventario guarda as fontes e os espaços que o C1 conhece, a partir do tópico configuracao.
// Lê-se em cada evento (RLock) e escreve-se quando chega uma alteração (Lock).
type Inventario struct {
	mu       sync.RWMutex
	fontes   map[string]mensagens.Fonte
	espacos  map[string]mensagens.Espaco
	externos map[string]string // identificador_externo -> fonte_id (para o GPS, T10)
	versoes  map[string]int    // "TIPO:id" -> última versão aplicada, também para elementos removidos
}

// NovoInventario cria um inventário vazio.
func NovoInventario() *Inventario {
	return &Inventario{
		fontes:   map[string]mensagens.Fonte{},
		espacos:  map[string]mensagens.Espaco{},
		externos: map[string]string{},
		versoes:  map[string]int{},
	}
}

// Aplicar põe um elemento de configuração no inventário. Versões iguais ou mais antigas são ignoradas,
// para que o tópico compactado e as alterações em tempo real não voltem atrás. removido=true apaga o elemento.
// Só ESPACO e FONTE interessam ao C1; os outros tipos são aceites e ignorados.
func (i *Inventario) Aplicar(e mensagens.ElementoConfiguracao) error {
	if err := e.Validar(); err != nil {
		return fmt.Errorf("elemento de configuração inválido: %w", err)
	}
	chave := mensagens.ChaveConfiguracao(string(e.Tipo), e.ID)

	i.mu.Lock()
	defer i.mu.Unlock()
	if atual, ok := i.versoes[chave]; ok && e.Versao <= atual {
		return nil
	}
	i.versoes[chave] = e.Versao

	switch e.Tipo {
	case mensagens.ElementoEspaco:
		if e.Removido {
			delete(i.espacos, e.ID)
			return nil
		}
		esp, err := e.Espaco()
		if err != nil {
			return err
		}
		i.espacos[esp.EspacoID] = esp
	case mensagens.ElementoFonte:
		if e.Removido {
			i.retirarFonte(e.ID)
			return nil
		}
		f, err := e.Fonte()
		if err != nil {
			return err
		}
		i.retirarFonte(f.FonteID) // se o identificador externo mudou, o antigo deixa de apontar para esta fonte
		i.fontes[f.FonteID] = f
		if f.IdentificadorExterno != nil {
			i.externos[*f.IdentificadorExterno] = f.FonteID
		}
	}
	return nil
}

// retirarFonte tira a fonte e o seu identificador externo do inventário. Chamado com o Lock.
func (i *Inventario) retirarFonte(id string) {
	if antiga, ok := i.fontes[id]; ok && antiga.IdentificadorExterno != nil {
		if i.externos[*antiga.IdentificadorExterno] == id {
			delete(i.externos, *antiga.IdentificadorExterno)
		}
	}
	delete(i.fontes, id)
}

// Fonte devolve a fonte com esse ID.
func (i *Inventario) Fonte(id string) (mensagens.Fonte, bool) {
	i.mu.RLock()
	defer i.mu.RUnlock()
	f, ok := i.fontes[id]
	return f, ok
}

// FontePorExterno devolve a fonte cujo identificador externo é o dado (por exemplo, o uuid do telemóvel do ZIG SIM).
func (i *Inventario) FontePorExterno(id string) (mensagens.Fonte, bool) {
	i.mu.RLock()
	defer i.mu.RUnlock()
	fonteID, ok := i.externos[id]
	if !ok {
		return mensagens.Fonte{}, false
	}
	f, ok := i.fontes[fonteID]
	return f, ok
}

// Espaco devolve o espaço com esse ID.
func (i *Inventario) Espaco(id string) (mensagens.Espaco, bool) {
	i.mu.RLock()
	defer i.mu.RUnlock()
	e, ok := i.espacos[id]
	return e, ok
}

// Tamanho devolve quantas fontes e espaços estão no inventário (para o aviso de inventário vazio).
func (i *Inventario) Tamanho() (fontes, espacos int) {
	i.mu.RLock()
	defer i.mu.RUnlock()
	return len(i.fontes), len(i.espacos)
}

// AplicarEnvelope lê um envelope do tópico configuracao e aplica o elemento. Mensagens de outro tipo são erro.
func (i *Inventario) AplicarEnvelope(env mensagens.Envelope) error {
	var e mensagens.ElementoConfiguracao
	if err := mensagens.Desembrulhar(env, mensagens.TipoElementoConfiguracao, &e); err != nil {
		return err
	}
	return i.Aplicar(e)
}
