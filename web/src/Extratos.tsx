import { useEffect, useState } from "react"
import { api, type Evento } from "./api"

export default function Extratos() {
  const [regras, setRegras] = useState<string[]>([])
  const [conta, setConta] = useState("")
  const [arquivo, setArquivo] = useState<File | null>(null)
  const [saida, setSaida] = useState("")
  const [simulado, setSimulado] = useState(false)
  const [erro, setErro] = useState("")
  const [ocupado, setOcupado] = useState(false)
  const [hist, setHist] = useState<Evento[]>([])

  const carregarHist = () =>
    api.historico({ limite: "200" }).then((l) => setHist(l.filter((e) => e.operacao === "importar_extrato"))).catch(() => {})
  useEffect(() => {
    api.regrasExtrato().then((l) => { setRegras(l); if (l.length) setConta(l[0]) }).catch((e) => setErro(String(e)))
    carregarHist()
  }, [])

  async function rodar(simular: boolean) {
    if (!arquivo || !conta) return setErro("escolha a conta e o arquivo")
    setErro(""); setOcupado(true)
    try {
      const r = await api.importarExtrato(conta, arquivo, simular)
      setSaida(r.saida || (simular ? "nenhuma transação nova" : "importado"))
      setSimulado(simular)
      if (!simular) { setArquivo(null); carregarHist() }
    } catch (e) {
      setErro(String(e)); setSaida((e as { saida?: string }).saida ?? "")
    } finally { setOcupado(false) }
  }

  return (
    <div className="space-y-4">
      <p className="text-sm text-zinc-500">
        Importa o CSV exportado do banco com <code>hledger import</code>, usando as regras <code>regras/&lt;conta&gt;.rules</code> do diretório de dados.
        OFX também serve: o bux converte para CSV (Data, Valor, Identificador, Descrição) antes. O que já foi importado não se repete. Simule primeiro para ver as transações; depois importe.
      </p>
      <div className="flex flex-wrap items-end gap-3">
        <label><span className="rotulo">Conta (regras)</span>
          <select className="campo !w-48" value={conta} onChange={(e) => setConta(e.target.value)}>
            {regras.map((r) => <option key={r} value={r}>{r}</option>)}
          </select>
        </label>
        <label><span className="rotulo">Arquivo CSV ou OFX</span>
          <input type="file" accept=".csv,.txt,.ofx" onChange={(e) => { setArquivo(e.target.files?.[0] ?? null); setSaida("") }} className="text-sm" />
        </label>
        <button className="btn" disabled={ocupado} onClick={() => rodar(true)}>Simular</button>
        <button className="btn !bg-zinc-900 !text-white disabled:opacity-40 dark:!bg-zinc-100 dark:!text-zinc-900" disabled={ocupado || !simulado || !arquivo} onClick={() => rodar(false)}
          title="Simule antes">Importar</button>
      </div>
      {regras.length === 0 && <p className="text-sm text-zinc-500">Nenhuma regra em regras/. Copie um exemplo de exemplos/regras do bux.</p>}
      {erro && <p className="text-sm text-rose-600">{erro}</p>}
      {saida && <pre className="max-h-[50vh] overflow-auto rounded-lg border border-zinc-200 p-3 text-xs dark:border-zinc-800">{saida}</pre>}
      <div>
        <h3 className="text-sm font-semibold">Importações anteriores</h3>
        {hist.length === 0 && <p className="text-xs text-zinc-500">Nenhuma.</p>}
        <ul className="mt-1 space-y-1 text-xs">
          {hist.map((e) => (
            <li key={e.id} className={e.erro ? "text-rose-600" : ""}>
              <span className="num text-zinc-500">{new Date(e.quando).toLocaleString("pt-BR", { dateStyle: "short", timeStyle: "short" })}</span>{" "}
              {e.alvo} · {e.detalhe.split("\n")[0]} · {e.autor}{e.erro && ` (falhou: ${e.erro})`}
            </li>
          ))}
        </ul>
      </div>
    </div>
  )
}
