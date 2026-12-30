package main

import (
	"bufio"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/gestor"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/privacidade"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// chaveBDExportacao é a chave de ordenação dos pedidos ao C9 desta parte.
const chaveBDExportacao = "exportacoes"

// prazoPagina é o prazo de cada página pedida ao C9.
const prazoPagina = 10 * time.Second

// errDemasiadasLinhas: o período pedido tem mais linhas do que MAX_LINHAS_EXPORTACAO.
var errDemasiadasLinhas = errors.New("demasiadas linhas")

// errFicheiro: o volume não deixa criar ou fechar o ficheiro.
var errFicheiro = errors.New("ficheiro de exportação")

// Exportador cria os ficheiros de exportação (T34) em DIR_EXPORTACOES, que o C0 lê para os entregar.
type Exportador struct {
	bd        AcessoDados
	rel       relogio.Relogio
	log       *slog.Logger
	dir       string
	maxLinhas int
	prazo     time.Duration

	criadas   *metricas.Contador
	suspeitos *metricas.Contador
}

// NovoExportador cria o exportador. prazo limita cada exportação: os comandos do C6 correm um de cada vez.
func NovoExportador(bd AcessoDados, rel relogio.Relogio, log *slog.Logger, reg *metricas.Registo, dir string, maxLinhas int, prazo time.Duration) *Exportador {
	return &Exportador{bd: bd, rel: rel, log: log, dir: dir, maxLinhas: maxLinhas, prazo: prazo,
		criadas: reg.Contador("exportacoes_criadas"), suspeitos: reg.Contador("exportacao_viatura_sem_pseudonimo")}
}

type pedidoExportacao struct {
	Tipo    string    `json:"tipo"`
	Formato string    `json:"formato"`
	Desde   time.Time `json:"desde"`
	Ate     time.Time `json:"ate"`
}

// validar devolve a mensagem de erro para o Gestor, ou "".
func (p pedidoExportacao) validar() string {
	switch {
	case p.Tipo != acessobd.ExportacaoMovimentos && p.Tipo != acessobd.ExportacaoIndicadores && p.Tipo != acessobd.ExportacaoAnomalias:
		return "tipo tem de ser MOVIMENTOS, INDICADORES ou ANOMALIAS"
	case p.Formato != acessobd.FormatoCSV && p.Formato != acessobd.FormatoJSON:
		return "formato tem de ser CSV ou JSON"
	case p.Desde.IsZero() || p.Ate.IsZero():
		return "desde e ate são obrigatórios"
	case !p.Ate.After(p.Desde):
		return "ate tem de ser posterior a desde"
	case p.Ate.Sub(p.Desde) > acessobd.MaxDiasExportacao*24*time.Hour:
		return fmt.Sprintf("o período máximo é de %d dias", acessobd.MaxDiasExportacao)
	}
	return ""
}

// criar trata exportacao.criar{tipo, formato, desde, ate} e responde {exportacao_id, linhas}.
func (e *Exportador) criar(ctx context.Context, cmd mensagens.ComandoGestor) mensagens.RespostaGestor {
	var p pedidoExportacao
	if err := json.Unmarshal(cmd.Parametros, &p); err != nil {
		return gestor.Erro(mensagens.CodigoInvalido, "parâmetros inválidos: "+err.Error())
	}
	if msg := p.validar(); msg != "" {
		return gestor.Erro(mensagens.CodigoInvalido, msg)
	}
	ctx, cancelar := context.WithTimeout(ctx, e.prazo)
	defer cancelar()

	agora := e.rel.Agora()
	id := mensagens.NovoID(agora)
	nome := id + "." + strings.ToLower(p.Formato)
	linhas, err := e.escreverFicheiro(ctx, nome, p)
	if err == nil {
		err = e.bd.Executar(ctx, "exportacao.registar", chaveBDExportacao, acessobd.RegistarExportacaoParams{
			ExportacaoID: id, Tipo: p.Tipo, Formato: p.Formato, Desde: p.Desde, Ate: p.Ate, Ficheiro: nome,
			Linhas: linhas, Utilizador: cmd.Utilizador, Em: agora}, nil)
		if err != nil {
			os.Remove(filepath.Join(e.dir, nome)) // sem auditoria não fica ficheiro
		}
	}
	switch {
	case errors.Is(err, errDemasiadasLinhas):
		return gestor.Erro(mensagens.CodigoInvalido, fmt.Sprintf("o período tem mais de %d linhas: escolhe um período mais curto", e.maxLinhas))
	case errors.Is(err, context.DeadlineExceeded):
		return gestor.Erro(mensagens.CodigoInvalido, "a exportação demorou demais: escolhe um período mais curto")
	case errors.Is(err, errFicheiro):
		e.log.Error("ficheiro de exportação não escrito", "dir", e.dir, "erro", err)
		return gestor.Erro(mensagens.CodigoErroInterno, "não foi possível escrever o ficheiro da exportação")
	case err != nil:
		return respostaDeErroBD(err, e.log)
	}
	e.criadas.Inc()
	e.log.Info("exportação criada", "exportacao_id", id, "tipo", p.Tipo, "formato", p.Formato, "linhas", linhas, "utilizador", cmd.Utilizador)
	return gestor.Ok(map[string]any{"exportacao_id": id, "linhas": linhas})
}

// registarDescarga trata exportacao.registar_descarga{exportacao_id}, que o C0 envia antes de entregar o ficheiro.
func (e *Exportador) registarDescarga(ctx context.Context, cmd mensagens.ComandoGestor) mensagens.RespostaGestor {
	var p struct {
		ExportacaoID string `json:"exportacao_id"`
	}
	if err := json.Unmarshal(cmd.Parametros, &p); err != nil || !mensagens.IDValido(p.ExportacaoID) {
		return gestor.Erro(mensagens.CodigoInvalido, "exportacao_id em falta ou inválido")
	}
	var r acessobd.ExportacaoRegistada
	if err := e.bd.Executar(ctx, "exportacao.registar_descarga", chaveBDExportacao, acessobd.RegistarDescargaParams{
		ExportacaoID: p.ExportacaoID, Utilizador: cmd.Utilizador, Em: e.rel.Agora()}, &r); err != nil {
		return respostaDeErroBD(err, e.log)
	}
	return gestor.Ok(r)
}

// escreverFicheiro escreve num temporário e só no fim lhe dá o nome definitivo: o C0 nunca vê um ficheiro a meio.
func (e *Exportador) escreverFicheiro(ctx context.Context, nome string, p pedidoExportacao) (linhas int, err error) {
	f, err := os.CreateTemp(e.dir, ".exportacao-*")
	if err != nil {
		return 0, fmt.Errorf("%w: criar: %w", errFicheiro, err)
	}
	defer func() {
		f.Close()
		if err != nil {
			os.Remove(f.Name())
		}
	}()
	buf := bufio.NewWriter(f)
	if linhas, err = e.escrever(ctx, buf, p); err != nil {
		return 0, err
	}
	if err = buf.Flush(); err != nil {
		return 0, fmt.Errorf("%w: escrever: %w", errFicheiro, err)
	}
	if err = f.Close(); err != nil {
		return 0, fmt.Errorf("%w: fechar: %w", errFicheiro, err)
	}
	if err = os.Rename(f.Name(), filepath.Join(e.dir, nome)); err != nil {
		return 0, fmt.Errorf("%w: dar nome: %w", errFicheiro, err)
	}
	return linhas, nil
}

// escrever junta a consulta, as colunas e o formato de cada tipo.
func (e *Exportador) escrever(ctx context.Context, w io.Writer, p pedidoExportacao) (int, error) {
	switch p.Tipo {
	case acessobd.ExportacaoMovimentos:
		return exportar(ctx, e, w, p, "exportacao.consultar_movimentos",
			[]string{"evento_id", "fonte_id", "espaco_id", "viatura_pseudonimo", "tipo_evento", "estado", "ts_evento"},
			e.protegerMovimento, func(l acessobd.LinhaMovimento) []string {
				return []string{celula(l.EventoID), celula(l.FonteID), celula(l.EspacoID), opcional(l.ViaturaPseudonimo),
					l.TipoEvento, opcional(l.Estado), instanteISO(l.TsEvento)}
			})
	case acessobd.ExportacaoIndicadores:
		return exportar(ctx, e, w, p, "exportacao.consultar_indicadores",
			[]string{"nome", "ambito", "valor", "unidade", "periodo_inicio", "periodo_fim"},
			nil, func(l acessobd.LinhaIndicador) []string {
				return []string{celula(l.Nome), celula(l.Ambito), strconv.FormatFloat(l.Valor, 'f', -1, 64), celula(l.Unidade),
					instanteISO(l.PeriodoInicio), instanteISO(l.PeriodoFim)}
			})
	default:
		return exportar(ctx, e, w, p, "exportacao.consultar_anomalias",
			[]string{"evento_id", "fonte_id", "espaco_id", "origem", "motivo", "detetado_em"},
			nil, func(l acessobd.LinhaAnomalia) []string {
				return []string{opcional(l.EventoID), opcional(l.FonteID), opcional(l.EspacoID), opcional(l.Origem),
					celula(l.Motivo), instanteISO(l.DetetadoEm)}
			})
	}
}

// protegerMovimento é a última guarda do RNF05: um valor que não tenha a forma de um pseudónimo (dados gravados
// antes da T34, por exemplo) não sai.
func (e *Exportador) protegerMovimento(l *acessobd.LinhaMovimento) {
	if l.ViaturaPseudonimo != nil && !privacidade.EPseudonimo(*l.ViaturaPseudonimo) {
		l.ViaturaPseudonimo = nil
		e.suspeitos.Inc()
	}
}

// exportar lê todas as páginas da operação e escreve-as em CSV (com cabeçalho) ou como lista JSON.
func exportar[L any](ctx context.Context, e *Exportador, w io.Writer, p pedidoExportacao, operacao string, colunas []string,
	proteger func(*L), emCSV func(L) []string) (int, error) {

	var tabela *csv.Writer
	if p.Formato == acessobd.FormatoCSV {
		tabela = csv.NewWriter(w)
		if err := tabela.Write(colunas); err != nil {
			return 0, err
		}
	} else if _, err := io.WriteString(w, "["); err != nil {
		return 0, err
	}
	pedido := acessobd.ConsultarExportacaoParams{Desde: p.Desde, Ate: p.Ate, Limite: acessobd.MaxLinhasPagina}
	total := 0
	for {
		var pag acessobd.PaginaExportacao[L]
		// Prazo por página: com o C9 em baixo, não se prendem os outros comandos do C6 até ao fim do prazo total.
		ctxPagina, cancelar := context.WithTimeout(ctx, prazoPagina)
		err := e.bd.Executar(ctxPagina, operacao, chaveBDExportacao, pedido, &pag)
		cancelar()
		if err != nil {
			// O prazo da exportação tem mensagem própria; o do pedido ao C9 segue o caminho normal.
			if ctx.Err() != nil {
				return 0, ctx.Err()
			}
			return 0, err
		}
		if total+len(pag.Linhas) > e.maxLinhas {
			return 0, errDemasiadasLinhas
		}
		for _, l := range pag.Linhas {
			if proteger != nil {
				proteger(&l)
			}
			if tabela != nil {
				if err := tabela.Write(emCSV(l)); err != nil {
					return 0, err
				}
			} else {
				b, err := json.Marshal(l)
				if err != nil {
					return 0, err
				}
				separador := ",\n"
				if total == 0 {
					separador = "\n"
				}
				if _, err := io.WriteString(w, separador+string(b)); err != nil {
					return 0, err
				}
			}
			total++
		}
		if pag.Proximo == nil {
			break
		}
		pedido.Depois = pag.Proximo
	}
	if tabela != nil {
		tabela.Flush()
		return total, tabela.Error()
	}
	_, err := io.WriteString(w, "\n]\n")
	return total, err
}

// celula protege quem abre o CSV numa folha de cálculo: um texto que comece por =, +, -, @ ou tabulação seria lido
// como fórmula, e os identificadores das anomalias podem vir de qualquer lado.
func celula(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func opcional(s *string) string {
	if s == nil {
		return ""
	}
	return celula(*s)
}

func instanteISO(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }
