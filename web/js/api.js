// Pedidos à API do C0. Todos levam o cookie de sessão e X-Requested-With: twinpark (proteção CSRF nas escritas).
// Um 401 avisa a aplicação (evento "nao-autenticado"), que mostra o ecrã de login.

export class ErroApi extends Error {
  constructor(estado, codigo, mensagem) {
    super(mensagem || codigo || `erro ${estado}`);
    this.estado = estado;
    this.codigo = codigo;
  }
}

export const eventosApi = new EventTarget();

// pedir faz o pedido e devolve o JSON da resposta (ou null num 204). Erros saem como ErroApi.
export async function pedir(metodo, caminho, corpo) {
  const opcoes = {
    method: metodo,
    credentials: "same-origin",
    headers: { "X-Requested-With": "twinpark", Accept: "application/json" },
  };
  if (corpo !== undefined) {
    opcoes.headers["Content-Type"] = "application/json";
    opcoes.body = JSON.stringify(corpo);
  }
  let r;
  try {
    r = await fetch(caminho, opcoes);
  } catch {
    throw new ErroApi(0, "SEM_LIGACAO", "sem ligação ao servidor");
  }
  if (r.status === 204) return null;
  let dados = null;
  const texto = await r.text();
  if (texto) {
    try {
      dados = JSON.parse(texto);
    } catch {
      dados = null;
    }
  }
  if (!r.ok) {
    const erro = dados && dados.erro ? dados.erro : {};
    if (r.status === 401 && caminho !== "/api/sessao") {
      eventosApi.dispatchEvent(new Event("nao-autenticado"));
    }
    throw new ErroApi(r.status, erro.codigo, mensagemDe(r.status, erro));
  }
  return dados;
}

// mensagemDe dá um texto claro ao Gestor para cada estado de erro.
function mensagemDe(estado, erro) {
  switch (estado) {
    case 401: return erro.mensagem || "sessão expirada; entre de novo";
    case 403: return erro.mensagem || "sem permissão para esta operação";
    case 404: return erro.mensagem || "não encontrado";
    case 409: return erro.mensagem || "o estado mudou entretanto";
    case 413: return "pedido demasiado grande";
    case 429: return erro.mensagem || "demasiadas tentativas; tente mais tarde";
    case 504: return "o serviço não respondeu a tempo (está a correr?)";
    default: return erro.mensagem || `erro ${estado}`;
  }
}

export const obter = (caminho) => pedir("GET", caminho);
export const enviar = (caminho, corpo) => pedir("POST", caminho, corpo === undefined ? {} : corpo);
export const atualizar = (caminho, corpo) => pedir("PUT", caminho, corpo);
export const apagar = (caminho) => pedir("DELETE", caminho);
