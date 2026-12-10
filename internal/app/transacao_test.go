package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTextoTransacao(t *testing.T) {
	v := func(c int64) *int64 { return &c }
	txt, err := Transacao{Data: "2026-12-10", Descricao: "Transferência", Lancamentos: []Posting{
		{Conta: "ativos:banco:c6", ValorCentavos: v(150000)}, {Conta: "ativos:banco:nubank"}}}.texto()
	if err != nil || !strings.Contains(txt, "2026-12-10 * Transferência") || !strings.Contains(txt, "R$ 1.500,00") {
		t.Fatalf("%q %v", txt, err)
	}
	casos := []Transacao{
		{Data: "10/12/2026", Descricao: "x", Lancamentos: []Posting{{Conta: "a"}, {Conta: "b", ValorCentavos: v(1)}}},
		{Data: "2026-12-10", Descricao: "", Lancamentos: []Posting{{Conta: "a"}, {Conta: "b", ValorCentavos: v(1)}}},
		{Data: "2026-12-10", Descricao: "x", Lancamentos: []Posting{{Conta: "a", ValorCentavos: v(1)}}},
		{Data: "2026-12-10", Descricao: "x", Lancamentos: []Posting{{Conta: "a"}, {Conta: "b"}}},
		{Data: "2026-12-10", Descricao: "x", Lancamentos: []Posting{{Conta: "a", ValorCentavos: v(1)}, {Conta: "b", ValorCentavos: v(2)}}},
		{Data: "2026-12-10", Descricao: "x", Lancamentos: []Posting{{Conta: "a;b", ValorCentavos: v(1)}, {Conta: "b"}}},
	}
	for i, c := range casos {
		if _, err := c.texto(); err == nil {
			t.Errorf("caso %d aceito", i)
		}
	}
}

func TestRemoverTransacaoPorTag(t *testing.T) {
	a := novo(t)
	os.WriteFile(filepath.Join(a.Dados, ArquivoManual), []byte(cabecalhoManual), 0o644)
	os.WriteFile(filepath.Join(a.Dados, "principal.journal"), []byte("include "+ArquivoManual+"\n"), 0o644)
	for _, c := range []string{"origem:12", "origem:123"} {
		if _, err := a.LancarTransacao(eu, Transacao{Data: "2026-03-01", Descricao: "x " + c, Comentario: c, Lancamentos: []Posting{{"ativos:a", p(int64(100))}, {"ativos:b", nil}}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.RemoverTransacaoPorTag(eu, "origem:1"); err == nil {
		t.Error("tag parcial removeu")
	}
	if _, err := a.RemoverTransacaoPorTag(eu, "origem:12"); err != nil {
		t.Fatal(err)
	}
	m, _ := os.ReadFile(filepath.Join(a.Dados, ArquivoManual))
	if strings.Contains(string(m), "x origem:12\n") || !strings.Contains(string(m), "x origem:123") {
		t.Errorf("manual:\n%s", m)
	}
}
