// Package dadosref lê e valida os ficheiros de dados de referência: a topologia (carregada pelo C3),
// a escala horária de exemplo (usada pelo simulador e pela previsão) e os cenários do simulador.
// Os dados são fictícios. Não correspondem ao CCTB real.
package dadosref

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Via é um troço da rede de circulação interna (O2.4.3.d). A topologia de referência não tem vias.
type Via struct {
	ViaID           string   `json:"via_id"`
	OrigemEspacoID  string   `json:"origem_espaco_id"`
	DestinoEspacoID string   `json:"destino_espaco_id"`
	ComprimentoM    *float64 `json:"comprimento_m"`
	Sentido         string   `json:"sentido"`
}

// Topologia é o conteúdo de topologia_referencia.json.
type Topologia struct {
	Parque    mensagens.Parque    `json:"parque"`
	Espacos   []mensagens.Espaco  `json:"espacos"`
	Fontes    []mensagens.Fonte   `json:"fontes"`
	Atuadores []mensagens.Atuador `json:"atuadores"`
	Vias      []Via               `json:"vias"`
}

// LerTopologia lê e valida a topologia. Campos desconhecidos são erro, para apanhar gralhas.
func LerTopologia(caminho string) (Topologia, error) {
	var t Topologia
	if err := lerJSON(caminho, &t); err != nil {
		return Topologia{}, err
	}
	if err := t.Validar(); err != nil {
		return Topologia{}, fmt.Errorf("topologia %s: %w", caminho, err)
	}
	return t, nil
}

// Validar verifica IDs únicos, referências entre elementos, capacidades e enums.
// Os erros dizem o ID do elemento que falhou.
func (t Topologia) Validar() error {
	if err := t.Parque.Validar(); err != nil {
		return fmt.Errorf("parque: %w", err)
	}

	espacos := make(map[string]bool, len(t.Espacos))
	for _, e := range t.Espacos {
		if espacos[e.EspacoID] {
			return fmt.Errorf("espaço %s: ID repetido", e.EspacoID)
		}
		if err := e.Validar(); err != nil {
			return fmt.Errorf("espaço %s: %w", e.EspacoID, err)
		}
		espacos[e.EspacoID] = true
	}

	fontes := make(map[string]bool, len(t.Fontes))
	for _, f := range t.Fontes {
		if fontes[f.FonteID] {
			return fmt.Errorf("fonte %s: ID repetido", f.FonteID)
		}
		if err := f.Validar(); err != nil {
			return fmt.Errorf("fonte %s: %w", f.FonteID, err)
		}
		if !espacos[f.EspacoID] {
			return fmt.Errorf("fonte %s aponta para o espaço %s, que não existe", f.FonteID, f.EspacoID)
		}
		fontes[f.FonteID] = true
	}

	atuadores := make(map[string]bool, len(t.Atuadores))
	for _, a := range t.Atuadores {
		if atuadores[a.AtuadorID] {
			return fmt.Errorf("atuador %s: ID repetido", a.AtuadorID)
		}
		if err := a.Validar(); err != nil {
			return fmt.Errorf("atuador %s: %w", a.AtuadorID, err)
		}
		if !espacos[a.EspacoID] {
			return fmt.Errorf("atuador %s aponta para o espaço %s, que não existe", a.AtuadorID, a.EspacoID)
		}
		atuadores[a.AtuadorID] = true
	}

	vias := make(map[string]bool, len(t.Vias))
	for _, v := range t.Vias {
		if vias[v.ViaID] {
			return fmt.Errorf("via %s: ID repetido", v.ViaID)
		}
		if !espacos[v.OrigemEspacoID] {
			return fmt.Errorf("via %s: origem %s não existe", v.ViaID, v.OrigemEspacoID)
		}
		if !espacos[v.DestinoEspacoID] {
			return fmt.Errorf("via %s: destino %s não existe", v.ViaID, v.DestinoEspacoID)
		}
		if v.Sentido != "UNICO" && v.Sentido != "DUPLO" {
			return fmt.Errorf("via %s: sentido %q inválido", v.ViaID, v.Sentido)
		}
		vias[v.ViaID] = true
	}
	return nil
}

// LinhaEscala é uma linha de escala_exemplo.csv.
type LinhaEscala struct {
	ServicoID       string
	ViaturaID       *string
	TipoViatura     mensagens.TipoViatura
	ComprimentoM    float64
	EspacoPreferido *string
	ChegadaOffset   time.Duration
	PartidaOffset   time.Duration
}

// cabecalhoEscala é o cabeçalho exato do CSV de escalas.
var cabecalhoEscala = []string{"servico_id", "viatura_id", "tipo_viatura", "comprimento_m", "espaco_preferido", "chegada_offset", "partida_offset"}

// LerEscalaCSV lê o CSV de escalas. Valida o cabeçalho, os campos e que a partida é posterior à chegada.
// A compatibilidade com a topologia é verificada à parte, por ValidarEscala.
func LerEscalaCSV(caminho string) ([]LinhaEscala, error) {
	f, err := os.Open(caminho)
	if err != nil {
		return nil, fmt.Errorf("abrir escala: %w", err)
	}
	defer f.Close()

	r := csv.NewReader(f)
	r.FieldsPerRecord = len(cabecalhoEscala)
	cab, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("escala %s: ler cabeçalho: %w", caminho, err)
	}
	for i, c := range cabecalhoEscala {
		if cab[i] != c {
			return nil, fmt.Errorf("escala %s: cabeçalho esperado %q na coluna %d, encontrado %q", caminho, c, i+1, cab[i])
		}
	}

	var linhas []LinhaEscala
	for {
		campos, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		linha, _ := r.FieldPos(0)
		if err != nil {
			return nil, fmt.Errorf("escala %s, linha %d: %w", caminho, linha, err)
		}
		l, err := analisarLinha(campos)
		if err != nil {
			return nil, fmt.Errorf("escala %s, linha %d: %w", caminho, linha, err)
		}
		linhas = append(linhas, l)
	}
	return linhas, nil
}

func analisarLinha(c []string) (LinhaEscala, error) {
	var l LinhaEscala
	l.ServicoID = strings.TrimSpace(c[0])
	if l.ServicoID == "" {
		return l, errors.New("servico_id vazio")
	}
	if v := strings.TrimSpace(c[1]); v != "" {
		l.ViaturaID = &v
	}
	l.TipoViatura = mensagens.TipoViatura(strings.TrimSpace(c[2]))
	if !l.TipoViatura.Valido() {
		return l, fmt.Errorf("servico %s: tipo_viatura %q inválido", l.ServicoID, c[2])
	}
	comp, err := strconv.ParseFloat(strings.TrimSpace(c[3]), 64)
	if err != nil || comp <= 0 {
		return l, fmt.Errorf("servico %s: comprimento_m %q inválido", l.ServicoID, c[3])
	}
	l.ComprimentoM = comp
	if v := strings.TrimSpace(c[4]); v != "" {
		l.EspacoPreferido = &v
	}
	if l.ChegadaOffset, err = time.ParseDuration(strings.TrimSpace(c[5])); err != nil {
		return l, fmt.Errorf("servico %s: chegada_offset %q inválido", l.ServicoID, c[5])
	}
	if l.PartidaOffset, err = time.ParseDuration(strings.TrimSpace(c[6])); err != nil {
		return l, fmt.Errorf("servico %s: partida_offset %q inválido", l.ServicoID, c[6])
	}
	if l.PartidaOffset <= l.ChegadaOffset {
		return l, fmt.Errorf("servico %s: partida_offset %s não é posterior à chegada_offset %s", l.ServicoID, c[6], c[5])
	}
	return l, nil
}

// ValidarEscala verifica a escala contra a topologia: IDs de serviço únicos, espaço preferido existente,
// e compatibilidade do tipo de viatura e do comprimento com o espaço (cais ou lugar).
func ValidarEscala(t Topologia, linhas []LinhaEscala) error {
	espacos := make(map[string]mensagens.Espaco, len(t.Espacos))
	for _, e := range t.Espacos {
		espacos[e.EspacoID] = e
	}
	vistos := make(map[string]bool, len(linhas))
	for _, l := range linhas {
		if vistos[l.ServicoID] {
			return fmt.Errorf("servico %s: ID repetido", l.ServicoID)
		}
		vistos[l.ServicoID] = true
		if l.EspacoPreferido == nil {
			continue
		}
		e, ok := espacos[*l.EspacoPreferido]
		if !ok {
			return fmt.Errorf("servico %s: espaco_preferido %s não existe", l.ServicoID, *l.EspacoPreferido)
		}
		if e.Tipo != mensagens.EspacoCais && e.Tipo != mensagens.EspacoLugar {
			return fmt.Errorf("servico %s: espaco_preferido %s é do tipo %s, que não recebe viaturas", l.ServicoID, e.EspacoID, e.Tipo)
		}
		if !tipoAceite(e, l.TipoViatura) {
			return fmt.Errorf("servico %s: %s não aceita viaturas do tipo %s", l.ServicoID, e.EspacoID, l.TipoViatura)
		}
		if e.ComprimentoMaxM != nil && l.ComprimentoM > *e.ComprimentoMaxM {
			return fmt.Errorf("servico %s: comprimento %.1f m excede os %.1f m de %s", l.ServicoID, l.ComprimentoM, *e.ComprimentoMaxM, e.EspacoID)
		}
	}
	return nil
}

func tipoAceite(e mensagens.Espaco, tipo mensagens.TipoViatura) bool {
	for _, t := range e.TiposViatura {
		if t == tipo {
			return true
		}
	}
	return false
}

// Duracao é time.Duration lida de uma string JSON, como "15m" ou "7h05m".
type Duracao time.Duration

// UnmarshalJSON lê a duração de uma string.
func (d *Duracao) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("duração deve ser uma string, por exemplo \"15m\": %w", err)
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("duração %q inválida: %w", s, err)
	}
	*d = Duracao(v)
	return nil
}

// T devolve a duração como time.Duration.
func (d Duracao) T() time.Duration { return time.Duration(d) }

// Cenario espelha cenarios/demo.json.
type Cenario struct {
	Nome              string             `json:"nome"`
	Descricao         string             `json:"descricao"`
	Duracao           Duracao            `json:"duracao"`
	Heartbeat         Duracao            `json:"heartbeat"`
	OcupacaoInicial   map[string]string  `json:"ocupacao_inicial"`
	LugaresAleatorios *LugaresAleatorios `json:"lugares_aleatorios"`
	Servicos          []ServicoCenario   `json:"servicos"`
	Falhas            Falhas             `json:"falhas"`
}

// LugaresAleatorios são chegadas geradas ao longo do cenário, nos lugares de estacionamento.
type LugaresAleatorios struct {
	ChegadasPorHora int     `json:"chegadas_por_hora"`
	PermanenciaMin  Duracao `json:"permanencia_min"`
	PermanenciaMax  Duracao `json:"permanencia_max"`
}

// ServicoCenario é um serviço fixo do cenário.
type ServicoCenario struct {
	ServicoID       string                `json:"servico_id"`
	TipoViatura     mensagens.TipoViatura `json:"tipo_viatura"`
	ComprimentoM    float64               `json:"comprimento_m"`
	EspacoPreferido string                `json:"espaco_preferido"`
	ChegadaOffset   Duracao               `json:"chegada_offset"`
	PartidaOffset   Duracao               `json:"partida_offset"`
	AtrasoPartida   *Duracao              `json:"atraso_partida"`
}

// Falhas são as anomalias injetadas no fluxo de eventos.
type Falhas struct {
	DuplicadosPct      int                  `json:"duplicados_pct"`
	ForaDeOrdemPct     int                  `json:"fora_de_ordem_pct"`
	InvalidosPct       int                  `json:"invalidos_pct"`
	SensorDesconhecido []SensorDesconhecido `json:"sensor_desconhecido"`
	FalhaFonte         []FalhaFonte         `json:"falha_fonte"`
	// EscalasIndisponivel são os intervalos (instantes relativos a T0) em que a API de escalas responde 503.
	EscalasIndisponivel []Intervalo `json:"escalas_indisponivel"`
}

// Intervalo é um período relativo a T0, de desde (inclusive) a ate (exclusive).
type Intervalo struct {
	Desde Duracao `json:"desde"`
	Ate   Duracao `json:"ate"`
}

// SensorDesconhecido é um sensor que não existe na topologia e começa a emitir.
type SensorDesconhecido struct {
	FonteID  string  `json:"fonte_id"`
	EspacoID string  `json:"espaco_id"`
	Em       Duracao `json:"em"`
}

// FalhaFonte é uma fonte que deixa de comunicar.
type FalhaFonte struct {
	FonteID string  `json:"fonte_id"`
	Desde   Duracao `json:"desde"`
}

// LerCenario lê e valida o cenário, sem consultar a topologia (ver ValidarCenario).
func LerCenario(caminho string) (Cenario, error) {
	var c Cenario
	if err := lerJSON(caminho, &c); err != nil {
		return Cenario{}, err
	}
	if err := c.validarForma(); err != nil {
		return Cenario{}, fmt.Errorf("cenário %s: %w", caminho, err)
	}
	return c, nil
}

func (c Cenario) validarForma() error {
	if strings.TrimSpace(c.Nome) == "" {
		return errors.New("nome vazio")
	}
	if c.Duracao.T() <= 0 {
		return errors.New("duracao tem de ser positiva")
	}
	if c.Heartbeat.T() <= 0 {
		return errors.New("heartbeat tem de ser positivo")
	}
	for nome, pct := range map[string]int{"duplicados_pct": c.Falhas.DuplicadosPct,
		"fora_de_ordem_pct": c.Falhas.ForaDeOrdemPct, "invalidos_pct": c.Falhas.InvalidosPct} {
		if pct < 0 || pct > 100 {
			return fmt.Errorf("%s = %d; esperado entre 0 e 100", nome, pct)
		}
	}
	for _, iv := range c.Falhas.EscalasIndisponivel {
		if iv.Desde.T() < 0 || iv.Ate.T() <= iv.Desde.T() {
			return fmt.Errorf("escalas_indisponivel: intervalo %s–%s inválido; ate tem de ser posterior a desde", iv.Desde.T(), iv.Ate.T())
		}
	}
	if la := c.LugaresAleatorios; la != nil {
		if la.ChegadasPorHora < 0 {
			return errors.New("lugares_aleatorios.chegadas_por_hora negativo")
		}
		if la.PermanenciaMax.T() < la.PermanenciaMin.T() {
			return errors.New("lugares_aleatorios: permanencia_max menor que permanencia_min")
		}
	}

	vistos := make(map[string]bool, len(c.Servicos))
	for _, s := range c.Servicos {
		if s.ServicoID == "" {
			return errors.New("serviço sem servico_id")
		}
		if vistos[s.ServicoID] {
			return fmt.Errorf("servico %s: ID repetido", s.ServicoID)
		}
		vistos[s.ServicoID] = true
		if !s.TipoViatura.Valido() {
			return fmt.Errorf("servico %s: tipo_viatura %q inválido", s.ServicoID, s.TipoViatura)
		}
		if s.ComprimentoM <= 0 {
			return fmt.Errorf("servico %s: comprimento_m tem de ser positivo", s.ServicoID)
		}
		if s.PartidaOffset.T() <= s.ChegadaOffset.T() {
			return fmt.Errorf("servico %s: partida_offset não é posterior à chegada_offset", s.ServicoID)
		}
	}
	return nil
}

// ValidarCenario confronta o cenário com a topologia: os espaços e os sensores que o cenário referencia têm de
// existir (exceto os sensores desconhecidos, que existem de propósito fora da topologia), e as escalas dos
// serviços têm de ser compatíveis com os espaços.
func ValidarCenario(t Topologia, c Cenario) error {
	espacos := make(map[string]bool, len(t.Espacos))
	for _, e := range t.Espacos {
		espacos[e.EspacoID] = true
	}
	fontes := make(map[string]bool, len(t.Fontes))
	for _, f := range t.Fontes {
		fontes[f.FonteID] = true
	}

	for espaco, estado := range c.OcupacaoInicial {
		if !espacos[espaco] {
			return fmt.Errorf("ocupacao_inicial: espaço %s não existe", espaco)
		}
		if !mensagens.EstadoEspaco(estado).Valido() {
			return fmt.Errorf("ocupacao_inicial: estado %q de %s inválido", estado, espaco)
		}
	}
	for _, sd := range c.Falhas.SensorDesconhecido {
		if fontes[sd.FonteID] {
			return fmt.Errorf("sensor_desconhecido %s existe na topologia; deixaria de ser desconhecido", sd.FonteID)
		}
		if !espacos[sd.EspacoID] {
			return fmt.Errorf("sensor_desconhecido %s aponta para o espaço %s, que não existe", sd.FonteID, sd.EspacoID)
		}
	}
	for _, ff := range c.Falhas.FalhaFonte {
		if !fontes[ff.FonteID] {
			return fmt.Errorf("falha_fonte: fonte %s não existe na topologia", ff.FonteID)
		}
	}

	linhas := make([]LinhaEscala, 0, len(c.Servicos))
	for _, s := range c.Servicos {
		pref := s.EspacoPreferido
		l := LinhaEscala{ServicoID: s.ServicoID, TipoViatura: s.TipoViatura, ComprimentoM: s.ComprimentoM,
			ChegadaOffset: s.ChegadaOffset.T(), PartidaOffset: s.PartidaOffset.T()}
		if pref != "" {
			l.EspacoPreferido = &pref
		}
		linhas = append(linhas, l)
	}
	return ValidarEscala(t, linhas)
}

// lerJSON lê um ficheiro JSON para destino. Campos desconhecidos são erro.
func lerJSON(caminho string, destino any) error {
	b, err := os.ReadFile(caminho)
	if err != nil {
		return fmt.Errorf("ler %s: %w", caminho, err)
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(destino); err != nil {
		return fmt.Errorf("ler %s: %w", caminho, err)
	}
	return nil
}
