package kafka

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
)

// CarregarAteAoFim lê os tópicos desde o início até às marcas de água atuais e chama f para cada mensagem.
// Usa-se para reconstruir o estado a partir de tópicos compactados (configuracao, comandos-atuacao) ou de
// eventos-validados. Devolve, por tópico e partição, a posição da última mensagem lida (-1 se a partição estava vazia);
// essa posição alimenta ComPosicoes.
// Se f devolver erro, a leitura para e o erro é devolvido. Quem chama deve usar um contexto com prazo.
func CarregarAteAoFim(ctx context.Context, cfg Config, topicos []string, f func(Mensagem) error) (map[string]map[int32]int64, error) {
	admin, err := kgo.NewClient(cfg.opcoesBase()...)
	if err != nil {
		return nil, fmt.Errorf("ligar ao broker: %w", err)
	}
	fins, err := kadm.NewClient(admin).ListEndOffsets(ctx, topicos...)
	admin.Close()
	if err != nil {
		return nil, fmt.Errorf("listar marcas de água: %w", err)
	}
	if err := fins.Error(); err != nil {
		return nil, fmt.Errorf("listar marcas de água: %w", err)
	}

	// fim[t][p] é o offset exclusivo a ler; posicoes começa em -1 (partição vazia).
	fim := map[string]map[int32]int64{}
	posicoes := map[string]map[int32]int64{}
	particoes := map[string]map[int32]kgo.Offset{}
	pendentes := 0
	terminadas := map[string]map[int32]bool{}
	fins.Each(func(lo kadm.ListedOffset) {
		if fim[lo.Topic] == nil {
			fim[lo.Topic] = map[int32]int64{}
			posicoes[lo.Topic] = map[int32]int64{}
			particoes[lo.Topic] = map[int32]kgo.Offset{}
		}
		fim[lo.Topic][lo.Partition] = lo.Offset
		posicoes[lo.Topic][lo.Partition] = -1
		particoes[lo.Topic][lo.Partition] = kgo.NewOffset().AtStart()
		if terminadas[lo.Topic] == nil {
			terminadas[lo.Topic] = map[int32]bool{}
		}
		if lo.Offset > 0 {
			pendentes++
		}
	})
	if pendentes == 0 {
		return posicoes, nil
	}

	cons, err := kgo.NewClient(append(cfg.opcoesBase(), kgo.ConsumePartitions(particoes))...)
	if err != nil {
		return nil, fmt.Errorf("criar leitor: %w", err)
	}
	defer cons.Close()

	log := cfg.log()
	var errF error
	for pendentes > 0 {
		fetches := cons.PollFetches(ctx)
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("leitura até ao fim interrompida com %d partições por terminar: %w", pendentes, err)
		}
		if fetches.IsClientClosed() {
			return nil, errors.New("leitor fechado antes de terminar")
		}
		if erros := fetches.Errors(); len(erros) > 0 {
			return nil, fmt.Errorf("erro ao ler %s/%d: %w", erros[0].Topic, erros[0].Partition, erros[0].Err)
		}

		fetches.EachRecord(func(r *kgo.Record) {
			if errF != nil {
				return
			}
			limite, ok := fim[r.Topic][r.Partition]
			if !ok || r.Offset >= limite {
				return
			}
			var env mensagens.Envelope
			if err := json.Unmarshal(r.Value, &env); err != nil {
				log.Error("mensagem inválida (JSON) na leitura até ao fim; saltada", "topico", r.Topic, "particao", r.Partition, "posicao", r.Offset, "erro", err)
			} else if err := f(Mensagem{Topico: r.Topic, Particao: r.Partition, Posicao: r.Offset, Chave: string(r.Key), Envelope: env}); err != nil {
				errF = fmt.Errorf("tratar %s/%d@%d: %w", r.Topic, r.Partition, r.Offset, err)
				return
			}
			posicoes[r.Topic][r.Partition] = r.Offset
			// Com compactação, o registo limite-1 pode já não existir: a partição termina no primeiro registo >= limite-1.
			if r.Offset >= limite-1 && !terminadas[r.Topic][r.Partition] {
				terminadas[r.Topic][r.Partition] = true
				pendentes--
			}
		})
		if errF != nil {
			return nil, errF
		}
	}
	return posicoes, nil
}
