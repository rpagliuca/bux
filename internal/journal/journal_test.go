package journal

import (
	"strings"
	"testing"
)

func TestFormatarValor(t *testing.T) {
	for c, s := range map[int64]string{0: "R$ 0,00", 5: "R$ 0,05", 123456: "R$ 1.234,56", 100000000: "R$ 1.000.000,00", -2050: "R$ -20,50"} {
		if got := FormatarValor(c); got != s {
			t.Errorf("%d: %q, esperado %q", c, got, s)
		}
	}
}

func TestNomeDeConta(t *testing.T) {
	if g := NomeDeConta("ativos:x  R$ 1\ninclude /etc/passwd;c"); strings.ContainsAny(g, "\n;") || strings.Contains(g, "  ") {
		t.Errorf("%q", g)
	}
}
