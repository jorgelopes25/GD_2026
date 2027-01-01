// Mapa (#mapa): um mosaico por espaço, agrupado por zona, com o estado em cor E em forma/ícone/texto (RNF07).
import { itens, configuracao, elementos, item, alertasDoEspaco, atribuicoesDoEspaco } from "./estado.js";
import { el, substituir, tabela, hora, horaCurta, nome, percentagem, segundosDesde, duracao } from "./util.js";

const ORDEM_ZONAS = ["NORTE", "SUL", "PARQUE", "ACESSOS"];
const NOMES_ZONAS = { NORTE: "Zona Norte", SUL: "Zona Sul", PARQUE: "Parque", ACESSOS: "Acessos" };

export function iniciar() {
  desenharLegenda();
  document.getElementById("mapa-zonas").addEventListener("click", (ev) => {
    const m = ev.target.closest(".mosaico");
    if (m) abrirDetalhe(m.dataset.espaco);
  });
}

// aspeto calcula o que um mosaico mostra a partir da configuração, do estado, das atribuições e dos alertas.
export function aspeto(id) {
  const cfg = configuracao("ESPACO", id);
  const est = item("ESPACO", id);
  const atribs = atribuicoesDoEspaco(id);
  const ativa = atribs.find((a) => a.estado === "ATIVA");
  const emCurso = atribs.find((a) => a.estado === "EM_CURSO");
  const conflito = alertasDoEspaco(id).length > 0;
  const estado = est?.estado || "DESCONHECIDO";
  const sync = est?.sync_status || "SINCRONIZADO";
  const operacional = cfg?.estado_operacional || "ATIVO";

  const r = { classes: ["mosaico"], icone: "", texto: "", extra: "", descricao: [] };
  if (cfg?.tipo === "ACESSO" && operacional === "ATIVO" && estado === "DESCONHECIDO") {
    // Os acessos não têm estado de ocupação no C2 (contam entradas e saídas): mostram-se à parte, sem "?".
    r.classes.push("acesso");
    r.icone = "⇅";
    r.texto = "Acesso";
    r.descricao.push("acesso de entrada e saída, sem estado de ocupação");
    if (conflito) {
      r.classes.push("conflito");
      r.descricao.push("com alerta ativo");
    }
    return r;
  }
  if (operacional === "FECHADO" || operacional === "MANUTENCAO") {
    // Texto sozinho na linha do estado ("Manutenção" não cabe com o ícone nos mosaicos do parque); o ícone vai abaixo.
    r.classes.push("fechado");
    r.texto = nome(operacional);
    r.extra = operacional === "FECHADO" ? "⛔" : "🔧";
  } else if (estado === "OCUPADO") {
    r.classes.push("ocupado");
    r.icone = "■";
    r.texto = "Ocupado";
    if (emCurso) r.extra = emCurso.servico_id;
  } else if (estado === "LIVRE" && ativa) {
    r.classes.push("atribuido");
    r.icone = "◆";
    r.texto = ativa.servico_id;
    r.extra = `às ${horaCurta(ativa.inicio_previsto)}`;
  } else if (estado === "LIVRE") {
    r.classes.push("livre");
    r.icone = "○";
    r.texto = "Livre";
  } else {
    r.classes.push("desconhecido");
    r.icone = "?";
    r.texto = "Desconhecido";
  }
  r.descricao.push(operacional === "ATIVO" ? nome(estado) : nome(operacional));
  if (ativa && estado === "LIVRE") r.descricao.push(`atribuído a ${ativa.servico_id}`);
  if (emCurso) r.descricao.push(`serviço ${emCurso.servico_id} em curso`);

  if (sync === "DESATUALIZADO" || sync === "INDISPONIVEL") {
    r.classes.push("sem-dados");
    const s = segundosDesde(est?.ultimo_evento_em || est?.alterado_em);
    r.semDados = `sem dados há ${duracao(s)}`;
    r.descricao.push(`${nome(sync).toLowerCase()}, ${r.semDados}`);
  }
  if (conflito) {
    r.classes.push("conflito");
    r.descricao.push("com alerta ativo");
  }
  return r;
}

function mosaico(e) {
  const a = aspeto(e.espaco_id);
  return el("li", {},
    el("button", {
      type: "button", class: a.classes.join(" "), "data-espaco": e.espaco_id,
      "aria-label": `${e.espaco_id}: ${a.descricao.join(", ")}`,
    },
    el("span", { class: "id" }, e.espaco_id),
    a.classes.includes("conflito") ? el("span", { class: "marca-conflito", "aria-hidden": "true" }, "⚠") : null,
    el("span", { class: "estado" }, a.icone ? el("span", { class: "icone", "aria-hidden": "true" }, a.icone) : null, el("span", {}, a.texto)),
    a.extra ? el("span", { class: "extra" }, a.extra) : null,
    a.semDados ? el("span", { class: "sem-dados-texto" }, el("span", { "aria-hidden": "true" }, "🕒 "), a.semDados) : null));
}

// espacosConhecidos junta os espaços da configuração com os que só aparecem no estado.
function espacosConhecidos() {
  const porId = new Map(elementos("ESPACO").map((e) => [e.espaco_id, e]));
  for (const s of itens("ESPACO")) {
    if (!porId.has(s.espaco_id)) porId.set(s.espaco_id, { espaco_id: s.espaco_id, zona: "", tipo: "" });
  }
  return [...porId.values()].sort((a, b) => a.espaco_id.localeCompare(b.espaco_id, "pt", { numeric: true }));
}

function zonaDe(e) {
  if (e.tipo === "ACESSO") return "ACESSOS";
  return e.zona || "SEM_ZONA";
}

function desenharResumo(espacos) {
  const partes = [];
  for (const p of itens("PARQUE")) {
    const taxa = p.capacidade > 0 ? p.ocupados / p.capacidade : null;
    partes.push(el("div", { class: "resumo-item" },
      el("span", { class: "rotulo" }, `Parque ${p.parque_id}`),
      el("strong", {}, `${p.ocupados}/${p.capacidade}`),
      el("span", {}, ` ocupados (${percentagem(taxa)})`),
      el("meter", { min: 0, max: p.capacidade, value: p.ocupados, high: p.capacidade * 0.85, optimum: 0, "aria-label": `ocupação do parque ${p.parque_id}` })));
  }
  const cais = espacos.filter((e) => e.tipo === "CAIS" && (e.estado_operacional || "ATIVO") === "ATIVO");
  const ocupados = cais.filter((e) => item("ESPACO", e.espaco_id)?.estado === "OCUPADO").length;
  partes.push(el("div", { class: "resumo-item" },
    el("span", { class: "rotulo" }, "Cais ocupados"),
    el("strong", {}, `${ocupados}/${cais.length}`),
    el("span", {}, ` (${percentagem(cais.length ? ocupados / cais.length : null)})`)));
  substituir(document.getElementById("mapa-resumo"), partes);
}

export function desenhar() {
  const espacos = espacosConhecidos();
  desenharResumo(espacos);
  const grupos = new Map();
  for (const e of espacos) {
    const z = zonaDe(e);
    if (!grupos.has(z)) grupos.set(z, []);
    grupos.get(z).push(e);
  }
  const ordem = [...grupos.keys()].sort((a, b) => {
    const ia = ORDEM_ZONAS.indexOf(a), ib = ORDEM_ZONAS.indexOf(b);
    return (ia < 0 ? 99 : ia) - (ib < 0 ? 99 : ib) || a.localeCompare(b);
  });
  const contentor = document.getElementById("mapa-zonas");
  if (!espacos.length) {
    substituir(contentor, el("p", { class: "vazio" }, "Ainda sem espaços: o C0 está a carregar as projeções ou a topologia não foi publicada."));
    return;
  }
  substituir(contentor, ordem.map((z) => el("section", { class: `zona zona-${z.toLowerCase()}`, "aria-label": NOMES_ZONAS[z] || z },
    el("h2", {}, NOMES_ZONAS[z] || (z === "SEM_ZONA" ? "Sem zona" : z), el("span", { class: "contagem" }, ` (${grupos.get(z).length})`)),
    el("ul", { class: "grelha" }, grupos.get(z).map(mosaico)))));
  const dialogo = document.getElementById("detalhe");
  if (dialogo.open && dialogo.dataset.espaco) preencherDetalhe(dialogo.dataset.espaco);
}

function desenharLegenda() {
  const exemplos = [
    ["livre", "○", "Livre"], ["ocupado", "■", "Ocupado"], ["atribuido", "◆", "Atribuído (serviço)"],
    ["desconhecido", "?", "Desconhecido"], ["acesso", "⇅", "Acesso (sem estado)"], ["fechado", "⛔", "Fechado / manutenção"],
    ["livre sem-dados", "🕒", "Sem dados recentes"], ["livre conflito", "⚠", "Com alerta"],
  ];
  substituir(document.getElementById("mapa-legenda"), el("ul", {}, exemplos.map(([c, i, t]) =>
    el("li", {}, el("span", { class: `mosaico mini ${c}`, "aria-hidden": "true" }, i), " ", t))));
}

function abrirDetalhe(id) {
  const d = document.getElementById("detalhe");
  d.dataset.espaco = id;
  preencherDetalhe(id);
  if (!d.open) d.showModal();
}

function preencherDetalhe(id) {
  const cfg = configuracao("ESPACO", id) || {};
  const est = item("ESPACO", id) || {};
  const fontes = elementos("FONTE").filter((f) => f.espaco_id === id);
  document.getElementById("detalhe-titulo").textContent = `${id}${cfg.designacao ? ` — ${cfg.designacao}` : ""}`;
  const linha = (rotulo, valor) => [el("dt", {}, rotulo), el("dd", {}, valor)];
  const alertas = alertasDoEspaco(id);
  substituir(document.getElementById("detalhe-corpo"),
    el("dl", { class: "detalhes" },
      linha("Estado", nome(est.estado || "DESCONHECIDO")),
      linha("Sincronização", `${nome(est.sync_status || "—")}${est.sync_status && est.sync_status !== "SINCRONIZADO" ? ` (sem dados há ${duracao(segundosDesde(est.ultimo_evento_em || est.alterado_em))})` : ""}`),
      linha("Último evento", est.ultimo_evento_id ? `${est.ultimo_evento_id} às ${hora(est.ultimo_evento_em)}` : "—"),
      linha("Estado alterado", hora(est.alterado_em)),
      linha("Tipo / zona", `${nome(cfg.tipo)} / ${cfg.zona || "—"}`),
      linha("Estado operacional", nome(cfg.estado_operacional || "—")),
      linha("Fontes", fontes.length ? fontes.map((f) => `${f.fonte_id}${f.ativa ? "" : " (inativa)"}`).join(", ") : "—")),
    alertas.length ? el("p", { class: "aviso" }, el("span", { "aria-hidden": "true" }, "⚠ "), alertas.map((a) => a.titulo).join("; ")) : null,
    el("h3", {}, "Atribuições"),
    tabela([
      { titulo: "Serviço", valor: (a) => a.servico_id },
      { titulo: "Estado", valor: (a) => nome(a.estado) },
      { titulo: "Início previsto", valor: (a) => hora(a.inicio_previsto) },
      { titulo: "Fim previsto", valor: (a) => hora(a.fim_previsto) },
      { titulo: "Motivo", valor: (a) => a.motivo || "—" },
    ], atribuicoesDoEspaco(id), { vazio: "Sem atribuições." }));
}
