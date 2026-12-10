// Comando bux: agenda de contas a pagar sobre SQLite, com as transações no hledger.
package main

import (
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/rpagliuca/bux/internal/banco"
	"github.com/rpagliuca/bux/internal/journal"
	"github.com/rpagliuca/bux/internal/planilha"
)

const uso = `bux: contas a pagar e finanças sobre hledger

Uso:
  bux importar-planilha -banco bux.db -config config.json planilha.csv
  bux gerar-journal     -banco bux.db -dir journals [-origem planilha]
  bux agenda            -banco bux.db [-de AAAA-MM] [-ate AAAA-MM] [-status a_pagar,pago] [-conta trecho]
  bux resumo            -banco bux.db [-de AAAA-MM] [-ate AAAA-MM]
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, uso)
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "importar-planilha":
		err = importarPlanilha(os.Args[2:])
	case "gerar-journal":
		err = gerarJournal(os.Args[2:])
	case "agenda":
		err = agenda(os.Args[2:])
	case "resumo":
		err = resumo(os.Args[2:])
	default:
		fmt.Fprint(os.Stderr, uso)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "bux:", err)
		os.Exit(1)
	}
}

func importarPlanilha(args []string) error {
	fs := flag.NewFlagSet("importar-planilha", flag.ExitOnError)
	caminhoBanco := fs.String("banco", "bux.db", "arquivo SQLite")
	caminhoConfig := fs.String("config", "", "configuração da planilha (JSON)")
	fs.Parse(args)
	if fs.NArg() != 1 || *caminhoConfig == "" {
		return fmt.Errorf("informe -config e o CSV da planilha")
	}
	cfg, err := planilha.LerConfig(*caminhoConfig)
	if err != nil {
		return err
	}
	f, err := os.Open(fs.Arg(0))
	if err != nil {
		return err
	}
	defer f.Close()
	res, err := planilha.Ler(f, cfg)
	if err != nil {
		return err
	}
	sort.Strings(res.Avisos)
	for _, a := range res.Avisos {
		fmt.Fprintln(os.Stderr, "aviso:", a)
	}
	b, err := banco.Abrir(*caminhoBanco)
	if err != nil {
		return err
	}
	defer b.Fechar()
	nc, no, err := planilha.Gravar(b, res, cfg.Origem)
	if err != nil {
		return err
	}
	fmt.Printf("%d blocos de mês, %d contas, %d ocorrências gravadas (origem %q)\n", len(res.Blocos), nc, no, cfg.Origem)
	return nil
}

func gerarJournal(args []string) error {
	fs := flag.NewFlagSet("gerar-journal", flag.ExitOnError)
	caminhoBanco := fs.String("banco", "bux.db", "arquivo SQLite")
	dir := fs.String("dir", "journals", "diretório dos journals gerados")
	origem := fs.String("origem", "planilha", "origem das ocorrências")
	fs.Parse(args)
	b, err := banco.Abrir(*caminhoBanco)
	if err != nil {
		return err
	}
	defer b.Fechar()
	os_, err := b.Ocorrencias(banco.Filtro{Status: []string{banco.StatusPago}})
	if err != nil {
		return err
	}
	var daOrigem []banco.Ocorrencia
	for _, o := range os_ {
		if o.Origem == *origem {
			daOrigem = append(daOrigem, o)
		}
	}
	arquivos, n, err := journal.Gerar(*dir, *origem, daOrigem)
	if err != nil {
		return err
	}
	fmt.Printf("%d transações em %d arquivos em %s (inclua %s no journal principal)\n", n, len(arquivos)-1, *dir, arquivos[0])
	return nil
}

func filtroDe(fs *flag.FlagSet, args []string) (string, banco.Filtro) {
	caminhoBanco := fs.String("banco", "bux.db", "arquivo SQLite")
	de := fs.String("de", "", "competência inicial AAAA-MM")
	ate := fs.String("ate", "", "competência final AAAA-MM")
	status := fs.String("status", "", "status separados por vírgula")
	conta := fs.String("conta", "", "trecho do nome da conta")
	fs.Parse(args)
	f := banco.Filtro{De: *de, Ate: *ate, Conta: *conta}
	if *status != "" {
		f.Status = strings.Split(*status, ",")
	}
	return *caminhoBanco, f
}

func valor(c *int64) string {
	if c == nil {
		return "-"
	}
	return journal.FormatarValor(*c)
}

func dia(o banco.Ocorrencia) string {
	if o.DataAlvo != nil {
		return o.DataAlvo.Format("02/01")
	}
	if o.Vencimento != nil {
		return o.Vencimento.Format("02/01")
	}
	return "-"
}

func agenda(args []string) error {
	caminho, f := filtroDe(flag.NewFlagSet("agenda", flag.ExitOnError), args)
	b, err := banco.Abrir(caminho)
	if err != nil {
		return err
	}
	defer b.Fechar()
	lista, err := b.Ocorrencias(f)
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "COMPET.\tALVO\tCONTA\tVALOR\tSTATUS\tSITUAÇÃO ORIGINAL")
	for _, o := range lista {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", o.Competencia, dia(o), o.ContaNome, valor(o.ValorCentavos), o.Status, o.SituacaoOriginal)
	}
	return w.Flush()
}

func resumo(args []string) error {
	caminho, f := filtroDe(flag.NewFlagSet("resumo", flag.ExitOnError), args)
	b, err := banco.Abrir(caminho)
	if err != nil {
		return err
	}
	defer b.Fechar()
	lista, err := b.Ocorrencias(f)
	if err != nil {
		return err
	}
	type tot struct {
		n     int
		soma  int64
		pagas int64
	}
	porMes := map[string]*tot{}
	var meses []string
	for _, o := range lista {
		t, ok := porMes[o.Competencia]
		if !ok {
			t = &tot{}
			porMes[o.Competencia] = t
			meses = append(meses, o.Competencia)
		}
		t.n++
		if journal.GeraTransacao(o) {
			t.pagas++
			t.soma += *o.ValorCentavos
		}
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintln(w, "COMPET.\tOCORRÊNCIAS\tPAGAS\tTOTAL PAGO\t")
	for _, m := range meses {
		t := porMes[m]
		fmt.Fprintf(w, "%s\t%d\t%d\t%s\t\n", m, t.n, t.pagas, journal.FormatarValor(t.soma))
	}
	return w.Flush()
}
