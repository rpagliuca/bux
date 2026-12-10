package app

import "testing"

func TestParear(t *testing.T) {
	l := []Lancamento{
		{Data: "2026-12-10", Descricao: "Luz", Valor: -100, Agenda: true},
		{Data: "2026-12-11", Descricao: "Pagamento boleto luz", Valor: 100},
		{Data: "2026-12-05", Descricao: "Aluguel", Valor: -2000, Agenda: true},
		{Data: "2026-12-30", Descricao: "PIX qualquer", Valor: 2000}, // longe demais
	}
	c := parear(l, 7)
	if len(c.Pares) != 1 || len(c.SoNaAgenda) != 1 || len(c.SoNoExtrato) != 1 || c.SaldoAConciliar != 0 {
		t.Fatalf("%+v", c)
	}
}
