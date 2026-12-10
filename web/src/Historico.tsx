import { useCallback, useEffect, useState } from "react"
import { api, centavos, STATUS, type Evento } from "./api"

const OPERACOES: Record<string, string> = {
  alterar_ocorrencia: "Alterou conta do mês",
  gerar_mes: "Gerou agenda",
  desfazer_geracao: "Desfez agenda gerada",
  ativar_conta: "Ativou/desativou conta",
  importar_extrato: "Importou extrato",
  simular_extrato: "Simulou extrato",
  importar_planilha: "Importou planilha",
  criar_ocorrencia: "Lançou conta no mês",
  apagar_ocorrencia: "Apagou conta do mês",
  criar_conta: "Criou conta",
  alterar_conta: "Alterou conta",
  lancar_transacao: "Lançou transação",
  restaurar_ocorrencia: "Restaurou conta do mês",
  apagar_conta: "Apagou conta",
  desfazer_transacao: "Removeu transação",
}
const CAMPOS: Record<string, string> = {
  status: "status", valor_centavos: "valor", pago_em: "pago em", pagador: "quem paga",
  contrapartida: "contrapartida", observacao: "obs.", ativa: "ativa", vencimento: "vencimento", data_alvo: "data alvo",
  nome: "nome", conta_hledger: "hledger", dia_vencimento: "dia vcto", dia_alvo: "dia alvo", tags: "tags", observacoes: "obs.",
}

function valor(campo: string, v: unknown): string {
  if (v == null || v === "") return "vazio"
  if (campo === "status") return STATUS[String(v)]?.rotulo ?? String(v)
  if (campo === "valor_centavos") return centavos(Number(v))
  return String(v)
}

const quando = (s: string) => new Date(s).toLocaleString("pt-BR", { dateStyle: "short", timeStyle: "medium" })

// Operações que marcam uma versão de um objeto (para "restaurar esta versão").
const VERSAO = ["alterar_ocorrencia", "criar_ocorrencia", "restaurar_ocorrencia", "alterar_conta", "criar_conta", "ativar_conta"]
// Criações: só elas têm "desfazer".
const CRIACOES = ["criar_ocorrencia", "criar_conta", "lancar_transacao", "gerar_mes"]

// A primeira linha do detalhe diz por que a operação aconteceu, quando veio de um restaurar ou desfazer.
function motivo(d: string) {
  const l = d.split("\n")[0]
  return /^(restaurou a versão|desfez o evento)/.test(l) ? l : ""
}
function semMotivo(d: string) {
  return (motivo(d) ? d.split("\n").slice(1).join("\n") : d).replace(/(^|\n)estado: .*/s, "").trim()
}

export default function Historico() {
  const [lista, setLista] = useState<Evento[]>([])
  const [fim, setFim] = useState(false)
  const [erro, setErro] = useState("")
  const [op, setOp] = useState("")
  const [busca, setBusca] = useState("")
  const [soFalhas, setSoFalhas] = useState(false)
  const [aviso, setAviso] = useState("")

  const carregar = useCallback((antes?: number) => {
    api.historico(antes ? { antes: String(antes), limite: "200" } : { limite: "200" })
      .then((l) => { setLista((x) => (antes ? [...x, ...l] : l)); setFim(l.length < 200) })
      .catch((e) => setErro(String(e)))
  }, [])
  useEffect(() => carregar(), [carregar])

  async function agir(e: Evento, acao: "desfazer" | "restaurar") {
    const pergunta = acao === "desfazer"
      ? `Desfazer “${OPERACOES[e.operacao] ?? e.operacao}” em ${e.alvo}? (apaga o que foi criado)`
      : e.operacao === "apagar_ocorrencia"
        ? `Restaurar ${e.alvo}, que foi apagada?`
        : `Pôr ${e.alvo} de volta como estava logo depois desta operação? (vira uma alteração nova; nada se perde)`
    if (!confirm(pergunta)) return
    try {
      setErro("")
      const r = acao === "desfazer" ? await api.desfazer(e.id) : await api.restaurar(e.id)
      setAviso(r.resultado)
      carregar()
    } catch (x) { setErro(String(x)) }
  }

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-2">
        <p className="text-sm text-zinc-500">Toda alteração feita pelo app, pelo MCP ou pela linha de comando, inclusive as que falharam.</p>
        <select className="campo !w-48" value={op} onChange={(e) => setOp(e.target.value)}>
          <option value="">todas as operações</option>
          {Object.entries(OPERACOES).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
        </select>
        <input className="campo !w-44" placeholder="buscar…" value={busca} onChange={(e) => setBusca(e.target.value)} />
        <label className="flex items-center gap-1 text-sm"><input type="checkbox" checked={soFalhas} onChange={(e) => setSoFalhas(e.target.checked)} /> só falhas</label>
        <button className="btn ml-auto" onClick={() => carregar()}>Atualizar</button>
      </div>
      {aviso && <p className="rounded-md bg-emerald-100 px-3 py-2 text-sm text-emerald-900 dark:bg-emerald-900/40 dark:text-emerald-200">{aviso}</p>}
      {erro && <p className="rounded-md bg-rose-100 px-3 py-2 text-sm text-rose-900 dark:bg-rose-900/40 dark:text-rose-200">{erro}</p>}
      <div className="overflow-x-auto rounded-lg border border-zinc-200 dark:border-zinc-800">
        <table className="w-full text-sm">
          <thead className="bg-zinc-100 text-left text-xs uppercase text-zinc-500 dark:bg-zinc-900">
            <tr><th className="px-3 py-2">Quando</th><th className="px-3 py-2">Quem</th><th className="px-3 py-2">Operação</th><th className="px-3 py-2">Onde</th><th className="px-3 py-2">O que mudou</th></tr>
          </thead>
          <tbody>
            {lista.filter((e) => (!op || e.operacao === op) && (!soFalhas || e.erro)
              && (!busca.trim() || `${e.alvo} ${e.autor} ${e.mudancas} ${e.detalhe} ${e.erro}`.toLowerCase().includes(busca.trim().toLowerCase()))).map((e) => {
              const m: Record<string, [unknown, unknown]> = e.mudancas ? JSON.parse(e.mudancas) : {}
              return (
                <tr key={e.id} className={`border-t border-zinc-200 align-top dark:border-zinc-800 ${e.erro ? "bg-rose-50 dark:bg-rose-950/40" : ""}`}>
                  <td className="num whitespace-nowrap px-3 py-1.5">{quando(e.quando)}</td>
                  <td className="px-3 py-1.5"><div>{e.autor}</div><div className="text-xs text-zinc-500">{e.origem}</div></td>
                  <td className="px-3 py-1.5">{OPERACOES[e.operacao] ?? e.operacao}</td>
                  <td className="px-3 py-1.5">{e.alvo}</td>
                  <td className="px-3 py-1.5">
                    {Object.entries(m).map(([c, [de, para]]) => (
                      <div key={c}><span className="text-zinc-500">{CAMPOS[c] ?? c}:</span> {valor(c, de)} → <b>{valor(c, para)}</b></div>
                    ))}
                    {motivo(e.detalhe) && <div className="text-xs italic text-zinc-500">{motivo(e.detalhe)}</div>}
                    {e.operacao !== "alterar_ocorrencia" && e.operacao !== "apagar_ocorrencia" && e.operacao !== "criar_ocorrencia" && semMotivo(e.detalhe) && <div className="whitespace-pre-wrap text-xs text-zinc-500">{semMotivo(e.detalhe)}</div>}
                    {e.operacao === "alterar_ocorrencia" && !e.erro && Object.keys(m).length === 0 && <div className="text-xs text-zinc-500">nada mudou</div>}
                    {e.erro && <div className="text-xs text-rose-700 dark:text-rose-300">falhou: {e.erro}</div>}
                    {!e.erro && (
                      <div className="mt-1 flex gap-1">
                        {VERSAO.includes(e.operacao) && (
                          <button className="btn !text-xs" title="Põe o objeto de volta como estava logo depois desta operação" onClick={() => agir(e, "restaurar")}>Restaurar esta versão</button>
                        )}
                        {e.operacao === "apagar_ocorrencia" && e.detalhe.includes("estado: ") && (
                          <button className="btn !text-xs" onClick={() => agir(e, "restaurar")}>Restaurar</button>
                        )}
                        {CRIACOES.includes(e.operacao) && (
                          <button className="btn !text-xs" title="Apaga o que esta operação criou" onClick={() => agir(e, "desfazer")}>Desfazer</button>
                        )}
                      </div>
                    )}
                  </td>
                </tr>
              )
            })}
            {lista.length === 0 && <tr><td colSpan={5} className="px-3 py-6 text-center text-zinc-500">Nada registrado ainda.</td></tr>}
          </tbody>
        </table>
      </div>
      {!fim && lista.length > 0 && <button className="btn" onClick={() => carregar(lista[lista.length - 1].id)}>Mais antigos</button>}
    </div>
  )
}
