import { useEffect, useState } from "react"
import { api, type Conta } from "./api"

export default function Contas() {
  const [contas, setContas] = useState<Conta[]>([])
  const [todas, setTodas] = useState(false)
  const [erro, setErro] = useState("")
  useEffect(() => { api.contas().then(setContas).catch((e) => setErro(String(e))) }, [])

  async function alternar(c: Conta) {
    try {
      await api.ativarConta(c.id, !c.ativa)
      setContas((l) => l.map((x) => (x.id === c.id ? { ...x, ativa: !x.ativa } : x)))
    } catch (e) {
      setErro(String(e))
    }
  }
  const visiveis = contas.filter((c) => todas || c.ativa)
  return (
    <div className="space-y-3">
      <label className="flex items-center gap-2 text-sm">
        <input type="checkbox" checked={todas} onChange={(e) => setTodas(e.target.checked)} /> mostrar inativas ({contas.filter((c) => !c.ativa).length})
      </label>
      {erro && <p className="text-sm text-rose-600">{erro}</p>}
      <div className="overflow-x-auto rounded-lg border border-zinc-200 dark:border-zinc-800">
        <table className="w-full text-sm">
          <thead className="bg-zinc-100 text-left text-xs uppercase text-zinc-500 dark:bg-zinc-900">
            <tr><th className="px-3 py-2">Conta</th><th className="px-3 py-2">hledger</th><th className="px-3 py-2">Tags</th><th className="px-3 py-2">Vcto</th><th className="px-3 py-2">Alvo</th><th className="px-3 py-2">Ativa</th></tr>
          </thead>
          <tbody>
            {visiveis.map((c) => (
              <tr key={c.id} className={`border-t border-zinc-200 dark:border-zinc-800 ${c.ativa ? "" : "text-zinc-400"}`}>
                <td className="px-3 py-1.5">{c.nome}</td>
                <td className="px-3 py-1.5 font-mono text-xs">{c.conta_hledger}</td>
                <td className="px-3 py-1.5 font-mono text-xs">{c.tags}</td>
                <td className="num px-3 py-1.5">{c.dia_vencimento ?? "–"}</td>
                <td className="num px-3 py-1.5">{c.dia_alvo ?? "–"}</td>
                <td className="px-3 py-1.5"><input type="checkbox" checked={c.ativa} onChange={() => alternar(c)} /></td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  )
}
