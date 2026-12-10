package app

import (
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
