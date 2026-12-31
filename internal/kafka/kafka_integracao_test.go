//go:build integracao

// Testes contra o Kafka a correr no Docker (make up). Correm com: go test -tags=integracao ./internal/kafka/
//
// Cada teste cria o seu próprio tópico temporário e apaga-o no fim. Nenhum escreve nos tópicos do sistema: os
// serviços leem-nos, e mensagens de teste em indicadores ou configuracao (compactado: ficava para sempre)
// apareciam ao Gestor como se fossem reais.
package kafka

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"

	"github.com/grupo4/pentagono-twinpark/internal/config"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

func configTeste(t *testing.T) Config {
	t.Helper()
	config.CarregarEnv("../../.env") // palavras-passe do Kafka
	return Config{
		Brokers:    config.Lista("KAFKA_BROKERS", []string{"localhost:9094"}),
		Origem:     "teste-integracao",
		Instancia:  fmt.Sprint("t-", time.Now().UnixNano()),
		Utilizador: UtilizadorAdmin, // cria e apaga tópicos
	}
}

// topicoTemporario cria um tópico só para o teste, com 2 partições como os do sistema, e apaga-o no fim.
func topicoTemporario(t *testing.T, cfg Config) string {
	t.Helper()
	cl, err := cfg.NovoCliente()
	if err != nil {
		t.Fatal(err)
	}
	adm := kadm.NewClient(cl)
	topico := fmt.Sprint("teste-kafka-", time.Now().UnixNano())
	ctx, cancelar := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancelar()
	r, err := adm.CreateTopic(ctx, 2, 1, nil, topico)
	if err == nil {
		err = r.Err
	}
	if err != nil {
		cl.Close()
		t.Fatalf("criar o tópico temporário %s: %v", topico, err)
	}
	t.Cleanup(func() {
		defer cl.Close()
		ctx, cancelar := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancelar()
		if _, err := adm.DeleteTopics(ctx, topico); err != nil {
			t.Errorf("apagar o tópico temporário %s: %v", topico, err)
		}
	})
	return topico
}

// Publica 100 mensagens com a mesma chave, consome-as com grupo e confirma ordem e ausência de perdas.
func TestPublicarEConsumirComGrupoSemPerdasNemDesordem(t *testing.T) {
	cfg := configTeste(t)
	sufixo := fmt.Sprint(time.Now().UnixNano())
	chave := "CAIS-TESTE-" + sufixo
	topico := topicoTemporario(t, cfg)
	const n = 100

	prod, err := NovoProdutor(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer prod.Fechar()

	ctxPub, cancelarPub := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancelarPub()
	for i := 0; i < n; i++ {
		ind := mensagens.Indicador{Nome: "teste", Ambito: chave, Valor: float64(i),
			PeriodoInicio: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), PeriodoFim: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC),
			CalculadoEm: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)}
		if _, err := prod.Publicar(ctxPub, topico, chave, mensagens.TipoIndicador, ind); err != nil {
			t.Fatalf("publicar %d: %v", i, err)
		}
	}

	cons, err := NovoConsumidor(cfg, []string{topico}, ComGrupo("teste-"+sufixo))
	if err != nil {
		t.Fatal(err)
	}
	defer cons.Fechar()

	ctx, cancelar := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancelar()
	var recebidos []float64
	err = cons.Executar(ctx, func(ctx context.Context, m Mensagem) error {
		if m.Chave != chave {
			return nil
		}
		var ind mensagens.Indicador
		if err := mensagens.Desembrulhar(m.Envelope, mensagens.TipoIndicador, &ind); err != nil {
			return err
		}
		recebidos = append(recebidos, ind.Valor)
		if len(recebidos) == n {
			cancelar()
		}
		return nil
	})
	if err != nil && ctx.Err() == nil {
		t.Fatalf("Executar: %v", err)
	}
	if len(recebidos) != n {
		t.Fatalf("recebidas %d de %d mensagens", len(recebidos), n)
	}
	for i, v := range recebidos {
		if v != float64(i) {
			t.Fatalf("posição %d recebeu %v; a ordem na partição não foi mantida", i, v)
		}
	}
}

// Lê um tópico até às marcas de água e confirma que a mensagem publicada aparece e que as posições são devolvidas.
func TestCarregarAteAoFimLeConfiguracaoAteAoFim(t *testing.T) {
	cfg := configTeste(t)
	chave := "ESPACO:TESTE-" + fmt.Sprint(time.Now().UnixNano())
	topico := topicoTemporario(t, cfg)

	prod, err := NovoProdutor(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer prod.Fechar()
	ctxPub, cancelarPub := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancelarPub()
	elem := mensagens.ElementoConfiguracao{Tipo: mensagens.ElementoEspaco, ID: "TESTE", Versao: 1, Dados: []byte(`{}`)}
	if _, err := prod.Publicar(ctxPub, topico, chave, mensagens.TipoElementoConfiguracao, elem); err != nil {
		t.Fatal(err)
	}

	ctx, cancelar := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancelar()
	viu := false
	pos, err := CarregarAteAoFim(ctx, cfg, []string{topico}, func(m Mensagem) error {
		if m.Chave == chave {
			viu = true
		}
		return nil
	})
	if err != nil {
		t.Fatalf("CarregarAteAoFim: %v", err)
	}
	if !viu {
		t.Error("a mensagem publicada não apareceu na leitura até ao fim")
	}
	if len(pos[topico]) != 2 {
		t.Errorf("posições de %s: %v; esperadas 2 partições", topico, pos)
	}
}

// Publica uma mensagem, marca o instante, publica outra: a leitura desde esse instante só vê a segunda, e as
// posições devolvidas deixam o seguimento depois dela.
func TestCarregarDesdeInstanteSoLeODepois(t *testing.T) {
	cfg := configTeste(t)
	sufixo := fmt.Sprint(time.Now().UnixNano())
	topico := topicoTemporario(t, cfg)
	prod, err := NovoProdutor(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer prod.Fechar()
	ctx, cancelar := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancelar()
	publicar := func(chave string) {
		if _, err := prod.Publicar(ctx, topico, chave, "teste_integracao", map[string]string{"chave": chave}); err != nil {
			t.Fatal(err)
		}
	}
	publicar("ANTES-" + sufixo)
	time.Sleep(50 * time.Millisecond)
	desde := time.Now()
	time.Sleep(50 * time.Millisecond)
	publicar("DEPOIS-" + sufixo)

	vistas := map[string]bool{}
	pos, err := CarregarDesdeInstante(ctx, cfg, []string{topico}, desde, func(m Mensagem) error {
		vistas[m.Chave] = true
		return nil
	})
	if err != nil {
		t.Fatalf("CarregarDesdeInstante: %v", err)
	}
	if vistas["ANTES-"+sufixo] || !vistas["DEPOIS-"+sufixo] {
		t.Errorf("vistas: antes %v, depois %v", vistas["ANTES-"+sufixo], vistas["DEPOIS-"+sufixo])
	}
	if len(pos[topico]) != 2 {
		t.Errorf("posições: %v; esperadas 2 partições", pos)
	}

	// Desde o futuro: nada a ler, e as posições ficam no fim (o seguimento não relê o tópico).
	vazio := 0
	pos, err = CarregarDesdeInstante(ctx, cfg, []string{topico}, time.Now().Add(time.Hour), func(Mensagem) error { vazio++; return nil })
	if err != nil || vazio != 0 {
		t.Fatalf("desde o futuro: %d mensagens, erro %v", vazio, err)
	}
	// As posições ficam no fim de cada partição: as mesmas que a leitura até ao fim devolve. (Num tópico novo, as
	// duas chaves podem cair em partições diferentes, cada uma no offset 0; não se supõe nada sobre isso.)
	fim, err := CarregarAteAoFim(ctx, cfg, []string{topico}, func(Mensagem) error { return nil })
	if err != nil {
		t.Fatalf("CarregarAteAoFim: %v", err)
	}
	for particao, posicao := range fim[topico] {
		if pos[topico][particao] != posicao {
			t.Errorf("partição %d: desde o futuro ficou em %d, o fim é %d (o seguimento releria o tópico)",
				particao, pos[topico][particao], posicao)
		}
	}
}
