// Indicadores (#indicadores): cartões dos indicadores e gráfico SVG da previsão de ocupação com o limiar.
import { itens } from "./estado.js";
import { el, svg, substituir, tabela, hora, nome, numero, percentagem } from "./util.js";

// LIMIAR_SATURACAO: o valor por omissão do C5 (a mensagem de previsão traz só risco_saturacao por ponto).
const LIMIAR_SATURACAO = 0.9;

export { iniciar } from "./exportacao.js";

export function desenhar(tipos) {
  if (!tipos || tipos.has("INDICADOR")) desenharCartoes();
  if (!tipos || tipos.has("PREVISAO")) desenharPrevisao();
}

function desenharCartoes() {
  const lista = itens("INDICADOR").sort((a, b) => a.nome.localeCompare(b.nome) || a.ambito.localeCompare(b.ambito));
  const contentor = document.getElementById("indicadores-cartoes");
  if (!lista.length) {
    substituir(contentor, el("p", { class: "vazio" }, "Ainda sem indicadores calculados (chegam com o C6)."));
    return;
  }
  substituir(contentor, lista.map((i) => {
    const v = i.variacao_pct;
    let variacao = el("span", { class: "variacao igual" }, "sem período anterior");
    if (typeof v === "number") {
      const seta = v > 0 ? "▲" : v < 0 ? "▼" : "▬";
      const texto = v > 0 ? "subiu" : v < 0 ? "desceu" : "igual";
      variacao = el("span", { class: `variacao ${v > 0 ? "sobe" : v < 0 ? "desce" : "igual"}` },
        el("span", { "aria-hidden": "true" }, `${seta} `), `${texto} ${numero(Math.abs(v))} %`);
    }
    return el("article", { class: "cartao indicador" },
      el("h3", {}, nomeIndicador(i.nome)),
      el("p", { class: "ambito" }, nomeAmbito(i.ambito)),
      el("p", { class: "valor" }, el("strong", {}, numero(i.valor)), ` ${i.unidade || ""}`),
      el("p", {}, variacao),
      el("p", { class: "meta" }, `período ${hora(i.periodo_inicio)}–${hora(i.periodo_fim)}`));
  }));
}

// Nomes dos indicadores da T31 (com acentos); um nome desconhecido aparece com os "_" trocados por espaços.
const NOMES_INDICADORES = {
  taxa_ocupacao: "Taxa de ocupação", tempo_medio_permanencia: "Tempo médio de permanência",
  entradas: "Entradas", saidas: "Saídas", atribuicoes: "Atribuições", realocacoes: "Realocações", anomalias: "Anomalias",
};

function nomeIndicador(n) {
  if (NOMES_INDICADORES[n]) return NOMES_INDICADORES[n];
  const s = String(n || "").replace(/_/g, " ");
  return s.charAt(0).toUpperCase() + s.slice(1);
}

// nomeAmbito: "TIPO:CAIS" → "Cais", "ZONA:NORTE" → "Zona NORTE", "TERMINAL" → "Terminal".
function nomeAmbito(a) {
  const [tipo, valor] = String(a || "").split(":");
  if (!valor) return tipo === "TERMINAL" ? "Terminal" : tipo;
  if (tipo === "TIPO") return nome(valor);
  return `${{ ZONA: "Zona", ESPACO: "Espaço", FONTE: "Fonte", PARQUE: "Parque" }[tipo] || tipo} ${valor}`;
}

// Séries distinguidas por cor, traço e forma do marcador (nunca só pela cor).
const ESTILOS = [
  { classe: "serie-a", traco: "", marcador: "circulo" },
  { classe: "serie-b", traco: "6 4", marcador: "quadrado" },
  { classe: "serie-c", traco: "2 3", marcador: "triangulo" },
];

function marcador(tipo, x, y, classe) {
  if (tipo === "quadrado") return svg("rect", { x: x - 5, y: y - 5, width: 10, height: 10, class: classe });
  if (tipo === "triangulo") return svg("path", { d: `M${x},${y - 6}L${x + 6},${y + 5}L${x - 6},${y + 5}Z`, class: classe });
  return svg("circle", { cx: x, cy: y, r: 5, class: classe });
}

function desenharPrevisao() {
  const previsoes = itens("PREVISAO").filter((p) => Array.isArray(p.pontos) && p.pontos.length)
    .sort((a, b) => a.tipo_espaco.localeCompare(b.tipo_espaco));
  const contentor = document.getElementById("indicadores-previsao");
  if (!previsoes.length) {
    substituir(contentor, el("p", { class: "vazio" }, "Ainda sem previsões (chegam com o C5)."));
    return;
  }
  const L = 680, A = 280, m = { e: 56, d: 150, t: 24, b: 44 };
  const lx = L - m.d + 36; // início da legenda, afastada do último ponto
  const horizontes = previsoes.flatMap((p) => p.pontos.map((q) => q.horizonte_min));
  const maxX = Math.max(60, ...horizontes);
  const maxY = Math.max(1, ...previsoes.flatMap((p) => p.pontos.map((q) => q.taxa))) * 1.05;
  const x = (h) => m.e + (h / maxX) * (L - m.e - m.d);
  const y = (t) => A - m.b - (t / maxY) * (A - m.t - m.b);

  const g = [];
  // Eixos e grelha.
  for (let t = 0; t <= maxY + 1e-9; t += 0.25) {
    g.push(svg("line", { x1: m.e, x2: L - m.d, y1: y(t), y2: y(t), class: "grelha" }));
    g.push(svg("text", { x: m.e - 8, y: y(t) + 4, class: "eixo", "text-anchor": "end" }, `${Math.round(t * 100)} %`));
  }
  for (const h of [...new Set([0, ...horizontes])].sort((a, b) => a - b)) {
    g.push(svg("text", { x: x(h), y: A - m.b + 18, class: "eixo", "text-anchor": "middle" }, `+${h} min`));
  }
  g.push(svg("text", { x: (m.e + L - m.d) / 2, y: A - 6, class: "eixo", "text-anchor": "middle" }, "horizonte"));
  // Limiar de saturação.
  g.push(svg("line", { x1: m.e, x2: L - m.d, y1: y(LIMIAR_SATURACAO), y2: y(LIMIAR_SATURACAO), class: "limiar" }));
  g.push(svg("text", { x: m.e + 6, y: y(LIMIAR_SATURACAO) - 6, class: "rotulo-limiar" }, `limiar de saturação ${Math.round(LIMIAR_SATURACAO * 100)} %`));

  previsoes.forEach((p, i) => {
    const e = ESTILOS[i % ESTILOS.length];
    const pontos = [...p.pontos].sort((a, b) => a.horizonte_min - b.horizonte_min);
    g.push(svg("polyline", {
      points: pontos.map((q) => `${x(q.horizonte_min)},${y(q.taxa)}`).join(" "),
      class: `linha ${e.classe}`, "stroke-dasharray": e.traco || null,
    }));
    for (const q of pontos) {
      const mk = marcador(e.marcador, x(q.horizonte_min), y(q.taxa), `marcador ${e.classe}${q.risco_saturacao ? " risco" : ""}`);
      mk.append(svg("title", {}, `${p.tipo_espaco} +${q.horizonte_min} min: ${percentagem(q.taxa)} (${q.ocupacao_prevista}/${q.capacidade})${q.risco_saturacao ? " — risco de saturação" : ""}`));
      g.push(mk);
      if (q.risco_saturacao) g.push(svg("text", { x: x(q.horizonte_min), y: y(q.taxa) - 10, class: "rotulo-risco", "text-anchor": "middle" }, "!"));
    }
    // Legenda à direita, com a mesma forma e traço.
    const ly = m.t + 20 + i * 22;
    g.push(svg("line", { x1: lx, x2: lx + 28, y1: ly, y2: ly, class: `linha ${e.classe}`, "stroke-dasharray": e.traco || null }));
    g.push(marcador(e.marcador, lx + 14, ly, `marcador ${e.classe}`));
    g.push(svg("text", { x: lx + 34, y: ly + 4, class: "legenda-serie" }, nome(p.tipo_espaco)));
  });

  const desc = previsoes.map((p) => `${p.tipo_espaco}: ${p.pontos.map((q) => `+${q.horizonte_min} min ${percentagem(q.taxa)}`).join(", ")}`).join("; ");
  substituir(contentor,
    svg("svg", { viewBox: `0 0 ${L} ${A}`, class: "grafico", role: "img", "aria-label": `Previsão de ocupação. ${desc}. Limiar ${Math.round(LIMIAR_SATURACAO * 100)} %.` }, g),
    el("p", { class: "meta" }, `calculada às ${previsoes.map((p) => `${hora(p.calculada_em)} (${p.tipo_espaco})`).join(", ")}`),
    tabela([
      { titulo: "Tipo", valor: (r) => r.tipo },
      { titulo: "Horizonte", valor: (r) => `+${r.horizonte_min} min` },
      { titulo: "Ocupação prevista", valor: (r) => `${r.ocupacao_prevista}/${r.capacidade}` },
      { titulo: "Taxa", valor: (r) => percentagem(r.taxa) },
      { titulo: "Risco de saturação", valor: (r) => (r.risco_saturacao ? el("span", { class: "etiqueta risco" }, "⚠ Sim") : "Não") },
    ], previsoes.flatMap((p) => p.pontos.map((q) => ({ tipo: p.tipo_espaco, ...q }))), { legenda: "Valores da previsão" }));
}
