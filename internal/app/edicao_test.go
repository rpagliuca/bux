package app

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rpagliuca/bux/internal/banco"
)

func TestEdicao(t *testing.T) {
	a := novo(t)
	c, err := a.CriarConta(eu, AlteracaoConta{Nome: p("Água"), ContaHledger: p("despesas:casa:sp:água"), DiaVencimento: p(10)})
	if err != nil || !c.Ativa || *c.DiaVencimento != 10 {
		t.Fatalf("criar conta: %+v %v", c, err)
	}
	if _, err := a.CriarConta(eu, AlteracaoConta{Nome: p("Água"), ContaHledger: p("x")}); err == nil {
		t.Error("nome repetido aceito")
	}
	if _, err := a.AlterarConta(eu, c.ID, AlteracaoConta{DiaVencimento: p(40)}); err == nil {
		t.Error("dia 40 aceito")
	}
	c, err = a.AlterarConta(eu, c.ID, AlteracaoConta{DiaAlvo: p(5), DiaVencimento: p(0), TetoCentavos: p(int64(10000))})
	if err != nil || c.DiaVencimento != nil || *c.DiaAlvo != 5 || *c.TetoCentavos != 10000 {
		t.Fatalf("alterar conta: %+v %v", c, err)
	}

	o, err := a.CriarOcorrencia(eu, NovaOcorrencia{ContaID: c.ID, Competencia: "2026-03", Vencimento: "2026-03-12", ValorCentavos: p(int64(9000))})
	if err != nil || o.Status != "a_pagar" || o.Vencimento.Format("02") != "12" || o.ContaTeto == nil || *o.ContaTeto != 10000 {
		t.Fatalf("lançar: %+v %v", o, err)
	}
	if _, err := a.CriarOcorrencia(eu, NovaOcorrencia{ContaID: c.ID, Competencia: "2026-03"}); err == nil {
		t.Error("lançamento repetido aceito")
	}
	av, err := a.CriarOcorrencia(eu, NovaOcorrencia{NovaConta: "Conserto", ContaHledger: "despesas:casa:sp:manutenção", Competencia: "2026-03", ValorCentavos: p(int64(50000))})
	if err != nil {
		t.Fatal(err)
	}
	if avc, _ := a.Banco.ObterConta(av.ContaID); avc.Ativa {
		t.Error("conta avulsa ficou ativa")
	}

	o, err = a.AlterarOcorrencia(eu, o.ID, Alteracao{DataAlvo: p("2026-03-08"), ValorCentavos: p(int64(9500))})
	if err != nil || o.DataAlvo.Format("02") != "08" {
		t.Fatalf("alterar datas: %+v %v", o, err)
	}
	// Restaurar a versão de quando foi criada (antes de alterar as datas).
	hs, _ := a.Historico(banco.FiltroHistorico{Ref: "ocorrencia:" + itoa(o.ID)})
	if _, err := a.RestaurarVersao(eu, hs[len(hs)-1].ID); err != nil {
		t.Fatal(err)
	}
	if o, _ = a.Banco.Obter(o.ID); o.DataAlvo != nil || *o.ValorCentavos != 9000 {
		t.Fatalf("restaurar versão: %+v", o)
	}
	if err := a.ApagarOcorrencia(eu, av.ID); err != nil {
		t.Fatal(err)
	}
	// A versão do apagamento é "não existe": restaurá-la não faz nada.
	h, _ := a.Historico(banco.FiltroHistorico{Ref: "ocorrencia:" + itoa(av.ID)})
	if it, err := a.RestaurarVersao(eu, h[0].ID); err != nil || it != nil {
		t.Fatalf("versão do apagamento: %+v %v", it, err)
	}
	// A versão de antes do apagamento traz de volta, com o mesmo id.
	if it, err := a.RestaurarVersao(eu, h[1].ID); err != nil || it == nil || it.Acao != "recriar" {
		t.Fatalf("recriar: %+v %v", it, err)
	}
	if _, err := a.Banco.Obter(av.ID); err != nil {
		t.Fatal("não recriou com o mesmo id")
	}
	// Restaurar duas vezes a mesma versão: a segunda não muda nada.
	if it, err := a.RestaurarVersao(eu, h[1].ID); err != nil || it != nil {
		t.Fatalf("segunda vez: %+v %v", it, err)
	}
	// Conta: restaurar a versão da criação (dia 10, sem teto).
	hk, _ := a.Historico(banco.FiltroHistorico{Ref: "conta:" + itoa(c.ID)})
	if _, err := a.RestaurarVersao(eu, hk[len(hk)-1].ID); err != nil {
		t.Fatal(err)
	}
	if cc, _ := a.Banco.ObterConta(c.ID); cc.DiaVencimento == nil || *cc.DiaVencimento != 10 || cc.TetoCentavos != nil || cc.DiaAlvo != nil {
		t.Errorf("restaurar conta: %+v", cc)
	}
}

func TestVoltarAoPonto(t *testing.T) {
	a := novo(t)
	os.WriteFile(filepath.Join(a.Dados, ArquivoManual), []byte(cabecalhoManual), 0o644)
	os.WriteFile(filepath.Join(a.Dados, "principal.journal"), []byte("include "+ArquivoManual+"\n"), 0o644)
	c, _ := a.CriarConta(eu, AlteracaoConta{Nome: p("Luz"), ContaHledger: p("despesas:luz")})
	o1, _ := a.CriarOcorrencia(eu, NovaOcorrencia{ContaID: c.ID, Competencia: "2026-03", ValorCentavos: p(int64(100))})
	o3, _ := a.CriarOcorrencia(eu, NovaOcorrencia{ContaID: c.ID, Competencia: "2026-04", ValorCentavos: p(int64(300))})
	ponto := ultimo(t, a)

	// Os "lançamentos errados" dos últimos 30 minutos.
	a.AlterarOcorrencia(eu, o1.ID, Alteracao{ValorCentavos: p(int64(999))})
	o2, _ := a.CriarOcorrencia(eu, NovaOcorrencia{ContaID: c.ID, Competencia: "2026-05", ValorCentavos: p(int64(200))})
	a.ApagarOcorrencia(eu, o3.ID)
	k, _ := a.CriarConta(eu, AlteracaoConta{Nome: p("Errada"), ContaHledger: p("despesas:errada")})
	ko, _ := a.CriarOcorrencia(eu, NovaOcorrencia{ContaID: k.ID, Competencia: "2026-03", ValorCentavos: p(int64(50))})
	if _, err := a.LancarTransacao(eu, Transacao{Data: "2026-03-01", Descricao: "errada", Lancamentos: []Posting{{"ativos:a", p(int64(100))}, {"ativos:b", nil}}}); err != nil {
		t.Fatal(err)
	}
	errados := ultimo(t, a)

	pl, err := a.VoltarAoPonto(eu, ponto, true)
	if err != nil || len(pl.Bloqueios) > 0 || len(pl.Itens) != 6 || pl.Feito {
		t.Fatalf("simular: %+v %v", pl, err)
	}
	if x, _ := a.Banco.Obter(o1.ID); *x.ValorCentavos != 999 {
		t.Fatal("a simulação mudou dados")
	}
	if pl, err = a.VoltarAoPonto(eu, ponto, false); err != nil || !pl.Feito {
		t.Fatalf("voltar: %+v %v", pl, err)
	}
	conferir := func(quando string, v1 int64, existe2, existe3, existeK, temTransacao bool) {
		t.Helper()
		if x, _ := a.Banco.Obter(o1.ID); *x.ValorCentavos != v1 {
			t.Errorf("%s: o1 = %d", quando, *x.ValorCentavos)
		}
		for _, c := range []struct {
			id    int64
			quero bool
		}{{o2.ID, existe2}, {o3.ID, existe3}, {ko.ID, existeK}} {
			if _, err := a.Banco.Obter(c.id); (err == nil) != c.quero {
				t.Errorf("%s: ocorrência %d existe=%v", quando, c.id, err == nil)
			}
		}
		if _, err := a.Banco.ObterConta(k.ID); (err == nil) != existeK {
			t.Errorf("%s: conta errada existe=%v", quando, err == nil)
		}
		m, _ := os.ReadFile(filepath.Join(a.Dados, ArquivoManual))
		if strings.Contains(string(m), "errada") != temTransacao {
			t.Errorf("%s: transação no manual = %v", quando, !temTransacao)
		}
	}
	conferir("depois de voltar", 100, false, true, false, false)
	// Voltar de novo ao mesmo ponto não muda nada.
	if pl, _ := a.VoltarAoPonto(eu, ponto, true); len(pl.Itens) != 0 {
		t.Errorf("segunda vez: %+v", pl.Itens)
	}
	// Reverter a volta: voltar ao evento guardado no detalhe dela.
	volta, _ := a.Historico(banco.FiltroHistorico{Limite: 1})
	if !strings.HasPrefix(volta[0].Detalhe, prefixoAntesDaVolta+strconv.FormatInt(errados, 10)) {
		t.Errorf("detalhe da volta: %q", volta[0].Detalhe[:40])
	}
	if _, err := a.VoltarAoPonto(eu, errados, false); err != nil {
		t.Fatal(err)
	}
	conferir("revertido", 999, true, false, true, true)
}

func ultimo(t *testing.T, a *App) int64 {
	t.Helper()
	l, _ := a.Historico(banco.FiltroHistorico{Limite: 1})
	return l[0].ID
}
func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestHojeLocal(t *testing.T) {
	a := novo(t)
	sp := time.FixedZone("BRT", -3*3600)
	a.Agora = func() time.Time { return time.Date(2026, 12, 31, 22, 30, 0, 0, sp) } // já é 01/01 em UTC
	if h := a.Hoje().Format("2006-01-02"); h != "2026-12-31" {
		t.Errorf("hoje = %s", h)
	}
	if atual, _ := a.MesesAbertos(); atual != "2026-12" {
		t.Errorf("mês atual = %s", atual)
	}
}

func TestInjecaoNoJournal(t *testing.T) {
	a := novo(t)
	if _, err := a.CriarConta(eu, AlteracaoConta{Nome: p("X"), ContaHledger: p("despesas:x\ninclude /etc/passwd")}); err == nil {
		t.Error("conta com quebra de linha aceita")
	}
	if _, err := a.CriarConta(eu, AlteracaoConta{Nome: p("Y\ninclude /etc/passwd"), ContaHledger: p("despesas:y")}); err == nil {
		t.Error("nome com quebra de linha aceito")
	}
	c, _ := a.CriarConta(eu, AlteracaoConta{Nome: p("Z"), ContaHledger: p("despesas:z")})
	o, _ := a.CriarOcorrencia(eu, NovaOcorrencia{ContaID: c.ID, Competencia: "2026-03", ValorCentavos: p(int64(100))})
	if _, err := a.AlterarOcorrencia(eu, o.ID, Alteracao{Contrapartida: p("ativos:x  R$ 1\n2026-01-01 x")}); err == nil {
		t.Error("contrapartida com quebra de linha aceita")
	}
}

// O caso 15, 8, 7; restaurar a versão da ação 2 dá 8 (e a da 1 dá 15), sem perder nada.
func TestRestaurarVersao(t *testing.T) {
	a := novo(t)
	c, _ := a.CriarConta(eu, AlteracaoConta{Nome: p("conta1"), ContaHledger: p("despesas:x")})
	o, _ := a.CriarOcorrencia(eu, NovaOcorrencia{ContaID: c.ID, Competencia: "2026-03", ValorCentavos: p(int64(100))})
	var ev []int64
	for _, v := range []int64{1500, 800, 700} {
		a.AlterarOcorrencia(eu, o.ID, Alteracao{ValorCentavos: p(v)})
		h, _ := a.Historico(banco.FiltroHistorico{Limite: 1})
		ev = append(ev, h[0].ID)
	}
	for _, caso := range []struct {
		evento int64
		quero  int64
	}{{ev[1], 800}, {ev[0], 1500}, {ev[2], 700}} {
		if _, err := a.RestaurarVersao(eu, caso.evento); err != nil {
			t.Fatal(err)
		}
		if x, _ := a.Banco.Obter(o.ID); *x.ValorCentavos != caso.quero {
			t.Errorf("evento %d: %d, quero %d", caso.evento, *x.ValorCentavos, caso.quero)
		}
	}
	// Sem a versão guardada (eventos antigos), reconstrói pelas mudanças posteriores.
	if _, err := a.Banco.DB().Exec(`UPDATE historico SET estado = ''`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.RestaurarVersao(eu, ev[1]); err != nil {
		t.Fatal(err)
	}
	if x, _ := a.Banco.Obter(o.ID); *x.ValorCentavos != 800 {
		t.Errorf("reconstruída: %d, quero 800", *x.ValorCentavos)
	}
}

func TestModeloELancamentos(t *testing.T) {
	a := novo(t)
	if _, err := a.CriarConta(eu, AlteracaoConta{Nome: p("X"), ContaHledger: p("despesas:x"), Modelo: p(`[{"conta":"despesas:x","parte":"100%"},{"conta":"a","parte":""},{"conta":"b","parte":""}]`)}); err == nil {
		t.Error("modelo com duas linhas vazias aceito")
	}
	c, err := a.CriarConta(eu, AlteracaoConta{Nome: p("Escola"), ContaHledger: p("despesas:escola"), Modelo: p(`[{"conta":"despesas:escola","parte":"100%"},{"conta":"passivos:Fulana","parte":""}]`)})
	if err != nil || c.Modelo == "" {
		t.Fatalf("%+v %v", c, err)
	}
	if v, _ := parte("-40%", 1000); *v != -400 {
		t.Errorf("parte -40%%: %d", *v)
	}
	if v, _ := parte("R$ 1.234,5", 0); *v != 123450 {
		t.Errorf("parte reais: %d", *v)
	}
	o, _ := a.CriarOcorrencia(eu, NovaOcorrencia{ContaID: c.ID, Competencia: "2026-03", ValorCentavos: p(int64(1000))})
	if _, err := a.AlterarOcorrencia(eu, o.ID, Alteracao{Status: p("pago"), Lancamentos: p(`[{"conta":"despesas:escola","valor_centavos":1000},{"conta":"passivos:Fulana","valor_centavos":-900}]`)}); err == nil {
		t.Error("lançamento que não fecha aceito")
	}
	o, err = a.AlterarOcorrencia(eu, o.ID, Alteracao{Status: p("pago"), Lancamentos: p(`[{"conta":"despesas:escola","valor_centavos":1000},{"conta":"passivos:Fulana"}]`)})
	if err != nil || !strings.Contains(o.Lancamentos, `-1000`) {
		t.Fatalf("%+v %v", o.Lancamentos, err)
	}
	j, _ := os.ReadFile(filepath.Join(a.Dados, "journals", PrefixoJournal+"-2026.journal"))
	if !strings.Contains(string(j), "passivos:Fulana") || strings.Contains(string(j), ContrapartidaPadrao) {
		t.Errorf("journal:\n%s", j)
	}
}

func TestPagarUsaModelo(t *testing.T) {
	a := novo(t)
	c, _ := a.CriarConta(eu, AlteracaoConta{Nome: p("Mercado"), ContaHledger: p("despesas:mercado"), Modelo: p(`[{"conta":"despesas:mercado","parte":"50%"},{"conta":"despesas:outra","parte":"50%"},{"conta":"passivos:Beltrana","parte":""}]`)})
	o, _ := a.CriarOcorrencia(eu, NovaOcorrencia{ContaID: c.ID, Competencia: "2026-03", ValorCentavos: p(int64(1001))})
	o, err := a.AlterarOcorrencia(eu, o.ID, Alteracao{Status: p("pago")})
	if err != nil || o.Lancamentos != `[{"conta":"despesas:mercado","valor_centavos":501},{"conta":"despesas:outra","valor_centavos":501},{"conta":"passivos:Beltrana","valor_centavos":-1002}]` {
		t.Fatalf("%s %v", o.Lancamentos, err)
	}
}
