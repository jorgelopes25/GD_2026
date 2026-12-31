// Simulação (#simulacao, T35): fotografar o terminal, criar cenários, executá-los e comparar os resultados.
// A lista vem de GET /api/simulacoes, com o último resultado de cada cenário. O SSE (projeção SIMULACAO) avisa de
// um resultado novo; enquanto houver um cenário em execução, a lista também se relê, para apanhar as falhas.
import { elementos } from "./estado.js";
import { obter, enviar } from "./api.js";
import { el, substituir, tabela, hora, numero, nome, mostrar, ocupado } from "./util.js";

const METRICAS = [
  ["servidos", "Servidos"], ["nao_servidos", "Não servidos"], ["pct_no_preferido", "No cais preferido (%)"],
  ["espera_media_min", "Espera média (min)"], ["espera_max_min", "Espera máxima (min)"],
  ["ocupacao_media_pct", "Ocupação média (%)"], ["ocupacao_max_pct", "Ocupação máxima (%)"], ["conflitos", "Conflitos"],
];
const RELER_MS = 2000;

let cenarios = [];
let referencias = [];
let anterior = null; // cenário de que se está a criar uma versão nova
let relogio = null;

const id = (x) => document.getElementById(x);
const visivel = () => !id("vista-simulacao").hidden;
const rotulo = (c) => (c.versao > 1 ? `${c.nome} (v${c.versao})` : c.nome);

export function iniciar() {
  id("simulacao-form").addEventListener("submit", criar);
  id("simulacao-referencia-form").addEventListener("submit", fotografar);
  id("simulacao-comparar-form").addEventListener("submit", comparar);
  id("simulacao-cancelar").addEventListener("click", () => prepararVersao(null));
  id("simulacao-lista").addEventListener("click", async (ev) => {
    const b = ev.target.closest("button");
    const c = b && cenarios.find((x) => x.cenario_id === (b.dataset.executar || b.dataset.versao));
    if (!c) return;
    if (b.dataset.versao) {
      prepararVersao(c);
      return;
    }
    await ocupado(b, async () => {
      try {
        await enviar(`/api/simulacoes/${encodeURIComponent(c.cenario_id)}/executar`);
        await listar();
      } catch (e) {
        mostrar(id("simulacao-lista-erro"), `Não foi possível executar: ${e.message}`);
      }
    });
  });
}

export function desenhar(tipos) {
  if (!tipos || tipos.has("CONFIGURACAO")) desenharCais();
  if (!tipos || tipos.has("SIMULACAO")) listar();
}

function desenharCais(fechados) {
  const contentor = id("simulacao-cais");
  const escolhidos = new Set(fechados || [...contentor.querySelectorAll("input:checked")].map((i) => i.value));
  const cais = elementos("ESPACO").filter((e) => e.tipo === "CAIS").map((e) => e.espaco_id)
    .sort((a, b) => a.localeCompare(b, "pt", { numeric: true }));
  substituir(contentor, cais.length ? cais.map((c) => el("label", { class: "em-linha" },
    el("input", { type: "checkbox", name: "espacos_fechados", value: c, checked: escolhidos.has(c) }), ` ${c}`))
    : el("p", { class: "vazio" }, "Sem cais configurados."));
}

// preencherSelect troca as opções e mantém a escolha, se ainda existir.
function preencherSelect(select, opcoes, vazio) {
  const antes = select.value;
  substituir(select, opcoes.length ? opcoes.map(([v, t]) => el("option", { value: v }, t)) : el("option", { value: "" }, vazio));
  if (opcoes.some(([v]) => v === antes)) select.value = antes;
}

async function listar() {
  clearTimeout(relogio);
  const aviso = id("simulacao-lista-erro");
  try {
    const r = await obter("/api/simulacoes");
    cenarios = r?.cenarios || [];
    referencias = r?.referencias || [];
    mostrar(aviso, "");
  } catch (e) {
    mostrar(aviso, `Lista de cenários indisponível: ${e.message}.`);
    return;
  }
  preencherSelect(id("simulacao-form").elements.referencia_id,
    referencias.map((r) => [r.referencia_id, `${r.nome} (${hora(r.criada_em)})`]), "Tira primeiro uma fotografia");
  const executados = cenarios.filter((c) => c.resultado).map((c) => [c.cenario_id, rotulo(c)]);
  const f = id("simulacao-comparar-form").elements;
  const primeira = !f.b.value;
  preencherSelect(f.a, executados, "Sem cenários executados");
  preencherSelect(f.b, executados, "Sem cenários executados");
  if (primeira && executados.length > 1) { // por omissão, o mais antigo contra o mais recente
    f.a.value = executados[executados.length - 1][0];
    f.b.value = executados[0][0];
  }
  desenharLista();
  if (visivel() && cenarios.some((c) => c.estado === "EM_EXECUCAO")) relogio = setTimeout(listar, RELER_MS);
}

function resumoParametros(c) {
  const p = c.parametros || {};
  const partes = [String(p.duracao || "").replace(/(\D)0[ms]/g, "$1").replace(/(\D)0s$/, "$1"), `chegadas ×${numero(p.multiplicador_chegadas)}`];
  if (p.espacos_fechados?.length) partes.push(`sem ${p.espacos_fechados.join(", ")}`);
  if (p.atraso_partida_prob > 0) partes.push(`${numero(p.atraso_partida_prob * 100)} % com atraso`);
  return partes.join("; ");
}

function comDiferenca(c, metrica) {
  const v = c.resultado?.metricas?.[metrica];
  const d = c.resultado?.comparacao?.[metrica];
  return d ? `${numero(v)} (${sinal(d)})` : numero(v);
}

const sinal = (d) => (d > 0 ? `+${numero(d)}` : numero(d));

function desenharLista() {
  substituir(id("simulacao-lista"), tabela([
    { titulo: "Cenário", valor: rotulo },
    { titulo: "Parâmetros", valor: resumoParametros },
    { titulo: "Semente", valor: (c) => String(c.semente ?? "—") },
    { titulo: "Estado", valor: (c) => nome(c.estado) },
    ...["servidos", "nao_servidos", "espera_media_min", "ocupacao_media_pct"].map((m) => ({
      titulo: METRICAS.find(([k]) => k === m)[1], valor: (c) => comDiferenca(c, m) })),
    { titulo: "", classe: "so-gestor", valor: (c) => [
      el("button", { type: "button", "data-executar": c.cenario_id, disabled: c.estado === "EM_EXECUCAO", "aria-label": `Executar ${rotulo(c)}` }, "Executar"),
      " ",
      el("button", { type: "button", "data-versao": c.cenario_id, "aria-label": `Nova versão de ${rotulo(c)}` }, "Nova versão")] },
  ], cenarios, { vazio: "Sem cenários.",
    legenda: "Entre parênteses, a diferença face ao cenário sem alterações com a mesma fotografia e duração, se já foi executado" }));
}

async function fotografar(ev) {
  ev.preventDefault();
  const f = ev.currentTarget;
  const [erro, ok] = [id("simulacao-referencia-erro"), id("simulacao-referencia-ok")];
  mostrar(erro, "");
  mostrar(ok, "");
  await ocupado(f.querySelector("button[type=submit]"), async () => {
    try {
      const r = await enviar("/api/simulacoes/referencias", { nome: f.elements.nome.value.trim() });
      f.reset();
      await listar();
      id("simulacao-form").elements.referencia_id.value = r.referencia_id;
      mostrar(ok, `Fotografia «${r.nome}» guardada: ${r.cais} cais, ${r.cais_ocupados} ocupados, ${r.escalas} serviços na escala.`);
    } catch (e) {
      mostrar(erro, `Não foi possível fotografar: ${e.message}`);
    }
  });
}

// prepararVersao enche o formulário com os parâmetros de um cenário; null volta ao cenário novo.
function prepararVersao(c) {
  const f = id("simulacao-form");
  anterior = c;
  f.reset();
  mostrar(id("simulacao-erro"), "");
  mostrar(id("simulacao-ok"), "");
  id("simulacao-cancelar").hidden = !c;
  id("simulacao-form-titulo").textContent = c ? `Nova versão de ${rotulo(c)}` : "Novo cenário";
  desenharCais(c?.parametros?.espacos_fechados || []);
  if (!c) return;
  const p = c.parametros;
  const e = f.elements;
  e.nome.value = c.nome;
  e.semente.value = c.semente;
  e.referencia_id.value = c.referencia_id;
  if (![...e.duracao.options].some((o) => o.value === p.duracao)) e.duracao.append(el("option", { value: p.duracao }, p.duracao));
  e.duracao.value = p.duracao;
  e.multiplicador_chegadas.value = p.multiplicador_chegadas;
  e.atraso_pct.value = Math.round(p.atraso_partida_prob * 100);
  e.atraso_min.value = minutos(p.atraso_partida_medio);
  f.scrollIntoView({ block: "start" });
  e.nome.focus();
}

// minutos lê uma duração do Go ("1h5m0s").
function minutos(d) {
  const [, h = 0, m = 0] = /^(?:(\d+)h)?(?:(\d+)m)?/.exec(d || "") || [];
  return Number(h) * 60 + Number(m);
}

async function criar(ev) {
  ev.preventDefault();
  const f = ev.currentTarget;
  const [erro, ok] = [id("simulacao-erro"), id("simulacao-ok")];
  mostrar(erro, "");
  mostrar(ok, "");
  const e = f.elements;
  const corpo = {
    nome: e.nome.value.trim(),
    referencia_id: e.referencia_id.value,
    semente: Number(e.semente.value),
    parametros: {
      duracao: e.duracao.value,
      multiplicador_chegadas: Number(e.multiplicador_chegadas.value),
      espacos_fechados: [...f.querySelectorAll("input[name=espacos_fechados]:checked")].map((i) => i.value),
      atraso_partida_prob: Number(e.atraso_pct.value) / 100,
      atraso_partida_medio: `${Number(e.atraso_min.value)}m`,
    },
  };
  if (anterior) corpo.cenario_anterior = anterior.cenario_id;
  await ocupado(f.querySelector("button[type=submit]"), async () => {
    try {
      const c = await enviar("/api/simulacoes", corpo);
      prepararVersao(null);
      await listar();
      e.referencia_id.value = c.referencia_id;
      mostrar(ok, `Cenário «${rotulo(c)}» criado. Falta executá-lo, na lista em baixo.`);
    } catch (x) {
      mostrar(erro, `Não foi possível criar o cenário: ${x.message}`);
    }
  });
}

async function comparar(ev) {
  ev.preventDefault();
  const f = ev.currentTarget;
  const erro = id("simulacao-comparar-erro");
  const contentor = id("simulacao-comparacao");
  mostrar(erro, "");
  const { a, b } = f.elements;
  await ocupado(f.querySelector("button[type=submit]"), async () => {
    try {
      const r = await obter(`/api/simulacoes/comparacao?a=${encodeURIComponent(a.value)}&b=${encodeURIComponent(b.value)}`);
      const nomes = [a, b].map((s) => s.selectedOptions[0].textContent);
      substituir(contentor,
        r.mesma_referencia ? null : el("p", { class: "aviso" }, "Os cenários partem de fotografias diferentes: parte da diferença pode vir daí."),
        tabela([
          { titulo: "Métrica", valor: ([, titulo]) => titulo },
          { titulo: `A: ${nomes[0]}`, valor: ([m]) => numero(r.metricas[m]?.a) },
          { titulo: `B: ${nomes[1]}`, valor: ([m]) => numero(r.metricas[m]?.b) },
          { titulo: "Diferença (B − A)", valor: ([m]) => (r.metricas[m] ? sinal(r.metricas[m].absoluta) : "—") },
          { titulo: "Diferença (%)", valor: ([m]) => (typeof r.metricas[m]?.percentual === "number" ? `${sinal(r.metricas[m].percentual)} %` : "—") },
        ], METRICAS));
    } catch (e) {
      substituir(contentor);
      mostrar(erro, `Não foi possível comparar: ${e.message}`);
    }
  });
}
