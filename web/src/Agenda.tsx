import { Pagar } from "./Pagar"
import { useCallback, useEffect, useMemo, useState } from "react"
import { api, centavos, diaLocal, emAberto, mesAtual, nomeMes, somarMes, STATUS, type Ocorrencia } from "./api"
import { EditarOcorrencia, LancarConta } from "./Edicao"

const hoje = () => diaLocal()
const prazo = (o: Ocorrencia) => o.data_alvo ?? o.vencimento
// Atrasada é só depois do vencimento; a data alvo é quando você quer pagar.
const vence = (o: Ocorrencia) => o.vencimento ?? o.data_alvo
const diaMes = (d: string | null) => (d ? `${d.slice(8, 10)}/${d.slice(5, 7)}` : "–")

export default function Agenda() {
  const [mes, setMes] = useState(mesAtual)
  const [lista, setLista] = useState<Ocorrencia[]>([])
  const [erro, setErro] = useState("")
  const [mostrarInativas, setMostrarInativas] = useState(false)
  const [busca, setBusca] = useState("")
  const [filtroStatus, setFiltroStatus] = useState("")
  const [editando, setEditando] = useState<Ocorrencia | null>(null)
  const [lancando, setLancando] = useState(false)
  const [sel, setSel] = useState<Set<number>>(new Set())
  const [loteStatus, setLoteStatus] = useState("pago_por_terceiro")
  const [loteData, setLoteData] = useState(hoje())
  const [ocupado, setOcupado] = useState(false)
  useEffect(() => setSel(new Set()), [mes])
  // Pendências de meses anteriores ao atual (a pagar esquecido).
  const [antigas, setAntigas] = useState<Ocorrencia[]>([])
  const [verAntigas, setVerAntigas] = useState(false)
  const carregarAntigas = useCallback(() => {
    api.ocorrencias({ status: "a_pagar,a_faturar", ate: somarMes(mesAtual(), -1) }).then(setAntigas).catch(() => {})
  }, [])
  useEffect(carregarAntigas, [carregarAntigas, lista])
  // ← e → trocam de mês (fora de campos de texto).
  useEffect(() => {
    const f = (e: KeyboardEvent) => {
      const t = (e.target as HTMLElement).tagName
      if (["INPUT", "SELECT", "TEXTAREA"].includes(t) || e.altKey || e.ctrlKey || e.metaKey) return
      if (e.key === "ArrowLeft") setMes((m) => somarMes(m, -1))
      if (e.key === "ArrowRight") setMes((m) => somarMes(m, 1))
    }
    addEventListener("keydown", f)
    return () => removeEventListener("keydown", f)
  }, [])

  // O mês anterior, para comparar o valor de cada conta.
  const [anterior, setAnterior] = useState<Map<number, number>>(new Map())
  const [ordem, setOrdem] = useState<"data" | "conta" | "valor" | "variacao">("data")
  const carregar = useCallback(() => {
    api.ocorrencias({ de: mes, ate: mes }).then(setLista).catch((e) => setErro(String(e)))
    const ant = somarMes(mes, -1)
    api.ocorrencias({ de: ant, ate: ant }).then((l) => setAnterior(new Map(l.filter((o) => o.valor_centavos != null).map((o) => [o.conta_id, o.valor_centavos!])))).catch(() => {})
  }, [mes])
  useEffect(carregar, [carregar])

  const soma = (f: (o: Ocorrencia) => boolean) => lista.filter(f).reduce((s, o) => s + (o.valor_centavos ?? 0), 0)
  const aPagar = lista.filter((o) => emAberto(o.status))
  const nFaturar = aPagar.filter((o) => o.status === "a_faturar").length
  const atrasadas = aPagar.filter((o) => (vence(o) ?? "9") < hoje())
  // Passou da data alvo (quando você queria pagar), mas ainda não venceu.
  const passouAlvo = aPagar.filter((o) => (o.data_alvo ?? "9") < hoje() && !((vence(o) ?? "9") < hoje()))
  const em7 = diaLocal(new Date(Date.now() + 7 * 864e5))
  const acimaDoTeto = lista.filter((o) => o.conta_teto != null && o.valor_centavos != null && o.valor_centavos > o.conta_teto && o.status !== "cancelado")
  const proximas = aPagar.filter((o) => { const p = vence(o); return p != null && p >= hoje() && p <= em7 })
  // Filtro: um status, ou um dos cartões (em aberto, atrasadas, passaram do alvo, vencem em 7 dias, acima do teto).
  const filtros: Record<string, { rotulo: string; ids?: Set<number> }> = {
    aberto: { rotulo: "Em aberto", ids: new Set(aPagar.map((o) => o.id)) },
    atrasadas: { rotulo: "Atrasadas", ids: new Set(atrasadas.map((o) => o.id)) },
    alvo: { rotulo: "Passaram do alvo", ids: new Set(passouAlvo.map((o) => o.id)) },
    em7: { rotulo: "Vencem em 7 dias", ids: new Set(proximas.map((o) => o.id)) },
    teto: { rotulo: "Acima do teto", ids: new Set(acimaDoTeto.map((o) => o.id)) },
  }
  const passa = (o: Ocorrencia) => !filtroStatus || (filtros[filtroStatus]?.ids?.has(o.id) ?? o.status === filtroStatus)
  const alternar = (f: string) => setFiltroStatus((x) => (x === f ? "" : f))
  const contagem = (k: string) => lista.filter((o) => o.status === k).length

  const visiveis = useMemo(() => {
    const b = busca.trim().toLowerCase()
    const l = lista.filter((o) => (mostrarInativas || !!filtroStatus || !["cancelado", "fora_do_controle"].includes(o.status))
      && passa(o)
      && (!b || `${o.conta} ${o.conta_hledger} ${o.observacao} ${o.pagador}`.toLowerCase().includes(b)))
    // Ordem escolhida (nunca pelo status): mudar o status não move a linha.
    const porData = (a: Ocorrencia, b: Ocorrencia) => (prazo(a) ?? "9").localeCompare(prazo(b) ?? "9") || (a.vencimento ?? "9").localeCompare(b.vencimento ?? "9") || a.conta_ordem - b.conta_ordem || a.conta.localeCompare(b.conta) || a.id - b.id
    const variacao = (o: Ocorrencia) => { const v = anterior.get(o.conta_id); return v && o.valor_centavos != null ? Math.abs(o.valor_centavos - v) / v : -1 }
    const cmp: Record<typeof ordem, (a: Ocorrencia, b: Ocorrencia) => number> = {
      data: porData,
      conta: (a, b) => a.conta.localeCompare(b.conta) || porData(a, b),
      valor: (a, b) => (b.valor_centavos ?? -1) - (a.valor_centavos ?? -1) || porData(a, b),
      variacao: (a, b) => variacao(b) - variacao(a) || porData(a, b),
    }
    return [...l].sort(cmp[ordem])
  }, [lista, mostrarInativas, busca, filtroStatus, ordem, anterior])


  async function alterar(o: Ocorrencia, alt: Record<string, unknown>) {
    setErro("")
    try {
      const nova = await api.alterar(o.id, alt)
      setLista((l) => l.map((x) => (x.id === o.id ? nova : x)))
    } catch (e) {
      setErro(String(e))
    }
  }

  const marcar = (id: number) => setSel((x) => { const n = new Set(x); if (n.has(id)) n.delete(id); else n.add(id); return n })
  async function emLote(alt: (o: Ocorrencia) => Record<string, unknown> | string) {
    setErro(""); setOcupado(true)
    const falhas: string[] = []
    for (const o of lista.filter((x) => sel.has(x.id))) {
      const a = alt(o)
      if (typeof a === "string") { falhas.push(`${o.conta}: ${a}`); continue }
      try {
        const nova = await api.alterar(o.id, a)
        setLista((l) => l.map((x) => (x.id === o.id ? nova : x)))
      } catch (e) { falhas.push(`${o.conta}: ${e}`) }
    }
    setOcupado(false)
    if (falhas.length) setErro(falhas.join(" · "))
    else setSel(new Set())
  }

  // Troca a ordem interna com a vizinha de mesma data alvo e vencimento (vale para os próximos meses).
  const mesmoDia = (a?: Ocorrencia, b?: Ocorrencia) => !!a && !!b && prazo(a) === prazo(b) && a.vencimento === b.vencimento
  async function mover(i: number, d: -1 | 1) {
    const a = visiveis[i], b = visiveis[i + d]
    if (!mesmoDia(a, b)) return
    const [oa, ob] = a.conta_ordem === b.conta_ordem ? [b.conta_ordem + d, a.conta_ordem] : [b.conta_ordem, a.conta_ordem]
    try {
      await api.alterarConta(a.conta_id, { ordem: oa })
      await api.alterarConta(b.conta_id, { ordem: ob })
      carregar()
    } catch (e) { setErro(String(e)) }
  }

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-2">
        <button className="btn" onClick={() => setMes(somarMes(mes, -1))}>←</button>
        <input type="month" value={mes} onChange={(e) => e.target.value && setMes(e.target.value)}
          className="rounded-md border border-zinc-300 bg-white px-2 py-1 dark:border-zinc-700 dark:bg-zinc-900" />
        <button className="btn" onClick={() => setMes(somarMes(mes, 1))}>→</button>
        <button className="btn" onClick={() => setMes(mesAtual())}>Hoje</button>
        <span className="text-xs text-zinc-500" title="De hora em hora o bux cria, para cada conta ativa, a ocorrência do mês atual e do próximo, com o último valor como estimativa.">agenda do mês atual e do próximo criada sozinha · ← → trocam de mês</span>
        <button className="btn" onClick={() => setLancando(true)}>+ Lançar conta</button>
        <input value={busca} onChange={(e) => setBusca(e.target.value)} placeholder="buscar…" className="campo !w-40" />
        <label className="ml-auto flex items-center gap-2 text-sm">
          <input type="checkbox" checked={mostrarInativas} onChange={(e) => setMostrarInativas(e.target.checked)} /> mostrar canceladas e fora do controle
        </label>
      </div>

      <div className="grid grid-cols-2 gap-3 md:grid-cols-4 xl:grid-cols-7">
        <Cartao titulo="Em aberto" valor={centavos(soma((o) => emAberto(o.status)))} detalhe={`${aPagar.length - nFaturar} a pagar · ${nFaturar} a faturar`} ativo={filtroStatus === "aberto"} clicar={() => alternar("aberto")} />
        <Cartao titulo="Atrasadas" valor={String(atrasadas.length)} detalhe={centavos(atrasadas.reduce((s, o) => s + (o.valor_centavos ?? 0), 0))} alerta={atrasadas.length > 0} ativo={filtroStatus === "atrasadas"} clicar={() => alternar("atrasadas")} />
        <Cartao titulo="Passaram do alvo" valor={String(passouAlvo.length)} detalhe={passouAlvo.length ? centavos(passouAlvo.reduce((t, o) => t + (o.valor_centavos ?? 0), 0)) + " · ainda no prazo" : "nada atrasado no seu plano"} aviso={passouAlvo.length > 0} ativo={filtroStatus === "alvo"} clicar={() => alternar("alvo")} />
        <Cartao titulo="Vencem em 7 dias" valor={String(proximas.length)} detalhe={centavos(proximas.reduce((s, o) => s + (o.valor_centavos ?? 0), 0))} ativo={filtroStatus === "em7"} clicar={() => alternar("em7")} />
        <Cartao titulo="Acima do teto" valor={String(acimaDoTeto.length)} detalhe={acimaDoTeto.map((o) => o.conta).join(", ") || "teto na aba Contas"} alerta={acimaDoTeto.length > 0} ativo={filtroStatus === "teto"} clicar={() => alternar("teto")} />
        <Cartao titulo="Pago" valor={centavos(soma((o) => o.status === "pago"))} detalhe={`${contagem("pago")} contas`} ativo={filtroStatus === "pago"} clicar={() => alternar("pago")} />
        <Cartao titulo="Pago por terceiros" valor={centavos(soma((o) => o.status === "pago_por_terceiro"))} detalhe={`${contagem("pago_por_terceiro")} contas`} ativo={filtroStatus === "pago_por_terceiro"} clicar={() => alternar("pago_por_terceiro")} />
      </div>

      {/* Filtro por status: um clique filtra, outro clique volta a todas. Só aparecem os status do mês. */}
      <div className="flex flex-wrap items-center gap-1.5 text-xs">
        <button onClick={() => setFiltroStatus("")}
          className={`rounded-full border px-2.5 py-0.5 ${!filtroStatus ? "border-zinc-900 bg-zinc-900 text-white dark:border-zinc-100 dark:bg-zinc-100 dark:text-zinc-900" : "border-zinc-300 hover:border-zinc-500 dark:border-zinc-700"}`}>
          Todas ({lista.filter((o) => mostrarInativas || !["cancelado", "fora_do_controle"].includes(o.status)).length})
        </button>
        {Object.entries(STATUS).filter(([k]) => contagem(k) > 0 || filtroStatus === k).map(([k, v]) => (
          <button key={k} onClick={() => alternar(k)} title={filtroStatus === k ? "Clique de novo para ver todas" : `Só ${v.rotulo.toLowerCase()}`}
            className={`rounded-full px-2.5 py-0.5 ${v.cor} ${filtroStatus === k ? "ring-2 ring-zinc-900 ring-offset-1 dark:ring-zinc-100 dark:ring-offset-zinc-950" : "opacity-80 hover:opacity-100"}`}>
            {v.rotulo} ({contagem(k)})
          </button>
        ))}
        {filtros[filtroStatus] && (
          <span className="ml-1 rounded-full bg-zinc-200 px-2.5 py-0.5 dark:bg-zinc-800">
            {filtros[filtroStatus].rotulo} ({filtros[filtroStatus].ids!.size})
            <button className="ml-1 text-zinc-500 hover:text-zinc-900 dark:hover:text-zinc-100" title="Tirar o filtro" onClick={() => setFiltroStatus("")}>×</button>
          </span>
        )}
      </div>

      {antigas.length > 0 && (
        <div className="rounded-lg border border-amber-300 bg-amber-50 px-2 py-1 text-sm dark:border-amber-800 dark:bg-amber-950/40">
          <b>{antigas.length} conta(s) a pagar em meses anteriores</b>{" "}
          <button className="text-xs underline" onClick={() => setVerAntigas(!verAntigas)}>{verAntigas ? "(ver menos)" : "(ver mais)"}</button>
          {verAntigas && (
            <div className="mt-1">
              {centavos(antigas.reduce((t, o) => t + (o.valor_centavos ?? 0), 0))}, esquecidas ou que deveriam ter outro status:{" "}
              {antigas.map((o, i) => (
                <span key={o.id}>{i > 0 && ", "}<button className="underline" onClick={() => setMes(o.competencia)}>{o.conta} ({nomeMes(o.competencia)})</button></span>
              ))}
            </div>
          )}
        </div>
      )}

      {sel.size > 0 && (
        <div className="sticky top-0 z-10 flex flex-wrap items-center gap-2 rounded-lg border border-zinc-300 bg-zinc-50 p-2 text-sm dark:border-zinc-700 dark:bg-zinc-900">
          <b>{sel.size} selecionada(s)</b>
          <span className="num text-zinc-500">{centavos(lista.filter((o) => sel.has(o.id)).reduce((t, o) => t + (o.valor_centavos ?? 0), 0))}</span>
          <span className="ml-2">status:</span>
          <select className="campo !w-44" value={loteStatus} onChange={(e) => setLoteStatus(e.target.value)}>
            {Object.entries(STATUS).filter(([k]) => k !== "pago").map(([k, v]) => <option key={k} value={k}>{v.rotulo}</option>)}
          </select>
          <button className="btn" disabled={ocupado} onClick={() => emLote(() => ({ status: loteStatus }))}>Aplicar</button>
          <span className="ml-2">pagar com o valor de cada uma em</span>
          <input type="date" className="campo !w-40" value={loteData} onChange={(e) => setLoteData(e.target.value)} />
          <button className="btn" disabled={ocupado} onClick={() => emLote((o) => (o.valor_centavos == null ? "sem valor" : { status: "pago", valor_centavos: o.valor_centavos, pago_em: loteData }))}>Pagar</button>
          <button className="btn ml-auto" onClick={() => setSel(new Set())}>Limpar seleção</button>
        </div>
      )}

      {erro && <p className="rounded-md bg-rose-100 px-3 py-2 text-sm text-rose-900 dark:bg-rose-900/40 dark:text-rose-200">{erro}</p>}

      <div className="overflow-x-auto rounded-lg border border-zinc-200 dark:border-zinc-800">
        <table className="w-full text-sm">
          <thead className="bg-zinc-100 text-left text-xs uppercase text-zinc-500 dark:bg-zinc-900">
            <tr>
              <th className="px-2 py-2"><input type="checkbox" title="Selecionar todas as visíveis" checked={visiveis.length > 0 && visiveis.every((o) => sel.has(o.id))}
                onChange={(e) => setSel(e.target.checked ? new Set(visiveis.map((o) => o.id)) : new Set())} /></th>
              <th className="cursor-pointer px-3 py-2" onClick={() => setOrdem("data")} title="Ordenar por data">Alvo{ordem === "data" && " ▾"}</th><th className="px-3 py-2">Vcto</th>
              <th className="cursor-pointer px-3 py-2" onClick={() => setOrdem("conta")} title="Ordenar por nome">Conta{ordem === "conta" && " ▾"}</th>
              <th className="cursor-pointer px-3 py-2 text-right" onClick={() => setOrdem(ordem === "valor" ? "variacao" : "valor")}
                title="Clique: maior valor; de novo: maior variação contra o mês anterior">{ordem === "variacao" ? "Valor (variação ▾)" : `Valor${ordem === "valor" ? " ▾" : ""}`}</th><th className="px-3 py-2">Status</th><th className="px-3 py-2" title="Quando outra pessoa paga a conta: fica a pagar para você lembrar e conferir, e o botão marca quando ela pagou. A contabilidade segue o lançamento escolhido ao pagar (modelo da conta).">Quem paga</th><th className="px-3 py-2">Pagamento</th><th className="px-3 py-2">Obs.</th>
            </tr>
          </thead>
          <tbody>
            {visiveis.map((o, i) => <Linha key={o.id} o={o} atualizado={(n) => setLista((l) => l.map((x) => (x.id === n.id ? n : x)))} mover={ordem === "data" && (mesmoDia(visiveis[i - 1], o) || mesmoDia(o, visiveis[i + 1])) ? (d) => mover(i, d) : undefined} atrasada={emAberto(o.status) && (vence(o) ?? "9") < hoje()} alvoPassou={emAberto(o.status) && (o.data_alvo ?? "9") < hoje()} alterar={alterar} editar={() => setEditando(o)} selecionada={sel.has(o.id)} marcar={() => marcar(o.id)} anterior={anterior.get(o.conta_id)} />)}
            {visiveis.length === 0 && (
              <tr><td colSpan={9} className="px-3 py-6 text-center text-zinc-500">{lista.length && (filtroStatus || busca) ? "Nada com esse filtro neste mês." : `Sem ocorrências em ${nomeMes(mes)}.`}</td></tr>
            )}
          </tbody>
        </table>
      </div>
      <p className="text-xs text-zinc-500">Clique no nome da conta para editar valor, datas, contrapartida e observação, ou apagar. {visiveis.length} de {lista.length} linhas.</p>
      {editando && <EditarOcorrencia o={editando} fechar={() => setEditando(null)}
        salvo={(n) => setLista((l) => (n ? l.map((x) => (x.id === editando.id ? n : x)) : l.filter((x) => x.id !== editando.id)))} />}
      {lancando && <LancarConta mes={mes} existentes={new Set(lista.map((o) => o.conta_id))} fechar={() => setLancando(false)}
        criado={(n) => setLista((l) => [...l, n])} />}
    </div>
  )
}

function Cartao({ titulo, valor, detalhe, alerta, aviso, ativo, clicar }: { titulo: string; valor: string; detalhe: string; alerta?: boolean; aviso?: boolean; ativo?: boolean; clicar?: () => void }) {
  return (
    <button type="button" onClick={clicar} title={ativo ? "Clique de novo para ver todas" : "Clique para filtrar a lista"}
      className={`rounded-lg border p-3 text-left transition hover:shadow-sm ${ativo ? "ring-2 ring-zinc-900 dark:ring-zinc-100" : ""} ${alerta ? "border-rose-300 bg-rose-50 dark:border-rose-800 dark:bg-rose-950" : aviso ? "border-amber-300 bg-amber-50 dark:border-amber-800 dark:bg-amber-950/40" : "border-zinc-200 bg-white hover:border-zinc-400 dark:border-zinc-800 dark:bg-zinc-900"}`}>
      <div className="text-xs uppercase text-zinc-500">{titulo}</div>
      <div className="num text-xl font-semibold">{valor}</div>
      <div className="num text-xs text-zinc-500">{detalhe}</div>
    </button>
  )
}

// As contas do lançamento além da despesa (ou a contrapartida, no padrão).
function resumoLancamento(o: Ocorrencia) {
  try {
    const l = JSON.parse(o.lancamentos || "[]") as { conta: string }[]
    if (l.length >= 2) return l.filter((x) => x.conta !== o.conta_hledger).map((x) => x.conta).join(", ")
  } catch { /* padrão */ }
  return o.contrapartida
}

function Linha({ o, atrasada, alvoPassou, alterar, editar, selecionada, marcar, anterior, mover, atualizado }: { o: Ocorrencia; atualizado: (o: Ocorrencia) => void; mover?: (d: -1 | 1) => void; atrasada: boolean; alvoPassou: boolean; alterar: (o: Ocorrencia, alt: Record<string, unknown>) => void; editar: () => void; selecionada: boolean; marcar: () => void; anterior?: number }) {
  const [pagando, setPagando] = useState(false)
  const st = STATUS[o.status] ?? { rotulo: o.status, cor: "" }

  return (
    <tr className={`border-t border-zinc-200 dark:border-zinc-800 ${atrasada ? "bg-rose-50 dark:bg-rose-950/40" : ""}`}>
      <td className="px-2 py-1.5"><input type="checkbox" checked={selecionada} onChange={marcar} /></td>
      <td className={`num px-3 py-1.5 ${alvoPassou && !atrasada ? "font-semibold text-amber-700 dark:text-amber-400" : ""}`} title={alvoPassou && !atrasada ? "A data alvo passou, mas ainda não venceu" : ""}>{diaMes(o.data_alvo)}</td>
      <td className="num px-3 py-1.5 text-zinc-500">{diaMes(o.vencimento)}</td>
      <td className="px-3 py-1.5">
        <button className="text-left underline decoration-zinc-300 underline-offset-2 hover:decoration-zinc-600" onClick={editar}>{o.conta}</button>
        {mover && (
          <span className="ml-1 whitespace-nowrap text-xs text-zinc-400">
            <button className="hover:text-zinc-900 dark:hover:text-zinc-100" title="Subir (entre as contas do mesmo dia; vale para os próximos meses)" onClick={() => mover(-1)}>↑</button>
            <button className="hover:text-zinc-900 dark:hover:text-zinc-100" title="Descer (entre as contas do mesmo dia; vale para os próximos meses)" onClick={() => mover(1)}>↓</button>
          </span>
        )}
        <div className="text-xs text-zinc-500">{o.conta_hledger}</div>
      </td>
      <td className="num px-3 py-1.5 text-right">
        {centavos(o.valor_centavos)}
        {o.conta_teto != null && o.valor_centavos != null && o.valor_centavos > o.conta_teto && (
          <div className="text-[10px] font-semibold text-rose-600" title="Teto definido na aba Contas">acima do teto ({centavos(o.conta_teto)})</div>
        )}
        {anterior != null && o.valor_centavos != null && anterior !== o.valor_centavos && (() => {
          // Mês anterior zerado (sem consumo): sem porcentagem, só o valor de antes.
          if (anterior === 0) return <div className="text-[10px] text-zinc-500" title="mês anterior: R$ 0,00">▲ antes {centavos(0)}</div>
          const d = (o.valor_centavos - anterior) / anterior
          if (Math.abs(d) < 0.05) return null
          return <div className={`text-[10px] ${Math.abs(d) >= 0.2 ? "font-semibold text-rose-600" : "text-zinc-500"}`} title={`mês anterior: ${centavos(anterior)}`}>
            {d > 0 ? "▲" : "▼"} {Math.round(Math.abs(d) * 100)}% ({centavos(anterior)})
          </div>
        })()}
      </td>
      <td className="px-3 py-1.5">
        <select value={o.status} onChange={(e) => alterar(o, { status: e.target.value })}
          className={`rounded px-1.5 py-0.5 text-xs ${st.cor}`} title={o.situacao_original ? `Planilha: ${o.situacao_original}` : ""}>
          {Object.entries(STATUS).map(([k, v]) => <option key={k} value={k}>{v.rotulo}</option>)}
        </select>
      </td>
      <td className="px-3 py-1.5">
        <input key={o.pagador} defaultValue={o.pagador} placeholder="você"
          title="Quem paga quando não é você (para lembrar e conferir). Enter ou sair do campo grava."
          onKeyDown={(e) => e.key === "Enter" && (e.target as HTMLInputElement).blur()}
          onBlur={(e) => e.target.value.trim() !== o.pagador && alterar(o, { pagador: e.target.value.trim() })}
          className="w-24 rounded border border-transparent bg-transparent px-1 py-0.5 text-xs hover:border-zinc-300 focus:border-zinc-300 dark:hover:border-zinc-700" />
      </td>
      <td className="px-3 py-1.5">
        {o.status === "pago" ? (
          <button className="num text-left text-xs text-zinc-500 underline decoration-zinc-300 underline-offset-2" title="Ver ou ajustar o lançamento no hledger" onClick={() => setPagando(true)}>
            {o.pago_em ? diaMes(o.pago_em) : "sem data"} · {resumoLancamento(o)}
          </button>
        ) : (
          o.pagador && emAberto(o.status)
            ? <button className="btn" title={`Marca como pago por ${o.pagador} (não entra na sua contabilidade)`} onClick={() => alterar(o, { status: "pago_por_terceiro" })}>{o.pagador} pagou</button>
            : <button className="btn" onClick={() => setPagando(true)}>Pagar</button>
        )}
        {pagando && <Pagar o={o} fechar={() => setPagando(false)} pago={(n) => atualizado(n)} />}
      </td>
      <td className="min-w-48 max-w-80 px-3 py-1.5 text-xs text-zinc-500">
        {/* Cresce com o texto (quebra linha); Enter grava, Shift+Enter quebra linha. */}
        <textarea key={o.observacao} defaultValue={o.observacao} rows={1}
          onKeyDown={(e) => { if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); (e.target as HTMLTextAreaElement).blur() } }}
          onBlur={(e) => e.target.value !== o.observacao && alterar(o, { observacao: e.target.value })}
          className="w-full resize-none bg-transparent [field-sizing:content]" placeholder="—" />
        <Anexos o={o} atualizado={atualizado} />
      </td>
    </tr>
  )
}

// Arquivos anexados (boleto, fatura, comprovante): abre em outra aba; 📎 anexa mais um.
function Anexos({ o, atualizado }: { o: Ocorrencia; atualizado: (o: Ocorrencia) => void }) {
  const [enviando, setEnviando] = useState(false)
  const enviar = async (f?: File) => {
    if (!f) return
    setEnviando(true)
    try {
      atualizado({ ...o, anexos: await api.anexar(o.id, f) })
    } catch (e) {
      alert(`Não anexou: ${(e as Error).message}`)
    } finally {
      setEnviando(false)
    }
  }
  const remover = async (nome: string) => {
    if (!confirm(`Remover o anexo ${nome}? (continua no histórico dos dados)`)) return
    try {
      atualizado({ ...o, anexos: await api.removerAnexo(o.id, nome) })
    } catch (e) {
      alert(`Não removeu: ${(e as Error).message}`)
    }
  }
  return (
    <div className="flex flex-wrap items-center gap-x-2">
      {(o.anexos ?? []).map((n) => (
        <span key={n} className="whitespace-nowrap">
          <a href={api.urlAnexo(o.id, n)} target="_blank" rel="noreferrer" className="underline decoration-zinc-300 underline-offset-2 hover:text-zinc-900 dark:hover:text-zinc-100" title="Abrir o anexo">📄 {n}</a>
          <button className="ml-0.5 text-zinc-400 hover:text-rose-600" title="Remover o anexo" onClick={() => remover(n)}>×</button>
        </span>
      ))}
      <label className="cursor-pointer text-zinc-400 hover:text-zinc-900 dark:hover:text-zinc-100" title="Anexar arquivo (boleto, fatura, comprovante)">
        {enviando ? "enviando…" : "📎"}
        <input type="file" className="hidden" disabled={enviando} onChange={(e) => { enviar(e.target.files?.[0]); e.target.value = "" }} />
      </label>
    </div>
  )
}
