package app

import (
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

func TestGerarMesEPagar(t *testing.T) {
	a := novo(t)
	a.Agora = func() time.Time { return time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC) }
	luz, _ := a.Banco.SalvarConta(banco.Conta{Nome: "Luz", ContaHledger: "despesas:casa:luz", DiaVencimento: p(31), DiaAlvo: p(25), Ativa: true})
	escola, _ := a.Banco.SalvarConta(banco.Conta{Nome: "Escola", ContaHledger: "despesas:escola", DiaAlvo: p(5), Ativa: true})
	a.Banco.SalvarConta(banco.Conta{Nome: "Antiga", Ativa: false})
	a.Banco.SalvarOcorrencia(banco.Ocorrencia{ContaID: luz, Competencia: "2026-01", Status: "pago", ValorCentavos: p(int64(12345)), Contrapartida: "ativos:x"})
	a.Banco.SalvarOcorrencia(banco.Ocorrencia{ContaID: escola, Competencia: "2026-01", Status: "pago_por_terceiro", Pagador: "Fulana"})

	criadas, err := a.GerarMes("2026-02")
	if err != nil || len(criadas) != 2 {
		t.Fatalf("criadas %d, %v", len(criadas), err)
	}
	l, _ := a.Banco.Ocorrencias(banco.Filtro{De: "2026-02"})
	var luzFev banco.Ocorrencia
	for _, o := range l {
		switch o.ContaNome {
		case "Luz":
			luzFev = o
			if o.Status != "a_pagar" || *o.ValorCentavos != 12345 || o.Vencimento.Format("2006-01-02") != "2026-02-28" {
				t.Errorf("luz: %+v", o)
			}
		case "Escola":
			if o.Status != "pago_por_terceiro" || o.Pagador != "Fulana" {
				t.Errorf("escola repete o terceiro: %+v", o)
			}
		}
	}
	if again, _ := a.GerarMes("2026-02"); len(again) != 0 {
		t.Errorf("gerar de novo não duplica")
	}
	if _, err := a.GerarMes("2025-12"); err == nil {
		t.Error("mês passado aceito")
	}
	if _, err := a.GerarMes("2026-03"); err == nil {
		t.Error("mês distante aceito")
	}
	o, err := a.AlterarOcorrencia(luzFev.ID, Alteracao{Status: p("pago"), ValorCentavos: p(int64(13000)), PagoEm: p("2026-02-20")})
	if err != nil || o.Contrapartida != ContrapartidaPadrao || o.PagoEm.Format("2006-01-02") != "2026-02-20" {
		t.Fatalf("pagar: %+v %v", o, err)
	}
	if _, err := a.AlterarOcorrencia(luzFev.ID, Alteracao{Status: p("xpto")}); err == nil {
		t.Error("status inválido aceito")
	}
	b, _ := os.ReadFile(filepath.Join(a.Dados, "journals", "bux-2026.journal"))
	if j := string(b); !strings.Contains(j, "2026-02-20 * Luz") || !strings.Contains(j, "R$ 130,00") {
		t.Errorf("journal:\n%s", j)
	}
	if n, err := a.DesfazerGeracao("2026-02"); err != nil || n != 1 { // a luz já foi paga e fica
		t.Errorf("desfazer: %d %v", n, err)
	}
	r, _ := a.ResumoDoMes("2026-02", time.Date(2026, 2, 21, 0, 0, 0, 0, time.UTC))
	if len(r.PorStatus) != 1 {
		t.Errorf("resumo: %+v", r)
	}
}
