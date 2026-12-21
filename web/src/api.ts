export type Ocorrencia = {
  id: number
  conta_id: number
  conta: string
  conta_hledger: string
  competencia: string
  vencimento: string | null
  data_alvo: string | null
  valor_centavos: number | null
  status: string
  pagador: string
  contrapartida: string
  situacao_original: string
  pago_em: string | null
  origem: string
  observacao: string
  conta_teto: number | null
  conta_ordem: number
  conta_modelo: string
  conta_ativa: boolean
  conta_observacoes?: string
  lancamentos: string
  anexos?: string[]
}

export type Conta = {
  id: number
  nome: string
  conta_hledger: string
  dia_vencimento: number | null
  dia_alvo: number | null
  ativa: boolean
  tags: string
  observacoes: string
  teto_centavos: number | null
  ordem: number
  modelo: string
  pagador: string
}

export type Series = { periodos: string[]; series: { conta: string; valores: number[]; total: number }[] | null }

async function req<T>(caminho: string, init?: RequestInit): Promise<T> {
  const r = await fetch(caminho, { headers: { "Content-Type": "application/json" }, ...init })
  if (r.status === 401 && r.headers.get("X-Bux-Login") === "necessario") {
    location.href = `/login/google?voltar=${encodeURIComponent(location.pathname + location.hash)}`
    throw new Error("login necessário")
  }
  const corpo = await r.json()
  if (!r.ok) throw new Error(corpo.erro ?? r.statusText)
  return corpo as T
}

const qs = (p: Record<string, string>) => new URLSearchParams(p).toString()

export const api = {
  ocorrencias: (p: Record<string, string>) => req<Ocorrencia[]>(`/api/ocorrencias?${qs(p)}`),
  alterar: (id: number, alt: Record<string, unknown>) =>
    req<Ocorrencia>(`/api/ocorrencias/${id}`, { method: "PATCH", body: JSON.stringify(alt) }),
  gerarMes: (c: string) => req<{ criadas: number }>(`/api/meses/${c}`, { method: "POST" }),
  contas: () => req<Conta[]>("/api/contas"),
  ativarConta: (id: number, ativa: boolean) =>
    req(`/api/contas/${id}`, { method: "PATCH", body: JSON.stringify({ ativa }) }),
  relatorio: (comando: string, args: string) => req<{ saida: string }>(`/api/relatorio?${qs({ comando, args })}`),
  series: (args: string) => req<Series>(`/api/series?${qs({ args })}`),
  criarOcorrencia: (n: Record<string, unknown>) => req<Ocorrencia>("/api/ocorrencias", { method: "POST", body: JSON.stringify(n) }),
  apagarOcorrencia: (id: number) => req(`/api/ocorrencias/${id}`, { method: "DELETE" }),
  criarConta: (c: Record<string, unknown>) => req<Conta>("/api/contas", { method: "POST", body: JSON.stringify(c) }),
  alterarConta: (id: number, c: Record<string, unknown>) => req<Conta>(`/api/contas/${id}`, { method: "PATCH", body: JSON.stringify(c) }),
  voltarAoPonto: (alvo: { evento?: number; quando?: string }, simular: boolean) =>
    req<Plano>(`/api/historico/ponto`, { method: "POST", body: JSON.stringify({ ...alvo, simular }) }),
  apagarConta: (id: number) => req<{ apagada: boolean }>(`/api/contas/${id}`, { method: "DELETE" }),
  restaurar: (evento: number) => req<{ resultado: string }>(`/api/historico/${evento}/restaurar`, { method: "POST" }),
  lancarTransacao: (t: Record<string, unknown>) => req<{ texto: string }>("/api/transacoes", { method: "POST", body: JSON.stringify(t) }),
  baixarAConciliar: (antes_de: string) => req<{ texto: string }>("/api/conciliacao/baixa", { method: "POST", body: JSON.stringify({ antes_de }) }),
  eu: () => req<{ email: string }>("/api/eu"),
  meses: (de: string, ate: string) => req<Mes[]>(`/api/meses?${qs({ de, ate })}`),
  regrasExtrato: () => req<string[]>("/api/extratos/regras"),
  importarExtrato: async (conta: string, arquivo: File, simular: boolean) => {
    const fd = new FormData()
    fd.append("conta", conta)
    fd.append("simular", String(simular))
    fd.append("arquivo", arquivo)
    const r = await fetch("/api/extratos", { method: "POST", body: fd })
    const corpo = await r.json()
    if (!r.ok) throw Object.assign(new Error(corpo.erro ?? r.statusText), { saida: corpo.saida as string | undefined })
    return corpo as { saida: string; simular: boolean }
  },
  anexar: async (id: number, arquivo: File) => {
    const fd = new FormData()
    fd.append("arquivo", arquivo)
    const r = await fetch(`/api/ocorrencias/${id}/anexos`, { method: "POST", body: fd })
    const corpo = await r.json()
    if (!r.ok) throw new Error(corpo.erro ?? r.statusText)
    return corpo as string[]
  },
  removerAnexo: (id: number, nome: string) =>
    req<string[]>(`/api/ocorrencias/${id}/anexos/${encodeURIComponent(nome)}`, { method: "DELETE" }),
  urlAnexo: (id: number, nome: string) => `/api/ocorrencias/${id}/anexos/${encodeURIComponent(nome)}`,
  contasHledger: () => req<string[]>("/api/contas-hledger"),
  historico: (p: Record<string, string>) => req<Evento[]>(`/api/historico?${qs(p)}`),
}

export type Evento = {
  id: number; quando: string; autor: string; origem: string; operacao: string
  alvo: string; ref: string; mudancas: string; detalhe: string; erro: string; objetos: number
}

export type ItemPlano = { ref: string; alvo: string; acao: "alterar" | "apagar" | "recriar"; mudancas?: Record<string, [unknown, unknown]> }
export type Plano = { evento: number; quando: string; itens: ItemPlano[]; bloqueios: string[]; feito: boolean }

const brl = new Intl.NumberFormat("pt-BR", { style: "currency", currency: "BRL" })
export const reais = (v: number) => brl.format(v)
export const centavos = (c: number | null | undefined) => (c == null ? "–" : brl.format(c / 100))

/** Lê "1.234,56", "1234.56" ou "1234" em centavos. */
export function lerValor(s: string): number | null {
  const t = s.trim().replace(/^R\$\s*/, "")
  if (!t) return null
  const normal = t.includes(",") ? t.replace(/\./g, "").replace(",", ".") : t
  const v = Number(normal)
  return Number.isFinite(v) ? Math.round(v * 100) : null
}

// Em aberto: a faturar (conta não chegou, valor estimado) ou a pagar (valor conhecido).
export const emAberto = (s: string) => s === "a_pagar" || s === "a_faturar"

export const STATUS: Record<string, { rotulo: string; cor: string }> = {
  a_faturar: { rotulo: "A faturar", cor: "bg-sky-100 text-sky-900 dark:bg-sky-900/40 dark:text-sky-200" },
  a_pagar: { rotulo: "A pagar", cor: "bg-amber-100 text-amber-900 dark:bg-amber-900/40 dark:text-amber-200" },
  pago: { rotulo: "Pago", cor: "bg-emerald-100 text-emerald-900 dark:bg-emerald-900/40 dark:text-emerald-200" },
  sem_consumo: { rotulo: "Sem consumo", cor: "bg-zinc-100 text-zinc-600 dark:bg-zinc-800 dark:text-zinc-400" },
  pago_por_terceiro: { rotulo: "Pago por terceiro", cor: "bg-sky-100 text-sky-900 dark:bg-sky-900/40 dark:text-sky-200" },
  cancelado: { rotulo: "Cancelado", cor: "bg-zinc-100 text-zinc-500 dark:bg-zinc-800 dark:text-zinc-500" },
  previsao: { rotulo: "Previsão", cor: "bg-violet-100 text-violet-900 dark:bg-violet-900/40 dark:text-violet-200" },
  desconhecido: { rotulo: "Desconhecido", cor: "bg-rose-100 text-rose-900 dark:bg-rose-900/40 dark:text-rose-200" },
  em_cancelamento: { rotulo: "Em cancelamento", cor: "bg-orange-100 text-orange-900 dark:bg-orange-900/40 dark:text-orange-200" },
  em_contratacao: { rotulo: "Em contratação", cor: "bg-teal-100 text-teal-900 dark:bg-teal-900/40 dark:text-teal-200" },
  fora_do_controle: { rotulo: "Fora do controle", cor: "bg-zinc-100 text-zinc-500 dark:bg-zinc-800 dark:text-zinc-400" },
}

/** Data local AAAA-MM-DD (toISOString daria o dia seguinte depois das 21h no Brasil). */
export function diaLocal(d = new Date()) {
  const p = (n: number) => String(n).padStart(2, "0")
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`
}
export const mesAtual = () => diaLocal().slice(0, 7)
export function somarMes(c: string, n: number) {
  const [a, m] = c.split("-").map(Number)
  const d = new Date(Date.UTC(a, m - 1 + n, 1))
  return d.toISOString().slice(0, 7)
}
const MESES = ["jan", "fev", "mar", "abr", "mai", "jun", "jul", "ago", "set", "out", "nov", "dez"]
export const nomeMes = (c: string) => `${MESES[Number(c.slice(5, 7)) - 1]}/${c.slice(0, 4)}`

/** Centavos em "1234,56" para um campo de texto. */
export const paraCampo = (c: number | null | undefined) => (c == null ? "" : (c / 100).toFixed(2).replace(".", ","))

export type Mes = { competencia: string; contas: number; previsto: number; pago: number; a_pagar: number; terceiros: number; n_a_pagar: number }
