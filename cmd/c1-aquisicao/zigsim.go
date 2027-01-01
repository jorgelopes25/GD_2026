package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"time"
	_ "time/tzdata" // a imagem alpine não traz fusos; sem isto, Europe/Lisbon falharia no contentor

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// posicaoZig é uma leitura GPS do ZIG SIM, já extraída do datagrama.
type posicaoZig struct {
	UUID      string     // identifica o telemóvel; vazio se o datagrama não o traz
	Instante  *time.Time // timestamp do datagrama, se vier e for legível
	Latitude  float64
	Longitude float64
}

// lerZigSIM extrai a posição de um datagrama do ZIG SIM. Aceita o uuid em device.uuid ou em uuid, e as coordenadas
// em gps ou em sensordata.gps (formato observado no datagrama real). O timestamp é opcional: se não vier, a
// chamada usa o instante de receção.
func lerZigSIM(bruto []byte) (posicaoZig, error) {
	var d struct {
		SensorInfo json.RawMessage `json:"sensorinfo"`
		Device     *struct {
			UUID string `json:"uuid"`
		} `json:"device"`
		UUID       string          `json:"uuid"`
		Timestamp  json.RawMessage `json:"timestamp"`
		GPS        *coordenadas    `json:"gps"`
		SensorData *struct {
			GPS *coordenadas `json:"gps"`
		} `json:"sensordata"`
	}
	if err := json.Unmarshal(bruto, &d); err != nil {
		return posicaoZig{}, fmt.Errorf("JSON inválido: %w", err)
	}
	gps := d.GPS
	if gps == nil && d.SensorData != nil {
		gps = d.SensorData.GPS
	}
	if gps == nil && d.SensorData == nil && len(d.SensorInfo) > 0 {
		// Cabeçalho que a app envia ao ligar: lista os sensores, sem leituras. Não é uma posição.
		return posicaoZig{}, errCabecalho
	}
	if gps == nil || gps.Latitude == nil || gps.Longitude == nil {
		return posicaoZig{}, errCampoEmFalta{"gps"}
	}
	p := posicaoZig{Latitude: *gps.Latitude, Longitude: *gps.Longitude, UUID: d.UUID}
	if d.Device != nil && d.Device.UUID != "" {
		p.UUID = d.Device.UUID
	}
	p.Instante = instanteDoZig(d.Timestamp)
	return p, nil
}

// coordenadas é o bloco gps do datagrama.
type coordenadas struct {
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
}

// errCabecalho marca o datagrama de cabeçalho do ZIG SIM (sensorinfo, sem leituras).
var errCabecalho = errors.New("cabeçalho do ZIG SIM")

// fusoZig é o fuso em que o telemóvel escreve as horas (Portugal). Em dezembro é UTC; no verão, UTC+1.
var fusoZig = carregarFuso("Europe/Lisbon")

func carregarFuso(nome string) *time.Location {
	loc, err := time.LoadLocation(nome)
	if err != nil {
		return time.UTC
	}
	return loc
}

// errCampoEmFalta diz qual o campo que o datagrama não tem.
type errCampoEmFalta struct{ campo string }

func (e errCampoEmFalta) Error() string { return "campo em falta: " + e.campo }

// instanteDoZig lê o timestamp: texto RFC 3339, ou número com milissegundos desde a época. Se não der, devolve nil.
func instanteDoZig(bruto json.RawMessage) *time.Time {
	if len(bruto) == 0 {
		return nil
	}
	var texto string
	if json.Unmarshal(bruto, &texto) == nil {
		if t, err := time.Parse(time.RFC3339Nano, texto); err == nil {
			t = t.UTC()
			return &t
		}
		// Formato da app: "2026/12/21 16:48:54.866", na hora local do telemóvel.
		if t, err := time.ParseInLocation("2006/01/02 15:04:05.000", texto, fusoZig); err == nil {
			t = t.UTC()
			return &t
		}
		return nil
	}
	var ms float64
	if json.Unmarshal(bruto, &ms) == nil && ms > 0 {
		t := time.UnixMilli(int64(ms)).UTC()
		return &t
	}
	return nil
}

// zigSIM recebe as posições por UDP e transforma as passagens na área do terminal em ENTRADA e SAIDA.
// Os eventos entram pela mesma receção que o HTTP e o UDP normal, para passarem a cadeia completa.
// Nunca envia nada para o telemóvel (RNF12).
type zigSIM struct {
	conn       net.PacketConn
	rececao    *Rececao
	inventario *Inventario
	poligono   Poligono
	anomalias  chan<- mensagens.Anomalia
	estados    map[string]*Histerese // por uuid
	tamanhoMax int
}

// novoZigSIM cria o receptor. As anomalias vão para o canal de anomalias da cadeia.
func novoZigSIM(conn net.PacketConn, rec *Rececao, inv *Inventario, poligono Poligono, anomalias chan<- mensagens.Anomalia, tamanhoMax int) *zigSIM {
	return &zigSIM{conn: conn, rececao: rec, inventario: inv, poligono: poligono, anomalias: anomalias,
		estados: map[string]*Histerese{}, tamanhoMax: tamanhoMax}
}

// ouvir lê datagramas até a ligação ser fechada.
func (z *zigSIM) ouvir(rel relogio.Relogio) {
	buf := make([]byte, z.tamanhoMax+1)
	for {
		n, _, err := z.conn.ReadFrom(buf)
		if err != nil {
			return
		}
		if n > z.tamanhoMax {
			z.rececao.rejeitadosTam.Inc()
			continue
		}
		bruto := append([]byte(nil), buf[:n]...)
		itens, anomalia := z.processar(bruto, rel.Agora())
		if anomalia != nil {
			select {
			case z.anomalias <- *anomalia:
			default:
				z.rececao.canalCheio.Inc()
			}
		}
		for _, it := range itens {
			if err := z.rececao.enviar(it); err != nil {
				if err == errFechado {
					return
				}
				z.rececao.canalCheio.Inc()
			}
		}
	}
}

// processar decide o que fazer com um datagrama. Devolve os itens de evento (no máximo um) ou uma anomalia.
// É a parte sem rede: testável diretamente.
func (z *zigSIM) processar(bruto []byte, agora time.Time) ([]Item, *mensagens.Anomalia) {
	p, err := lerZigSIM(bruto)
	if errors.Is(err, errCabecalho) {
		return nil, nil
	}
	if err != nil {
		motivo := mensagens.MotivoValorInvalido
		var falta errCampoEmFalta
		switch {
		case errors.As(err, &falta):
			motivo = mensagens.MotivoCampoEmFalta
		default:
			motivo = mensagens.MotivoJSONInvalido
		}
		return nil, anomalia(motivo, "ZIG SIM: "+err.Error(), bruto, nil, agora)
	}
	if p.UUID == "" {
		return nil, anomalia(mensagens.MotivoSensorDesconhecido,
			"ZIG SIM: datagrama sem uuid do telemóvel; não é possível identificar a fonte", bruto, nil, agora)
	}
	fonte, ok := z.inventario.FontePorExterno(p.UUID)
	if !ok {
		return nil, anomalia(mensagens.MotivoSensorDesconhecido,
			"ZIG SIM: nenhuma fonte com identificador_externo "+p.UUID, bruto, nil, agora)
	}

	dentro := z.poligono.Contem(p.Latitude, p.Longitude)
	h, ok := z.estados[p.UUID]
	if !ok {
		h = &Histerese{}
		z.estados[p.UUID] = h
	}
	tipo := h.Observar(dentro)
	if tipo == "" {
		return nil, nil
	}
	instante := agora
	if p.Instante != nil {
		instante = *p.Instante
	}
	ev := mensagens.EventoFisico{
		EventoID:   fmt.Sprintf("%s-%d", fonte.FonteID, instante.UnixMilli()),
		FonteID:    fonte.FonteID,
		EspacoID:   fonte.EspacoID,
		TipoEvento: tipo,
		Timestamp:  instante,
	}
	corpo, err := json.Marshal(ev)
	if err != nil {
		return nil, anomalia(mensagens.MotivoValorInvalido, "ZIG SIM: evento não serializa", bruto, nil, agora)
	}
	return []Item{{Bruto: corpo, RecebidoEm: agora}}, nil
}
