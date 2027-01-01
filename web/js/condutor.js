// Ecrã do condutor (condutor.html?servico=S011): o cais em vigor do serviço, legível ao longe.
// É a atuação digital (O2.1.2.i). Consulta GET /api/condutor/{servico} a cada 10 s; não precisa de sessão.
import { el, substituir, horaCurta, hora } from "./util.js";

const PERIODO_MS = 10000;
const servico = new URLSearchParams(location.search).get("servico") || "";
const titulo = document.getElementById("condutor-titulo");
const elHora = document.getElementById("condutor-hora");
const elEstado = document.getElementById("condutor-estado");
const atualizado = document.getElementById("condutor-atualizado");
let ultimoCais = null;

const ESTADOS = { ATIVA: "Dirija-se ao cais indicado.", EM_CURSO: "Em cais." };

async function atualizar() {
  try {
    const r = await fetch(`/api/condutor/${encodeURIComponent(servico)}`, { headers: { Accept: "application/json" } });
    if (r.status === 404) {
      substituir(titulo, `Serviço ${servico}: sem cais atribuído`);
      elHora.textContent = "";
      elEstado.textContent = "Aguarde indicação.";
      ultimoCais = null;
    } else if (!r.ok) {
      throw new Error(`erro ${r.status}`);
    } else {
      const a = await r.json();
      const mudou = ultimoCais !== null && ultimoCais !== a.espaco_id;
      substituir(titulo, `Serviço ${a.servico_id} `, el("span", { "aria-hidden": "true" }, "→"), el("span", { class: "sr-only" }, " vai para "), " ", el("strong", { class: mudou ? "mudou" : "" }, a.espaco_id));
      elHora.textContent = `Hora prevista: ${horaCurta(a.inicio_previsto)}`;
      elEstado.textContent = mudou ? `Atenção: o cais mudou para ${a.espaco_id}.` : (ESTADOS[a.estado] || "");
      ultimoCais = a.espaco_id;
    }
    atualizado.textContent = `Atualizado às ${hora(new Date())}`;
    atualizado.classList.remove("falha");
  } catch {
    atualizado.textContent = `Sem ligação ao servidor; última atualização mantida (${hora(new Date())}).`;
    atualizado.classList.add("falha");
  }
}

if (!/^[A-Za-z0-9_-]{1,32}$/.test(servico)) {
  titulo.textContent = "Indique o serviço no endereço, por exemplo condutor.html?servico=S011";
} else {
  document.title = `TwinPark — ${servico}`;
  atualizar();
  setInterval(atualizar, PERIODO_MS);
}
