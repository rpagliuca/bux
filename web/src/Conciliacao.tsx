import { useEffect, useState } from "react"
import { api, reais, somarMes, mesAtual } from "./api"

type Lanc = { data: string; descricao: string; valor: number }
type Res = { pares: { agenda: Lanc; extrato: Lanc }[] | null; so_na_agenda: Lanc[] | null; so_no_extrato: Lanc[] | null; saldo_a_conciliar: number }

function Lista({ titulo, itens, dica }: { titulo: string; itens: Lanc[]; dica: string }) {
  return (
    <section className="rounded-lg border border-zinc-200 bg-white p-3 dark:border-zinc-800 dark:bg-zinc-900">
      <h2 className="text-sm font-medium">{titulo} ({itens.length})</h2>
      <p className="mb-2 text-xs text-zinc-500">{dica}</p>
      <table className="w-full text-sm"><tbody>
        {itens.map((l, i) => (
          <tr key={i} className="border-t border-zinc-100 dark:border-zinc-800">
            <td className="num py-1 pr-2 text-zinc-500">{l.data}</td><td className="py-1">{l.descricao}</td>
            <td className="num py-1 text-right">{reais(Math.abs(l.valor))}</td>
          </tr>
        ))}
      </tbody></table>
    </section>
  )
}

export default function Conciliacao() {
  const [desde, setDesde] = useState(`${somarMes(mesAtual(), -2)}-01`)
  const [res, setRes] = useState<Res | null>(null)
  const [erro, setErro] = useState("")
  const [corte, setCorte] = useState(`${mesAtual()}-01`)
  const [msg, setMsg] = useState("")
  const [recarregar, setRecarregar] = useState(0)
  async function baixar() {
    if (!confirm(`Zerar o saldo de "ativos:a conciliar" acumulado antes de ${corte.split("-").reverse().join("/")}? Grava uma transação em manual.journal contra "patrimônio:pagamentos sem extrato" (dá para apagar lá).`)) return
    setErro(""); setMsg("")
    try { setMsg((await api.baixarAConciliar(corte)).texto); setRecarregar((n) => n + 1) } catch (e) { setErro(String(e)) }
  }
  useEffect(() => {
    fetch(`/api/conciliacao?desde=${desde}`).then(async (r) => {
      const c = await r.json()
      if (!r.ok) throw new Error(c.erro)
      setRes(c)
    }).catch((e) => setErro(String(e)))
  }, [desde, recarregar])
  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-3 text-sm">
        <label className="flex items-center gap-1">Desde
          <input type="date" value={desde} onChange={(e) => setDesde(e.target.value)} className="rounded border border-zinc-300 bg-white px-1 py-0.5 dark:border-zinc-700 dark:bg-zinc-900" />
        </label>
        {res && <span>Saldo em <code>ativos:a conciliar</code>: <b className="num">{reais(res.saldo_a_conciliar)}</b> · {res.pares?.length ?? 0} pares</span>}
      </div>
      <div className="flex flex-wrap items-center gap-2 rounded-lg border border-zinc-200 p-2 text-sm dark:border-zinc-800">
        <span className="text-zinc-500">Pagamentos de antes de haver extratos nunca vão parear e deixam o saldo de “a conciliar” sem sentido. Dar baixa no que veio antes de</span>
        <input type="date" className="campo !w-40" value={corte} onChange={(e) => setCorte(e.target.value)} />
        <button className="btn" onClick={baixar}>Dar baixa</button>
      </div>
      {msg && <pre className="text-xs text-emerald-700 dark:text-emerald-300">gravado:{msg}</pre>}
      {erro && <p className="text-sm text-rose-600">{erro}</p>}
      {res && (
        <div className="grid gap-4 lg:grid-cols-2">
          <Lista titulo="Só na agenda" itens={res.so_na_agenda ?? []} dica="Pagamento marcado no bux sem lançamento de extrato com o mesmo valor (falta importar o extrato, ou foi pago por outro meio)." />
          <Lista titulo="Só no extrato" itens={res.so_no_extrato ?? []} dica="Saída do extrato sem conta na agenda: classifique nas regras ou crie a conta recorrente." />
        </div>
      )}
    </div>
  )
}
