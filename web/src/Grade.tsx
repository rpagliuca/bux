import { useCallback, useEffect, useMemo, useState } from "react"
import { api, centavos, mesAtual, nomeMes, somarMes, STATUS, type Conta, type Ocorrencia } from "./api"
import { EditarOcorrencia, LancarConta } from "./Edicao"

// Cor de fundo por status (como a planilha): só o estado tem cor.
const FUNDO: Record<string, string> = {
  a_faturar: "bg-sky-100 dark:bg-sky-900/40", a_pagar: "bg-amber-100 dark:bg-amber-900/40", pago: "bg-emerald-50 dark:bg-emerald-900/30",
  pago_por_terceiro: "bg-sky-50 dark:bg-sky-900/30", previsao: "bg-violet-50 dark:bg-violet-900/30",
  desconhecido: "bg-rose-100 dark:bg-rose-900/40", em_cancelamento: "bg-orange-100 dark:bg-orange-900/40",
  em_contratacao: "bg-teal-50 dark:bg-teal-900/30", sem_consumo: "text-zinc-400", cancelado: "text-zinc-300 line-through dark:text-zinc-600", fora_do_controle: "text-zinc-300 dark:text-zinc-600",
}

/** Grade conta × mês, como a planilha de onde o bux veio. Clique numa célula para editar. */
export default function Grade() {
  const [fim, setFim] = useState(somarMes(mesAtual(), 1))
  const [n, setN] = useState(12)
  const [lista, setLista] = useState<Ocorrencia[]>([])
  const [busca, setBusca] = useState("")
  const [soComAPagar, setSoComAPagar] = useState(false)
  const [editando, setEditando] = useState<Ocorrencia | null>(null)
  const [lancar, setLancar] = useState<{ mes: string; contaId: number } | null>(null)
  const [erro, setErro] = useState("")
  const inicio = somarMes(fim, -n + 1)
  // Mais recente à esquerda (como a planilha): o mês atual fica à vista e o passado vai para o scroll.
  const meses = useMemo(() => Array.from({ length: n }, (_, i) => somarMes(fim, -i)), [fim, n])
  const [contas, setContas] = useState<Map<number, Conta>>(new Map())
  useEffect(() => { api.contas().then((l) => setContas(new Map(l.map((c) => [c.id, c])))).catch(() => {}) }, [])

  const carregar = useCallback(() => {
    api.ocorrencias({ de: inicio, ate: fim }).then(setLista).catch((e) => setErro(String(e)))
  }, [inicio, fim])
  useEffect(carregar, [carregar])

  const linhas = useMemo(() => {
    const por = new Map<string, Map<string, Ocorrencia>>()
    for (const o of lista) {
      if (!por.has(o.conta)) por.set(o.conta, new Map())
      por.get(o.conta)!.set(o.competencia, o)
    }
    const b = busca.trim().toLowerCase()
    return [...por.entries()]
      .filter(([conta, m]) => (!b || conta.toLowerCase().includes(b)) && (!soComAPagar || [...m.values()].some((o) => o.status === "a_pagar" || o.status === "a_faturar")))
      .filter(([, m]) => [...m.values()].some((o) => !["cancelado", "fora_do_controle"].includes(o.status)))
      .sort((a, b) => {
        // Como a planilha: pela data alvo, depois vencimento, depois a ordem interna da conta.
        const ca = contas.get([...a[1].values()][0].conta_id), cb = contas.get([...b[1].values()][0].conta_id)
        const alvo = (c?: Conta) => c?.dia_alvo ?? c?.dia_vencimento ?? 99
        return alvo(ca) - alvo(cb) || (ca?.dia_vencimento ?? 99) - (cb?.dia_vencimento ?? 99) || (ca?.ordem ?? 0) - (cb?.ordem ?? 0) || a[0].localeCompare(b[0])
      })
  }, [lista, busca, soComAPagar, contas])

  function baixarCSV() {
    const q = (v: string) => `"${v.replace(/"/g, '""')}"`
    const linhasCSV = [["conta", ...meses.flatMap((m) => [m, `${m} status`])].map(q).join(",")]
    for (const [conta, m] of linhas) {
      linhasCSV.push([q(conta), ...meses.flatMap((c) => {
        const o = m.get(c)
        return [o?.valor_centavos != null ? (o.valor_centavos / 100).toFixed(2) : "", o ? q(STATUS[o.status]?.rotulo ?? o.status) : ""]
      })].join(","))
    }
    const url = URL.createObjectURL(new Blob(["\ufeff" + linhasCSV.join("\n")], { type: "text/csv" }))
    Object.assign(document.createElement("a"), { href: url, download: `bux-grade-${inicio}-a-${fim}.csv` }).click()
    URL.revokeObjectURL(url)
  }

  const total = (c: string) => lista.filter((o) => o.competencia === c && !["pago_por_terceiro", "cancelado", "sem_consumo", "fora_do_controle"].includes(o.status))
    .reduce((s, o) => s + (o.valor_centavos ?? 0), 0)

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-2">
        <button className="btn" onClick={() => setFim(somarMes(fim, n))} title="Meses mais novos">←</button>
        <span className="text-sm">{nomeMes(fim)} a {nomeMes(inicio)}</span>
        <button className="btn" onClick={() => setFim(somarMes(fim, -n))} title="Meses mais antigos">→</button>
        <button className="btn" onClick={() => setFim(somarMes(mesAtual(), 1))}>Hoje</button>
        <select className="campo !w-32" value={n} onChange={(e) => setN(Number(e.target.value))}>
          {[6, 12, 18, 24].map((x) => <option key={x} value={x}>{x} meses</option>)}
        </select>
        <input value={busca} onChange={(e) => setBusca(e.target.value)} placeholder="buscar conta…" className="campo !w-44" />
        <button className="btn" onClick={baixarCSV} title="A grade visível em CSV (valores em reais e status)">CSV</button>
        <label className="flex items-center gap-1 text-sm"><input type="checkbox" checked={soComAPagar} onChange={(e) => setSoComAPagar(e.target.checked)} /> só com algo a pagar</label>
      </div>
      <div className="flex flex-wrap gap-2 text-xs">
        {Object.entries(STATUS).map(([k, v]) => <span key={k} className={`rounded px-1.5 py-0.5 ${FUNDO[k] ?? ""}`}>{v.rotulo}</span>)}
      </div>
      {erro && <p className="text-sm text-rose-600">{erro}</p>}
      <div className="max-h-[75vh] overflow-auto rounded-lg border border-zinc-200 dark:border-zinc-800">
        <table className="text-xs">
          <thead className="sticky top-0 z-10 bg-zinc-100 dark:bg-zinc-900">
            <tr>
              <th className="sticky left-0 bg-zinc-100 px-2 py-1.5 text-left dark:bg-zinc-900">Conta</th>
              <th className="px-2 py-1.5 text-right font-medium" title="Dia alvo / dia de vencimento">Dia</th>
              {meses.map((m) => <th key={m} className={`px-2 py-1.5 text-right font-medium ${m === mesAtual() ? "bg-amber-200 dark:bg-amber-800" : ""}`}>{nomeMes(m).replace(" de ", "/")}</th>)}
              <th className="px-2 py-1.5 text-right font-medium" title="Média dos meses com valor no período">Média</th>
              <th className="px-2 py-1.5 text-right font-medium" title="Soma do período, sem pago por terceiro, sem consumo e cancelado">Total</th>
            </tr>
          </thead>
          <tbody>
            {linhas.map(([conta, m]) => (
              <tr key={conta} className="border-t border-zinc-200 dark:border-zinc-800">
                <td className="sticky left-0 max-w-56 truncate bg-white px-2 py-1 dark:bg-zinc-950" title={conta}>{conta}</td>
                {(() => { const c = contas.get([...m.values()][0].conta_id); return <td className="num whitespace-nowrap px-2 py-1 text-right text-zinc-500">{c?.dia_alvo ?? "–"}/{c?.dia_vencimento ?? "–"}</td> })()}
                {meses.map((c) => {
                  const o = m.get(c)
                  return (
                    <td key={c} className={`num cursor-pointer whitespace-nowrap px-2 py-1 text-right hover:outline hover:outline-1 ${o ? FUNDO[o.status] ?? "" : ""} ${o && o.conta_teto != null && o.valor_centavos != null && o.valor_centavos > o.conta_teto ? "font-bold text-rose-700 dark:text-rose-300" : ""}`}
                      title={o ? `${STATUS[o.status]?.rotulo ?? o.status}${o.pagador ? " · " + o.pagador : ""}${o.observacao ? " · " + o.observacao : ""}` : "sem lançamento: clique para lançar"}
                      onClick={() => (o ? setEditando(o) : setLancar({ mes: c, contaId: [...m.values()][0].conta_id }))}>
                      {o ? (o.valor_centavos != null ? centavos(o.valor_centavos).replace("R$", "").trim() : "·") : ""}
                    </td>
                  )
                })}
                {(() => {
                  const vals = [...m.values()].filter((o) => o.valor_centavos != null && !["pago_por_terceiro", "cancelado", "sem_consumo", "fora_do_controle"].includes(o.status)).map((o) => o.valor_centavos!)
                  const soma = vals.reduce((t, v) => t + v, 0)
                  return <>
                    <td className="num whitespace-nowrap px-2 py-1 text-right text-zinc-500">{vals.length ? centavos(Math.round(soma / vals.length)).replace("R$", "").trim() : ""}</td>
                    <td className="num whitespace-nowrap px-2 py-1 text-right font-medium">{soma ? centavos(soma).replace("R$", "").trim() : ""}</td>
                  </>
                })()}
              </tr>
            ))}
          </tbody>
          <tfoot className="sticky bottom-0 bg-zinc-100 font-medium dark:bg-zinc-900">
            <tr>
              <td className="sticky left-0 bg-zinc-100 px-2 py-1.5 dark:bg-zinc-900" title="Sem pago por terceiro, sem consumo e cancelado">Total seu</td>
              <td></td>
              {meses.map((c) => <td key={c} className="num whitespace-nowrap px-2 py-1.5 text-right">{centavos(total(c)).replace("R$", "").trim()}</td>)}
              <td className="num whitespace-nowrap px-2 py-1.5 text-right">{centavos(Math.round(meses.reduce((t, c) => t + total(c), 0) / meses.length)).replace("R$", "").trim()}</td>
              <td className="num whitespace-nowrap px-2 py-1.5 text-right">{centavos(meses.reduce((t, c) => t + total(c), 0)).replace("R$", "").trim()}</td>
            </tr>
          </tfoot>
        </table>
      </div>
      <p className="text-xs text-zinc-500">{linhas.length} contas. Clique numa célula para editar, ou numa vazia para lançar aquela conta naquele mês. Em vermelho: acima do teto.</p>
      {lancar && <LancarConta mes={lancar.mes} contaId={lancar.contaId} existentes={new Set()} fechar={() => setLancar(null)} criado={() => carregar()} />}
      {editando && <EditarOcorrencia o={editando} fechar={() => setEditando(null)} salvo={() => carregar()} />}
    </div>
  )
}
