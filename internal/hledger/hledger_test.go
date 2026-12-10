package hledger

import (
	"context"
	"strings"
	"testing"
)

func TestLerCSV(t *testing.T) {
	s, err := lerCSV("\"account\",\"commodity\",\"2026-01\",\"2026-02\",\"total\"\n\"despesas:casa\",\"R$\",\"1234,5\",\"0\",\"1234,5\"\n\"Total:\",\"R$\",\"1\",\"0\",\"1\"\n")
	if err != nil || len(s.Periodos) != 2 || len(s.Series) != 1 || s.Series[0].Valores[0] != 1234.5 {
		t.Fatalf("%+v %v", s, err)
	}
}

func TestRecusaOpcoesDeArquivo(t *testing.T) {
	h := Hledger{Journal: "/nao/existe"}
	for _, args := range [][]string{{"-f", "x"}, {"--file=x"}, {"-o", "x"}, {"-fx"}, {"--rules-file", "r"}} {
		if _, err := h.Rodar(context.Background(), "bal", args); err == nil || !strings.HasPrefix(err.Error(), "opção") {
			t.Errorf("%v aceito: %v", args, err)
		}
	}
	if _, err := h.Rodar(context.Background(), "import", nil); err == nil {
		t.Error("import aceito")
	}
}
