# bux

Finanças pessoais sobre o [hledger](https://hledger.org): o hledger guarda as transações (extratos,
ativos, despesas) em texto; o bux acrescenta o que ele não faz bem, a **agenda de contas a pagar**
(boletos, faturas, mensalidades) com status por mês, e vai ganhar frontend com relatórios e
gráficos e um servidor MCP para agentes de IA.

O nome vem de *bucks*. Este repositório é o código genérico; a configuração e os dados de cada
pessoa ficam em repositórios dela.

## Modelo

- **Conta** (SQLite): uma obrigação recorrente, com dia de vencimento, data alvo de pagamento e a
  conta do hledger que ela movimenta.
- **Ocorrência** (SQLite): a conta numa competência (`AAAA-MM`), com valor, status e quem pagou.
  Status: `a_pagar`, `pago`, `sem_consumo`, `pago_por_terceiro`, `cancelado`, `previsao`,
  `desconhecido`.
- **Transação** (hledger): cada ocorrência `pago` com valor vira uma transação com a tag
  `bux:<id da ocorrência>`, a competência e a origem da data.

## O que tem

- **Frontend** (`bux servir`, só loopback, sem login): Agenda do mês (status, pagar com valor e
  data, observação, gerar o mês), Painel (gráficos mensais por grupo de contas, despesas × dívidas
  pagas × receitas, maiores grupos, casas por cidade), Relatórios (qualquer relatório do hledger,
  com atalhos), Conciliação e Contas.
- **Login pelo Google** (`-endereco-com-login` + `-login login.json`, desenho do
  [rex](https://github.com/rpagliuca/rex), `docs/login.md`): frontend e API só para os e-mails
  liberados, e o MCP remoto em `/mcp` (OAuth 2.1) para usar como conector no app do Claude. O
  `-endereco` sem login fica só em loopback, para o MCP local.
- **MCP** (`bux mcp`, stdio): `agenda`, `resumo_do_mes`, `marcar_pago`, `alterar_ocorrencia`,
  `gerar_mes`, `listar_contas`, `relatorio_hledger`, `importar_extrato`, `conciliacao`.
- **Journals**: cada ocorrência `pago` com valor vira uma transação em `journals/bux-AAAA.journal`
  (regravados a cada alteração; com `-git`, commit no diretório de dados). A data é a do pagamento,
  senão a data alvo, o vencimento ou o dia 1 da competência (a tag `data:` diz qual).
- **Extratos**: `bux importar-extrato CONTA arquivo.csv` roda `hledger import` com
  `regras/CONTA.rules` para `journals/extratos.journal`, sem duplicar ([exemplos](exemplos/regras)).
- **Conciliação**: o pagamento da agenda sai de `ativos:a conciliar` e o extrato entra nela; o
  saldo zera quando os dois lados existem. O relatório pareia por valor e data e mostra o que sobra
  de cada lado.
- **Migração de planilha**: `bux importar-planilha` lê uma planilha-calendário em CSV (uma linha
  por conta, um bloco de colunas por mês), com um JSON que traduz cada texto da coluna Situação para
  status, pagador e contrapartida, dá a conta do hledger e as tags de cada linha e corrige
  ocorrências específicas (`ajustes`). Exemplo em
  [`internal/planilha/testdata/config.json`](internal/planilha/testdata/config.json).

Status de uma ocorrência: `a_pagar`, `pago`, `sem_consumo`, `pago_por_terceiro`, `cancelado`,
`previsao`, `desconhecido`, `em_cancelamento` (cancelamento pedido; pode vir residual) e
`em_contratacao` (a cobrança pode começar). Gerar o mês repete `pago_por_terceiro`, `previsao`,
`em_cancelamento` e `em_contratacao` do mês anterior e estima o valor pelo último conhecido.

## Usar

```bash
make build                                   # frontend (npm) + binário
./bux servir -dados DIR -git                 # http://127.0.0.1:8799
claude mcp add bux -- "$PWD/bux" mcp -dados DIR -git
```

O diretório de dados tem `bux.db`, `principal.journal` (que inclui `journals/bux.journal`,
`journals/extratos.journal` e o que mais você quiser), `regras/` e `extratos/`. O journal
principal precisa de `decimal-mark ,`, `commodity R$ 1.000,00` e dos tipos de conta
(`account ativos ; type: A`, e assim por diante), porque os nomes são em português.

## Desenvolver

```bash
go test ./...
```
