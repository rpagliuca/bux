import { useEffect, useMemo, useState } from "react"
import { Bar, BarChart, CartesianGrid, Legend, Line, LineChart, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts"
import { api, mesAtual, reais, somarMes, type Mes, type Series } from "./api"

const CORES = ["#2563eb", "#16a34a", "#f59e0b", "#dc2626", "#7c3aed", "#0891b2", "#db2777", "#65a30d", "#ea580c", "#64748b"]
const PERIODOS = [{ n: 12, r: "12 meses" }, { n: 24, r: "24 meses" }, { n: 36, r: "36 meses" }, { n: 0, r: "Tudo" }]
const compacto = (v: number) => (Math.abs(v) >= 1000 ? `${(v / 1000).toFixed(0)} mil` : v.toFixed(0))
const curto = (conta: string, raiz: string) => conta.startsWith(raiz + ":") ? conta.slice(raiz.length + 1) : conta

function tabela(s: Series | null, raiz: string, max = 8) {
  if (!s?.series) return { linhas: [] as Record<string, number | string>[], chaves: [] as string[] }
  const ordenadas = [...s.series].sort((a, b) => b.total - a.total)
  const principais = ordenadas.slice(0, max)
  const resto = ordenadas.slice(max)
  const chaves = principais.map((x) => curto(x.conta, raiz))
  if (resto.length) chaves.push("outras")
  const linhas = s.periodos.map((p, i) => {
    const l: Record<string, number | string> = { periodo: p.slice(0, 7) }
    principais.forEach((x) => (l[curto(x.conta, raiz)] = Math.round(x.valores[i])))
    if (resto.length) l["outras"] = Math.round(resto.reduce((t, x) => t + x.valores[i], 0))
    return l
  })
  return { linhas, chaves }
}

function Grafico({ titulo, children }: { titulo: string; children: React.ReactNode }) {
  return (
    <section className="rounded-lg border border-zinc-200 bg-white p-3 dark:border-zinc-800 dark:bg-zinc-900">
      <h2 className="mb-2 text-sm font-medium">{titulo}</h2>
      <div className="h-80">{children}</div>
    </section>
  )
}

const dica = { contentStyle: { background: "rgba(24,24,27,.92)", border: "none", borderRadius: 6, color: "#fff", fontSize: 12 }, formatter: (v: unknown) => reais(Number(v)) }

export default function Painel() {
  const [meses, setMeses] = useState(24)
  const [raiz, setRaiz] = useState("despesas")
  const [prof, setProf] = useState(2)
  const [porGrupo, setPorGrupo] = useState<Series | null>(null)
  const [casas, setCasas] = useState<Series | null>(null)
  const [fluxo, setFluxo] = useState<Series | null>(null)
  const [erro, setErro] = useState("")
  const [agenda, setAgenda] = useState<Mes[]>([])

  const inicio = meses ? `-b ${somarMes(mesAtual(), -meses + 1)}` : ""
  useEffect(() => {
    setErro("")
    const falha = (e: unknown) => setErro(String(e))
    api.series(`${raiz} --depth ${prof} -M ${inicio}`).then(setPorGrupo).catch(falha)
    api.series(`despesas:casa --depth 3 -M ${inicio}`).then(setCasas).catch(falha)
    api.series(`despesas receitas passivos --depth 1 -M ${inicio}`).then(setFluxo).catch(falha)
    api.meses(meses ? somarMes(mesAtual(), -meses + 1) : "", somarMes(mesAtual(), 1)).then(setAgenda).catch(falha)
  }, [raiz, prof, inicio])

  const grupos = useMemo(() => tabela(porGrupo, raiz), [porGrupo, raiz])
  const casasT = useMemo(() => tabela(casas, "despesas:casa", 6), [casas])
  const totais = useMemo(() => {
    if (!porGrupo?.series) return []
    return [...porGrupo.series].sort((a, b) => b.total - a.total).slice(0, 15).map((s) => ({ conta: curto(s.conta, raiz), total: Math.round(s.total) }))
  }, [porGrupo, raiz])
  const linhaFluxo = useMemo(() => {
    if (!fluxo?.series) return []
    const de = (n: string) => fluxo.series!.find((s) => s.conta === n)?.valores ?? []
    const d = de("despesas"), p = de("passivos"), r = de("receitas")
    return fluxo.periodos.map((per, i) => ({ periodo: per.slice(0, 7), despesas: Math.round(d[i] ?? 0), "dívidas pagas": Math.round(p[i] ?? 0), receitas: Math.round(-(r[i] ?? 0)) }))
  }, [fluxo])

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-3 text-sm">
        <div className="flex gap-1">
          {PERIODOS.map((p) => (
            <button key={p.n} className={`btn ${meses === p.n ? "!bg-zinc-900 !text-white dark:!bg-zinc-100 dark:!text-zinc-900" : ""}`} onClick={() => setMeses(p.n)}>{p.r}</button>
          ))}
        </div>
        <label className="flex items-center gap-1">Conta
          <input value={raiz} onChange={(e) => setRaiz(e.target.value)} className="w-48 rounded border border-zinc-300 bg-white px-2 py-0.5 dark:border-zinc-700 dark:bg-zinc-900" />
        </label>
        <label className="flex items-center gap-1">Profundidade
          <select value={prof} onChange={(e) => setProf(Number(e.target.value))} className="rounded border border-zinc-300 bg-white px-1 py-0.5 dark:border-zinc-700 dark:bg-zinc-900">
            {[1, 2, 3, 4, 5].map((n) => <option key={n}>{n}</option>)}
          </select>
        </label>
      </div>
      {erro && <p className="rounded-md bg-rose-100 px-3 py-2 text-sm text-rose-900 dark:bg-rose-900/40 dark:text-rose-200">{erro}</p>}

      <Grafico titulo="Agenda: o que é seu por mês (pago e ainda a pagar) e o que terceiros pagaram">
        <ResponsiveContainer>
          <BarChart data={agenda.map((m) => ({ periodo: m.competencia, pago: m.pago / 100, "a pagar e a faturar": m.a_pagar / 100, "outros previstos": (m.previsto - m.pago - m.a_pagar) / 100, terceiros: m.terceiros / 100 }))}>
            <CartesianGrid strokeDasharray="3 3" opacity={0.3} />
            <XAxis dataKey="periodo" fontSize={11} />
            <YAxis tickFormatter={compacto} fontSize={11} />
            <Tooltip {...dica} />
            <Legend />
            <Bar dataKey="pago" stackId="s" fill="#16a34a" />
            <Bar dataKey="a pagar e a faturar" stackId="s" fill="#f59e0b" />
            <Bar dataKey="outros previstos" stackId="s" fill="#a78bfa" />
            <Bar dataKey="terceiros" fill="#0891b2" />
          </BarChart>
        </ResponsiveContainer>
      </Grafico>

      <div className="grid gap-4 lg:grid-cols-2">
        <Grafico titulo={`${raiz} por mês, por grupo`}>
          <ResponsiveContainer>
            <BarChart data={grupos.linhas}>
              <CartesianGrid strokeDasharray="3 3" opacity={0.3} />
              <XAxis dataKey="periodo" fontSize={11} />
              <YAxis tickFormatter={compacto} fontSize={11} width={50} />
              <Tooltip {...dica} />
              <Legend wrapperStyle={{ fontSize: 11 }} />
              {grupos.chaves.map((k, i) => <Bar key={k} dataKey={k} stackId="a" fill={CORES[i % CORES.length]} />)}
            </BarChart>
          </ResponsiveContainer>
        </Grafico>

        <Grafico titulo="Despesas, dívidas pagas e receitas por mês">
          <ResponsiveContainer>
            <LineChart data={linhaFluxo}>
              <CartesianGrid strokeDasharray="3 3" opacity={0.3} />
              <XAxis dataKey="periodo" fontSize={11} />
              <YAxis tickFormatter={compacto} fontSize={11} width={50} />
              <Tooltip {...dica} />
              <Legend wrapperStyle={{ fontSize: 11 }} />
              <Line dataKey="despesas" stroke={CORES[3]} dot={false} strokeWidth={2} />
              <Line dataKey="dívidas pagas" stroke={CORES[4]} dot={false} strokeWidth={2} />
              <Line dataKey="receitas" stroke={CORES[1]} dot={false} strokeWidth={2} />
            </LineChart>
          </ResponsiveContainer>
        </Grafico>

        <Grafico titulo={`Maiores grupos de ${raiz} no período`}>
          <ResponsiveContainer>
            <BarChart data={totais} layout="vertical" margin={{ left: 40 }}>
              <CartesianGrid strokeDasharray="3 3" opacity={0.3} />
              <XAxis type="number" tickFormatter={compacto} fontSize={11} />
              <YAxis type="category" dataKey="conta" width={170} fontSize={11} />
              <Tooltip {...dica} />
              <Bar dataKey="total" fill={CORES[0]} />
            </BarChart>
          </ResponsiveContainer>
        </Grafico>

        <Grafico titulo="Casas por cidade (despesas:casa)">
          <ResponsiveContainer>
            <BarChart data={casasT.linhas}>
              <CartesianGrid strokeDasharray="3 3" opacity={0.3} />
              <XAxis dataKey="periodo" fontSize={11} />
              <YAxis tickFormatter={compacto} fontSize={11} width={50} />
              <Tooltip {...dica} />
              <Legend wrapperStyle={{ fontSize: 11 }} />
              {casasT.chaves.map((k, i) => <Bar key={k} dataKey={k} fill={CORES[i % CORES.length]} />)}
            </BarChart>
          </ResponsiveContainer>
        </Grafico>
      </div>
      <p className="text-xs text-zinc-500">Os valores vêm do hledger (balance mensal). Clique em Relatórios para a tabela completa de qualquer consulta.</p>
    </div>
  )
}
