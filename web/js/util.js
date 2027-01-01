// Utilitários de DOM e de formatação. Todo o texto vindo do servidor entra como nó de texto (nunca como HTML).

// el cria um elemento: el("td", {class: "x", "data-id": "A1"}, "texto", outroElemento).
// Atributos a null/undefined/false são ignorados; true põe o atributo vazio. "on<evento>" liga um handler.
export function el(tag, atributos = {}, ...filhos) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(atributos || {})) {
    if (v === null || v === undefined || v === false) continue;
    if (k.startsWith("on") && typeof v === "function") {
      e.addEventListener(k.slice(2), v);
    } else {
      e.setAttribute(k, v === true ? "" : String(v));
    }
  }
  juntar(e, filhos);
  return e;
}

const NS_SVG = "http://www.w3.org/2000/svg";

// svg cria um elemento SVG com os atributos dados.
export function svg(tag, atributos = {}, ...filhos) {
  const e = document.createElementNS(NS_SVG, tag);
  for (const [k, v] of Object.entries(atributos || {})) {
    if (v === null || v === undefined || v === false) continue;
    e.setAttribute(k, String(v));
  }
  juntar(e, filhos);
  return e;
}

function juntar(e, filhos) {
  for (const f of filhos.flat()) {
    if (f === null || f === undefined || f === false) continue;
    e.append(f instanceof Node ? f : document.createTextNode(String(f)));
  }
}

// substituir troca o conteúdo de um contentor.
export function substituir(contentor, ...filhos) {
  contentor.replaceChildren();
  juntar(contentor, filhos);
}

// tabela monta uma tabela: colunas = [{titulo, valor: (linha) => texto|Node, classe?}].
export function tabela(colunas, linhas, { vazio = "Sem dados.", legenda = null } = {}) {
  if (!linhas.length) return el("p", { class: "vazio" }, vazio);
  return el("div", { class: "rolar" },
    el("table", {},
      legenda ? el("caption", {}, legenda) : null,
      el("thead", {}, el("tr", {}, colunas.map((c) => el("th", { scope: "col" }, c.titulo)))),
      el("tbody", {}, linhas.map((l) => el("tr", {}, colunas.map((c) => el("td", { class: c.classe }, c.valor(l))))))));
}

const formatoHora = new Intl.DateTimeFormat("pt-PT", { hour: "2-digit", minute: "2-digit", second: "2-digit", hour12: false });
const formatoHoraCurta = new Intl.DateTimeFormat("pt-PT", { hour: "2-digit", minute: "2-digit", hour12: false });
const formatoData = new Intl.DateTimeFormat("pt-PT", { day: "2-digit", month: "2-digit" });

function data(v) {
  if (!v) return null;
  const d = v instanceof Date ? v : new Date(v);
  return Number.isNaN(d.getTime()) ? null : d;
}

// hora: HH:MM:SS na hora local do browser; se não for de hoje, junta dd/mm.
export function hora(v) {
  const d = data(v);
  if (!d) return "—";
  const hoje = new Date();
  const h = formatoHora.format(d);
  return d.toDateString() === hoje.toDateString() ? h : `${formatoData.format(d)} ${h}`;
}

// horaCurta: HH:MM (ecrã do condutor).
export function horaCurta(v) {
  const d = data(v);
  return d ? formatoHoraCurta.format(d) : "—";
}

// segundosDesde: segundos inteiros desde o instante (ou null).
export function segundosDesde(v) {
  const d = data(v);
  return d ? Math.max(0, Math.round((Date.now() - d.getTime()) / 1000)) : null;
}

// duracao: "45 s", "3 min", "2 h".
export function duracao(s) {
  if (s === null || s === undefined) return "?";
  if (s < 120) return `${s} s`;
  if (s < 7200) return `${Math.round(s / 60)} min`;
  return `${Math.round(s / 3600)} h`;
}

const formatoNumero = new Intl.NumberFormat("pt-PT", { maximumFractionDigits: 2 });
export function numero(v) {
  return typeof v === "number" && Number.isFinite(v) ? formatoNumero.format(v) : "—";
}

export function percentagem(v) {
  return typeof v === "number" && Number.isFinite(v) ? `${formatoNumero.format(Math.round(v * 1000) / 10)} %` : "—";
}

// mostrar escreve (ou limpa) uma mensagem num elemento de erro/estado.
export function mostrar(elemento, texto) {
  if (!elemento) return;
  elemento.textContent = texto || "";
}

// ocupado desliga o botão enquanto a promessa corre.
export async function ocupado(botao, fn) {
  botao.disabled = true;
  try {
    return await fn();
  } finally {
    botao.disabled = false;
  }
}

// Nomes legíveis dos valores dos enums (com acentos, para a interface).
export const NOMES = {
  LIVRE: "Livre", OCUPADO: "Ocupado", DESCONHECIDO: "Desconhecido",
  SINCRONIZADO: "Sincronizado", DESATUALIZADO: "Desatualizado", INDISPONIVEL: "Indisponível",
  ATIVO: "Ativo", MANUTENCAO: "Manutenção", FECHADO: "Fechado",
  PROPOSTA: "Proposta", ATIVA: "Ativa", EM_CURSO: "Em curso", TERMINADA: "Terminada", REALOCADA: "Realocada", CANCELADA: "Cancelada",
  INFO: "Informação", AVISO: "Aviso", CRITICO: "Crítico",
  RECONHECIDO: "Reconhecido", RESOLVIDO: "Resolvido",
  CAIS: "Cais", LUGAR: "Lugar", ACESSO: "Acesso",
  CRIADO: "Criado", EM_EXECUCAO: "Em execução", CONCLUIDO: "Concluído", FALHADO: "Falhou",
  SENSOR_VAGA: "Sensor de vaga", CANCELA: "Cancela", GPS: "GPS",
};

export function nome(v) {
  return NOMES[v] || v || "—";
}
