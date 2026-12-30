// Exportação de dados (aba Indicadores, T34): pede o ficheiro ao C6 e mostra a ligação para o descarregar.
// A descarga é um GET normal com o cookie de sessão; o C0 regista quem descarregou.
import { enviar } from "./api.js";
import { el, substituir, mostrar, ocupado } from "./util.js";

export function iniciar() {
  const form = document.getElementById("exportacao-form");
  const erro = document.getElementById("exportacao-erro");
  const resultado = document.getElementById("exportacao-resultado");
  form.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    mostrar(erro, "");
    substituir(resultado);
    const ate = new Date();
    const desde = new Date(ate.getTime() - Number(form.elements.horas.value) * 3600 * 1000);
    await ocupado(form.querySelector("button[type=submit]"), async () => {
      try {
        const r = await enviar("/api/exportacoes", {
          tipo: form.elements.tipo.value, formato: form.elements.formato.value,
          desde: desde.toISOString(), ate: ate.toISOString(),
        });
        substituir(resultado, `Exportação pronta, com ${r.linhas} linhas. `,
          el("a", { href: `/api/exportacoes/${encodeURIComponent(r.exportacao_id)}/ficheiro`, download: "" }, "Descarregar o ficheiro"));
      } catch (e) {
        mostrar(erro, `Não foi possível exportar: ${e.message}`);
      }
    });
  });
}
