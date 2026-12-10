# Regras de importação de extratos

Arquivos de regras CSV do hledger ([manual](https://hledger.org/hledger.html#csv)). Copie para
`regras/<conta>.rules` no diretório de dados e importe com
`bux importar-extrato -dados DIR CONTA arquivo.csv` (ou a ferramenta MCP `importar_extrato`).
O arquivo vai para `extratos/<conta>/` e as transações para `journals/extratos.journal`; o
hledger guarda a data da última importação e não duplica.

Comece com `-simular` e refine os blocos `if` até `despesas:a classificar` ficar vazio.
