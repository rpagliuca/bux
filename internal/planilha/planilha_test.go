package planilha

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rpagliuca/bux/internal/banco"
	"github.com/rpagliuca/bux/internal/journal"
)

func ler(t *testing.T) (*Resultado, Config) {
	t.Helper()
	cfg, err := LerConfig("testdata/config.json")
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open("testdata/exemplo.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	res, err := Ler(f, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return res, cfg
}

func TestBlocosCorrigeCabecalhoErrado(t *testing.T) {
	res, _ := ler(t)
	var got []string
	for _, b := range res.Blocos {
		got = append(got, b.Competencia)
	}
	// "Março 2024" entre março e janeiro de 2025 é fevereiro de 2025.
	if strings.Join(got, " ") != "2025-03 2025-02 2025-01 2024-12" {
		t.Fatalf("competências = %v; avisos %v", got, res.Avisos)
	}
}

func TestOcorrencias(t *testing.T) {
	res, _ := ler(t)
	por := map[string]map[string]banco.Ocorrencia{}
	for _, l := range res.Linhas {
		por[l.Nome] = map[string]banco.Ocorrencia{}
		for _, o := range l.Ocorrencias {
			por[l.Nome][o.Competencia] = o
		}
	}
	al := por["Aluguel Exemplo"]
	if o := al["2025-01"]; o.Status != "pago" || *o.ValorCentavos != 145050 {
		t.Errorf("situação em minúsculas e valor com uma casa: %+v", o)
	}
	if o := al["2024-12"]; o.Vencimento == nil || o.Vencimento.Format("2006-01-02") != "2024-12-05" || o.DataAlvo != nil {
		t.Errorf("bloco sem data alvo e com data completa: %+v", o)
	}
	if o := por["Energia Exemplo"]["2025-02"]; o.Status != "sem_consumo" || o.ValorCentavos != nil || o.Vencimento.Day() != 28 {
		t.Errorf("dia 31 em fevereiro vira 28, valor ? vira nulo: %+v", o)
	}
	if o := por["Escola Exemplo"]["2025-03"]; o.Status != "pago_por_terceiro" || o.Pagador != "Fulana" {
		t.Errorf("terceiro: %+v", o)
	}
	if o := por["Escola Exemplo"]["2025-02"]; o.Contrapartida != "receitas:salário" {
		t.Errorf("contrapartida da situação: %+v", o)
	}
	if o := por["Escola Exemplo"]["2024-12"]; o.Status != "desconhecido" {
		t.Errorf("situação sem tradução: %+v", o)
	}
	if res.Contas["Academia Antiga"].Ativa || !res.Contas["Energia Exemplo"].Ativa {
		t.Errorf("ativa pela ocorrência mais recente")
	}
	if c := res.Contas["Energia Exemplo"]; c.ContaHledger != "despesas:a classificar:Energia Exemplo" || *c.DiaVencimento != 31 {
		t.Errorf("conta padrão: %+v", c)
	}
}

func TestGravarEGerarJournal(t *testing.T) {
	res, cfg := ler(t)
	dir := t.TempDir()
	b, err := banco.Abrir(filepath.Join(dir, "bux.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Fechar()
	var primeiros []banco.Ocorrencia
	for i := 0; i < 2; i++ { // reimportar não duplica e mantém os ids
		if _, _, err := Gravar(b, res, cfg.Origem); err != nil {
			t.Fatal(err)
		}
		l, _ := b.Ocorrencias(banco.Filtro{})
		if i == 0 {
			primeiros = l
		} else if len(l) != len(primeiros) || l[0].ID != primeiros[0].ID || l[len(l)-1].ID != primeiros[len(l)-1].ID {
			t.Fatalf("reimportar mudou os ids ou a quantidade: %d → %d", len(primeiros), len(l))
		}
	}
	// Renomear no bux e reimportar não recria a conta com o nome antigo.
	contas, _ := b.Contas()
	c := contas[0]
	antigo := c.Nome
	c.Nome = "Renomeada no bux"
	if err := b.AtualizarConta(c); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Gravar(b, res, cfg.Origem); err != nil {
		t.Fatal(err)
	}
	depois, _ := b.Contas()
	if len(depois) != len(contas) {
		t.Fatalf("reimportar depois de renomear criou conta: %d → %d", len(contas), len(depois))
	}
	for _, x := range depois {
		if x.Nome == antigo {
			t.Errorf("voltou o nome antigo %q", antigo)
		}
	}
	c.Nome = antigo
	b.AtualizarConta(c)
	pagas, err := b.Ocorrencias(banco.Filtro{Status: []string{"pago"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(pagas) != 6 {
		t.Fatalf("pagas = %d", len(pagas))
	}
	arquivos, n, err := journal.Gerar(filepath.Join(dir, "j"), cfg.Origem, pagas)
	if err != nil || n != 6 || len(arquivos) != 3 {
		t.Fatalf("gerar: %v %d %v", err, n, arquivos)
	}
	j, _ := os.ReadFile(filepath.Join(dir, "j", "exemplo-2025.journal"))
	for _, esperado := range []string{
		"2025-01-01 * Aluguel Exemplo  ; bux:",
		"despesas:moradia:aluguel", "R$ 1.450,50", "ativos:a conciliar",
		"receitas:salário", "data:data alvo",
	} {
		if !strings.Contains(string(j), esperado) {
			t.Errorf("journal sem %q:\n%s", esperado, j)
		}
	}
}

func TestAjuste(t *testing.T) {
	res, _ := ler(t)
	for _, l := range res.Linhas {
		for _, o := range l.Ocorrencias {
			if l.Nome == "Energia Exemplo" && o.Competencia == "2025-03" {
				if o.Status != "pago" || o.Observacao != "confirmado à parte" || o.Contrapartida != "ativos:a conciliar" {
					t.Fatalf("ajuste não aplicado: %+v", o)
				}
				return
			}
		}
	}
	t.Fatal("ocorrência não encontrada")
}
