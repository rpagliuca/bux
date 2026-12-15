// Comando bux: agenda de contas a pagar sobre SQLite, com as transações no hledger.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rpagliuca/bux/internal/app"
	"github.com/rpagliuca/bux/internal/banco"
	"github.com/rpagliuca/bux/internal/ferramentas"
	"github.com/rpagliuca/bux/internal/journal"
	"github.com/rpagliuca/bux/internal/login"
	"github.com/rpagliuca/bux/internal/planilha"
	"github.com/rpagliuca/bux/internal/servidor"
	"github.com/rpagliuca/bux/web"
)

const uso = `bux: contas a pagar e finanças sobre hledger

Uso:
  bux servir            -dados DIR [-endereco 127.0.0.1:8799] [-git] [-endereco-com-login 127.0.0.1:8800 -login login.json]
  bux mcp               -dados DIR [-git]                              servidor MCP (stdio)
  bux importar-extrato  -dados DIR [-simular] CONTA arquivo.csv         hledger import com regras/CONTA.rules
  bux desfazer-geracao  -dados DIR AAAA-MM                             apaga as ocorrências geradas e não pagas do mês
  bux importar-planilha -banco bux.db -config config.json planilha.csv
  bux gerar-journal     -dados DIR                                     regrava journals/bux*.journal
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
	case "servir":
		err = servir(os.Args[2:])
	case "mcp":
		err = rodarMCP(os.Args[2:])
	case "importar-extrato":
		err = importarExtrato(os.Args[2:])
	case "desfazer-geracao":
		err = desfazerGeracao(os.Args[2:])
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
	ev := banco.Evento{Quando: time.Now(), Autor: os.Getenv("USER"), Origem: "cli", Operacao: "importar_planilha", Alvo: cfg.Origem,
		Ref: "origem:" + cfg.Origem, Detalhe: fmt.Sprintf("%s: %d contas, %d ocorrências (as da mesma origem foram apagadas antes)", fs.Arg(0), nc, no)}
	if err != nil {
		ev.Erro = err.Error()
	}
	b.Registrar(ev)
	if err != nil {
		return err
	}
	fmt.Printf("%d blocos de mês, %d contas, %d ocorrências gravadas (origem %q)\n", len(res.Blocos), nc, no, cfg.Origem)
	return nil
}

func flagsDados(fs *flag.FlagSet) (*string, *string, *bool) {
	return fs.String("dados", ".", "diretório de dados (bux.db, principal.journal, journals/)"),
		fs.String("hledger", "hledger", "binário do hledger"),
		fs.Bool("git", false, "commit no diretório de dados a cada alteração")
}

func gerarJournal(args []string) error {
	fs := flag.NewFlagSet("gerar-journal", flag.ExitOnError)
	dados, bin, git := flagsDados(fs)
	fs.Parse(args)
	a, err := app.Abrir(*dados, *bin, *git)
	if err != nil {
		return err
	}
	defer a.Fechar()
	if err := a.Regravar("journals regravados"); err != nil {
		return err
	}
	n, err := a.Banco.Ocorrencias(banco.Filtro{Status: []string{banco.StatusPago}})
	fmt.Printf("journals regravados (%d ocorrências pagas)\n", len(n))
	return err
}

func servir(args []string) error {
	fs := flag.NewFlagSet("servir", flag.ExitOnError)
	dados, bin, git := flagsDados(fs)
	endereco := fs.String("endereco", "127.0.0.1:8799", "endereço sem login (só loopback)")
	enderecoComLogin := fs.String("endereco-com-login", "", "endereço com login pelo Google (o que vai para o proxy/túnel)")
	configLogin := fs.String("login", "", "configuração do login (JSON; ver docs/login.md do rex)")
	fs.Parse(args)
	if (*enderecoComLogin == "") != (*configLogin == "") {
		return fmt.Errorf("-endereco-com-login e -login andam juntos")
	}
	a, err := app.Abrir(*dados, *bin, *git)
	if err != nil {
		return err
	}
	defer a.Fechar()
	go func() {
		for {
			if n, err := a.GerarMesesAbertos(app.ComAutor(context.Background(), "sistema", "sistema")); err != nil {
				log.Printf("agenda: %v", err)
			} else if n > 0 {
				log.Printf("agenda: %d ocorrência(s) criada(s)", n)
			}
			time.Sleep(time.Hour)
		}
	}()
	handler := servidor.Novo(a, web.Handler())
	ouvir := map[string]http.Handler{*endereco: handler}
	if *configLogin != "" {
		l, err := login.Carregar(*configLogin)
		if err != nil {
			return fmt.Errorf("login: %w", err)
		}
		conector := ferramentas.Novo(a).Servidor()
		l.ComConector(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return conector },
			&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, DisableLocalhostProtection: true}))
		l.ComPublicos("/favicon")
		ouvir[*enderecoComLogin] = l.Proteger(handler)
		log.Printf("login pelo Google ativo em %s (%s)", *enderecoComLogin, *configLogin)
	}
	falhou := make(chan error, len(ouvir))
	for e, h := range ouvir {
		log.Printf("bux em http://%s (dados %s)", e, *dados)
		go func() { falhou <- http.ListenAndServe(e, h) }()
	}
	return <-falhou
}

func desfazerGeracao(args []string) error {
	fs := flag.NewFlagSet("desfazer-geracao", flag.ExitOnError)
	dados, bin, git := flagsDados(fs)
	fs.Parse(args)
	a, err := app.Abrir(*dados, *bin, *git)
	if err != nil {
		return err
	}
	defer a.Fechar()
	for _, c := range fs.Args() {
		n, err := a.DesfazerGeracao(cli(), c)
		if err != nil {
			return err
		}
		fmt.Printf("%s: %d ocorrências apagadas\n", c, n)
	}
	return nil
}

func rodarMCP(args []string) error {
	fs := flag.NewFlagSet("mcp", flag.ExitOnError)
	dados, bin, git := flagsDados(fs)
	fs.Parse(args)
	a, err := app.Abrir(*dados, *bin, *git)
	if err != nil {
		return err
	}
	defer a.Fechar()
	return ferramentas.NovoLocal(a).Servidor().Run(context.Background(), &mcp.StdioTransport{})
}

func importarExtrato(args []string) error {
	fs := flag.NewFlagSet("importar-extrato", flag.ExitOnError)
	dados, bin, git := flagsDados(fs)
	simular := fs.Bool("simular", false, "só mostra o que seria importado")
	fs.Parse(args)
	if fs.NArg() != 2 {
		return fmt.Errorf("informe CONTA e o arquivo CSV")
	}
	a, err := app.Abrir(*dados, *bin, *git)
	if err != nil {
		return err
	}
	defer a.Fechar()
	r, err := a.ImportarExtrato(cli(), fs.Arg(0), fs.Arg(1), *simular)
	fmt.Print(r.Saida)
	return err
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

// cli é o autor das operações pela linha de comando: o usuário do sistema.
func cli() context.Context {
	quem := os.Getenv("USER")
	if quem == "" {
		quem = "cli"
	}
	return app.ComAutor(context.Background(), quem, "cli")
}
