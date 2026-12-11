package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rpagliuca/bux/internal/banco"
)

func novo(t *testing.T) *App {
	t.Helper()
	a, err := Abrir(t.TempDir(), "hledger", false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Fechar() })
	return a
}

func p[T any](v T) *T { return &v }

var eu = ComAutor(context.Background(), "teste@exemplo", "web")

func TestGerarMesEPagar(t *testing.T) {
	a := novo(t)
	a.Agora = func() time.Time { return time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC) }
	luz, _ := a.Banco.SalvarConta(banco.Conta{Nome: "Luz", ContaHledger: "despesas:casa:luz", DiaVencimento: p(31), DiaAlvo: p(25), Ativa: true})
	escola, _ := a.Banco.SalvarConta(banco.Conta{Nome: "Escola", ContaHledger: "despesas:escola", DiaAlvo: p(5), Ativa: true})
	a.Banco.SalvarConta(banco.Conta{Nome: "Antiga", Ativa: false})
	a.Banco.DB().Exec(`UPDATE contas SET pagador = 'Fulana' WHERE id = ?`, escola) // quem paga vem da conta
	a.Banco.SalvarOcorrencia(banco.Ocorrencia{ContaID: luz, Competencia: "2026-01", Status: "pago", ValorCentavos: p(int64(12345)), Contrapartida: "ativos:x"})
	a.Banco.SalvarOcorrencia(banco.Ocorrencia{ContaID: escola, Competencia: "2026-01", Status: "pago_por_terceiro", Pagador: "Fulana"})

	criadas, err := a.GerarMes(eu, "2026-02")
	if err != nil || len(criadas) != 2 {
		t.Fatalf("criadas %d, %v", len(criadas), err)
	}
	l, _ := a.Banco.Ocorrencias(banco.Filtro{De: "2026-02"})
	var luzFev banco.Ocorrencia
	for _, o := range l {
		switch o.ContaNome {
		case "Luz":
			luzFev = o
			if o.Status != "a_faturar" || *o.ValorCentavos != 12345 || o.Vencimento.Format("2006-01-02") != "2026-02-28" {
				t.Errorf("luz: %+v", o)
			}
		case "Escola":
			if o.Status != "a_faturar" || o.Pagador != "Fulana" {
				t.Errorf("escola: a faturar com quem paga: %+v", o)
			}
		}
	}
	if again, _ := a.GerarMes(eu, "2026-02"); len(again) != 0 {
		t.Errorf("gerar de novo não duplica")
	}
	if _, err := a.GerarMes(eu, "2025-12"); err == nil {
		t.Error("mês passado aceito")
	}
	if _, err := a.GerarMes(eu, "2026-03"); err == nil {
		t.Error("mês distante aceito")
	}
	o, err := a.AlterarOcorrencia(eu, luzFev.ID, Alteracao{Status: p("pago"), ValorCentavos: p(int64(13000)), PagoEm: p("2026-02-20")})
	if err != nil || o.Contrapartida != ContrapartidaPadrao || o.PagoEm.Format("2006-01-02") != "2026-02-20" {
		t.Fatalf("pagar: %+v %v", o, err)
	}
	if _, err := a.AlterarOcorrencia(eu, luzFev.ID, Alteracao{Status: p("xpto")}); err == nil {
		t.Error("status inválido aceito")
	}
	b, _ := os.ReadFile(filepath.Join(a.Dados, "journals", "bux-2026.journal"))
	if j := string(b); !strings.Contains(j, "2026-02-20 * Luz") || !strings.Contains(j, "R$ 130,00") {
		t.Errorf("journal:\n%s", j)
	}
	if n, err := a.DesfazerGeracao(eu, "2026-02"); err != nil || n != 1 { // a luz já foi paga e fica
		t.Errorf("desfazer: %d %v", n, err)
	}
	r, _ := a.ResumoDoMes("2026-02", time.Date(2026, 2, 21, 0, 0, 0, 0, time.UTC))
	h, _ := a.Historico(banco.FiltroHistorico{})
	ops := map[string]int{}
	for _, e := range h {
		ops[e.Operacao]++
		if e.Autor != "teste@exemplo" || e.Origem != "web" {
			t.Errorf("autor: %+v", e)
		}
	}
	// 1 geração + 2 recusadas, 1 pagamento + 1 status inválido, 1 desfazer
	if ops["gerar_mes"] != 3 || ops["alterar_ocorrencia"] != 2 || ops["desfazer_geracao"] != 1 {
		t.Errorf("histórico: %v", ops)
	}
	for _, e := range h {
		if e.Operacao == "alterar_ocorrencia" && e.Erro == "" && !strings.Contains(e.Mudancas, `"status":["a_faturar","pago"]`) {
			t.Errorf("mudanças: %s", e.Mudancas)
		}
	}
	if len(r.PorStatus) != 1 {
		t.Errorf("resumo: %+v", r)
	}
}

func TestAFaturarViraAPagarComValor(t *testing.T) {
	a := novo(t)
	c, _ := a.Banco.SalvarConta(banco.Conta{Nome: "Luz", ContaHledger: "despesas:casa:luz", Ativa: true})
	id, _ := a.Banco.SalvarOcorrencia(banco.Ocorrencia{ContaID: c, Competencia: "2026-01", Status: banco.StatusAFaturar, ValorCentavos: p(int64(100))})
	o, err := a.AlterarOcorrencia(eu, id, Alteracao{ValorCentavos: p(int64(150))})
	if err != nil || o.Status != banco.StatusAPagar {
		t.Fatalf("status %q, %v", o.Status, err)
	}
	o, _ = a.AlterarOcorrencia(eu, id, Alteracao{Status: p(banco.StatusAFaturar), ValorCentavos: p(int64(200))})
	if o.Status != banco.StatusAFaturar {
		t.Fatalf("status explícito ignorado: %q", o.Status)
	}
}
