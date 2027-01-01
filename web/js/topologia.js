// Topologia (#topologia): espaços e fontes; editar um espaço (estado operacional, comprimento, tipos de viatura),
// criar espaço e fonte. As edições levam a versão vista; um 409 quer dizer que alguém mudou entretanto.
import { elementos, recarregarTopologia } from "./estado.js";
import { enviar, atualizar } from "./api.js";
import { el, substituir, tabela, nome, numero, mostrar, ocupado } from "./util.js";

const TIPOS_VIATURA = ["MINI", "URBANO", "INTERURBANO", "ARTICULADO", "TURISMO"];
const ESTADOS_OPERACIONAIS = ["ATIVO", "MANUTENCAO", "FECHADO"];
const TIPOS_ESPACO = ["CAIS", "LUGAR", "ACESSO"];
const TIPOS_FONTE = ["SENSOR_VAGA", "CANCELA", "GPS"];
const ZONAS = ["NORTE", "SUL", "PARQUE"];

let emEdicao = null; // {modo: "editar"|"espaco"|"fonte", id?}

export function iniciar() {
  document.getElementById("topologia-novo-espaco").addEventListener("click", () => abrir({ modo: "espaco" }));
  document.getElementById("topologia-nova-fonte").addEventListener("click", () => abrir({ modo: "fonte" }));
  document.getElementById("topologia-recarregar").addEventListener("click", async (ev) => {
    await ocupado(ev.currentTarget, async () => {
      try {
        await recarregarTopologia();
        mensagens("", "Configuração recarregada.");
      } catch (e) {
        mensagens(`Não foi possível recarregar: ${e.message}`);
      }
    });
  });
  document.getElementById("topologia-espacos").addEventListener("click", (ev) => {
    const b = ev.target.closest("button[data-editar]");
    if (b) abrir({ modo: "editar", id: b.dataset.editar });
  });
}

function mensagens(erro, ok = "") {
  mostrar(document.getElementById("topologia-erro"), erro);
  mostrar(document.getElementById("topologia-ok"), ok);
}

function abrir(estado) {
  emEdicao = estado;
  mensagens("");
  desenharFormulario();
  document.getElementById("topologia-formulario").querySelector("input, select")?.focus();
}

function fechar() {
  emEdicao = null;
  substituir(document.getElementById("topologia-formulario"));
}

export function desenhar(tipos) {
  if (tipos && !tipos.has("CONFIGURACAO")) return;
  const espacos = elementos("ESPACO").sort((a, b) => a.espaco_id.localeCompare(b.espaco_id, "pt", { numeric: true }));
  substituir(document.getElementById("topologia-espacos"), tabela([
    { titulo: "Espaço", valor: (e) => e.espaco_id },
    { titulo: "Designação", valor: (e) => e.designacao },
    { titulo: "Tipo", valor: (e) => nome(e.tipo) },
    { titulo: "Zona", valor: (e) => e.zona || "—" },
    { titulo: "Estado operacional", valor: (e) => el("span", { class: `etiqueta op-${e.estado_operacional}` }, nome(e.estado_operacional)) },
    { titulo: "Comprimento máx.", valor: (e) => (e.comprimento_max_m == null ? "—" : `${numero(e.comprimento_max_m)} m`) },
    { titulo: "Tipos de viatura", valor: (e) => (e.tipos_viatura || []).join(", ") || "—" },
    { titulo: "Versão", valor: (e) => String(e.versao) },
    { titulo: "", classe: "so-gestor", valor: (e) => el("button", { type: "button", "data-editar": e.espaco_id, "aria-label": `Editar ${e.espaco_id}` }, "Editar") },
  ], espacos, { vazio: "Sem espaços configurados." }));

  const fontes = elementos("FONTE").sort((a, b) => a.fonte_id.localeCompare(b.fonte_id, "pt", { numeric: true }));
  substituir(document.getElementById("topologia-fontes"), tabela([
    { titulo: "Fonte", valor: (f) => f.fonte_id },
    { titulo: "Tipo", valor: (f) => nome(f.tipo_fonte) },
    { titulo: "Espaço", valor: (f) => f.espaco_id },
    { titulo: "Ativa", valor: (f) => (f.ativa ? "Sim" : "Não") },
    { titulo: "Versão", valor: (f) => String(f.versao) },
  ], fontes, { vazio: "Sem fontes configuradas." }));

  // Se o espaço em edição mudou de versão por outra via, avisa (o envio daria 409).
  if (emEdicao?.modo === "editar") {
    const atual = elementos("ESPACO").find((e) => e.espaco_id === emEdicao.id);
    const form = document.querySelector("#topologia-formulario form");
    if (form && atual && String(atual.versao) !== form.dataset.versao) {
      mensagens("A configuração deste espaço mudou entretanto. Feche o formulário e volte a abri-lo para ver a versão nova.");
    }
  }
}

function campo(rotulo, controlo) {
  return el("label", {}, rotulo, " ", controlo);
}

function selecao(nomeCampo, opcoes, valor, extra = {}) {
  return el("select", { name: nomeCampo, ...extra }, opcoes.map((o) => el("option", { value: o, selected: o === valor }, nome(o))));
}

function caixasViatura(escolhidos) {
  return el("fieldset", {}, el("legend", {}, "Tipos de viatura"),
    el("div", { class: "opcoes" }, TIPOS_VIATURA.map((t) =>
      el("label", { class: "em-linha" }, el("input", { type: "checkbox", name: "tipos_viatura", value: t, checked: escolhidos.includes(t) }), ` ${t}`))));
}

function desenharFormulario() {
  const c = document.getElementById("topologia-formulario");
  if (!emEdicao) return substituir(c);
  const botoes = el("div", { class: "acoes" },
    el("button", { type: "submit", class: "primario" }, "Gravar"), " ",
    el("button", { type: "button", onclick: fechar }, "Cancelar"));

  if (emEdicao.modo === "editar") {
    const e = elementos("ESPACO").find((x) => x.espaco_id === emEdicao.id);
    if (!e) return fechar();
    const form = el("form", { class: "cartao formulario", "data-versao": String(e.versao) },
      el("h2", {}, `Editar ${e.espaco_id} (versão ${e.versao})`),
      campo("Estado operacional", selecao("estado_operacional", ESTADOS_OPERACIONAIS, e.estado_operacional)),
      campo("Comprimento máximo (m)", el("input", { name: "comprimento_max_m", type: "number", step: "0.1", min: "0", value: e.comprimento_max_m ?? "" })),
      caixasViatura(e.tipos_viatura || []),
      botoes);
    form.addEventListener("submit", (ev) => gravarEdicao(ev, e));
    return substituir(c, form);
  }

  if (emEdicao.modo === "espaco") {
    const form = el("form", { class: "cartao formulario" },
      el("h2", {}, "Criar espaço"),
      campo("Identificador", el("input", { name: "espaco_id", required: true, maxlength: 32, pattern: "[A-Za-z0-9_-]+" })),
      campo("Designação", el("input", { name: "designacao", required: true, maxlength: 100 })),
      campo("Tipo", selecao("tipo", TIPOS_ESPACO, "CAIS")),
      campo("Zona", selecao("zona", ZONAS, "NORTE")),
      campo("Capacidade", el("input", { name: "capacidade", type: "number", min: 1, step: 1, value: 1, required: true })),
      campo("Comprimento máximo (m)", el("input", { name: "comprimento_max_m", type: "number", step: "0.1", min: "0" })),
      caixasViatura(["URBANO"]),
      campo("Estado operacional", selecao("estado_operacional", ESTADOS_OPERACIONAIS, "ATIVO")),
      botoes);
    form.addEventListener("submit", criarEspaco);
    return substituir(c, form);
  }

  const espacos = elementos("ESPACO").map((e) => e.espaco_id).sort((a, b) => a.localeCompare(b, "pt", { numeric: true }));
  const form = el("form", { class: "cartao formulario" },
    el("h2", {}, "Criar fonte"),
    campo("Identificador", el("input", { name: "fonte_id", required: true, maxlength: 64, pattern: "[A-Za-z0-9_-]+" })),
    campo("Tipo", selecao("tipo_fonte", TIPOS_FONTE, "SENSOR_VAGA")),
    campo("Espaço", el("select", { name: "espaco_id", required: true }, espacos.map((id) => el("option", { value: id }, id)))),
    campo("Identificador externo (opcional)", el("input", { name: "identificador_externo", maxlength: 100 })),
    el("label", { class: "em-linha" }, el("input", { type: "checkbox", name: "ativa", checked: true }), " Ativa"),
    botoes);
  form.addEventListener("submit", criarFonte);
  return substituir(c, form);
}

function comprimento(form) {
  const v = form.elements.comprimento_max_m.value;
  return v === "" ? null : Number(v);
}

function viaturas(form) {
  return [...form.querySelectorAll("input[name=tipos_viatura]:checked")].map((i) => i.value);
}

async function submeter(form, fn, sucesso) {
  const botao = form.querySelector("button[type=submit]");
  mensagens("");
  if (!form.reportValidity()) return;
  await ocupado(botao, async () => {
    try {
      await fn();
      fechar();
      mensagens("", sucesso);
    } catch (e) {
      if (e.estado === 409) {
        mensagens(`A configuração mudou entretanto (${e.message}). Carregue em "Recarregar" e repita a alteração.`);
      } else {
        mensagens(`Não foi possível gravar: ${e.message}`);
      }
    }
  });
}

function gravarEdicao(ev, original) {
  ev.preventDefault();
  const form = ev.currentTarget;
  const corpo = {
    ...original,
    estado_operacional: form.elements.estado_operacional.value,
    comprimento_max_m: comprimento(form),
    tipos_viatura: viaturas(form),
    versao: Number(form.dataset.versao),
  };
  submeter(form, () => atualizar(`/api/topologia/espaco/${encodeURIComponent(original.espaco_id)}`, corpo),
    `${original.espaco_id} gravado; o mapa atualiza quando a configuração for publicada.`);
}

function criarEspaco(ev) {
  ev.preventDefault();
  const f = ev.currentTarget;
  const corpo = {
    espaco_id: f.elements.espaco_id.value.trim(),
    tipo: f.elements.tipo.value,
    designacao: f.elements.designacao.value.trim(),
    zona: f.elements.zona.value,
    capacidade: Number(f.elements.capacidade.value),
    comprimento_max_m: comprimento(f),
    tipos_viatura: viaturas(f),
    estado_operacional: f.elements.estado_operacional.value,
  };
  submeter(f, () => enviar("/api/topologia/espaco", corpo), `Espaço ${corpo.espaco_id} criado.`);
}

function criarFonte(ev) {
  ev.preventDefault();
  const f = ev.currentTarget;
  const externo = f.elements.identificador_externo.value.trim();
  const corpo = {
    fonte_id: f.elements.fonte_id.value.trim(),
    tipo_fonte: f.elements.tipo_fonte.value,
    espaco_id: f.elements.espaco_id.value,
    ativa: f.elements.ativa.checked,
    identificador_externo: externo || null,
  };
  submeter(f, () => enviar("/api/topologia/fonte", corpo), `Fonte ${corpo.fonte_id} criada.`);
}
