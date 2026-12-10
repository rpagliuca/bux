package app

import (
	"context"
	"encoding/csv"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/rpagliuca/bux/internal/hledger"
)

// ContaAConciliar é a conta de passagem entre a agenda e os extratos: a
// transação da agenda credita, a do extrato debita, e o saldo zera quando os
// dois lados existem.
const ContaAConciliar = ContrapartidaPadrao

// Lancamento é um lançamento na conta a conciliar.
type Lancamento struct {
	Data      string  `json:"data"`
	Descricao string  `json:"descricao"`
	Valor     float64 `json:"valor"` // positivo: veio do extrato; negativo: veio da agenda
	Agenda    bool    `json:"agenda"`
}

// Par junta um pagamento da agenda e o lançamento do extrato correspondente.
type Par struct {
	Agenda  Lancamento `json:"agenda"`
	Extrato Lancamento `json:"extrato"`
}

// Conciliacao é o resultado do pareamento.
type Conciliacao struct {
	Pares           []Par        `json:"pares"`
	SoNaAgenda      []Lancamento `json:"so_na_agenda"`
	SoNoExtrato     []Lancamento `json:"so_no_extrato"`
	SaldoAConciliar float64      `json:"saldo_a_conciliar"`
}

// Conciliar pareia, pelo valor e por até toleranciaDias de distância, os
// lançamentos da conta a conciliar desde a data dada (AAAA-MM-DD; vazio = tudo).
func (a *App) Conciliar(ctx context.Context, desde string, toleranciaDias int) (Conciliacao, error) {
	args := []string{ContaAConciliar, "-O", "csv"}
	if desde != "" {
		args = append(args, "-b", desde)
	}
	saida, err := a.Hledger.Rodar(ctx, "register", args)
	if err != nil {
		return Conciliacao{}, err
	}
	l, err := lerRegistro(saida)
	if err != nil {
		return Conciliacao{}, err
	}
	return parear(l, toleranciaDias), nil
}

func lerRegistro(saida string) ([]Lancamento, error) {
	r := csv.NewReader(strings.NewReader(saida))
	r.FieldsPerRecord = -1
	linhas, err := r.ReadAll()
	if err != nil || len(linhas) == 0 {
		return nil, err
	}
	idx := map[string]int{}
	for i, c := range linhas[0] {
		idx[c] = i
	}
	var out []Lancamento
	for _, l := range linhas[1:] {
		v := hledger.Numero(l[idx["amount"]])
		out = append(out, Lancamento{Data: l[idx["date"]], Descricao: l[idx["description"]], Valor: v, Agenda: v < 0})
	}
	return out, nil
}

func parear(l []Lancamento, tolerancia int) Conciliacao {
	var c Conciliacao
	var agenda, extrato []Lancamento
	for _, x := range l {
		c.SaldoAConciliar += x.Valor
		if x.Agenda {
			agenda = append(agenda, x)
		} else {
			extrato = append(extrato, x)
		}
	}
	usado := make([]bool, len(extrato))
	for _, ag := range agenda {
		melhor, dist := -1, tolerancia+1
		da, _ := time.Parse("2006-01-02", ag.Data)
		for i, ex := range extrato {
			if usado[i] || math.Abs(ex.Valor+ag.Valor) > 0.005 {
				continue
			}
			de, _ := time.Parse("2006-01-02", ex.Data)
			d := int(math.Abs(de.Sub(da).Hours() / 24))
			if d < dist {
				melhor, dist = i, d
			}
		}
		if melhor >= 0 {
			usado[melhor] = true
			c.Pares = append(c.Pares, Par{Agenda: ag, Extrato: extrato[melhor]})
		} else {
			c.SoNaAgenda = append(c.SoNaAgenda, ag)
		}
	}
	for i, ex := range extrato {
		if !usado[i] {
			c.SoNoExtrato = append(c.SoNoExtrato, ex)
		}
	}
	sort.Slice(c.SoNaAgenda, func(i, j int) bool { return c.SoNaAgenda[i].Data > c.SoNaAgenda[j].Data })
	c.SaldoAConciliar = math.Round(c.SaldoAConciliar*100) / 100
	return c
}
