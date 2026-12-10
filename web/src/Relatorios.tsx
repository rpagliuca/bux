import { useEffect, useState } from "react"
import { api } from "./api"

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

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap gap-1">
        {ATALHOS.map((x) => (
          <button key={x.r} className="btn" onClick={() => { setComando(x.c); setArgs(x.a); rodar(x.c, x.a) }}>{x.r}</button>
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
      </form>
      {erro && <pre className="whitespace-pre-wrap rounded-md bg-rose-100 px-3 py-2 text-sm text-rose-900 dark:bg-rose-900/40 dark:text-rose-200">{erro}</pre>}
      <pre className="num overflow-x-auto rounded-lg border border-zinc-200 bg-white p-3 font-mono text-xs leading-5 dark:border-zinc-800 dark:bg-zinc-900">{saida}</pre>
    </div>
  )
}
