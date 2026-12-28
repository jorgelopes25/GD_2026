// Anomalias (#anomalias): tabela filtrável por fonte, motivo e período (GET /api/anomalias).
import { elementos } from "./estado.js";
import { obter } from "./api.js";
import { el, substituir, tabela, hora, mostrar, ocupado } from "./util.js";

const MOTIVOS = [
  "JSON_INVALIDO", "CAMPO_EM_FALTA", "VALOR_INVALIDO", "TIMESTAMP_FUTURO", "TIMESTAMP_ANTIGO",
  "SENSOR_DESCONHECIDO", "FONTE_INATIVA", "ESPACO_INCOERENTE", "TIPO_INCOMPATIVEL", "DUPLICADO",
  "FORA_DE_SEQUENCIA", "FONTE_INDISPONIVEL", "CAPACIDADE_EXCEDIDA", "TRANSICAO_INVALIDA",
];

let jaPesquisou = false;

export function iniciar() {
  const form = document.getElementById("anomalias-filtros");
  form.elements.motivo.append(...MOTIVOS.map((m) => el("option", { value: m }, m.replace(/_/g, " ").toLowerCase())));
  form.addEventListener("submit", (ev) => {
    ev.preventDefault();
    pesquisar();
  });
}

export function desenhar(tipos) {
  if (!tipos || tipos.has("CONFIGURACAO")) {
    substituir(document.getElementById("lista-fontes"), elementos("FONTE").map((f) => el("option", { value: f.fonte_id })));
  }
  // Ao abrir a aba pela primeira vez, mostra as mais recentes sem filtros.
  if (!tipos && !jaPesquisou) pesquisar();
}

// instante converte o valor de um datetime-local (hora local) para RFC 3339 em UTC.
function instante(v) {
  if (!v) return null;
  const d = new Date(v);
  return Number.isNaN(d.getTime()) ? null : d.toISOString().replace(/\.\d{3}Z$/, "Z");
}

async function pesquisar() {
  jaPesquisou = true;
  const form = document.getElementById("anomalias-filtros");
  const erro = document.getElementById("anomalias-erro");
  mostrar(erro, "");
  const q = new URLSearchParams();
  const fonte = form.elements.fonte.value.trim();
  if (fonte) q.set("fonte", fonte);
  if (form.elements.motivo.value) q.set("motivo", form.elements.motivo.value);
  const desde = instante(form.elements.desde.value);
  const ate = instante(form.elements.ate.value);
  if (desde) q.set("desde", desde);
  if (ate) q.set("ate", ate);
  if (form.elements.limite.value) q.set("limite", form.elements.limite.value);
  const contentor = document.getElementById("anomalias-tabela");
  await ocupado(form.querySelector("button[type=submit]"), async () => {
    try {
      const lista = await obter(`/api/anomalias?${q}`);
      substituir(contentor,
        el("p", { class: "meta" }, `${lista.length} anomalias (mais recentes primeiro)`),
        tabela([
          { titulo: "Detetada", valor: (a) => hora(a.detetado_em) },
          { titulo: "Motivo", valor: (a) => a.motivo },
          { titulo: "Fonte", valor: (a) => a.fonte_id || "—" },
          { titulo: "Espaço", valor: (a) => a.espaco_id || "—" },
          { titulo: "Origem", valor: (a) => a.origem || "—" },
          { titulo: "Evento", valor: (a) => a.evento_id || "—" },
          { titulo: "Conteúdo original", classe: "codigo", valor: (a) => resumo(a.payload_original) },
        ], lista, { vazio: "Sem anomalias com estes filtros." }));
    } catch (e) {
      substituir(contentor);
      mostrar(erro, `Não foi possível obter as anomalias: ${e.message}`);
    }
  });
}

function resumo(p) {
  if (p === null || p === undefined) return "—";
  const s = typeof p === "string" ? p : JSON.stringify(p);
  return s.length > 120 ? `${s.slice(0, 117)}…` : s;
}
