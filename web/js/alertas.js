// Alertas (#alertas): lista por severidade e hora, com "Reconhecer". Severidade em cor E ícone/texto.
import { itens, alertaPorResolver } from "./estado.js";
import { enviar } from "./api.js";
import { el, substituir, hora, nome, mostrar, ocupado } from "./util.js";

const PESO = { CRITICO: 0, AVISO: 1, INFO: 2 };
export const ICONE_SEVERIDADE = { CRITICO: "⛔", AVISO: "⚠", INFO: "ℹ" };

export function iniciar() {
  document.getElementById("alertas-resolvidos").addEventListener("change", () => desenhar(null));
  document.getElementById("alertas-lista").addEventListener("click", async (ev) => {
    const b = ev.target.closest("button[data-reconhecer]");
    if (!b) return;
    const erro = document.getElementById("alertas-erro");
    mostrar(erro, "");
    await ocupado(b, async () => {
      try {
        await enviar(`/api/alertas/${encodeURIComponent(b.dataset.reconhecer)}/reconhecer`);
      } catch (e) {
        mostrar(erro, `Não foi possível reconhecer: ${e.message}`);
      }
    });
  });
}

export function ordenar(lista) {
  return lista.sort((a, b) => (PESO[a.severidade] ?? 9) - (PESO[b.severidade] ?? 9)
    || String(b.emitido_em).localeCompare(String(a.emitido_em)));
}

export function desenhar(tipos) {
  if (tipos && !tipos.has("ALERTA")) return;
  const comResolvidos = document.getElementById("alertas-resolvidos").checked;
  const lista = ordenar(itens("ALERTA").filter((a) => comResolvidos || alertaPorResolver(a)));
  const contentor = document.getElementById("alertas-lista");
  if (!lista.length) {
    substituir(contentor, el("p", { class: "vazio" }, comResolvidos ? "Sem alertas." : "Sem alertas por resolver."));
    return;
  }
  substituir(contentor, el("ul", { class: "lista-alertas" }, lista.map((a) =>
    el("li", { class: `alerta sev-${a.severidade} est-${a.estado}` },
      el("div", { class: "severidade" },
        el("span", { class: "icone", "aria-hidden": "true" }, ICONE_SEVERIDADE[a.severidade] || "•"),
        el("span", {}, nome(a.severidade))),
      el("div", { class: "corpo" },
        el("strong", {}, a.titulo || a.regra_id),
        a.descricao ? el("p", {}, a.descricao) : null,
        el("p", { class: "meta" }, `${hora(a.emitido_em)} · ${a.referencia || "—"} · ${nome(a.estado)}`)),
      a.estado === "ATIVO"
        ? el("button", { type: "button", class: "so-gestor", "data-reconhecer": a.alerta_id, "aria-label": `Reconhecer: ${a.titulo || a.alerta_id}` }, "Reconhecer")
        : null))));
}
