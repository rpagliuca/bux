import { Assinatura } from "./Logotipo"
import { lazy, Suspense, useEffect, useState } from "react"
import { api } from "./api"
import Agenda from "./Agenda"
import Conciliacao from "./Conciliacao"
import Contas from "./Contas"
import Historico from "./Historico"
import Extratos from "./Extratos"
import Grade from "./Grade"
import Relatorios from "./Relatorios"
// O painel traz a biblioteca de gráficos: carrega só quando a aba é aberta.
const Painel = lazy(() => import("./Painel"))

const ABAS = [
  { id: "agenda", rotulo: "Agenda" },
  { id: "grade", rotulo: "Grade" },
  { id: "painel", rotulo: "Painel" },
  { id: "relatorios", rotulo: "Relatórios" },
  { id: "extratos", rotulo: "Extratos" },
  { id: "conciliacao", rotulo: "Conciliação" },
  { id: "contas", rotulo: "Contas" },
  { id: "historico", rotulo: "Histórico" },
] as const
type Aba = (typeof ABAS)[number]["id"]

function abaDaUrl(): Aba {
  const h = location.hash.slice(1)
  return (ABAS.find((a) => a.id === h)?.id ?? "agenda") as Aba
}

export default function App() {
  const [aba, setAba] = useState<Aba>(abaDaUrl)
  const [email, setEmail] = useState("")
  useEffect(() => { api.eu().then((e) => setEmail(e.email)).catch(() => {}) }, [])
  useEffect(() => {
    const f = () => setAba(abaDaUrl())
    addEventListener("hashchange", f)
    return () => removeEventListener("hashchange", f)
  }, [])
  return (
    <div className="mx-auto max-w-7xl px-4 py-4">
      <header className="mb-4 flex flex-wrap items-center gap-4">
        <h1><Assinatura className="h-9 w-auto text-[#061f0c] dark:text-zinc-100" /></h1>
        <nav className="flex gap-1">
          {ABAS.map((a) => (
            <a key={a.id} href={`#${a.id}`}
              className={`rounded-md px-3 py-1.5 text-sm ${aba === a.id ? "bg-zinc-900 text-white dark:bg-zinc-100 dark:text-zinc-900" : "hover:bg-zinc-200 dark:hover:bg-zinc-800"}`}>
              {a.rotulo}
            </a>
          ))}
        </nav>
        {email && (
          <span className="ml-auto text-xs text-zinc-500">{email} · <a className="underline" href="/login/sair">sair</a></span>
        )}
      </header>
      {aba === "agenda" && <Agenda />}
      {aba === "grade" && <Grade />}
      {aba === "painel" && <Suspense fallback={<p className="text-sm text-zinc-500">carregando gráficos…</p>}><Painel /></Suspense>}
      {aba === "relatorios" && <Relatorios />}
      {aba === "extratos" && <Extratos />}
      {aba === "conciliacao" && <Conciliacao />}
      {aba === "contas" && <Contas />}
      {aba === "historico" && <Historico />}
    </div>
  )
}
