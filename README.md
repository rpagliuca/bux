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

## Estado atual

- `bux importar-planilha`: importa uma planilha-calendário exportada em CSV (uma linha por conta,
  um bloco de colunas por mês, mês mais recente à esquerda ou à direita). Cabeçalho de mês
  incoerente com os vizinhos é corrigido e avisado; a tradução de cada texto da coluna Situação
  para status, pagador e contrapartida vem de um JSON (exemplo em
  [`internal/planilha/testdata/config.json`](internal/planilha/testdata/config.json)).
  Reimportar substitui as ocorrências da mesma origem.
- `bux gerar-journal`: escreve as ocorrências pagas em `<origem>-AAAA.journal` e um
  `<origem>.journal` que inclui todos. Data da transação: pagamento, senão data alvo, senão
  vencimento, senão o dia 1 da competência (a tag `data:` diz qual).
- `bux agenda` e `bux resumo`: listagem e totais por mês no terminal.

Próximos passos: frontend web com relatórios do hledger e gráficos, servidor MCP, importação de
extratos (regras CSV do hledger) e conciliação extrato × ocorrência.

## Usar

```bash
go build -o bux ./cmd/bux
./bux importar-planilha -banco bux.db -config config.json planilha.csv
./bux gerar-journal -banco bux.db -dir journals
hledger -f principal.journal bal -M   # com "include journals/planilha.journal" no principal
```

O journal principal precisa de `decimal-mark ,` e `commodity R$ 1.000,00`: os valores saem no
formato brasileiro.

## Desenvolver

```bash
go test ./...
```
