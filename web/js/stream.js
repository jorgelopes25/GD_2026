// Ligação SSE a /api/stream. O EventSource religa-se sozinho; depois de uma quebra relemos a fotografia,
// porque as alterações enviadas durante a quebra perderam-se.
import { TIPOS, aplicar } from "./estado.js";

let fonte = null;
let temporizador = null;
const ESPERA_RELIGAR_MS = 3000;

// ligar abre a ligação. aoLigar() é chamado em cada (re)ligação; aoMudar(estado) com "ligado" ou "a-religar".
export function ligar({ aoLigar, aoMudar, aoFechar }) {
  desligar();
  fonte = new EventSource("/api/stream", { withCredentials: true });
  aoMudar("a-religar");
  fonte.addEventListener("open", () => {
    aoMudar("ligado");
    aoLigar();
  });
  fonte.addEventListener("error", () => {
    aoMudar("a-religar");
    // Fechado de vez (ex.: 401 ou o servidor recusou): tentamos de novo daqui a pouco, a partir do zero.
    if (fonte && fonte.readyState === EventSource.CLOSED) {
      fonte = null;
      clearTimeout(temporizador);
      temporizador = setTimeout(() => aoFechar(), ESPERA_RELIGAR_MS);
    }
  });
  for (const tipo of TIPOS) {
    fonte.addEventListener(tipo, (ev) => {
      try {
        aplicar(tipo, JSON.parse(ev.data));
      } catch (e) {
        console.warn("evento SSE ilegível", tipo, e);
      }
    });
  }
}

export function desligar() {
  clearTimeout(temporizador);
  if (fonte) {
    fonte.close();
    fonte = null;
  }
}
