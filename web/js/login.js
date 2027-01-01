// Ecrã de login e sessão (POST/DELETE /api/sessao, GET /api/eu).
import { pedir, obter, ErroApi } from "./api.js";
import { mostrar } from "./util.js";

// quemSou devolve {utilizador, papel} ou null se não houver sessão (401).
export async function quemSou() {
  try {
    return await obter("/api/eu");
  } catch (e) {
    if (e instanceof ErroApi && e.estado === 401) return null;
    throw e;
  }
}

// pedirLogin mostra o ecrã de login e resolve com o utilizador quando a sessão começa.
export function pedirLogin() {
  const ecra = document.getElementById("ecra-login");
  const form = document.getElementById("form-login");
  const erro = document.getElementById("login-erro");
  document.getElementById("aplicacao").hidden = true;
  ecra.hidden = false;
  mostrar(erro, "");
  form.elements.utilizador.focus();

  return new Promise((resolver) => {
    const submeter = async (ev) => {
      ev.preventDefault();
      const utilizador = form.elements.utilizador.value.trim();
      const palavraPasse = form.elements.palavra_passe.value;
      if (!utilizador || !palavraPasse) {
        mostrar(erro, "Indique o utilizador e a palavra-passe.");
        return;
      }
      const botao = form.querySelector("button[type=submit]");
      botao.disabled = true;
      try {
        const eu = await pedir("POST", "/api/sessao", { utilizador, palavra_passe: palavraPasse });
        form.elements.palavra_passe.value = "";
        form.removeEventListener("submit", submeter);
        ecra.hidden = true;
        resolver(eu);
      } catch (e) {
        mostrar(erro, e.estado === 401 ? "Utilizador ou palavra-passe errados." : e.message);
        form.elements.palavra_passe.select();
      } finally {
        botao.disabled = false;
      }
    };
    form.addEventListener("submit", submeter);
  });
}

export async function sair() {
  try {
    await pedir("DELETE", "/api/sessao");
  } catch {
    // Mesmo que falhe, a página volta ao início e pede login se a sessão já não existir.
  }
}
