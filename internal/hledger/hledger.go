// Package hledger roda o hledger sobre o journal principal e interpreta as
// saídas em CSV usadas nos gráficos.
package hledger

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Hledger sabe onde estão o binário e o journal principal.
type Hledger struct {
	Binario string // "hledger" por padrão
	Journal string // caminho do journal principal
}

// Comandos de relatório aceitos vindos de fora (frontend e MCP). Nenhum escreve.
var Comandos = map[string]bool{
	"balance": true, "bal": true, "balancesheet": true, "bs": true, "incomestatement": true, "is": true,
	"cashflow": true, "cf": true, "register": true, "reg": true, "aregister": true, "areg": true,
	"accounts": true, "print": true, "stats": true, "payees": true, "tags": true, "activity": true,
	"balancesheetequity": true, "bse": true, "check": true, "descriptions": true, "commodities": true,
	"prices": true, "roi": true,
}

// Opções que leem ou escrevem arquivos e por isso são recusadas.
var opcoesProibidas = []string{"-f", "--file", "-o", "--output-file", "--rules-file", "--rules", "--alias", "--pivot-file", "--debug"}

// Rodar executa um relatório. args é o resto da linha (consulta e opções).
func (h Hledger) Rodar(ctx context.Context, comando string, args []string) (string, error) {
	if !Comandos[comando] {
		return "", fmt.Errorf("comando %q não permitido", comando)
	}
	for _, a := range args {
		for _, p := range opcoesProibidas {
			if a == p || strings.HasPrefix(a, p+"=") || (len(p) == 2 && strings.HasPrefix(a, p) && a != p && !strings.HasPrefix(a, "--")) {
				return "", fmt.Errorf("opção %q não permitida", a)
			}
		}
	}
	return h.exec(ctx, append([]string{comando}, args...)...)
}

func (h Hledger) exec(ctx context.Context, args ...string) (string, error) {
	bin := h.Binario
	if bin == "" {
		bin = "hledger"
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, append([]string{"-f", h.Journal}, args...)...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("hledger %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

// Importar roda "hledger import" de um CSV para o journal de destino, com as regras dadas.
// O hledger guarda em .latest.<arquivo> o que já importou, e não duplica.
func (h Hledger) Importar(ctx context.Context, destino, regras, arquivo string, simular bool) (string, error) {
	bin := h.Binario
	if bin == "" {
		bin = "hledger"
	}
	args := []string{"-f", destino, "import", "--rules-file", regras, arquivo}
	if simular {
		args = append(args, "--dry-run")
	}
	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("hledger import: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

// Serie é uma conta com um valor por período.
type Serie struct {
	Conta   string    `json:"conta"`
	Valores []float64 `json:"valores"`
	Total   float64   `json:"total"`
}

// Series é a tabela de um relatório periódico.
type Series struct {
	Periodos []string `json:"periodos"`
	Series   []Serie  `json:"series"`
}

// SeriesDe roda "balance" periódico em CSV e o converte. args leva consulta e
// opções (por exemplo: despesas --depth 3 -M -b 2025).
func (h Hledger) SeriesDe(ctx context.Context, args []string) (Series, error) {
	saida, err := h.Rodar(ctx, "balance", append(append([]string{}, args...), "-O", "csv", "--layout", "bare", "-T"))
	if err != nil {
		return Series{}, err
	}
	return lerCSV(saida)
}

func lerCSV(saida string) (Series, error) {
	r := csv.NewReader(strings.NewReader(saida))
	r.FieldsPerRecord = -1
	linhas, err := r.ReadAll()
	if err != nil {
		return Series{}, err
	}
	var s Series
	if len(linhas) == 0 {
		return s, nil
	}
	// Cabeçalho: account, commodity, períodos..., total
	cab := linhas[0]
	if len(cab) < 3 {
		return s, fmt.Errorf("csv inesperado: %v", cab)
	}
	s.Periodos = cab[2 : len(cab)-1]
	for _, l := range linhas[1:] {
		if len(l) != len(cab) || l[0] == "Total:" || l[0] == "total" {
			continue
		}
		serie := Serie{Conta: l[0]}
		for _, v := range l[2 : len(l)-1] {
			serie.Valores = append(serie.Valores, Numero(v))
		}
		serie.Total = Numero(l[len(l)-1])
		s.Series = append(s.Series, serie)
	}
	return s, nil
}

// Numero lê "1.234,56", "-12,5" ou "0".
func Numero(v string) float64 {
	v = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(v), "R$"))
	v = strings.ReplaceAll(strings.ReplaceAll(v, ".", ""), ",", ".")
	f, _ := strconv.ParseFloat(strings.TrimSpace(v), 64)
	return f
}
