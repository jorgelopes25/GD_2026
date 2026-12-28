// Armazenamento em memória das projeções do C0 (as mesmas chaves que o servidor usa) e subscrições.
// Carrega a fotografia pelas rotas GET e aplica depois as alterações do SSE.
import { obter } from "./api.js";

// chaves: como cada tipo de projeção identifica um item (igual a cmd/c0-gateway/projecoes.go).
const chaves = {
  ESPACO: (d) => d.espaco_id,
  PARQUE: (d) => d.parque_id,
  CONFIGURACAO: (d) => `${d.tipo}:${d.id}`,
  ATRIBUICAO: (d) => d.atribuicao_id,
  ALERTA: (d) => d.alerta_id,
  PREVISAO: (d) => d.tipo_espaco,
  INDICADOR: (d) => `${d.nome}|${d.ambito}`,
  SIMULACAO: (d) => d.cenario_id,
};

export const TIPOS = Object.keys(chaves);

const dados = Object.fromEntries(TIPOS.map((t) => [t, new Map()]));
const subscritores = new Set();
let carregado = false;
let pendentes = []; // alterações do SSE que chegaram durante uma carga

// subscrever(fn): fn(tipos alterados: Set, detalhe) a cada alteração. Devolve a função que cancela.
export function subscrever(fn) {
  subscritores.add(fn);
  return () => subscritores.delete(fn);
}

function avisar(tipos, detalhe) {
  for (const fn of subscritores) {
    try {
      fn(tipos, detalhe);
    } catch (e) {
      console.error("subscritor falhou", e);
    }
  }
}

// itens devolve a lista dos itens de um tipo.
export function itens(tipo) {
  return [...(dados[tipo]?.values() || [])];
}

export function item(tipo, chave) {
  return dados[tipo]?.get(chave);
}

// configuracao devolve os dados de um elemento de configuração (ex. ("ESPACO","CAIS01")), com a versão.
export function configuracao(tipo, id) {
  const e = dados.CONFIGURACAO.get(`${tipo}:${id}`);
  return e ? { ...(e.dados || {}), versao: e.versao } : null;
}

export function elementos(tipo) {
  return itens("CONFIGURACAO").filter((e) => e.tipo === tipo && !e.removido)
    .map((e) => ({ ...(e.dados || {}), versao: e.versao }));
}

// aplicar trata uma alteração recebida pelo SSE: dados de um item, ou {chave, removido: true}.
export function aplicar(tipo, valor) {
  if (!chaves[tipo] || !valor || typeof valor !== "object") return;
  if (!carregado) {
    pendentes.push([tipo, valor]);
    return;
  }
  const antes = aplicarUm(tipo, valor);
  avisar(new Set([tipo]), { tipo, valor, antes });
}

function aplicarUm(tipo, valor) {
  if (valor.removido === true && typeof valor.chave === "string" && Object.keys(valor).length === 2) {
    const antes = dados[tipo].get(valor.chave);
    dados[tipo].delete(valor.chave);
    return antes;
  }
  const chave = chaves[tipo](valor);
  if (!chave) return undefined;
  const antes = dados[tipo].get(chave);
  dados[tipo].set(chave, valor);
  return antes;
}

// carregar lê a fotografia completa. As alterações do SSE que chegam entretanto ficam guardadas e são
// aplicadas por ordem depois da fotografia (são mais recentes ou iguais ao que ela traz).
export async function carregar() {
  carregado = false;
  pendentes = [];
  const [estado, topologia, alocacoes, alertas, previsoes, indicadores] = await Promise.all([
    obter("/api/estado"), obter("/api/topologia"), obter("/api/alocacoes"),
    obter("/api/alertas"), obter("/api/previsoes"), obter("/api/indicadores"),
  ]);
  const novos = {
    ESPACO: estado.espacos || [], PARQUE: estado.parques || [], CONFIGURACAO: topologia,
    ATRIBUICAO: alocacoes, ALERTA: alertas, PREVISAO: previsoes, INDICADOR: indicadores,
  };
  for (const [tipo, lista] of Object.entries(novos)) {
    dados[tipo].clear();
    for (const v of lista || []) aplicarUm(tipo, v);
  }
  carregado = true;
  for (const [tipo, valor] of pendentes) aplicarUm(tipo, valor);
  pendentes = [];
  avisar(new Set(TIPOS), { carga: true });
}

// recarregarTopologia relê só a configuração (depois de um 409, por exemplo).
export async function recarregarTopologia() {
  const topologia = await obter("/api/topologia");
  dados.CONFIGURACAO.clear();
  for (const v of topologia || []) aplicarUm("CONFIGURACAO", v);
  avisar(new Set(["CONFIGURACAO"]), { carga: true });
}

// Consultas comuns às vistas.

// referenciaEspaco: "ESPACO:CAIS03" ou "CAIS03" → "CAIS03".
export function referenciaEspaco(ref) {
  if (typeof ref !== "string") return "";
  return ref.startsWith("ESPACO:") ? ref.slice(7) : ref;
}

export function alertaPorResolver(a) {
  return a.estado === "ATIVO" || a.estado === "RECONHECIDO";
}

// alertasDoEspaco: alertas ATIVOS/RECONHECIDOS que se referem ao espaço.
export function alertasDoEspaco(espacoId) {
  return itens("ALERTA").filter((a) => alertaPorResolver(a) && referenciaEspaco(a.referencia) === espacoId);
}

export function atribuicoesDoEspaco(espacoId) {
  return itens("ATRIBUICAO").filter((a) => a.espaco_id === espacoId)
    .sort((a, b) => String(a.inicio_previsto).localeCompare(String(b.inicio_previsto)));
}
