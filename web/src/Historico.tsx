import { useCallback, useEffect, useState } from "react"
import { api, centavos, STATUS, type Evento, type Plano } from "./api"

const OPERACOES: Record<string, string> = {
  alterar_ocorrencia: "Alterou conta do mês",
  gerar_mes: "Gerou agenda",
  desfazer_geracao: "Apagou agenda gerada",
  ativar_conta: "Ativou/desativou conta",
  importar_extrato: "Importou extrato",
  simular_extrato: "Simulou extrato",
  importar_planilha: "Importou planilha",
  criar_ocorrencia: "Lançou conta no mês",
  apagar_ocorrencia: "Apagou conta do mês",
  restaurar_ocorrencia: "Recriou conta do mês",
  criar_conta: "Criou conta",
  alterar_conta: "Alterou conta",
  apagar_conta: "Apagou conta",
  restaurar_conta: "Recriou conta",
  lancar_transacao: "Lançou transação",
  remover_transacao: "Removeu transação",
  restaurar_arquivo: "Restaurou arquivo",
  voltar_ao_ponto: "Voltou tudo a um ponto",
}
const CAMPOS: Record<string, string> = {
  status: "status", valor_centavos: "valor", pago_em: "pago em", pagador: "quem paga",
  contrapartida: "contrapartida", observacao: "obs.", ativa: "ativa", vencimento: "vencimento", data_alvo: "data alvo",
  nome: "nome", conta_hledger: "hledger", dia_vencimento: "dia vcto", dia_alvo: "dia alvo", tags: "tags", observacoes: "obs.",
  teto_centavos: "teto",
}
const ACOES: Record<string, string> = { alterar: "altera", apagar: "apaga", recriar: "recria" }

function valor(campo: string, v: unknown): string {
  if (v == null || v === "") return "vazio"
  if (campo === "status") return STATUS[String(v)]?.rotulo ?? String(v)
  if (campo === "valor_centavos" || campo === "teto_centavos") return centavos(Number(v))
  return String(v)
}

const quando = (s: string) => new Date(s).toLocaleString("pt-BR", { dateStyle: "short", timeStyle: "medium" })

// O evento mexeu num objeto só? Então tem "restaurar esta versão" (versão de objeto).
function umObjeto(e: Evento): boolean {
  return !e.erro && e.objetos === 1
}

// A primeira linha do detalhe diz por que a operação aconteceu, quando veio de uma restauração.
function motivo(d: string) {
  const l = d.split("\n")[0]
  return /^(restaurou a versão|voltou tudo ao ponto)/.test(l) ? l : ""
}
function semMotivo(e: Evento) {
  let d = motivo(e.detalhe) ? e.detalhe.split("\n").slice(1).join("\n") : e.detalhe
  d = d.replace(/(^|\n)estado: .*/s, "")
  if (e.operacao === "voltar_ao_ponto") d = d.replace(/^reverter: voltar ao evento \d+\n?/, "").replace(/: \[.*$/s, "")
  if (["alterar_ocorrencia", "criar_ocorrencia"].includes(e.operacao)) d = d.replace(/(^|\n)pedido: .*/s, "")
  return d.trim()
}

// Para reverter uma volta: o evento logo antes dela.
function antesDaVolta(e: Evento): number | null {
  const m = /^reverter: voltar ao evento (\d+)/.exec(e.detalhe)
  return e.operacao === "voltar_ao_ponto" && !e.erro && m ? Number(m[1]) : null
}

// Datetime-local de agora menos n minutos.
function haMinutos(n: number) {
  const d = new Date(Date.now() - n * 60000 - new Date().getTimezoneOffset() * 60000)
  return d.toISOString().slice(0, 16)
}

export default function Historico() {
  const [lista, setLista] = useState<Evento[]>([])
  const [erro, setErro] = useState("")
  const [aviso, setAviso] = useState("")
  const [fim, setFim] = useState(false)
  const [op, setOp] = useState("")
  const [busca, setBusca] = useState("")
  const [soFalhas, setSoFalhas] = useState(false)
  const [momento, setMomento] = useState(haMinutos(30))
  const [plano, setPlano] = useState<{ alvo: { evento?: number; quando?: string }; p: Plano } | null>(null)

  const carregar = useCallback((antes?: number) => {
    api.historico(antes ? { antes: String(antes), limite: "200" } : { limite: "200" })
      .then((l) => { setLista((x) => (antes ? [...x, ...l] : l)); setFim(l.length < 200) })
      .catch((e) => setErro(String(e)))
  }, [])
  useEffect(() => carregar(), [carregar])

  async function restaurar(e: Evento) {
    if (!confirm(`Pôr ${e.alvo} como estava logo depois desta operação? Vira uma operação nova; nada se perde.`)) return
    try {
      setErro("")
      setAviso((await api.restaurar(e.id)).resultado)
      carregar()
    } catch (x) { setErro(String(x)) }
  }

  async function verPonto(alvo: { evento?: number; quando?: string }) {
    try {
      setErro(""); setAviso("")
      setPlano({ alvo, p: await api.voltarAoPonto(alvo, true) })
    } catch (x) { setErro(String(x)) }
  }

  async function confirmarPonto() {
    if (!plano) return
    try {
      const p = await api.voltarAoPonto(plano.alvo, false)
      setAviso(`Pronto: ${p.itens.length} mudança(s). Se precisar, use “Reverter esta volta” na linha nova do histórico.`)
      setPlano(null)
      carregar()
    } catch (x) { setErro(String(x)) }
  }

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-2">
        <p className="text-sm text-zinc-500">Toda alteração feita pelo app, pelo MCP ou pela linha de comando, inclusive as que falharam. Nada se desfaz: restaura-se uma versão.</p>
        <select className="campo !w-48" value={op} onChange={(e) => setOp(e.target.value)}>
          <option value="">todas as operações</option>
          {Object.entries(OPERACOES).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
        </select>
        <input className="campo !w-44" placeholder="buscar…" value={busca} onChange={(e) => setBusca(e.target.value)} />
        <label className="flex items-center gap-1 text-sm"><input type="checkbox" checked={soFalhas} onChange={(e) => setSoFalhas(e.target.checked)} /> só falhas</label>
        <button className="btn ml-auto" onClick={() => carregar()}>Atualizar</button>
      </div>
      <div className="flex flex-wrap items-center gap-2 rounded-lg border border-zinc-200 px-3 py-2 text-sm dark:border-zinc-800">
        <span className="font-medium">Voltar tudo para</span>
        <input type="datetime-local" className="campo !w-52" value={momento} onChange={(e) => setMomento(e.target.value)} />
        {[30, 60, 24 * 60].map((n) => (
          <button key={n} className="btn !text-xs" onClick={() => setMomento(haMinutos(n))}>{n < 60 ? `${n} min atrás` : n === 60 ? "1 h atrás" : "ontem"}</button>
        ))}
        <button className="btn" onClick={() => verPonto({ quando: new Date(momento).toISOString() })}>Ver o que muda</button>
        <span className="text-xs text-zinc-500">Tudo o que mudou depois desse momento volta como estava. Cada mudança entra no histórico como ação nova, e a volta inteira pode ser revertida.</span>
      </div>
      {plano && (
        <div className="space-y-2 rounded-lg border border-amber-300 bg-amber-50 px-3 py-2 text-sm dark:border-amber-800 dark:bg-amber-950/40">
          <div className="font-medium">
            Voltar tudo ao estado {plano.p.evento ? `logo depois do evento ${plano.p.evento} (${quando(plano.p.quando)})` : "de antes de qualquer evento"}: {plano.p.itens.length} mudança(s)
          </div>
          {plano.p.itens.map((it) => (
            <div key={it.ref}>
              <b>{ACOES[it.acao]}</b> {it.alvo}
              {it.acao === "alterar" && it.mudancas && Object.entries(it.mudancas).map(([c, [de, para]]) => (
                <span key={c} className="ml-2 text-zinc-600 dark:text-zinc-400">{CAMPOS[c] ?? c}: {valor(c, de)} → <b>{valor(c, para)}</b></span>
              ))}
            </div>
          ))}
          {plano.p.itens.length === 0 && <div className="text-zinc-500">Nada a mudar: já está assim.</div>}
          {plano.p.bloqueios.length > 0 && (
            <div className="text-rose-700 dark:text-rose-300">
              Não dá para voltar a esse ponto pelo bux:
              <ul className="list-disc pl-5">{plano.p.bloqueios.map((b) => <li key={b}>{b}</li>)}</ul>
            </div>
          )}
          <div className="flex gap-2">
            {plano.p.itens.length > 0 && plano.p.bloqueios.length === 0 && (
              <button className="btn !bg-zinc-900 !text-white dark:!bg-zinc-100 dark:!text-zinc-900" onClick={confirmarPonto}>Confirmar</button>
            )}
            <button className="btn" onClick={() => setPlano(null)}>Fechar</button>
          </div>
        </div>
      )}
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
              const d = semMotivo(e)
              return (
                <tr key={e.id} className={`border-t border-zinc-200 align-top dark:border-zinc-800 ${e.erro ? "bg-rose-50 dark:bg-rose-950/40" : ""}`}>
                  <td className="num whitespace-nowrap px-3 py-1.5">{quando(e.quando)}<div className="text-xs text-zinc-400">evento {e.id}</div></td>
                  <td className="px-3 py-1.5"><div>{e.autor}</div><div className="text-xs text-zinc-500">{e.origem}</div></td>
                  <td className="px-3 py-1.5">{OPERACOES[e.operacao] ?? e.operacao}</td>
                  <td className="px-3 py-1.5">{e.alvo}</td>
                  <td className="px-3 py-1.5">
                    {Object.entries(m).map(([c, [de, para]]) => (
                      <div key={c}><span className="text-zinc-500">{CAMPOS[c] ?? c}:</span> {valor(c, de)} → <b>{valor(c, para)}</b></div>
                    ))}
                    {motivo(e.detalhe) && <div className="text-xs italic text-zinc-500">{motivo(e.detalhe)}</div>}
                    {d && <div className="whitespace-pre-wrap text-xs text-zinc-500">{d}</div>}
                    {e.operacao === "alterar_ocorrencia" && !e.erro && Object.keys(m).length === 0 && <div className="text-xs text-zinc-500">nada mudou</div>}
                    {e.erro && <div className="text-xs text-rose-700 dark:text-rose-300">falhou: {e.erro}</div>}
                    <div className="mt-1 flex gap-1">
                      {umObjeto(e) && (
                        <button className="btn !text-xs" title="Versão de objeto: põe só este objeto como estava logo depois desta operação" onClick={() => restaurar(e)}>Restaurar esta versão</button>
                      )}
                      {antesDaVolta(e) != null && (
                        <button className="btn !text-xs" title="Põe tudo como estava antes desta volta (também é uma ação nova, que pode ser revertida)" onClick={() => verPonto({ evento: antesDaVolta(e)! })}>Reverter esta volta</button>
                      )}
                      <button className="btn !text-xs" title="Versão global: põe tudo como estava logo depois desta operação" onClick={() => verPonto({ evento: e.id })}>Voltar tudo a este ponto</button>
                    </div>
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
