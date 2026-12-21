import { useEffect, useState } from "react"
import { api, lerValor, nomeMes, paraCampo, STATUS, type Conta, type Evento, type Ocorrencia } from "./api"

/** Lista de contas do hledger para sugerir ao digitar (um <datalist> por página). */
export function ContasHledger() {
  const [l, setL] = useState<string[]>([])
  useEffect(() => { api.contasHledger().then(setL).catch(() => {}) }, [])
  return <datalist id="contas-hledger">{l.map((c) => <option key={c} value={c} />)}</datalist>
}

export function Gaveta({ titulo, fechar, children }: { titulo: string; fechar: () => void; children: React.ReactNode }) {
  useEffect(() => {
    const f = (e: KeyboardEvent) => e.key === "Escape" && fechar()
    addEventListener("keydown", f)
    return () => removeEventListener("keydown", f)
  }, [fechar])
  return (
    <div className="fixed inset-0 z-20 flex justify-end bg-black/30" onClick={fechar}>
      <div className="h-full w-full max-w-md overflow-y-auto bg-white p-4 shadow-xl dark:bg-zinc-900" onClick={(e) => e.stopPropagation()}>
        <div className="mb-3 flex items-center gap-2">
          <h2 className="text-lg font-semibold">{titulo}</h2>
          <button className="btn ml-auto" onClick={fechar} title="Esc">×</button>
        </div>
        {children}
      </div>
    </div>
  )
}

const CAMPOS: [keyof Ocorrencia, string][] = [["vencimento", "Vencimento"], ["data_alvo", "Data alvo (quando você quer pagar)"], ["pago_em", "Pago em"]]

/** Observações da conta recorrente (instruções de pagamento), que valem para todos os meses; editam-se na aba Contas. */
export function InstrucoesDaConta({ o }: { o: Ocorrencia }) {
  if (!o.conta_observacoes) return null
  return (
    <div className="my-0.5 border-l-2 border-sky-400 pl-2 text-xs text-zinc-700 dark:text-zinc-300" title="Observações da conta, iguais em todos os meses; edite na aba Contas">
      <div className="whitespace-pre-wrap break-words">{o.conta_observacoes}</div>
    </div>
  )
}

/** Editor de todos os campos de uma conta no mês, com o histórico dela. */
export function EditarOcorrencia({ o, fechar, salvo }: { o: Ocorrencia; fechar: () => void; salvo: (o: Ocorrencia | null) => void }) {
  const [f, setF] = useState({
    status: o.status, valor: paraCampo(o.valor_centavos), vencimento: o.vencimento ?? "", data_alvo: o.data_alvo ?? "",
    pago_em: o.pago_em ?? "", pagador: o.pagador, contrapartida: o.contrapartida, observacao: o.observacao,
  })
  const [erro, setErro] = useState("")
  const [hist, setHist] = useState<Evento[]>([])
  useEffect(() => { api.historico({ ref: `ocorrencia:${o.id}`, limite: "50" }).then(setHist).catch(() => {}) }, [o.id])
  const muda = (k: keyof typeof f) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement | HTMLTextAreaElement>) => setF({ ...f, [k]: e.target.value })

  async function salvar() {
    setErro("")
    const alt: Record<string, unknown> = {}
    const v = f.valor.trim() === "" ? null : lerValor(f.valor)
    if (f.valor.trim() !== "" && v == null) return setErro("valor inválido")
    if (v != null && v !== o.valor_centavos) alt.valor_centavos = v
    for (const k of ["status", "vencimento", "data_alvo", "pago_em", "pagador", "contrapartida", "observacao"] as const) {
      if (f[k] !== ((o[k] as string | null) ?? "")) alt[k] = f[k]
    }
    if (Object.keys(alt).length === 0) return fechar()
    try {
      salvo(await api.alterar(o.id, alt))
      fechar()
    } catch (e) { setErro(String(e)) }
  }
  async function apagar() {
    if (!confirm(`Apagar ${o.conta} de ${nomeMes(o.competencia)}? Fica registrado no histórico.`)) return
    try {
      await api.apagarOcorrencia(o.id)
      salvo(null)
      fechar()
    } catch (e) { setErro(String(e)) }
  }

  return (
    <Gaveta titulo={`${o.conta} · ${nomeMes(o.competencia)}`} fechar={fechar}>
      <div className="space-y-3" onKeyDown={(e) => e.key === "Enter" && (e.target as HTMLElement).tagName === "INPUT" && salvar()}>
        <p className="font-mono text-xs text-zinc-500">{o.conta_hledger}{o.situacao_original && ` · planilha: ${o.situacao_original}`} · origem {o.origem || "?"}</p>
        <InstrucoesDaConta o={o} />
        <div className="grid grid-cols-2 gap-3">
          {CAMPOS.map(([k, r]) => (
            <label key={k}><span className="rotulo">{r}</span><input type="date" className="campo" value={f[k as keyof typeof f]} onChange={muda(k as keyof typeof f)} /></label>
          ))}
          <label><span className="rotulo">Status</span>
            <select className="campo" value={f.status} onChange={muda("status")}>
              {Object.entries(STATUS).map(([k, v]) => <option key={k} value={k}>{v.rotulo}</option>)}
            </select>
          </label>
          <label><span className="rotulo">Valor (R$)</span><input className="campo num" value={f.valor} onChange={muda("valor")} placeholder="0,00" /></label>
          <label title="Quem paga quando não é você; numa conta nova, vale também para os próximos meses"><span className="rotulo">Quem paga (vazio = você)</span><input className="campo" value={f.pagador} onChange={muda("pagador")} placeholder="você" /></label>
        </div>
        <label className="block"><span className="rotulo">Contrapartida (de onde sai o dinheiro, no hledger)</span>
          <input className="campo font-mono" list="contas-hledger" value={f.contrapartida} onChange={muda("contrapartida")} placeholder="ativos:a conciliar" /></label>
        <label className="block"><span className="rotulo">Observação deste mês</span><textarea className="campo" rows={2} value={f.observacao} onChange={muda("observacao")} /></label>
        <Anexos o={o} atualizado={(n) => salvo(n)} />
        {erro && <p className="text-sm text-rose-600">{erro}</p>}
        <div className="flex gap-2">
          <button className="btn !bg-zinc-900 !text-white dark:!bg-zinc-100 dark:!text-zinc-900" onClick={salvar}>Salvar</button>
          <button className="btn" onClick={fechar}>Cancelar</button>
          <button className="btn ml-auto text-rose-600" onClick={apagar}>Apagar</button>
        </div>
        <ContasHledger />
        <div>
          <h3 className="mt-4 text-sm font-semibold">Histórico desta conta no mês</h3>
          {hist.length === 0 && <p className="text-xs text-zinc-500">Nenhuma alteração registrada.</p>}
          <ul className="mt-1 space-y-1 text-xs">
            {hist.map((e) => (
              <li key={e.id} className={e.erro ? "text-rose-600" : ""}>
                <span className="num text-zinc-500">{new Date(e.quando).toLocaleString("pt-BR", { dateStyle: "short", timeStyle: "short" })}</span>{" "}
                {e.autor}: {e.mudancas ? Object.entries(JSON.parse(e.mudancas) as Record<string, [unknown, unknown]>).map(([c, [a, b]]) => `${c} ${a ?? "vazio"} → ${b ?? "vazio"}`).join("; ") : e.operacao}
                {e.erro && ` (falhou: ${e.erro})`}
              </li>
            ))}
          </ul>
        </div>
      </div>
    </Gaveta>
  )
}

/** Lança uma conta no mês: recorrente que ainda não está nele, ou nova. */
export function LancarConta({ mes, contaId, existentes, fechar, criado }: { mes: string; contaId?: number; existentes: Set<number>; fechar: () => void; criado: (o: Ocorrencia) => void }) {
  const [contas, setContas] = useState<Conta[]>([])
  const [modo, setModo] = useState<"existente" | "nova">("existente")
  const [f, setF] = useState({ conta_id: "", nova_conta: "", conta_hledger: "", recorrente: false, vencimento: "", data_alvo: "", valor: "", status: "a_pagar", observacao: "", pagador: "" })
  const [erro, setErro] = useState("")
  useEffect(() => { api.contas().then(setContas).catch((e) => setErro(String(e))) }, [])
  // Vindo da grade, a conta já vem escolhida (com os dias dela).
  useEffect(() => { if (contaId && contas.length) escolher(String(contaId)) }, [contaId, contas.length]) // eslint-disable-line react-hooks/exhaustive-deps
  const livres = contas.filter((c) => !existentes.has(c.id)).sort((a, b) => Number(b.ativa) - Number(a.ativa) || a.nome.localeCompare(b.nome))
  const muda = (k: keyof typeof f) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement | HTMLTextAreaElement>) =>
    setF({ ...f, [k]: e.target.type === "checkbox" ? (e.target as HTMLInputElement).checked : e.target.value })

  function escolher(id: string) {
    const c = contas.find((x) => String(x.id) === id)
    const dia = (d: number | null) => (d ? `${mes}-${String(Math.min(d, 28)).padStart(2, "0")}` : "")
    setF({ ...f, conta_id: id, vencimento: c ? dia(c.dia_vencimento) : "", data_alvo: c ? dia(c.dia_alvo) : "", pagador: c?.pagador ?? "" })
  }
  async function lancar() {
    setErro("")
    const v = f.valor.trim() === "" ? undefined : lerValor(f.valor)
    if (v === null) return setErro("valor inválido")
    const n: Record<string, unknown> = { competencia: mes, vencimento: f.vencimento, data_alvo: f.data_alvo, status: f.status, observacao: f.observacao, valor_centavos: v, pagador: f.pagador }
    if (modo === "existente") n.conta_id = Number(f.conta_id)
    else Object.assign(n, { nova_conta: f.nova_conta, conta_hledger: f.conta_hledger, recorrente: f.recorrente })
    try {
      criado(await api.criarOcorrencia(n))
      fechar()
    } catch (e) { setErro(String(e)) }
  }

  return (
    <Gaveta titulo={`Lançar conta em ${nomeMes(mes)}`} fechar={fechar}>
      <div className="space-y-3">
        <div className="flex gap-4 text-sm">
          <label className="flex items-center gap-1"><input type="radio" checked={modo === "existente"} onChange={() => setModo("existente")} /> conta que já existe</label>
          <label className="flex items-center gap-1"><input type="radio" checked={modo === "nova"} onChange={() => setModo("nova")} /> conta nova</label>
        </div>
        {modo === "existente" ? (
          <label className="block"><span className="rotulo">Conta (só as que ainda não estão neste mês)</span>
            <select className="campo" value={f.conta_id} onChange={(e) => escolher(e.target.value)}>
              <option value="">escolha…</option>
              {livres.map((c) => <option key={c.id} value={c.id}>{c.nome}{c.ativa ? "" : " (inativa)"}</option>)}
            </select>
          </label>
        ) : (
          <>
            <label className="block"><span className="rotulo">Nome</span><input className="campo" value={f.nova_conta} onChange={muda("nova_conta")} placeholder="Conserto do portão" /></label>
            <label className="block"><span className="rotulo">Conta do hledger</span>
              <input className="campo font-mono" list="contas-hledger" value={f.conta_hledger} onChange={muda("conta_hledger")} placeholder="despesas:casa:sp:manutenção" /></label>
            <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={f.recorrente} onChange={muda("recorrente")} /> repete todo mês (senão, é avulsa: só neste mês)</label>
          </>
        )}
        <div className="grid grid-cols-2 gap-3">
          <label><span className="rotulo">Vencimento</span><input type="date" className="campo" value={f.vencimento} onChange={muda("vencimento")} /></label>
          <label><span className="rotulo">Data alvo</span><input type="date" className="campo" value={f.data_alvo} onChange={muda("data_alvo")} /></label>
          <label><span className="rotulo">Valor (R$)</span><input className="campo num" value={f.valor} onChange={muda("valor")} placeholder="0,00" /></label>
          <label><span className="rotulo">Status</span>
            <select className="campo" value={f.status} onChange={muda("status")}>
              {Object.entries(STATUS).filter(([k]) => k !== "pago").map(([k, v]) => <option key={k} value={k}>{v.rotulo}</option>)}
            </select>
          </label>
        </div>
        <label className="block"><span className="rotulo">Observação</span><textarea className="campo" rows={2} value={f.observacao} onChange={muda("observacao")} /></label>
        <p className="text-xs text-zinc-500">Já pagou? Lance como “A pagar” e use “Pagar” na linha: o pagamento pede valor, data e de onde saiu o dinheiro.</p>
        {erro && <p className="text-sm text-rose-600">{erro}</p>}
        <div className="flex gap-2">
          <button className="btn !bg-zinc-900 !text-white dark:!bg-zinc-100 dark:!text-zinc-900" onClick={lancar}>Lançar</button>
          <button className="btn" onClick={fechar}>Cancelar</button>
        </div>
        <ContasHledger />
      </div>
    </Gaveta>
  )
}

// Arquivos anexados (boleto, fatura, comprovante): abrem em outra aba.
function Anexos({ o, atualizado }: { o: Ocorrencia; atualizado: (o: Ocorrencia) => void }) {
  const [anexos, setAnexos] = useState(o.anexos ?? [])
  const [enviando, setEnviando] = useState(false)
  const [erro, setErro] = useState("")
  const trocar = (l: string[]) => { setAnexos(l); atualizado({ ...o, anexos: l }) }
  const enviar = async (f?: File) => {
    if (!f) return
    setEnviando(true); setErro("")
    try { trocar(await api.anexar(o.id, f)) } catch (e) { setErro(`Não anexou: ${(e as Error).message}`) } finally { setEnviando(false) }
  }
  const remover = async (nome: string) => {
    if (!confirm(`Remover o anexo ${nome}? (continua no histórico dos dados)`)) return
    try { trocar(await api.removerAnexo(o.id, nome)) } catch (e) { setErro(`Não removeu: ${(e as Error).message}`) }
  }
  return (
    <div>
      <span className="rotulo">Anexos (boleto, fatura, comprovante)</span>
      {anexos.length === 0 && <p className="text-xs text-zinc-500">Nenhum.</p>}
      <ul className="text-sm">
        {anexos.map((n) => (
          <li key={n} className="flex items-center gap-2">
            <a href={api.urlAnexo(o.id, n)} target="_blank" rel="noreferrer" className="underline underline-offset-2">{n}</a>
            <button className="text-xs text-rose-600" onClick={() => remover(n)}>remover</button>
          </li>
        ))}
      </ul>
      <label className="btn mt-1 inline-block cursor-pointer text-sm">
        {enviando ? "Enviando…" : "Adicionar anexo"}
        <input type="file" className="hidden" disabled={enviando} onChange={(e) => { enviar(e.target.files?.[0]); e.target.value = "" }} />
      </label>
      {erro && <p className="text-sm text-rose-600">{erro}</p>}
    </div>
  )
}
