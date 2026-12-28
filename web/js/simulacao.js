// Simulação (#simulacao), preparada para a T35: criar cenário, listar cenários e comparar resultados.
// Os resultados chegam pela projeção SIMULACAO (tópico simulacao-resultados) através do SSE.
import { itens, elementos } from "./estado.js";
import { obter, enviar } from "./api.js";
import { el, substituir, tabela, hora, numero, nome, mostrar, ocupado } from "./util.js";

const NOMES_METRICAS = {
  servidos: "Servidos", nao_servidos: "Não servidos", pct_no_preferido: "% no cais preferido",
  espera_media_min: "Espera média (min)", espera_max_min: "Espera máxima (min)",
  ocupacao_max_pct: "Ocupação máxima (%)", ocupacao_media_pct: "Ocupação média (%)", conflitos: "Conflitos",
};

let cenarios = [];

export function iniciar() {
  document.getElementById("simulacao-form").addEventListener("submit", criar);
  document.getElementById("simulacao-lista").addEventListener("click", async (ev) => {
    const b = ev.target.closest("button[data-executar]");
    if (!b) return;
    await ocupado(b, async () => {
      try {
        await enviar(`/api/simulacoes/${encodeURIComponent(b.dataset.executar)}/executar`);
        mostrar(document.getElementById("simulacao-lista-erro"), `Cenário ${b.dataset.executar} em execução; o resultado aparece na comparação.`);
      } catch (e) {
        mostrar(document.getElementById("simulacao-lista-erro"), `Não foi possível executar: ${e.message}`);
      }
    });
  });
}

export function desenhar(tipos) {
  if (!tipos || tipos.has("CONFIGURACAO")) desenharCais();
  if (!tipos || tipos.has("SIMULACAO")) desenharComparacao();
  if (!tipos) listar();
}

function desenharCais() {
  const contentor = document.getElementById("simulacao-cais");
  const escolhidos = new Set([...contentor.querySelectorAll("input:checked")].map((i) => i.value));
  const cais = elementos("ESPACO").filter((e) => e.tipo === "CAIS").map((e) => e.espaco_id)
    .sort((a, b) => a.localeCompare(b, "pt", { numeric: true }));
  substituir(contentor, cais.length ? cais.map((id) => el("label", { class: "em-linha" },
    el("input", { type: "checkbox", name: "espacos_fechados", value: id, checked: escolhidos.has(id) }), ` ${id}`))
    : el("p", { class: "vazio" }, "Sem cais configurados."));
}

async function listar() {
  const aviso = document.getElementById("simulacao-lista-erro");
  try {
    const r = await obter("/api/simulacoes");
    cenarios = Array.isArray(r) ? r : (r?.cenarios || []);
    mostrar(aviso, "");
  } catch (e) {
    cenarios = [];
    mostrar(aviso, `Lista de cenários indisponível: ${e.message}. A simulação chega com a T35 (C7).`);
  }
  substituir(document.getElementById("simulacao-lista"), tabela([
    { titulo: "Cenário", valor: (c) => c.nome || c.cenario_id },
    { titulo: "Identificador", valor: (c) => c.cenario_id || "—" },
    { titulo: "Semente", valor: (c) => String(c.semente ?? "—") },
    { titulo: "Estado", valor: (c) => nome(c.estado) },
    { titulo: "", classe: "so-gestor", valor: (c) => (c.cenario_id ? el("button", { type: "button", "data-executar": c.cenario_id }, "Executar") : "") },
  ], cenarios, { vazio: "Sem cenários." }));
}

async function criar(ev) {
  ev.preventDefault();
  const f = ev.currentTarget;
  const erro = document.getElementById("simulacao-erro");
  const ok = document.getElementById("simulacao-ok");
  mostrar(erro, "");
  mostrar(ok, "");
  if (!f.reportValidity()) return;
  const corpo = {
    nome: f.elements.nome.value.trim(),
    semente: Number(f.elements.semente.value),
    parametros: {
      multiplicador_chegadas: Number(f.elements.multiplicador_chegadas.value),
      espacos_fechados: [...f.querySelectorAll("input[name=espacos_fechados]:checked")].map((i) => i.value),
    },
  };
  await ocupado(f.querySelector("button[type=submit]"), async () => {
    try {
      await enviar("/api/simulacoes", corpo);
      mostrar(ok, `Cenário "${corpo.nome}" criado.`);
      listar();
    } catch (e) {
      mostrar(erro, `Não foi possível criar o cenário: ${e.message}`);
    }
  });
}

function desenharComparacao() {
  const resultados = itens("SIMULACAO").sort((a, b) => String(a.concluido_em).localeCompare(String(b.concluido_em)));
  const contentor = document.getElementById("simulacao-comparacao");
  if (!resultados.length) {
    substituir(contentor, el("p", { class: "vazio" }, "Ainda sem resultados de simulação."));
    return;
  }
  const nomeDe = (r) => cenarios.find((c) => c.cenario_id === r.cenario_id)?.nome || r.cenario_id;
  const metricas = [...new Set(resultados.flatMap((r) => Object.keys(r.metricas || {})))]
    .sort((a, b) => (NOMES_METRICAS[a] || a).localeCompare(NOMES_METRICAS[b] || b));
  substituir(contentor, tabela([
    { titulo: "Métrica", valor: (m) => NOMES_METRICAS[m] || m },
    ...resultados.map((r) => ({
      titulo: `${nomeDe(r)} (semente ${r.semente}, ${hora(r.concluido_em)})`,
      valor: (m) => {
        const v = r.metricas?.[m];
        const d = r.comparacao?.[m];
        return typeof d === "number" ? `${numero(v)} (${d > 0 ? "▲ +" : d < 0 ? "▼ " : ""}${numero(d)})` : numero(v);
      },
    })),
  ], metricas, { legenda: "Métricas por cenário (entre parênteses, a diferença face à referência)" }));
}
