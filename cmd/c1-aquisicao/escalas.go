// ConsultorEscalas é uma exceção autorizada a RNF12: o C1 consulta periodicamente
// o Sistema de Escalas Horárias (fonte de dados externa, não comando a dispositivo).
package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http" // exceção RNF12: escalas Horárias são dados, não comando
	"net/url"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/privacidade"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// ConsultorEscalas consulta periodicamente o Sistema de Escalas Horárias e publica alterações.
type ConsultorEscalas struct {
	url            string
	periodo        time.Duration
	janela         time.Duration
	timeout        time.Duration
	rel            relogio.Relogio
	produtor       PublicadorKafka
	segredo        []byte // pseudónimo do viatura_id (RNF05)
	log            *slog.Logger
	reg            *metricas.Registo
	hashes         map[string]string // servico_id → hash dos campos
	ultimasEscalas map[string]*mensagens.Escala
	ultimaFalha    bool
	publicadas     *metricas.Contador
	falhas         *metricas.Contador
}

// NovoConsultorEscalas cria um novo consultor de escalas.
func NovoConsultorEscalas(urlEscalas string, periodo, janela, timeout time.Duration,
	rel relogio.Relogio, produtor PublicadorKafka, segredo []byte, reg *metricas.Registo, log *slog.Logger) *ConsultorEscalas {
	return &ConsultorEscalas{
		url:            urlEscalas,
		periodo:        periodo,
		janela:         janela,
		timeout:        timeout,
		rel:            rel,
		produtor:       produtor,
		segredo:        segredo,
		log:            log,
		reg:            reg,
		hashes:         make(map[string]string),
		ultimasEscalas: make(map[string]*mensagens.Escala),
		publicadas:     reg.Contador("escalas_publicadas"),
		falhas:         reg.Contador("escalas_falhas"),
	}
}

// Executar inicia o consultor em background. A primeira consulta é imediata.
func (c *ConsultorEscalas) Executar(ctx context.Context) {
	ticker := c.rel.NovoTicker(c.periodo)
	defer ticker.Parar()

	// Primeira consulta imediata.
	c.consultar(ctx)

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C():
			c.consultar(ctx)
		}
	}
}

// consultar faz uma consulta ao Sistema de Escalas e publica alterações.
func (c *ConsultorEscalas) consultar(ctx context.Context) {
	agora := c.rel.Agora()
	desde := agora.Add(-1 * time.Hour)
	ate := agora.Add(c.janela)

	// Construir URL com query parameters.
	u, err := url.Parse(c.url)
	if err != nil {
		c.log.Error("URL de escalas inválida", "url", c.url, "erro", err)
		return
	}
	q := u.Query()
	q.Set("desde", desde.Format(time.RFC3339))
	q.Set("ate", ate.Format(time.RFC3339))
	u.RawQuery = q.Encode()

	// Fazer o pedido com timeout (sem cancelar ctx principal).
	ctxReq, cancelar := context.WithTimeout(context.Background(), c.timeout)
	defer cancelar()

	req, err := http.NewRequestWithContext(ctxReq, "GET", u.String(), nil)
	if err != nil {
		c.registarFalha()
		return
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.registarFalha()
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		c.registarFalha()
		return
	}

	// Ler a resposta.
	corpo, err := io.ReadAll(resp.Body)
	if err != nil {
		c.registarFalha()
		return
	}

	servicos, err := lerRespostaEscalas(corpo)
	if err != nil {
		c.log.Warn("resposta do Sistema de Escalas fora do contrato", "erro", err)
		c.registarFalha()
		return
	}

	// Processar cada serviço com um contexto sem deadline.
	processCtx := context.Background()
	c.processarServicos(processCtx, servicos, agora)

	// Se estava em falha, recuperou.
	if c.ultimaFalha {
		c.ultimaFalha = false
		c.log.Info("Sistema de Escalas recuperado; republicando")
		// Republicar tudo.
		for _, escala := range c.ultimasEscalas {
			if err := c.publicarEscala(ctx, escala); err != nil {
				c.log.Error("escala não publicada", "servico_id", escala.ServicoID, "erro", err)
			}
		}
	}
}

// processarServicos processa os serviços recebidos e publica alterações.
func (c *ConsultorEscalas) processarServicos(ctx context.Context, servicos []map[string]interface{}, agora time.Time) {
	vistos := make(map[string]bool)

	for _, svcRaw := range servicos {
		escala := &mensagens.Escala{}

		// Desserializar em Escala (lenient: conversão de tipos).
		if err := c.lerEscala(svcRaw, escala); err != nil {
			// Serviço inválido → anomalia.
			c.publicarAnomaliaValorInvalido(ctx, svcRaw, err)
			continue
		}

		escala.RecebidaEm = agora

		// Validar.
		if err := escala.Validar(); err != nil {
			c.publicarAnomaliaValorInvalido(ctx, svcRaw, err)
			continue
		}

		// Daqui para a frente (hash, memória e tópico escalas) só existe o pseudónimo.
		escala.ViaturaID = privacidade.Pseudonimizar(c.segredo, escala.ViaturaID)

		vistos[escala.ServicoID] = true

		// Comparar hash: só publicar se novo ou alterado.
		novoHash := c.hashEscala(escala)
		if anterior, existe := c.hashes[escala.ServicoID]; existe && anterior == novoHash {
			// Sem alterações.
			continue
		}

		// Publicar.
		if err := c.publicarEscala(ctx, escala); err != nil {
			c.log.Error("escala não publicada", "servico_id", escala.ServicoID, "erro", err)
		}

		c.hashes[escala.ServicoID] = novoHash
		c.ultimasEscalas[escala.ServicoID] = escala
	}

	// Remover escalas que deixaram de existir.
	for id := range c.hashes {
		if !vistos[id] {
			delete(c.hashes, id)
			delete(c.ultimasEscalas, id)
		}
	}
}

// lerEscala preenche uma Escala a partir de um mapa JSON (lenient).
func (c *ConsultorEscalas) lerEscala(src map[string]interface{}, dst *mensagens.Escala) error {
	// Usar JSON como intermediário para conversão de tipos.
	dados, err := json.Marshal(src)
	if err != nil {
		return fmt.Errorf("serializar mapa: %w", err)
	}
	if err := json.Unmarshal(dados, dst); err != nil {
		return fmt.Errorf("desserializar Escala: %w", err)
	}
	return nil
}

// hashEscala calcula um hash dos campos de uma Escala (excepto RecebidaEm).
func (c *ConsultorEscalas) hashEscala(e *mensagens.Escala) string {
	h := sha256.New()
	// Os campos opcionais são ponteiros: entra o valor (ou "-"), nunca o endereço, que muda a cada leitura.
	fmt.Fprintf(h, "%s|%s|%s|%.2f|%s|%d|%d",
		e.ServicoID,
		textoOuTraco(e.ViaturaID),
		e.TipoViatura,
		e.ComprimentoM,
		textoOuTraco(e.EspacoPreferido),
		e.ChegadaPrevista.UnixMilli(),
		e.PartidaPrevista.UnixMilli(),
	)
	return fmt.Sprintf("%x", h.Sum(nil))
}

// publicarEscala publica uma escala no Kafka.
func (c *ConsultorEscalas) publicarEscala(ctx context.Context, e *mensagens.Escala) error {
	_, err := c.produtor.Publicar(ctx, mensagens.TopicoEscalas, e.ServicoID, mensagens.TipoEscala, e)
	if err == nil {
		c.publicadas.Inc()
	}
	return err
}

// publicarAnomaliaValorInvalido publica uma anomalia de serviço inválido. O payload é o serviço tal como veio do
// Sistema de Escalas, sem a viatura (D12).
func (c *ConsultorEscalas) publicarAnomaliaValorInvalido(ctx context.Context, servico map[string]interface{}, err error) {
	payload, errJSON := json.Marshal(servico)
	if errJSON != nil {
		payload = []byte("{}")
	}
	agora := c.rel.Agora()
	fonte := "ESCALAS"
	anom := &mensagens.Anomalia{
		AnomaliaID:      mensagens.NovoID(agora),
		Motivo:          mensagens.MotivoValorInvalido,
		Detalhe:         fmt.Sprintf("Serviço inválido: %v", err),
		Origem:          origemC1,
		FonteID:         &fonte,
		PayloadOriginal: privacidade.LimparPayload(payload),
		DetetadoEm:      agora,
	}
	if _, err := c.produtor.Publicar(ctx, mensagens.TopicoAnomalias, fonte, mensagens.TipoAnomalia, anom); err != nil {
		c.log.Error("anomalia não publicada", "anomalia_id", anom.AnomaliaID, "erro", err)
	}
}

// registarFalha regista uma falha e publica anomalia se for a primeira.
func (c *ConsultorEscalas) registarFalha() {
	c.falhas.Inc()
	if !c.ultimaFalha {
		c.ultimaFalha = true
		c.log.Warn("Sistema de Escalas indisponível")
		// Publicar anomalia na primeira falha.
		agora := c.rel.Agora()
		fonte := "ESCALAS"
		anom := &mensagens.Anomalia{
			AnomaliaID:      mensagens.NovoID(agora),
			Motivo:          mensagens.MotivoFonteIndisponivel,
			Detalhe:         "Sistema de Escalas Horárias indisponível",
			Origem:          origemC1,
			FonteID:         &fonte,
			PayloadOriginal: []byte("{}"),
			DetetadoEm:      agora,
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if _, err := c.produtor.Publicar(ctx, mensagens.TopicoAnomalias, fonte, mensagens.TipoAnomalia, anom); err != nil {
			c.log.Error("anomalia FONTE_INDISPONIVEL não publicada", "erro", err)
		}
	}
}

// lerRespostaEscalas lê o corpo de GET /escalas (docs/contratos.md, secção 6):
// {"gerado_em": "...", "servicos": [ ... ]}. Sem o campo servicos, a resposta não cumpre o contrato.
func lerRespostaEscalas(corpo []byte) ([]map[string]interface{}, error) {
	var r struct {
		Servicos *[]map[string]interface{} `json:"servicos"`
	}
	if err := json.Unmarshal(corpo, &r); err != nil {
		return nil, fmt.Errorf("esperado um objeto {gerado_em, servicos}: %w", err)
	}
	if r.Servicos == nil {
		return nil, fmt.Errorf("falta o campo servicos")
	}
	return *r.Servicos, nil
}

func textoOuTraco(s *string) string {
	if s == nil {
		return "-"
	}
	return *s
}
