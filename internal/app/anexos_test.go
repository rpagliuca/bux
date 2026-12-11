package app

import (
	"os"
	"strings"
	"testing"

	"github.com/rpagliuca/bux/internal/banco"
)

func TestAnexos(t *testing.T) {
	a := novo(t)
	c, _ := a.Banco.SalvarConta(banco.Conta{Nome: "Luz", ContaHledger: "despesas:casa:luz", Ativa: true})
	id, err := a.Banco.SalvarOcorrencia(banco.Ocorrencia{ContaID: c, Competencia: "2026-01", Status: "a_pagar"})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Anexar(eu, id, "boleto.pdf", strings.NewReader("%PDF")); err != nil {
		t.Fatal(err)
	}
	if l, _ := a.Anexos(id); len(l) != 1 || l[0] != "boleto.pdf" {
		t.Fatalf("anexos %v", l)
	}
	if m := a.TodosOsAnexos(); len(m[id]) != 1 {
		t.Fatalf("todos %v", m)
	}
	p, err := a.CaminhoAnexo(id, "boleto.pdf")
	if b, _ := os.ReadFile(p); err != nil || string(b) != "%PDF" {
		t.Fatalf("caminho %q %v", p, err)
	}
	for _, ruim := range []string{"../x", ".oculto", "a/b", ""} {
		if err := a.Anexar(eu, id, ruim, strings.NewReader("x")); err == nil {
			t.Errorf("aceitou o nome %q", ruim)
		}
	}
	if err := a.Anexar(eu, id+999, "x.pdf", strings.NewReader("x")); err == nil {
		t.Error("anexou em ocorrência inexistente")
	}
	if err := a.RemoverAnexo(eu, id, "boleto.pdf"); err != nil {
		t.Fatal(err)
	}
	if l, _ := a.Anexos(id); len(l) != 0 {
		t.Fatalf("sobrou %v", l)
	}
}
