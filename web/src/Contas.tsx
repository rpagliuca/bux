import { useEffect, useState } from "react"
import { api, centavos, lerValor, type Conta } from "./api"
import { ContasHledger } from "./Edicao"

type Campo = "nome" | "conta_hledger" | "tags" | "dia_vencimento" | "dia_alvo" | "observacoes" | "ordem" | "pagador"

export default function Contas() {
  const [contas, setContas] = useState<Conta[]>([])
  const [todas, setTodas] = useState(false)
  const [busca, setBusca] = useState("")
  const [erro, setErro] = useState("")
  const [nova, setNova] = useState(false)
  useEffect(() => { api.contas().then(setContas).catch((e) => setErro(String(e))) }, [])

  async function alterar(c: Conta, alt: Record<string, unknown>) {
    setErro("")
    try {
      const n = await api.alterarConta(c.id, alt)
      setContas((l) => l.map((x) => (x.id === c.id ? n : x)))
    } catch (e) {
      setErro(`${c.nome}: ${e}`)
      setContas((l) => [...l]) // redesenha para voltar o campo ao valor gravado
    }
  }
  function gravarCampo(c: Conta, campo: Campo, v: string) {
    const atual = c[campo] == null ? "" : String(c[campo])
    if (v.trim() === atual) return
    if (campo === "dia_vencimento" || campo === "dia_alvo" || campo === "ordem") alterar(c, { [campo]: v.trim() === "" ? 0 : Number(v) })
    else alterar(c, { [campo]: v })
  }
  const b = busca.trim().toLowerCase()
  const visiveis = contas.filter((c) => (todas || c.ativa) && (!b || `${c.nome} ${c.conta_hledger} ${c.tags} ${c.observacoes}`.toLowerCase().includes(b)))
  const campo = (c: Conta, k: Campo, cls = "") => (
    <input key={`${c.id}-${k}-${c[k] ?? ""}`} defaultValue={c[k] == null ? "" : String(c[k])} list={k === "conta_hledger" ? "contas-hledger" : undefined}
      onKeyDown={(e) => e.key === "Enter" && (e.target as HTMLInputElement).blur()}
      onBlur={(e) => gravarCampo(c, k, e.target.value)}
      className={`w-full rounded border border-transparent bg-transparent px-1 py-0.5 hover:border-zinc-300 focus:border-zinc-300 dark:hover:border-zinc-700 ${cls}`} />
  )
  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-3">
        <button className="btn" onClick={() => setNova(true)}>+ Nova conta recorrente</button>
        <input value={busca} onChange={(e) => setBusca(e.target.value)} placeholder="buscar…" className="campo !w-48" />
        <label className="flex items-center gap-2 text-sm">
          <input type="checkbox" checked={todas} onChange={(e) => setTodas(e.target.checked)} /> mostrar inativas ({contas.filter((c) => !c.ativa).length})
        </label>
      </div>
      <p className="text-xs text-zinc-500">Clique num campo para editar; Enter ou sair do campo grava (em Obs., Enter quebra a linha e sair grava). Dias novos valem para os próximos meses gerados; para mudar um mês já lançado, edite-o na Agenda. Conta inativa não entra mais na agenda.</p>
      {nova && <NovaConta fechar={() => setNova(false)} criada={(c) => setContas((l) => [...l, c])} />}
      {erro && <p className="text-sm text-rose-600">{erro}</p>}
      <div className="overflow-x-auto rounded-lg border border-zinc-200 dark:border-zinc-800">
        <table className="w-full text-sm">
          <thead className="bg-zinc-100 text-left text-xs uppercase text-zinc-500 dark:bg-zinc-900">
            <tr><th className="px-3 py-2">Conta</th><th className="px-3 py-2">hledger</th><th className="px-3 py-2">Tags</th><th className="px-3 py-2 w-16">Vcto</th><th className="px-3 py-2 w-16">Alvo</th><th className="px-3 py-2 w-16" title="Desempate entre contas com a mesma data alvo e vencimento (menor primeiro); também pelas setas ↑↓ da Agenda">Ordem</th><th className="px-3 py-2" title="Teto mensal: acima dele a agenda e a grade avisam">Teto</th><th className="px-3 py-2" title="Quem paga quando não é você: os meses novos nascem a pagar com o nome, e a Agenda mostra o botão “fulana pagou”">Quem paga</th><th className="px-3 py-2">Obs.</th><th className="px-3 py-2">Ativa</th><th></th></tr>
          </thead>
          <tbody>
            {visiveis.map((c) => (
              <tr key={c.id} className={`border-t border-zinc-200 dark:border-zinc-800 ${c.ativa ? "" : "text-zinc-400"}`}>
                <td className="px-2 py-1">{campo(c, "nome", "min-w-40")}</td>
                <td className="px-2 py-1">{campo(c, "conta_hledger", "min-w-48 font-mono text-xs")}</td>
                <td className="px-2 py-1">{campo(c, "tags", "font-mono text-xs")}</td>
                <td className="px-2 py-1">{campo(c, "dia_vencimento", "num w-12")}</td>
                <td className="px-2 py-1">{campo(c, "dia_alvo", "num w-12")}</td>
                <td className="px-2 py-1">{campo(c, "ordem", "num w-12")}</td>
                <td className="px-2 py-1">
                  <input key={`${c.id}-teto-${c.teto_centavos ?? ""}`} defaultValue={c.teto_centavos != null ? centavos(c.teto_centavos).replace("R$", "").trim() : ""} placeholder="—"
                    onKeyDown={(e) => e.key === "Enter" && (e.target as HTMLInputElement).blur()}
                    onBlur={(e) => {
                      const t = e.target.value.trim()
                      const v = t === "" ? 0 : lerValor(t)
                      if (v == null) return setErro(`${c.nome}: teto inválido`)
                      if (v !== (c.teto_centavos ?? 0)) alterar(c, { teto_centavos: v })
                    }}
                    className="num w-24 rounded border border-transparent bg-transparent px-1 py-0.5 hover:border-zinc-300 focus:border-zinc-300 dark:hover:border-zinc-700" />
                </td>
                <td className="px-2 py-1">{campo(c, "pagador", "text-xs w-24")}</td>
                <td className="px-2 py-1"><Observacoes key={`${c.id}-${c.observacoes}`} valor={c.observacoes} gravar={(v) => gravarCampo(c, "observacoes", v)} /></td>
                <td className="px-3 py-1"><input type="checkbox" checked={c.ativa} onChange={() => alterar(c, { ativa: !c.ativa })} /></td>
                <td className="px-2 py-1">
                  <button className="text-xs text-zinc-400 hover:text-rose-600" title="Apaga a conta (só se não tiver lançamentos; para as que têm, desative)"
                    onClick={async () => {
                      if (!confirm(`Apagar a conta ${c.nome}? Dá para recriar pelo Histórico.`)) return
                      try { await api.apagarConta(c.id); setContas((l) => l.filter((x) => x.id !== c.id)) } catch (e) { setErro(`${c.nome}: ${e}`) }
                    }}>apagar</button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <ContasHledger />
    </div>
  )
}

// Texto inteiro, em quantas linhas precisar: o div invisível dá a altura e o textarea a ocupa.
function Observacoes({ valor, gravar }: { valor: string; gravar: (v: string) => void }) {
  const [v, setV] = useState(valor)
  const cls = "col-start-1 row-start-1 w-full whitespace-pre-wrap break-words rounded border px-1 py-0.5 text-xs"
  return (
    <div className="grid min-w-64">
      <div aria-hidden className={`${cls} invisible border-transparent`}>{v + " "}</div>
      <textarea rows={1} aria-label="Observações" value={v} onChange={(e) => setV(e.target.value)} onBlur={() => v !== valor && gravar(v)}
        className={`${cls} resize-none overflow-hidden border-transparent bg-transparent hover:border-zinc-300 focus:border-zinc-300 dark:hover:border-zinc-700`} />
    </div>
  )
}

function NovaConta({ fechar, criada }: { fechar: () => void; criada: (c: Conta) => void }) {
  const [f, setF] = useState({ nome: "", conta_hledger: "", dia_vencimento: "", dia_alvo: "", tags: "", observacoes: "", pagador: "" })
  const [erro, setErro] = useState("")
  const muda = (k: keyof typeof f) => (e: React.ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) => setF({ ...f, [k]: e.target.value })
  async function criar() {
    setErro("")
    try {
      criada(await api.criarConta({ ...f, dia_vencimento: Number(f.dia_vencimento) || 0, dia_alvo: Number(f.dia_alvo) || 0 }))
      fechar()
    } catch (e) { setErro(String(e)) }
  }
  return (
    <div className="grid grid-cols-2 gap-3 rounded-lg border border-zinc-200 p-3 md:grid-cols-6 dark:border-zinc-800" onKeyDown={(e) => e.key === "Enter" && (e.target as HTMLElement).tagName === "INPUT" && criar()}>
      <label className="col-span-2"><span className="rotulo">Nome</span><input className="campo" value={f.nome} onChange={muda("nome")} autoFocus /></label>
      <label className="col-span-2"><span className="rotulo">Conta do hledger</span><input className="campo font-mono" list="contas-hledger" value={f.conta_hledger} onChange={muda("conta_hledger")} placeholder="despesas:casa:sp:luz" /></label>
      <label><span className="rotulo">Dia do vencimento</span><input className="campo num" value={f.dia_vencimento} onChange={muda("dia_vencimento")} /></label>
      <label><span className="rotulo">Dia alvo</span><input className="campo num" value={f.dia_alvo} onChange={muda("dia_alvo")} /></label>
      <label className="col-span-2"><span className="rotulo">Tags do hledger</span><input className="campo font-mono" value={f.tags} onChange={muda("tags")} placeholder="imovel:centro" /></label>
      <label className="col-span-2"><span className="rotulo">Quem paga (vazio = você)</span><input className="campo" value={f.pagador} onChange={muda("pagador")} placeholder="você" /></label>
      <label className="col-span-2"><span className="rotulo">Observações (instruções de pagamento)</span><textarea rows={2} className="campo" value={f.observacoes} onChange={muda("observacoes")} /></label>
      <div className="col-span-2 flex items-end gap-2">
        <button className="btn !bg-zinc-900 !text-white dark:!bg-zinc-100 dark:!text-zinc-900" onClick={criar}>Criar</button>
        <button className="btn" onClick={fechar}>Cancelar</button>
      </div>
      {erro && <p className="col-span-full text-sm text-rose-600">{erro}</p>}
      <p className="col-span-full text-xs text-zinc-500">Ativa: entra sozinha na agenda do mês atual e do próximo (em até 1 hora). Para lançar já, use “+ Lançar conta” na Agenda.</p>
    </div>
  )
}
