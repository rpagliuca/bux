package ferramentas

import (
	"testing"

	"github.com/rpagliuca/bux/internal/app"
	"github.com/rpagliuca/bux/internal/banco"
)

// As instruções de pagamento ficam nas observações da conta e têm de chegar ao agente
// tanto pela lista de contas quanto pela agenda do mês.
func TestObservacoesDaContaNoMCP(t *testing.T) {
	a, err := app.Abrir(t.TempDir(), "hledger", false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Fechar()
	const obs = "Imobiliária Exemplo\nPIX: chave de teste"
	c, _ := a.Banco.SalvarConta(banco.Conta{Nome: "Aluguel", ContaHledger: "despesas:casa:aluguel", Ativa: true, Observacoes: obs})
	a.Banco.SalvarOcorrencia(banco.Ocorrencia{ContaID: c, Competencia: "2027-01", Status: "a_pagar", Observacao: "só deste mês"})
	cs := sessao(t, Novo(a))

	var l Contas
	if e := chamar(t, cs, "listar_contas", map[string]any{}, &l); e != "" || len(l.Contas) != 1 || l.Contas[0].Observacoes != obs {
		t.Fatalf("listar_contas %+v %q", l, e)
	}
	var ag Lista
	if e := chamar(t, cs, "agenda", map[string]any{"de": "2027-01", "ate": "2027-01"}, &ag); e != "" || len(ag.Ocorrencias) != 1 ||
		ag.Ocorrencias[0].ContaObservacoes != obs || ag.Ocorrencias[0].Observacao != "só deste mês" {
		t.Fatalf("agenda %+v %q", ag, e)
	}
}
