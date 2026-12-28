// Arranque da aplicação do Gestor: sessão, carga das projeções, SSE, navegação por abas e redesenho das vistas.
import { eventosApi } from "./api.js";
import { carregar, subscrever, itens } from "./estado.js";
import { ligar, desligar } from "./stream.js";
import { quemSou, pedirLogin, sair } from "./login.js";
import { el, hora } from "./util.js";
import * as mapa from "./mapa.js";
import * as alocacoes from "./alocacoes.js";
import * as alertas from "./alertas.js";
import * as indicadores from "./indicadores.js";
import * as topologia from "./topologia.js";
import * as anomalias from "./anomalias.js";
import * as simulacao from "./simulacao.js";

const vistas = { mapa, alocacoes, alertas, indicadores, topologia, anomalias, simulacao };
let atual = "mapa";
let pedidoDesenho = null;
let alterados = new Set();
let emLogin = false;

function abaDoEndereco() {
  const nome = location.hash.slice(1);
  return vistas[nome] ? nome : "mapa";
}

// mudarAba mostra a vista pedida no endereço e redesenha-a por inteiro.
function mudarAba() {
  atual = abaDoEndereco();
  for (const s of document.querySelectorAll(".vista")) s.hidden = s.dataset.vista !== atual;
  for (const a of document.querySelectorAll(".abas a")) {
    if (a.dataset.aba === atual) a.setAttribute("aria-current", "page");
    else a.removeAttribute("aria-current");
  }
  vistas[atual].desenhar?.(null);
}

// agendar junta as alterações e redesenha a vista visível uma vez por fotograma.
function agendar(tipos) {
  for (const t of tipos) alterados.add(t);
  if (pedidoDesenho) return;
  pedidoDesenho = requestAnimationFrame(() => {
    pedidoDesenho = null;
    const t = alterados;
    alterados = new Set();
    vistas[atual].desenhar?.(t);
    atualizarBadges();
  });
}

function atualizarBadges() {
  const ativos = itens("ALERTA").filter((a) => a.estado === "ATIVO").length;
  badge("badge-alertas", ativos, `${ativos} alertas ativos`);
  const propostas = itens("ATRIBUICAO").filter((a) => a.estado === "PROPOSTA").length;
  badge("badge-propostas", propostas, `${propostas} propostas por decidir`);
}

function badge(id, n, rotulo) {
  const b = document.getElementById(id);
  b.hidden = n === 0;
  b.textContent = String(n);
  b.setAttribute("aria-label", rotulo);
}

// anunciarAlerta mostra (e anuncia pelo aria-live) um alerta que acabou de ficar ATIVO.
function anunciarAlerta(detalhe) {
  if (!detalhe || detalhe.tipo !== "ALERTA" || detalhe.carga) return;
  const a = detalhe.valor;
  if (!a || a.estado !== "ATIVO" || (detalhe.antes && detalhe.antes.estado === "ATIVO")) return;
  const zona = document.getElementById("alertas-novos");
  const aviso = el("p", { class: `alerta-novo sev-${a.severidade}` },
    el("span", { class: "icone", "aria-hidden": "true" }, a.severidade === "CRITICO" ? "⛔" : a.severidade === "AVISO" ? "⚠" : "ℹ"),
    ` ${hora(a.emitido_em)} — ${a.titulo || "Novo alerta"} `,
    el("a", { href: "#alertas" }, "ver"));
  zona.prepend(aviso);
  while (zona.children.length > 3) zona.lastElementChild.remove();
  setTimeout(() => aviso.remove(), 20000);
}

function indicarLigacao(estado) {
  const l = document.getElementById("ligacao");
  l.className = `ligacao ${estado}`;
  l.querySelector(".texto").textContent = estado === "ligado" ? "ligado" : "a religar…";
}

async function carregarComAviso() {
  try {
    await carregar();
  } catch (e) {
    console.error("carga das projeções falhou", e);
  }
}

function ligarStream() {
  ligar({
    aoLigar: carregarComAviso,
    aoMudar: indicarLigacao,
    // A ligação fechou de vez: pode ser o fim da sessão. Confirmamos antes de voltar a ligar.
    aoFechar: async () => {
      const eu = await quemSou().catch(() => undefined);
      if (eu === null) return entrar();
      ligarStream();
    },
  });
}

function mostrarUtilizador(eu) {
  document.getElementById("eu-utilizador").textContent = eu.utilizador;
  document.getElementById("eu-papel").textContent = eu.papel === "GESTOR" ? "Gestor" : "Consulta";
  document.body.classList.toggle("papel-consulta", eu.papel !== "GESTOR");
}

async function entrar() {
  if (emLogin) return;
  emLogin = true;
  desligar();
  try {
    let eu = await quemSou().catch(() => null);
    if (!eu) eu = await pedirLogin();
    mostrarUtilizador(eu);
    document.getElementById("aplicacao").hidden = false;
    mudarAba();
    ligarStream();
  } finally {
    emLogin = false;
  }
}

function iniciar() {
  for (const v of Object.values(vistas)) v.iniciar?.();
  subscrever((tipos, detalhe) => {
    anunciarAlerta(detalhe);
    agendar(tipos);
  });
  window.addEventListener("hashchange", mudarAba);
  eventosApi.addEventListener("nao-autenticado", () => entrar());
  document.getElementById("botao-sair").addEventListener("click", async () => {
    desligar();
    await sair();
    location.hash = "";
    location.reload();
  });
  // Os contadores "sem dados há N s" do mapa avançam sem esperar por eventos.
  setInterval(() => { if (atual === "mapa") vistas.mapa.desenhar(new Set(["RELOGIO"])); }, 5000);
  entrar();
}

iniciar();
