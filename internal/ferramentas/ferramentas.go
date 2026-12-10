// Package ferramentas é o servidor MCP do bux (stdio), para um agente de IA
// operar a agenda de contas e consultar o hledger.
package ferramentas

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rpagliuca/bux/internal/app"
	"github.com/rpagliuca/bux/internal/banco"
	"github.com/rpagliuca/bux/internal/servidor"
)

const instrucoes = `bux: finanças pessoais sobre o hledger. A agenda (contas recorrentes e a ocorrência de cada mês, com status) fica no banco do bux; as transações ficam no hledger. Valores em centavos nas ferramentas da agenda.
Status: a_pagar, pago, sem_consumo, pago_por_terceiro, cancelado, previsao, desconhecido, em_cancelamento (pediu para cancelar; pode vir residual), em_contratacao (cobrança pode começar).
Rotina: a agenda do mês atual e do próximo é criada sozinha; ao pagar, marcar_pago com o valor real e a data (gera a transação no hledger com a tag bux:<id>). "O que vence esta semana?": agenda com status a_pagar e o mês atual. Relatórios: relatorio_hledger (bal, is, bs, cf, reg...), só leitura.
Ao alterar algo, diga o que ficou gravado (conta, mês, status, valor).`

// Ferramentas guarda o app.
type Ferramentas struct{ a *app.App }

// Novo cria as ferramentas.
func Novo(a *app.App) *Ferramentas { return &Ferramentas{a: a} }

// Servidor monta o servidor MCP.
func (f *Ferramentas) Servidor() *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "bux", Version: "0.1.0"}, &mcp.ServerOptions{Instructions: instrucoes})
	mcp.AddTool(s, &mcp.Tool{Name: "agenda", Description: "Lista ocorrências da agenda (conta num mês), filtrando por competência AAAA-MM (de/ate), status e trecho do nome da conta. Sem filtro de mês, usa o mês atual."}, f.agenda)
	mcp.AddTool(s, &mcp.Tool{Name: "resumo_do_mes", Description: "Contagem e soma por status de uma competência, com quantas a_pagar estão atrasadas e quantas vencem em 7 dias."}, f.resumo)
	mcp.AddTool(s, &mcp.Tool{Name: "marcar_pago", Description: "Marca uma ocorrência como paga, com o valor real (centavos) e a data do pagamento (AAAA-MM-DD; padrão hoje). Gera a transação no hledger."}, f.marcarPago)
	mcp.AddTool(s, &mcp.Tool{Name: "alterar_ocorrencia", Description: "Altera status, valor (centavos), data de pagamento, pagador, contrapartida (conta do hledger de onde saiu o dinheiro) ou observação de uma ocorrência."}, f.alterar)
	mcp.AddTool(s, &mcp.Tool{Name: "gerar_mes", Description: "Cria as ocorrências de uma competência (AAAA-MM; só o mês atual ou o próximo) para as contas ativas que ainda não a têm, com o último valor como estimativa. O servidor já faz isso sozinho de hora em hora."}, f.gerarMes)
	mcp.AddTool(s, &mcp.Tool{Name: "listar_contas", Description: "Lista as contas recorrentes (boletos, faturas), com conta do hledger, dias de vencimento e alvo e se está ativa."}, f.contas)
	mcp.AddTool(s, &mcp.Tool{Name: "relatorio_hledger", Description: "Roda um relatório do hledger, só leitura: comando (bal, is, bs, cf, reg, aregister, print, accounts, stats, payees, tags, activity...) e args (consulta e opções, como 'despesas --depth 3 -M -b 2025'). Devolve o texto."}, f.relatorio)
	mcp.AddTool(s, &mcp.Tool{Name: "importar_extrato", Description: "Importa um extrato CSV com hledger import, usando as regras regras/<conta>.rules do diretório de dados; não duplica o que já foi importado. Use simular=true primeiro para ver as transações."}, f.importar)
	mcp.AddTool(s, &mcp.Tool{Name: "conciliacao", Description: "Pareia pagamentos da agenda com lançamentos de extrato pela conta de passagem 'ativos:a conciliar' (mesmo valor, até N dias). Mostra os pares, o que só está na agenda (falta extrato ou foi pago por outro meio) e o que só está no extrato (despesa sem conta na agenda)."}, f.conciliacao)
	return s
}

// PedidoConciliacao filtra a conciliação.
type PedidoConciliacao struct {
	Desde      string `json:"desde,omitempty" jsonschema:"AAAA-MM-DD; padrão tudo"`
	Tolerancia int    `json:"tolerancia_dias,omitempty" jsonschema:"distância máxima em dias; padrão 7"`
}

func (f *Ferramentas) conciliacao(ctx context.Context, _ *mcp.CallToolRequest, in PedidoConciliacao) (*mcp.CallToolResult, app.Conciliacao, error) {
	if in.Tolerancia <= 0 {
		in.Tolerancia = 7
	}
	c, err := f.a.Conciliar(ctx, in.Desde, in.Tolerancia)
	return nil, c, err
}

// FiltroAgenda são os filtros da agenda.
type FiltroAgenda struct {
	De     string   `json:"de,omitempty" jsonschema:"competência inicial AAAA-MM"`
	Ate    string   `json:"ate,omitempty" jsonschema:"competência final AAAA-MM"`
	Status []string `json:"status,omitempty" jsonschema:"status aceitos"`
	Conta  string   `json:"conta,omitempty" jsonschema:"trecho do nome da conta"`
}

// Lista embrulha a lista para a saída estruturada.
type Lista struct {
	Ocorrencias []servidor.OcorrenciaJSON `json:"ocorrencias"`
}

func mesAtual() string { return time.Now().Format("2006-01") }

func (f *Ferramentas) agenda(_ context.Context, _ *mcp.CallToolRequest, in FiltroAgenda) (*mcp.CallToolResult, Lista, error) {
	fl := banco.Filtro{De: in.De, Ate: in.Ate, Status: in.Status, Conta: in.Conta}
	if fl.De == "" && fl.Ate == "" && fl.Conta == "" {
		fl.De, fl.Ate = mesAtual(), mesAtual()
	}
	l, err := f.a.Banco.Ocorrencias(fl)
	out := Lista{Ocorrencias: []servidor.OcorrenciaJSON{}}
	for _, o := range l {
		out.Ocorrencias = append(out.Ocorrencias, servidor.ParaJSON(o))
	}
	return nil, out, err
}

// Competencia identifica um mês.
type Competencia struct {
	Competencia string `json:"competencia,omitempty" jsonschema:"AAAA-MM; padrão o mês atual"`
}

func (f *Ferramentas) resumo(_ context.Context, _ *mcp.CallToolRequest, in Competencia) (*mcp.CallToolResult, app.Resumo, error) {
	c := in.Competencia
	if c == "" {
		c = mesAtual()
	}
	r, err := f.a.ResumoDoMes(c, time.Now().UTC().Truncate(24*time.Hour))
	return nil, r, err
}

// Pagamento marca uma ocorrência como paga.
type Pagamento struct {
	ID            int64  `json:"id" jsonschema:"id da ocorrência"`
	ValorCentavos *int64 `json:"valor_centavos,omitempty" jsonschema:"valor pago em centavos; padrão o valor já registrado"`
	PagoEm        string `json:"pago_em,omitempty" jsonschema:"AAAA-MM-DD; padrão hoje"`
	Contrapartida string `json:"contrapartida,omitempty" jsonschema:"conta do hledger de onde saiu o dinheiro, como ativos:banco:nubank"`
}

func (f *Ferramentas) marcarPago(ctx context.Context, req *mcp.CallToolRequest, in Pagamento) (*mcp.CallToolResult, servidor.OcorrenciaJSON, error) {
	pago := banco.StatusPago
	alt := app.Alteracao{Status: &pago, ValorCentavos: in.ValorCentavos}
	if in.PagoEm != "" {
		alt.PagoEm = &in.PagoEm
	}
	if in.Contrapartida != "" {
		alt.Contrapartida = &in.Contrapartida
	}
	o, err := f.a.AlterarOcorrencia(autor(ctx, req), in.ID, alt)
	return nil, servidor.ParaJSON(o), err
}

// AlteracaoMCP é a alteração com id.
type AlteracaoMCP struct {
	ID int64 `json:"id" jsonschema:"id da ocorrência"`
	app.Alteracao
}

func (f *Ferramentas) alterar(ctx context.Context, req *mcp.CallToolRequest, in AlteracaoMCP) (*mcp.CallToolResult, servidor.OcorrenciaJSON, error) {
	o, err := f.a.AlterarOcorrencia(autor(ctx, req), in.ID, in.Alteracao)
	return nil, servidor.ParaJSON(o), err
}

// Criadas conta as ocorrências criadas.
type Criadas struct {
	Criadas []servidor.OcorrenciaJSON `json:"criadas"`
}

func (f *Ferramentas) gerarMes(ctx context.Context, req *mcp.CallToolRequest, in Competencia) (*mcp.CallToolResult, Criadas, error) {
	c := in.Competencia
	if c == "" {
		c = mesAtual()
	}
	l, err := f.a.GerarMes(autor(ctx, req), c)
	out := Criadas{Criadas: []servidor.OcorrenciaJSON{}}
	for _, o := range l {
		out.Criadas = append(out.Criadas, servidor.ParaJSON(o))
	}
	return nil, out, err
}

// ContaMCP é uma conta recorrente.
type ContaMCP struct {
	ID            int64  `json:"id"`
	Nome          string `json:"nome"`
	ContaHledger  string `json:"conta_hledger"`
	DiaVencimento *int   `json:"dia_vencimento"`
	DiaAlvo       *int   `json:"dia_alvo"`
	Ativa         bool   `json:"ativa"`
}

// Contas embrulha a lista.
type Contas struct {
	Contas []ContaMCP `json:"contas"`
}

// SoAtivas filtra as contas.
type SoAtivas struct {
	Todas bool `json:"todas,omitempty" jsonschema:"inclui as inativas"`
}

func (f *Ferramentas) contas(_ context.Context, _ *mcp.CallToolRequest, in SoAtivas) (*mcp.CallToolResult, Contas, error) {
	l, err := f.a.Banco.Contas()
	out := Contas{Contas: []ContaMCP{}}
	for _, c := range l {
		if c.Ativa || in.Todas {
			out.Contas = append(out.Contas, ContaMCP{c.ID, c.Nome, c.ContaHledger, c.DiaVencimento, c.DiaAlvo, c.Ativa})
		}
	}
	return nil, out, err
}

// Relatorio é um comando do hledger.
type Relatorio struct {
	Comando string `json:"comando" jsonschema:"bal, is, bs, cf, reg, aregister, print, accounts, stats..."`
	Args    string `json:"args,omitempty" jsonschema:"consulta e opções, como 'despesas --depth 2 -M -b 2026'"`
}

// Texto é a saída do relatório.
type Texto struct {
	Saida string `json:"saida"`
}

func (f *Ferramentas) relatorio(ctx context.Context, _ *mcp.CallToolRequest, in Relatorio) (*mcp.CallToolResult, Texto, error) {
	s, err := f.a.Hledger.Rodar(ctx, strings.TrimSpace(in.Comando), servidor.Dividir(in.Args))
	return nil, Texto{Saida: s}, err
}

// Extrato é um pedido de importação.
type Extrato struct {
	Conta   string `json:"conta" jsonschema:"nome das regras em regras/<conta>.rules, como nubank"`
	Arquivo string `json:"arquivo" jsonschema:"caminho do CSV no disco"`
	Simular bool   `json:"simular,omitempty" jsonschema:"só mostra o que seria importado"`
}

func (f *Ferramentas) importar(ctx context.Context, req *mcp.CallToolRequest, in Extrato) (*mcp.CallToolResult, app.ResultadoExtrato, error) {
	r, err := f.a.ImportarExtrato(autor(ctx, req), in.Conta, in.Arquivo, in.Simular)
	if err != nil {
		return nil, r, fmt.Errorf("%w\n%s", err, r.Saida)
	}
	return nil, r, nil
}

// autor anota no contexto quem chamou: o e-mail do conector remoto, ou "local" no MCP por stdio.
func autor(ctx context.Context, req *mcp.CallToolRequest) context.Context {
	quem := "local"
	if req != nil && req.Extra != nil && req.Extra.Header != nil {
		if e := req.Extra.Header.Get("X-Bux-Email"); e != "" {
			quem = e
		}
	}
	return app.ComAutor(ctx, quem, "mcp")
}
