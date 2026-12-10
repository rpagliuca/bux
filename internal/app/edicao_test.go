package app

import (
	"strconv"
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
	criacao := hs[len(hs)-1]
	if _, err := a.RestaurarVersao(eu, criacao.ID); err != nil {
		t.Fatal(err)
	}
	if o, _ = a.Banco.Obter(o.ID); o.DataAlvo != nil || *o.ValorCentavos != 9000 {
		t.Fatalf("restaurar versão: %+v", o)
	}
	if _, err := a.DesfazerCriacao(eu, hs[0].ID); err == nil {
		t.Error("desfazer uma alteração foi aceito")
	}
	if err := a.ApagarOcorrencia(eu, av.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Banco.Obter(av.ID); err == nil {
		t.Error("não apagou")
	}
	// Restaurar o apagamento recria; desfazer a criação apaga de novo.
	h, _ := a.Historico(banco.FiltroHistorico{Ref: "ocorrencia:" + itoa(av.ID), Limite: 1})
	if _, err := a.RestaurarVersao(eu, h[0].ID); err != nil {
		t.Fatalf("restaurar apagamento: %v", err)
	}
	h, _ = a.Historico(banco.FiltroHistorico{Limite: 1})
	if h[0].Operacao != "restaurar_ocorrencia" {
		t.Fatalf("esperava restaurar_ocorrencia, veio %s", h[0].Operacao)
	}
	novoID, _ := idDaRef(h[0].Ref, "ocorrencia:")
	if novoID != av.ID {
		t.Errorf("restaurou com id %d, era %d", novoID, av.ID)
	}
	if err := a.ApagarOcorrencia(eu, novoID); err != nil {
		t.Fatal(err)
	}
	// Conta: restaurar a versão da criação (dia 10, sem teto).
	hk, _ := a.Historico(banco.FiltroHistorico{Ref: "conta:" + itoa(c.ID)})
	var criarConta banco.Evento
	for _, e := range hk {
		if e.Operacao == "criar_conta" && e.Erro == "" {
			criarConta = e
		}
	}
	if _, err := a.RestaurarVersao(eu, criarConta.ID); err != nil {
		t.Fatal(err)
	}
	if cc, _ := a.Banco.ObterConta(c.ID); cc.DiaVencimento == nil || *cc.DiaVencimento != 10 || cc.TetoCentavos != nil || cc.DiaAlvo != nil {
		t.Errorf("restaurar conta: %+v", cc)
	}
	todos, _ := a.Historico(banco.FiltroHistorico{})
	ops := map[string]int{}
	for _, e := range todos {
		ops[e.Operacao]++
	}
	want := map[string]int{"criar_conta": 3, "alterar_conta": 3, "criar_ocorrencia": 3, "alterar_ocorrencia": 2, "apagar_ocorrencia": 2, "restaurar_ocorrencia": 1}
	for k, v := range want {
		if ops[k] != v {
			t.Errorf("%s: %d, quero %d (%v)", k, ops[k], v, ops)
		}
	}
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
