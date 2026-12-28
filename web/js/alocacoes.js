// Alocações (#alocacoes): propostas de realocação (Confirmar / Rejeitar) e atribuições ativas e em curso.
import { itens, item } from "./estado.js";
import { enviar } from "./api.js";
import { el, substituir, tabela, hora, nome, mostrar, ocupado } from "./util.js";

const RELEVANTES = new Set(["ATRIBUICAO", "ESPACO", "CONFIGURACAO"]);

export function iniciar() {
  document.getElementById("alocacoes-propostas").addEventListener("click", async (ev) => {
    const b = ev.target.closest("button[data-acao]");
    if (!b) return;
    const erro = document.getElementById("alocacoes-erro");
    mostrar(erro, "");
    await ocupado(b, async () => {
      try {
        await enviar(`/api/alocacoes/${encodeURIComponent(b.dataset.id)}/${b.dataset.acao}`);
        mostrar(erro, "");
      } catch (e) {
        mostrar(erro, e.estado === 409
          ? `Esta proposta já não pode ser ${b.dataset.acao === "confirmar" ? "confirmada" : "rejeitada"}: ${e.message}`
          : `Não foi possível ${b.dataset.acao}: ${e.message}`);
      }
    });
  });
}

function porInicio(a, b) {
  return String(a.inicio_previsto).localeCompare(String(b.inicio_previsto));
}

export function desenhar(tipos) {
  if (tipos && ![...tipos].some((t) => RELEVANTES.has(t))) return;
  const todas = itens("ATRIBUICAO");
  const propostas = todas.filter((a) => a.estado === "PROPOSTA").sort(porInicio);
  const ativas = todas.filter((a) => a.estado === "ATIVA" || a.estado === "EM_CURSO").sort(porInicio);

  substituir(document.getElementById("alocacoes-propostas"), tabela([
    { titulo: "Serviço", valor: (p) => el("strong", {}, p.servico_id) },
    { titulo: "Chegada prevista", valor: (p) => hora(p.inicio_previsto) },
    { titulo: "Cais original", valor: (p) => item("ATRIBUICAO", p.substitui_id)?.espaco_id || "—" },
    { titulo: "Cais proposto", valor: (p) => el("strong", {}, p.espaco_id) },
    { titulo: "Motivo", valor: (p) => p.motivo || "—" },
    {
      titulo: "Decisão", classe: "acoes so-gestor", valor: (p) => [
        el("button", { type: "button", class: "primario", "data-acao": "confirmar", "data-id": p.atribuicao_id,
          "aria-label": `Confirmar ${p.espaco_id} para ${p.servico_id}` }, "Confirmar"),
        " ",
        el("button", { type: "button", "data-acao": "rejeitar", "data-id": p.atribuicao_id,
          "aria-label": `Rejeitar ${p.espaco_id} para ${p.servico_id}` }, "Rejeitar"),
      ],
    },
  ], propostas, { vazio: "Sem propostas por decidir." }));

  substituir(document.getElementById("alocacoes-ativas"), tabela([
    { titulo: "Serviço", valor: (a) => a.servico_id },
    { titulo: "Espaço", valor: (a) => a.espaco_id },
    { titulo: "Estado", valor: (a) => el("span", { class: `etiqueta atrib-${a.estado}` }, nome(a.estado)) },
    { titulo: "Início previsto", valor: (a) => hora(a.inicio_previsto) },
    { titulo: "Fim previsto", valor: (a) => hora(a.fim_previsto) },
    { titulo: "Ocupado desde", valor: (a) => hora(a.ocupado_desde) },
    { titulo: "Decidido por", valor: (a) => a.decidido_por || "—" },
  ], ativas, { vazio: "Sem atribuições ativas." }));
}
