import { useEffect, useState } from "react"
import { api, lerValor } from "./api"
import { ContasHledger } from "./Edicao"

const ATALHOS = [
  { r: "Resultado anual", c: "is", a: "-Y --depth 3" },
  { r: "Resultado mensal (12m)", c: "is", a: "-M --depth 2 -b -12months" },
  { r: "Balanço", c: "bs", a: "--depth 3" },
  { r: "Despesas por mês", c: "bal", a: "despesas --depth 3 -M -b -12months -T -A" },
  { r: "Casa: SP × SFS por ano", c: "bal", a: "despesas:casa --depth 3 -Y" },
  { r: "Cartões pagos por mês", c: "bal", a: "passivos:cartões -M -b -12months -T" },
  { r: "Últimos lançamentos", c: "reg", a: "-b -2months" },
  { r: "Por imóvel (tag)", c: "bal", a: "despesas:casa --pivot imovel -Y" },
  { r: "Estatísticas", c: "stats", a: "" },
  { r: "Contas", c: "accounts", a: "--tree" },
]
const COMANDOS = ["bal", "is", "bs", "cf", "reg", "aregister", "print", "accounts", "stats", "payees", "tags", "activity", "check"]

export default function Relatorios() {
  const [comando, setComando] = useState("is")
  const [args, setArgs] = useState("-Y --depth 3")
  const [saida, setSaida] = useState("")
  const [erro, setErro] = useState("")
  const [carregando, setCarregando] = useState(false)

  async function rodar(c = comando, a = args) {
    setErro("")
    setCarregando(true)
    try {
      setSaida((await api.relatorio(c, a)).saida)
    } catch (e) {
      setErro(String(e))
    } finally {
      setCarregando(false)
    }
  }
  useEffect(() => { rodar() }, []) // eslint-disable-line react-hooks/exhaustive-deps

  // Relatórios favoritos, guardados neste navegador.
  const [favs, setFavs] = useState<{ r: string; c: string; a: string }[]>(() => JSON.parse(localStorage.getItem("bux:favoritos") ?? "[]"))
  const guardarFavs = (l: typeof favs) => { setFavs(l); localStorage.setItem("bux:favoritos", JSON.stringify(l)) }
  function favoritar() {
    const r = prompt("Nome do relatório", `${comando} ${args}`.trim())
    if (r) guardarFavs([...favs.filter((f) => f.r !== r), { r, c: comando, a: args }])
  }
  async function baixarCSV() {
    try {
      const { saida } = await api.relatorio(comando, `${args} -O csv`)
      const url = URL.createObjectURL(new Blob([saida], { type: "text/csv" }))
      Object.assign(document.createElement("a"), { href: url, download: `hledger-${comando}.csv` }).click()
      URL.revokeObjectURL(url)
    } catch (e) { setErro(String(e)) }
  }
  const [transacao, setTransacao] = useState(false)

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap gap-1">
        {ATALHOS.map((x) => (
          <button key={x.r} className="btn" onClick={() => { setComando(x.c); setArgs(x.a); rodar(x.c, x.a) }}>{x.r}</button>
        ))}
        {favs.map((x) => (
          <span key={x.r} className="inline-flex">
            <button className="btn !rounded-r-none" title={`${x.c} ${x.a}`} onClick={() => { setComando(x.c); setArgs(x.a); rodar(x.c, x.a) }}>★ {x.r}</button>
            <button className="btn !rounded-l-none !border-l-0" title="Remover dos favoritos" onClick={() => guardarFavs(favs.filter((f) => f.r !== x.r))}>×</button>
          </span>
        ))}
      </div>
      <form className="flex flex-wrap items-center gap-2" onSubmit={(e) => { e.preventDefault(); rodar() }}>
        <span className="font-mono text-sm text-zinc-500">hledger</span>
        <select value={comando} onChange={(e) => setComando(e.target.value)} className="rounded border border-zinc-300 bg-white px-1 py-1 font-mono text-sm dark:border-zinc-700 dark:bg-zinc-900">
          {COMANDOS.map((c) => <option key={c}>{c}</option>)}
        </select>
        <input value={args} onChange={(e) => setArgs(e.target.value)} placeholder="consulta e opções, como despesas --depth 2 -M"
          className="min-w-80 flex-1 rounded border border-zinc-300 bg-white px-2 py-1 font-mono text-sm dark:border-zinc-700 dark:bg-zinc-900" />
        <button className="btn" type="submit">{carregando ? "…" : "Rodar"}</button>
        <button className="btn" type="button" onClick={favoritar} title="Guardar este relatório nos favoritos">★</button>
        <button className="btn" type="button" onClick={baixarCSV} title="Mesmo relatório em CSV (-O csv)">CSV</button>
        <button className="btn" type="button" onClick={() => setTransacao(!transacao)}>+ Transação</button>
      </form>
      {transacao && <NovaTransacao fechar={() => setTransacao(false)} gravada={() => rodar()} />}
      {erro && <pre className="whitespace-pre-wrap rounded-md bg-rose-100 px-3 py-2 text-sm text-rose-900 dark:bg-rose-900/40 dark:text-rose-200">{erro}</pre>}
      <pre className="num overflow-x-auto rounded-lg border border-zinc-200 bg-white p-3 font-mono text-xs leading-5 dark:border-zinc-800 dark:bg-zinc-900">{saida}</pre>
    </div>
  )
}

/** Transação livre do hledger: transferência, ativo, saldo inicial, ajuste. Vai para manual.journal. */
function NovaTransacao({ fechar, gravada }: { fechar: () => void; gravada: () => void }) {
  const [data, setData] = useState(new Date().toISOString().slice(0, 10))
  const [descricao, setDescricao] = useState("")
  const [linhas, setLinhas] = useState([{ conta: "", valor: "" }, { conta: "", valor: "" }])
  const [erro, setErro] = useState("")
  const [ok, setOk] = useState("")
  const soma = linhas.reduce((t, l) => t + (lerValor(l.valor) ?? 0), 0)
  const muda = (i: number, k: "conta" | "valor", v: string) => setLinhas(linhas.map((l, j) => (j === i ? { ...l, [k]: v } : l)))
  async function gravar() {
    setErro(""); setOk("")
    const lancamentos = linhas.filter((l) => l.conta.trim()).map((l) => ({ conta: l.conta.trim(), valor_centavos: l.valor.trim() ? lerValor(l.valor) : undefined }))
    if (lancamentos.some((l) => l.valor_centavos === null)) return setErro("valor inválido")
    try {
      const r = await api.lancarTransacao({ data, descricao, lancamentos })
      setOk(r.texto); setDescricao(""); setLinhas([{ conta: "", valor: "" }, { conta: "", valor: "" }])
      gravada()
    } catch (e) { setErro(String(e)) }
  }
  return (
    <div className="space-y-2 rounded-lg border border-zinc-200 p-3 dark:border-zinc-800">
      <p className="text-xs text-zinc-500">Transação livre (transferência entre contas, compra de ativo, saldo inicial, ajuste), gravada em manual.journal e conferida pelo hledger. Valores somam zero, ou deixe uma conta sem valor. Despesa negativa = crédito (ex.: -100 em ativos:banco).</p>
      <div className="flex flex-wrap gap-2">
        <input type="date" className="campo !w-40" value={data} onChange={(e) => setData(e.target.value)} />
        <input className="campo flex-1" placeholder="descrição" value={descricao} onChange={(e) => setDescricao(e.target.value)} />
      </div>
      {linhas.map((l, i) => (
        <div key={i} className="flex gap-2">
          <input className="campo flex-1 font-mono" list="contas-hledger" placeholder="conta" value={l.conta} onChange={(e) => muda(i, "conta", e.target.value)} />
          <input className="campo num !w-36" placeholder="valor (vazio = resto)" value={l.valor} onChange={(e) => muda(i, "valor", e.target.value)} />
        </div>
      ))}
      <div className="flex flex-wrap items-center gap-2">
        <button className="btn" onClick={() => setLinhas([...linhas, { conta: "", valor: "" }])}>+ linha</button>
        <span className="num text-xs text-zinc-500">soma: {(soma / 100).toFixed(2).replace(".", ",")}</span>
        <button className="btn ml-auto !bg-zinc-900 !text-white dark:!bg-zinc-100 dark:!text-zinc-900" onClick={gravar}>Gravar</button>
        <button className="btn" onClick={fechar}>Fechar</button>
      </div>
      {erro && <p className="whitespace-pre-wrap text-sm text-rose-600">{erro}</p>}
      {ok && <pre className="text-xs text-emerald-700 dark:text-emerald-300">gravado:{ok}</pre>}
      <ContasHledger />
    </div>
  )
}
