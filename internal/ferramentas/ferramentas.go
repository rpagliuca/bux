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
Status: a_faturar (a conta ainda não chegou: valor estimado; informar o valor a torna a_pagar), a_pagar (conta chegou, valor conhecido), pago, sem_consumo, pago_por_terceiro, cancelado, previsao, desconhecido, em_cancelamento (pediu para cancelar; pode vir residual), em_contratacao (cobrança pode começar), fora_do_controle (no mês, a conta é de outra pessoa: some da agenda). pago_por_terceiro é para acompanhar quem paga (duplo controle).
Rotina: a agenda do mês atual e do próximo é criada sozinha; ao pagar, marcar_pago com o valor real e a data (gera a transação no hledger com a tag bux:<id>). "O que vence esta semana?": agenda com status a_pagar,a_faturar e o mês atual. A agenda gerada nasce a_faturar. Relatórios: relatorio_hledger (bal, is, bs, cf, reg...), só leitura.
Lançar conta nova ou avulsa num mês: lancar_conta; contas recorrentes: criar_conta, alterar_conta; apagar um lançamento: apagar_ocorrencia. Toda alteração (de qualquer origem) fica no historico com as versões dos objetos. Nada se desfaz: restaurar_versao põe um objeto como estava logo depois de um evento; voltar_ao_ponto põe tudo como estava num momento (simule antes e mostre o plano). Extratos: importar_extrato (simular primeiro); conciliacao pareia agenda e extrato.
Ao pagar, o lançamento no hledger segue o modelo da conta (campo modelo: [{conta, parte}], parte "100%", "-40%", "R$ 10,00" ou "" para fechar em zero); para um lançamento diferente, mande lancamentos [{conta, valor_centavos}]. O campo pagador é só informativo. Ao alterar algo, diga o que ficou gravado (conta, mês, status, valor, lançamento).
Anexos (boleto, fatura, comprovante) por ocorrência: listar_anexos, anexar (caminho local ou base64), baixar_anexo, remover_anexo; antes de anexar, veja se o mesmo documento já está lá com outro nome.`

// Ferramentas guarda o app.
type Ferramentas struct {
	a *app.App
	// local: MCP por stdio na máquina do bux; só então as ferramentas leem e gravam caminhos do disco.
	local bool
}

// Novo cria as ferramentas do conector remoto (sem acesso a caminhos do disco).
func Novo(a *app.App) *Ferramentas { return &Ferramentas{a: a} }

// NovoLocal cria as ferramentas do MCP por stdio, que podem ler e gravar caminhos do disco.
func NovoLocal(a *app.App) *Ferramentas { return &Ferramentas{a: a, local: true} }

// Servidor monta o servidor MCP.
func (f *Ferramentas) Servidor() *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "bux", Version: "0.1.0"}, &mcp.ServerOptions{Instructions: instrucoes})
	mcp.AddTool(s, &mcp.Tool{Name: "agenda", Description: "Lista ocorrências da agenda (conta num mês), filtrando por competência AAAA-MM (de/ate), status e trecho do nome da conta. Sem filtro de mês, usa o mês atual. conta_observacoes traz as instruções de pagamento da conta; observacao é só daquele mês."}, f.agenda)
	mcp.AddTool(s, &mcp.Tool{Name: "resumo_do_mes", Description: "Contagem e soma por status de uma competência, com quantas a_pagar ou a_faturar estão atrasadas e quantas vencem em 7 dias."}, f.resumo)
	mcp.AddTool(s, &mcp.Tool{Name: "marcar_pago", Description: "Marca uma ocorrência como paga, com o valor real (centavos) e a data do pagamento (AAAA-MM-DD; padrão hoje). Gera a transação no hledger."}, f.marcarPago)
	mcp.AddTool(s, &mcp.Tool{Name: "alterar_ocorrencia", Description: "Altera status, valor (centavos), data de pagamento, vencimento, data alvo, pagador (quem paga quando não é o dono), contrapartida (conta do hledger de onde saiu o dinheiro) ou observação de uma ocorrência. Datas em AAAA-MM-DD; \"\" limpa."}, f.alterar)
	mcp.AddTool(s, &mcp.Tool{Name: "gerar_mes", Description: "Cria as ocorrências de uma competência (AAAA-MM; só o mês atual ou o próximo) para as contas ativas que ainda não a têm, com o último valor como estimativa. O servidor já faz isso sozinho de hora em hora."}, f.gerarMes)
	mcp.AddTool(s, &mcp.Tool{Name: "listar_contas", Description: "Lista as contas recorrentes (boletos, faturas), com conta do hledger, dias de vencimento e alvo, se está ativa, tags, teto e observacoes (instruções de pagamento: para quem, PIX, banco)."}, f.contas)
	mcp.AddTool(s, &mcp.Tool{Name: "relatorio_hledger", Description: "Roda um relatório do hledger, só leitura: comando (bal, is, bs, cf, reg, aregister, print, accounts, stats, payees, tags, activity...) e args (consulta e opções, como 'despesas --depth 3 -M -b 2025'). Devolve o texto."}, f.relatorio)
	mcp.AddTool(s, &mcp.Tool{Name: "importar_extrato", Description: "Importa um extrato CSV com hledger import, usando as regras regras/<conta>.rules do diretório de dados; não duplica o que já foi importado. Use simular=true primeiro para ver as transações."}, f.importar)
	mcp.AddTool(s, &mcp.Tool{Name: "conciliacao", Description: "Pareia pagamentos da agenda com lançamentos de extrato pela conta de passagem 'ativos:a conciliar' (mesmo valor, até N dias). Mostra os pares, o que só está na agenda (falta extrato ou foi pago por outro meio) e o que só está no extrato (despesa sem conta na agenda)."}, f.conciliacao)
	mcp.AddTool(s, &mcp.Tool{Name: "lancar_conta", Description: "Lança uma conta num mês (competência AAAA-MM): de uma conta recorrente existente (conta_id, quando o mês ainda não a tem) ou de uma conta nova (nova_conta + conta_hledger; recorrente=true para ela entrar nos próximos meses). Vencimento e data alvo em AAAA-MM-DD, valor em centavos."}, f.lancar)
	mcp.AddTool(s, &mcp.Tool{Name: "apagar_ocorrencia", Description: "Apaga o lançamento de uma conta num mês (o estado anterior fica no histórico)."}, f.apagar)
	mcp.AddTool(s, &mcp.Tool{Name: "criar_conta", Description: "Cria uma conta recorrente (nome, conta_hledger, dia_vencimento, dia_alvo, tags, observacoes). Ativa: entra na agenda do mês atual e do próximo na geração automática."}, f.criarConta)
	mcp.AddTool(s, &mcp.Tool{Name: "alterar_conta", Description: "Altera uma conta recorrente: nome, conta_hledger, dias de vencimento e alvo (0 limpa), ativa, tags, observacoes. Meses já lançados não mudam de data."}, f.alterarConta)
	mcp.AddTool(s, &mcp.Tool{Name: "historico", Description: "Histórico de alterações (quem, quando, de onde, o que mudou), mais recentes primeiro; filtro opcional por ref, como ocorrencia:123 ou conta:5."}, f.historico)
	mcp.AddTool(s, &mcp.Tool{Name: "restaurar_versao", Description: "Versão de objeto: põe o objeto de um evento do histórico (id) como estava logo depois dele (conta do mês, conta recorrente ou transação). Depois de um apagamento a versão é 'não existe'; para trazer de volta, restaure o evento anterior. Vira uma operação nova; nada se perde."}, f.restaurar)
	mcp.AddTool(s, &mcp.Tool{Name: "voltar_ao_ponto", Description: "Versão global: põe tudo o que mudou depois de um evento (id) ou de um instante (quando, RFC 3339) como estava ali. Use simular=true primeiro e mostre o plano; recusa se algum evento posterior não tiver versão guardada. Para reverter, volte ao ponto de antes dele."}, f.voltar)
	mcp.AddTool(s, &mcp.Tool{Name: "lancar_transacao", Description: "Grava uma transação livre do hledger em manual.journal (transferência entre contas, compra de ativo, saldo inicial, ajuste): data AAAA-MM-DD, descrição e lançamentos [{conta, valor_centavos}]; os valores somam zero ou um fica sem valor. Conferida com hledger check antes de gravar. comentario vira tags do hledger ('origem:123, x:y'): use para marcar de onde a transação veio e achar depois (relatorio_hledger print tag:origem=123)."}, f.lancarTransacao)
	mcp.AddTool(s, &mcp.Tool{Name: "remover_transacao", Description: "Tira do manual.journal a transação livre que tem a tag no comentário do cabeçalho (como 'origem:123', posta em lancar_transacao pelo campo comentario). Para corrigir uma transação, remova e lance de novo. Fica no histórico."}, f.removerTransacao)
	mcp.AddTool(s, &mcp.Tool{Name: "listar_anexos", Description: "Lista os anexos (boleto, fatura, comprovante) de uma ocorrência: nome e tamanho. A agenda também traz os nomes no campo anexos."}, f.listarAnexos)
	mcp.AddTool(s, &mcp.Tool{Name: "anexar", Description: "Anexa um documento (até 20 MB) a uma ocorrência (id da agenda): de um caminho local (só no MCP local) ou de conteudo_base64. nome é o nome do arquivo no bux (padrão: o do caminho); um anexo de mesmo nome é substituído. Fica no historico."}, f.anexar)
	mcp.AddTool(s, &mcp.Tool{Name: "baixar_anexo", Description: "Devolve um anexo de uma ocorrência: no MCP local, o caminho do arquivo (salvar_em copia para outro caminho; conteudo=true traz também o base64); no conector remoto, o conteúdo em base64."}, f.baixarAnexo)
	mcp.AddTool(s, &mcp.Tool{Name: "remover_anexo", Description: "Remove um anexo de uma ocorrência (continua no histórico do git dos dados). Fica no historico."}, f.removerAnexo)
	mcp.AddTool(s, &mcp.Tool{Name: "baixar_a_conciliar", Description: "Zera o saldo de 'ativos:a conciliar' acumulado antes de uma data (AAAA-MM-DD), contra patrimônio:pagamentos sem extrato: para pagamentos de antes de haver extratos importados, que nunca vão parear. Grava em manual.journal."}, f.baixa)
	return s
}

// AntesDe é a data de corte.
type AntesDe struct {
	AntesDe string `json:"antes_de" jsonschema:"AAAA-MM-DD; zera o saldo acumulado antes deste dia"`
}

func (f *Ferramentas) baixa(ctx context.Context, req *mcp.CallToolRequest, in AntesDe) (*mcp.CallToolResult, TextoTransacao, error) {
	txt, err := f.a.BaixarAConciliar(autor(ctx, req), in.AntesDe)
	return nil, TextoTransacao{txt}, err
}

// TextoTransacao devolve o que foi gravado.
type TextoTransacao struct {
	Texto string `json:"texto"`
}

func (f *Ferramentas) lancarTransacao(ctx context.Context, req *mcp.CallToolRequest, in app.Transacao) (*mcp.CallToolResult, TextoTransacao, error) {
	txt, err := f.a.LancarTransacao(autor(ctx, req), in)
	return nil, TextoTransacao{txt}, err
}

func (f *Ferramentas) lancar(ctx context.Context, req *mcp.CallToolRequest, in app.NovaOcorrencia) (*mcp.CallToolResult, servidor.OcorrenciaJSON, error) {
	o, err := f.a.CriarOcorrencia(autor(ctx, req), in)
	return nil, servidor.ParaJSON(o), err
}

// ID identifica um registro.
type ID struct {
	ID int64 `json:"id"`
}

// Ok confirma uma operação.
type Ok struct {
	Ok bool `json:"ok"`
}

func (f *Ferramentas) apagar(ctx context.Context, req *mcp.CallToolRequest, in ID) (*mcp.CallToolResult, Ok, error) {
	err := f.a.ApagarOcorrencia(autor(ctx, req), in.ID)
	return nil, Ok{err == nil}, err
}

func (f *Ferramentas) criarConta(ctx context.Context, req *mcp.CallToolRequest, in app.AlteracaoConta) (*mcp.CallToolResult, servidor.ContaJSON, error) {
	c, err := f.a.CriarConta(autor(ctx, req), in)
	return nil, servidor.ContaParaJSON(c), err
}

// AlteracaoContaMCP é a alteração de conta com id.
type AlteracaoContaMCP struct {
	ID int64 `json:"id" jsonschema:"id da conta"`
	app.AlteracaoConta
}

func (f *Ferramentas) alterarConta(ctx context.Context, req *mcp.CallToolRequest, in AlteracaoContaMCP) (*mcp.CallToolResult, servidor.ContaJSON, error) {
	c, err := f.a.AlterarConta(autor(ctx, req), in.ID, in.AlteracaoConta)
	return nil, servidor.ContaParaJSON(c), err
}

// FiltroHistorico filtra o histórico.
type FiltroHistorico struct {
	Ref    string `json:"ref,omitempty" jsonschema:"ocorrencia:ID, conta:ID ou mes:AAAA-MM"`
	Limite int    `json:"limite,omitempty" jsonschema:"padrão 50"`
}

// Eventos embrulha a lista.
type Eventos struct {
	Eventos []banco.Evento `json:"eventos"`
}

func (f *Ferramentas) historico(_ context.Context, _ *mcp.CallToolRequest, in FiltroHistorico) (*mcp.CallToolResult, Eventos, error) {
	if in.Limite <= 0 {
		in.Limite = 50
	}
	l, err := f.a.Historico(banco.FiltroHistorico{Ref: in.Ref, Limite: in.Limite})
	return nil, Eventos{l}, err
}

// Resultado descreve o que foi feito.
type Resultado struct {
	Resultado string `json:"resultado"`
}

func (f *Ferramentas) restaurar(ctx context.Context, req *mcp.CallToolRequest, in ID) (*mcp.CallToolResult, Resultado, error) {
	it, err := f.a.RestaurarVersao(autor(ctx, req), in.ID)
	if err != nil || it == nil {
		return nil, Resultado{"já estava nessa versão"}, err
	}
	return nil, Resultado{it.Acao + ": " + it.Alvo}, nil
}

// Ponto escolhe o momento de voltar_ao_ponto.
type Ponto struct {
	Evento  *int64 `json:"evento,omitempty" jsonschema:"id do evento: volta ao estado logo depois dele"`
	Quando  string `json:"quando,omitempty" jsonschema:"instante RFC 3339 (alternativa ao evento)"`
	Simular bool   `json:"simular,omitempty" jsonschema:"só diz o que faria"`
}

func (f *Ferramentas) voltar(ctx context.Context, req *mcp.CallToolRequest, in Ponto) (*mcp.CallToolResult, app.Plano, error) {
	var id int64
	switch {
	case in.Evento != nil:
		id = *in.Evento
	case in.Quando != "":
		t, err := time.Parse(time.RFC3339, in.Quando)
		if err != nil {
			return nil, app.Plano{}, err
		}
		if id, err = f.a.EventoAte(t); err != nil {
			return nil, app.Plano{}, err
		}
	default:
		return nil, app.Plano{}, fmt.Errorf("informe evento ou quando")
	}
	p, err := f.a.VoltarAoPonto(autor(ctx, req), id, in.Simular)
	return nil, p, err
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

func (f *Ferramentas) mesAtual() string { return f.a.Hoje().Format("2006-01") }

func (f *Ferramentas) agenda(_ context.Context, _ *mcp.CallToolRequest, in FiltroAgenda) (*mcp.CallToolResult, Lista, error) {
	fl := banco.Filtro{De: in.De, Ate: in.Ate, Status: in.Status, Conta: in.Conta}
	if fl.De == "" && fl.Ate == "" && fl.Conta == "" {
		fl.De, fl.Ate = f.mesAtual(), f.mesAtual()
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
		c = f.mesAtual()
	}
	r, err := f.a.ResumoDoMes(c, f.a.Hoje())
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
		c = f.mesAtual()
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
	Tags          string `json:"tags,omitempty"`
	TetoCentavos  *int64 `json:"teto_centavos,omitempty"`
	Observacoes   string `json:"observacoes,omitempty"`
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
			out.Contas = append(out.Contas, ContaMCP{c.ID, c.Nome, c.ContaHledger, c.DiaVencimento, c.DiaAlvo, c.Ativa, c.Tags, c.TetoCentavos, c.Observacoes})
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

// Tag identifica uma transação livre pela tag do comentário.
type Tag struct {
	Tag string `json:"tag" jsonschema:"tag do comentário, como origem:123"`
}

func (f *Ferramentas) removerTransacao(ctx context.Context, req *mcp.CallToolRequest, in Tag) (*mcp.CallToolResult, Resultado, error) {
	msg, err := f.a.RemoverTransacaoPorTag(autor(ctx, req), in.Tag)
	return nil, Resultado{"removida: " + msg}, err
}
