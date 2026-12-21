import { useMemo, useState } from "react"
import { api, centavos, diaLocal, lerValor, mesAtual, type Ocorrencia } from "./api"
import { ContasHledger, Gaveta, InstrucoesDaConta } from "./Edicao"

type LinhaModelo = { conta: string; parte: string }
type Linha = { conta: string; valor: string; fecha: boolean } // fecha: a linha que completa o zero

const CONTRAPARTIDA = "ativos:a conciliar"

function lerModelo(o: Ocorrencia): LinhaModelo[] {
  try {
    const l = JSON.parse(o.conta_modelo || "[]") as LinhaModelo[]
    if (l.length >= 2) return l
  } catch { /* modelo inválido: usa o padrão */ }
  return [{ conta: o.conta_hledger, parte: "100%" }, { conta: o.contrapartida || CONTRAPARTIDA, parte: "" }]
}

function valorDaParte(p: string, total: number): number | null {
  const t = p.trim()
  if (!t) return null
  const pc = /^(-?)\s*(\d+(?:[.,]\d+)?)\s*%$/.exec(t)
  if (pc) return (pc[1] ? -1 : 1) * Math.round((total * Number(pc[2].replace(",", "."))) / 100)
  const v = lerValor(t.replace(/^-/, ""))
  return v == null ? null : (t.startsWith("-") ? -v : v)
}

const emReais = (c: number) => (c / 100).toFixed(2).replace(".", ",")

/** Pagar uma conta do mês: o bux sugere o lançamento pelo modelo da conta; dá para ajustar e guardar como modelo. */
export function Pagar({ o, fechar, pago }: { o: Ocorrencia; fechar: () => void; pago: (o: Ocorrencia) => void }) {
  const modelo = useMemo(() => lerModelo(o), [o])
  const temModelo = !!o.conta_modelo
  const [valor, setValor] = useState(o.valor_centavos != null ? emReais(o.valor_centavos) : "")
  // Mês passado: sugere o vencimento (ou a data alvo) em vez de hoje.
  const passado = o.competencia < mesAtual()
  const [data, setData] = useState(o.pago_em ?? (passado ? o.vencimento ?? o.data_alvo : null) ?? diaLocal())
  const [editado, setEditado] = useState(false)
  const [linhas, setLinhas] = useState<Linha[]>(() => {
    try {
      const l = JSON.parse(o.lancamentos || "[]") as { conta: string; valor_centavos: number }[]
      if (l.length >= 2) return l.map((x, i) => ({ conta: x.conta, valor: emReais(x.valor_centavos), fecha: i === l.length - 1 }))
    } catch { /* sem lançamento gravado */ }
    return []
  })
  // Guardar como modelo vem desmarcado; só vem marcado na primeira vez de uma conta ativa, no mês atual ou futuro.
  const [guardar, setGuardar] = useState(!temModelo && o.conta_ativa && !passado)
  const [erro, setErro] = useState("")
  const total = lerValor(valor)

  // Sem ajuste à mão, as linhas seguem o modelo e o valor.
  const vistas: Linha[] = editado || linhas.length ? linhas : modelo.map((m) => {
    const v = total == null ? null : valorDaParte(m.parte, total)
    return { conta: m.conta, valor: v == null ? "" : emReais(v), fecha: !m.parte.trim() }
  })
  const soma = vistas.reduce((s, l) => s + (l.fecha ? 0 : (valorDaParte(l.valor, 0) ?? 0)), 0)

  function mudar(i: number, campo: "conta" | "valor", v: string) {
    setEditado(true)
    setLinhas(vistas.map((l, j) => (j === i ? { ...l, [campo]: v } : l)))
  }

  async function confirmar() {
    setErro("")
    if (total == null) return setErro("informe o valor")
    const lanc = vistas.filter((l) => l.conta.trim()).map((l) => ({ conta: l.conta.trim(), valor_centavos: l.fecha ? undefined : valorDaParte(l.valor, 0) ?? 0 }))
    try {
      const novo = await api.alterar(o.id, { status: "pago", valor_centavos: total, pago_em: data, lancamentos: JSON.stringify(lanc) })
      if (guardar) {
        // O modelo guarda proporções do valor pago; a linha que fecha fica sem parte.
        const m = vistas.filter((l) => l.conta.trim()).map((l) => {
          if (l.fecha) return { conta: l.conta.trim(), parte: "" }
          const v = valorDaParte(l.valor, 0) ?? 0
          return { conta: l.conta.trim(), parte: `${+((v / total) * 100).toFixed(4)}%` }
        })
        await api.alterarConta(o.conta_id, { modelo: JSON.stringify(m) })
      }
      pago(novo)
      fechar()
    } catch (e) { setErro(String(e)) }
  }

  return (
    <Gaveta titulo={`Pagar ${o.conta} (${o.competencia})`} fechar={fechar}>
      <ContasHledger />
      <div className="space-y-3 text-sm">
        <InstrucoesDaConta o={o} />
        <div className="grid grid-cols-2 gap-2">
          <label className="rotulo">Valor pago<input className="campo num" value={valor} autoFocus onChange={(e) => setValor(e.target.value)} /></label>
          <label className="rotulo">Data<input type="date" className="campo" value={data} onChange={(e) => setData(e.target.value)} /></label>
        </div>
        <div>
          <div className="rotulo">Lançamento no hledger {temModelo ? "(modelo da conta)" : "(padrão: ainda sem modelo)"}</div>
          <table className="w-full">
            <tbody>
              {vistas.map((l, i) => (
                <tr key={i}>
                  <td className="py-0.5 pr-1"><input className="campo font-mono !text-xs" list="contas-hledger" value={l.conta} onChange={(e) => mudar(i, "conta", e.target.value)} /></td>
                  <td className="w-28 py-0.5">
                    {l.fecha
                      ? <span className="num block px-2 text-right text-zinc-500" title="Fecha em zero">{centavos(-soma)}</span>
                      : <input className="campo num text-right" value={l.valor} onChange={(e) => mudar(i, "valor", e.target.value)} />}
                  </td>
                  <td className="w-6 text-center">
                    <button className="text-zinc-400 hover:text-rose-600" title="Tirar a linha" onClick={() => { setEditado(true); setLinhas(vistas.filter((_, j) => j !== i)) }}>×</button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          <div className="mt-1 flex gap-2">
            <button className="btn !text-xs" onClick={() => { setEditado(true); setLinhas([...vistas.slice(0, -1), { conta: "", valor: "", fecha: false }, ...vistas.slice(-1)]) }}>+ linha</button>
            {(editado || linhas.length > 0) && <button className="btn !text-xs" onClick={() => { setEditado(false); setLinhas([]) }}>Voltar ao modelo</button>}
          </div>
          <p className="mt-1 text-xs text-zinc-500">
            Ex.: conta paga por outra pessoa → <span className="font-mono">despesas:… 100%</span> contra <span className="font-mono">passivos:&lt;pessoa&gt;</span> (você passa a dever a ela);
            transferência para ela depois quita. A última linha fecha em zero.
          </p>
        </div>
        <label className="flex items-center gap-2"><input type="checkbox" checked={guardar} onChange={(e) => setGuardar(e.target.checked)} /> Usar como modelo desta conta nos próximos meses</label>
        {erro && <p className="text-rose-600">{erro}</p>}
        <div className="flex gap-2">
          <button className="btn !bg-zinc-900 !text-white dark:!bg-zinc-100 dark:!text-zinc-900" onClick={confirmar}>Confirmar pagamento</button>
          <button className="btn" onClick={fechar}>Cancelar</button>
        </div>
      </div>
    </Gaveta>
  )
}
