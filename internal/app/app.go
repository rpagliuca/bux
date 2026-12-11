// Package app reúne as operações do bux usadas pela API HTTP, pelo MCP e pela
// linha de comando: agenda, alterar ocorrência, gerar o mês, relatórios do
// hledger e importação de extratos. Toda alteração na agenda regrava os
// journals gerados e, se configurado, faz commit no diretório de dados.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/rpagliuca/bux/internal/banco"
	"github.com/rpagliuca/bux/internal/hledger"
	"github.com/rpagliuca/bux/internal/journal"
)

// PrefixoJournal é o prefixo dos arquivos gerados pela agenda.
const PrefixoJournal = "bux"

// App é o bux sobre um diretório de dados (bux.db, principal.journal, journals/).
type App struct {
	Dados   string
	Banco   *banco.Banco
	Hledger hledger.Hledger
	Git     bool             // commit no diretório de dados a cada alteração
	Agora   func() time.Time // relógio (testes trocam)
	mu      sync.Mutex
}

// Abrir abre o bux sobre o diretório de dados.
func Abrir(dados, binarioHledger string, git bool) (*App, error) {
	b, err := banco.Abrir(filepath.Join(dados, "bux.db"))
	if err != nil {
		return nil, err
	}
	return &App{Dados: dados, Banco: b, Git: git, Agora: time.Now,
		Hledger: hledger.Hledger{Binario: binarioHledger, Journal: filepath.Join(dados, "principal.journal")}}, nil
}

// Fechar fecha o banco.
func (a *App) Fechar() error { return a.Banco.Fechar() }

// Alteracao muda campos de uma ocorrência; nil não muda.
type Alteracao struct {
	Status        *string `json:"status,omitempty"`
	ValorCentavos *int64  `json:"valor_centavos,omitempty"`
	PagoEm        *string `json:"pago_em,omitempty"` // AAAA-MM-DD; "" limpa
	Pagador       *string `json:"pagador,omitempty"`
	Contrapartida *string `json:"contrapartida,omitempty"`
	Observacao    *string `json:"observacao,omitempty"`
	Vencimento    *string `json:"vencimento,omitempty"` // AAAA-MM-DD; "" limpa
	DataAlvo      *string `json:"data_alvo,omitempty"`  // AAAA-MM-DD; "" limpa
	// Lancamentos: JSON [{conta, valor_centavos}] do lançamento no hledger (uma linha pode ficar
	// sem valor e fecha em zero); "" volta ao padrão (conta_hledger contra contrapartida).
	Lancamentos *string `json:"lancamentos,omitempty"`
}

// lerData converte "AAAA-MM-DD" (ou "" para limpar) numa data.
func lerData(campo, v string) (*time.Time, error) {
	if v == "" {
		return nil, nil
	}
	t, err := time.Parse("2006-01-02", v)
	if err != nil {
		return nil, fmt.Errorf("%s: use AAAA-MM-DD", campo)
	}
	return &t, nil
}

// ContrapartidaPadrao é de onde sai o pagamento quando ninguém disse.
const ContrapartidaPadrao = "ativos:a conciliar"

// AlterarOcorrencia aplica a alteração, regrava os journals e faz commit.
func (a *App) AlterarOcorrencia(ctx context.Context, id int64, alt Alteracao) (o banco.Ocorrencia, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	antes, err := a.Banco.Obter(id)
	pedido, _ := json.Marshal(alt)
	ref := fmt.Sprintf("ocorrencia:%d", id)
	defer func() {
		a.RegistrarVersao(ctx, "alterar_ocorrencia", antes.ContaNome+" "+antes.Competencia, ref, diferencas(antes, o), "pedido: "+string(pedido), so(ref, antes), so(ref, o), err)
	}()
	if err != nil {
		return antes, err
	}
	o = antes
	if alt.Status != nil {
		if !banco.StatusValido(*alt.Status) {
			return o, fmt.Errorf("status inválido %q; válidos: %s", *alt.Status, strings.Join(banco.StatusValidos, ", "))
		}
		o.Status = *alt.Status
	}
	if alt.ValorCentavos != nil {
		o.ValorCentavos = alt.ValorCentavos
		// A conta chegou: informar o valor de uma ocorrência a faturar a torna a pagar.
		if alt.Status == nil && o.Status == banco.StatusAFaturar {
			o.Status = banco.StatusAPagar
		}
	}
	for _, d := range []struct {
		campo string
		v     *string
		dst   **time.Time
	}{{"pago_em", alt.PagoEm, &o.PagoEm}, {"vencimento", alt.Vencimento, &o.Vencimento}, {"data_alvo", alt.DataAlvo, &o.DataAlvo}} {
		if d.v != nil {
			t, err := lerData(d.campo, *d.v)
			if err != nil {
				return o, err
			}
			*d.dst = t
		}
	}
	if alt.Pagador != nil {
		o.Pagador = *alt.Pagador
	}
	if alt.Contrapartida != nil {
		if err := validarContaHledger("contrapartida", *alt.Contrapartida); err != nil {
			return o, err
		}
		o.Contrapartida = strings.TrimSpace(*alt.Contrapartida)
	}
	if alt.Observacao != nil {
		o.Observacao = *alt.Observacao
	}
	if alt.Lancamentos != nil {
		l, err := normalizarLancamentos(*alt.Lancamentos)
		if err != nil {
			return o, err
		}
		o.Lancamentos = l
	}
	if o.Status == banco.StatusPago {
		if o.Contrapartida == "" {
			o.Contrapartida = ContrapartidaPadrao
		}
		if o.PagoEm == nil && alt.Status != nil {
			hoje := a.Hoje()
			o.PagoEm = &hoje
		}
		if o.ValorCentavos == nil {
			return o, errors.New("ocorrência paga precisa de valor")
		}
		// Pago sem lançamento escolhido (em lote, pelo MCP): vale o modelo da conta.
		if o.Lancamentos == "" && o.ContaModelo != "" {
			l, err := lancamentosDoModelo(o.ContaModelo, *o.ValorCentavos)
			if err != nil {
				return o, err
			}
			o.Lancamentos = l
		}
	}
	if _, err := a.Banco.SalvarOcorrencia(o); err != nil {
		return o, err
	}
	if err := a.regravar(fmt.Sprintf("%s %s: %s", o.ContaNome, o.Competencia, o.Status)); err != nil {
		return o, err
	}
	return a.Banco.Obter(id)
}

// MesesAbertos são as competências que a agenda cria sozinha: a atual e a próxima.
func (a *App) MesesAbertos() (atual, proximo string) {
	agora := a.Agora()
	ini := time.Date(agora.Year(), agora.Month(), 1, 0, 0, 0, 0, time.UTC)
	return ini.Format("2006-01"), ini.AddDate(0, 1, 0).Format("2006-01")
}

// GerarMesesAbertos cria a agenda do mês atual e do próximo (chamado de hora em hora pelo servidor).
func (a *App) GerarMesesAbertos(ctx context.Context) (int, error) {
	atual, proximo := a.MesesAbertos()
	n := 0
	for _, c := range []string{atual, proximo} {
		l, err := a.GerarMes(ctx, c)
		n += len(l)
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

// GerarMes cria as ocorrências da competência para as contas ativas que ainda
// não a têm, com os dias da conta e, como estimativa, o último valor conhecido.
// Só o mês atual e o próximo: mês passado é histórico, e mês distante criaria
// estimativas sem base.
func (a *App) GerarMes(ctx context.Context, competencia string) (criadas []banco.Ocorrencia, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	defer func() {
		if err != nil || len(criadas) > 0 { // a geração automática sem nada novo não polui o histórico
			nomes := make([]string, 0, len(criadas))
			for _, o := range criadas {
				nomes = append(nomes, o.ContaNome)
			}
			antes, depois := Foto{}, Foto{}
			for _, o := range criadas {
				r := fmt.Sprintf("ocorrencia:%d", o.ID)
				antes[r], depois[r] = nil, o
			}
			a.RegistrarVersao(ctx, "gerar_mes", "agenda de "+competencia, "mes:"+competencia, nil,
				fmt.Sprintf("%d ocorrência(s): %s", len(criadas), strings.Join(nomes, ", ")), antes, depois, err)
		}
	}()
	ini, err := time.Parse("2006-01", competencia)
	if err != nil {
		return nil, fmt.Errorf("competência: use AAAA-MM")
	}
	if atual, proximo := a.MesesAbertos(); competencia != atual && competencia != proximo {
		return nil, fmt.Errorf("a agenda só é criada para o mês atual (%s) e o próximo (%s)", atual, proximo)
	}
	contas, err := a.Banco.Contas()
	if err != nil {
		return nil, err
	}
	existentes, err := a.Banco.Ocorrencias(banco.Filtro{De: competencia, Ate: competencia})
	if err != nil {
		return nil, err
	}
	tem := map[int64]bool{}
	for _, o := range existentes {
		tem[o.ContaID] = true
	}
	historico, err := a.Banco.Ocorrencias(banco.Filtro{Ate: competencia})
	if err != nil {
		return nil, err
	}
	ultimo := map[int64]*int64{}
	recentes := map[int64][]int64{}
	anterior := map[int64]banco.Ocorrencia{}
	for _, o := range historico { // em ordem de competência: fica o mais recente
		if o.Competencia >= competencia {
			continue
		}
		anterior[o.ContaID] = o
		if o.ValorCentavos != nil && *o.ValorCentavos != 0 {
			recentes[o.ContaID] = append(recentes[o.ContaID], *o.ValorCentavos)
		}
	}
	// Estimativa: mediana dos últimos 3 valores conhecidos (um mês fora da curva não contamina o próximo).
	for id, vs := range recentes {
		if len(vs) > 3 {
			vs = vs[len(vs)-3:]
		}
		m := mediana(vs)
		ultimo[id] = &m
	}
	criadas = nil
	for _, c := range contas {
		if !c.Ativa || tem[c.ID] {
			continue
		}
		// Nasce a faturar (valor estimado até a conta chegar). Quem paga vem da conta, para lembrar a pessoa.
		o := banco.Ocorrencia{ContaID: c.ID, Competencia: competencia, Status: banco.StatusAFaturar, Origem: "bux", Pagador: c.Pagador,
			Vencimento: diaNoMes(ini, c.DiaVencimento), DataAlvo: diaNoMes(ini, c.DiaAlvo), ValorCentavos: ultimo[c.ID]}
		if o.ValorCentavos != nil {
			o.Observacao = "valor estimado (mediana dos últimos 3 meses)"
		}
		// Situações que se repetem de um mês para o outro.
		if ant, ok := anterior[c.ID]; ok {
			switch ant.Status {
			case banco.StatusPrevisao, banco.StatusEmCancelamento, banco.StatusEmContratacao:
				o.Status = ant.Status
			}
		}
		id, err := a.Banco.SalvarOcorrencia(o)
		if err != nil {
			return criadas, err
		}
		o.ID, o.ContaNome = id, c.Nome
		criadas = append(criadas, o)
	}
	if len(criadas) > 0 {
		if err := a.regravar(fmt.Sprintf("agenda de %s gerada (%d contas)", competencia, len(criadas))); err != nil {
			return criadas, err
		}
	}
	return criadas, nil
}

func diaNoMes(ini time.Time, dia *int) *time.Time {
	if dia == nil {
		return nil
	}
	d := *dia
	if ultimo := ini.AddDate(0, 1, -1).Day(); d > ultimo {
		d = ultimo
	}
	t := time.Date(ini.Year(), ini.Month(), d, 0, 0, 0, 0, time.UTC)
	return &t
}

// DesfazerGeracao apaga as ocorrências criadas pelo bux (não pela importação)
// na competência e ainda não pagas.
func (a *App) DesfazerGeracao(ctx context.Context, competencia string) (n int64, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	antes, depois := Foto{}, Foto{}
	defer func() {
		a.RegistrarVersao(ctx, "desfazer_geracao", "agenda de "+competencia, "mes:"+competencia, nil, fmt.Sprintf("%d ocorrência(s) apagada(s)", n), antes, depois, err)
	}()
	l, err := a.Banco.Ocorrencias(banco.Filtro{De: competencia, Ate: competencia})
	if err != nil {
		return 0, err
	}
	for _, o := range l {
		if o.Origem == "bux" && o.Status != banco.StatusPago {
			r := fmt.Sprintf("ocorrencia:%d", o.ID)
			antes[r], depois[r] = o, nil
		}
	}
	n, err = a.Banco.ApagarGeradas(competencia)
	if err != nil || n == 0 {
		return n, err
	}
	return n, a.regravar(fmt.Sprintf("agenda gerada de %s desfeita (%d ocorrências)", competencia, n))
}

// AtivarConta liga ou desliga uma conta recorrente.
func (a *App) AtivarConta(ctx context.Context, id int64, ativa bool) (err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	c, err := a.Banco.ObterConta(id)
	defer func() {
		depois := c
		depois.Ativa = ativa
		ref := fmt.Sprintf("conta:%d", id)
		a.RegistrarVersao(ctx, "ativar_conta", c.Nome, ref, Mudancas{"ativa": {c.Ativa, ativa}}, "", so(ref, c), so(ref, depois), err)
	}()
	if err != nil {
		return err
	}
	if err = a.Banco.AtivarConta(id, ativa); err != nil {
		return err
	}
	return a.commit(fmt.Sprintf("conta %s: ativa=%v", c.Nome, ativa))
}

// Regravar escreve os journals da agenda e faz commit (usado após importações).
func (a *App) Regravar(mensagem string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.regravar(mensagem)
}

func (a *App) regravar(mensagem string) error {
	pagas, err := a.Banco.Ocorrencias(banco.Filtro{Status: []string{banco.StatusPago}})
	if err != nil {
		return err
	}
	dir := filepath.Join(a.Dados, "journals")
	// Remove arquivos de anos que deixaram de ter transação.
	antigos, _ := filepath.Glob(filepath.Join(dir, PrefixoJournal+"-*.journal"))
	novos, _, err := journal.Gerar(dir, PrefixoJournal, pagas)
	if err != nil {
		return err
	}
	manter := map[string]bool{}
	for _, n := range novos {
		manter[n] = true
	}
	for _, v := range antigos {
		if !manter[filepath.Base(v)] {
			os.Remove(v)
		}
	}
	return a.commit(mensagem)
}

func (a *App) commit(mensagem string) error {
	if !a.Git {
		return nil
	}
	if out, err := exec.Command("git", "-C", a.Dados, "add", "-A").CombinedOutput(); err != nil {
		return fmt.Errorf("git add: %v: %s", err, out)
	}
	if exec.Command("git", "-C", a.Dados, "diff", "--cached", "--quiet").Run() == nil {
		return nil // nada mudou
	}
	if out, err := exec.Command("git", "-C", a.Dados, "commit", "-q", "-m", "bux: "+mensagem).CombinedOutput(); err != nil {
		return fmt.Errorf("git commit: %v: %s", err, out)
	}
	return nil
}

// ResultadoExtrato é o resultado de uma importação.
type ResultadoExtrato struct {
	Saida   string `json:"saida"`
	Simular bool   `json:"simular"`
}

// ImportarExtrato copia o arquivo para extratos/<conta>/ e roda hledger import
// com as regras regras/<conta>.rules para journals/extratos.journal.
func (a *App) ImportarExtrato(ctx context.Context, conta, arquivo string, simular bool) (res ResultadoExtrato, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var fotoAntes Foto
	defer func() {
		op := "importar_extrato"
		if simular {
			op = "simular_extrato"
			a.Registrar(ctx, op, conta, "extrato:"+conta, nil, filepath.Base(arquivo)+"\n"+res.Saida, err)
			return
		}
		antes, depois := a.diferencaArquivos(fotoAntes, a.fotoArquivos(conta))
		a.RegistrarVersao(ctx, op, conta, "extrato:"+conta, nil, filepath.Base(arquivo)+"\n"+res.Saida, antes, depois, err)
	}()
	conta = strings.TrimSpace(conta)
	if conta == "" || strings.ContainsAny(conta, "/\\.") {
		return ResultadoExtrato{}, fmt.Errorf("conta inválida %q: use o nome das regras, como nubank", conta)
	}
	fotoAntes = a.fotoArquivos(conta)
	regras := filepath.Join(a.Dados, "regras", conta+".rules")
	if _, err := os.Stat(regras); err != nil {
		return ResultadoExtrato{}, fmt.Errorf("faltam as regras %s (veja exemplos/regras no bux)", regras)
	}
	destDir := filepath.Join(a.Dados, "extratos", conta)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return ResultadoExtrato{}, err
	}
	copia := filepath.Join(destDir, filepath.Base(arquivo))
	if _, e := os.Stat(copia); os.IsNotExist(e) && simular {
		defer os.Remove(copia) // a simulação não deixa a cópia para trás
	}
	if abs, _ := filepath.Abs(arquivo); abs != copia {
		dados, err := os.ReadFile(arquivo)
		if err != nil {
			return ResultadoExtrato{}, err
		}
		if err := os.WriteFile(copia, dados, 0o644); err != nil {
			return ResultadoExtrato{}, err
		}
	}
	if strings.EqualFold(filepath.Ext(copia), ".ofx") {
		// O hledger não lê OFX: converte para o CSV das regras (Data,Valor,Identificador,Descrição).
		csvCopia := strings.TrimSuffix(copia, filepath.Ext(copia)) + ".csv"
		if _, e := os.Stat(csvCopia); os.IsNotExist(e) && simular {
			defer os.Remove(csvCopia)
		}
		if _, err := OFXParaCSV(copia, csvCopia); err != nil {
			return ResultadoExtrato{}, err
		}
		copia = csvCopia
	}
	destino := filepath.Join(a.Dados, "journals", "extratos.journal")
	if _, err := os.Stat(destino); os.IsNotExist(err) {
		// O commodity define o formato em que o hledger import escreve os valores.
		cab := "decimal-mark ,\ncommodity R$ 1.000,00\n; Transações importadas de extratos (hledger import). Pode editar.\n"
		if err := os.WriteFile(destino, []byte(cab), 0o644); err != nil {
			return ResultadoExtrato{}, err
		}
	}
	saida, err := a.Hledger.Importar(ctx, destino, regras, copia, simular)
	if err != nil {
		return ResultadoExtrato{Saida: saida, Simular: simular}, err
	}
	if !simular {
		if err := a.commit("extrato " + conta + " " + filepath.Base(arquivo)); err != nil {
			return ResultadoExtrato{Saida: saida}, err
		}
	}
	return ResultadoExtrato{Saida: saida, Simular: simular}, nil
}

// Resumo é a situação de um mês da agenda.
type Resumo struct {
	Competencia  string  `json:"competencia"`
	PorStatus    []Total `json:"por_status"`
	Atrasadas    int     `json:"atrasadas"`
	ProximosDias int     `json:"vencem_em_7_dias"`
}

// Total é contagem e soma de um grupo.
type Total struct {
	Chave   string `json:"chave"`
	N       int    `json:"n"`
	Centavo int64  `json:"centavos"`
}

// ResumoDoMes conta a agenda da competência por status e o que está atrasado.
func (a *App) ResumoDoMes(competencia string, hoje time.Time) (Resumo, error) {
	l, err := a.Banco.Ocorrencias(banco.Filtro{De: competencia, Ate: competencia})
	if err != nil {
		return Resumo{}, err
	}
	r := Resumo{Competencia: competencia}
	por := map[string]*Total{}
	for _, o := range l {
		t, ok := por[o.Status]
		if !ok {
			t = &Total{Chave: o.Status}
			por[o.Status] = t
		}
		t.N++
		if o.ValorCentavos != nil {
			t.Centavo += *o.ValorCentavos
		}
		if o.Status == banco.StatusAPagar || o.Status == banco.StatusAFaturar {
			if d := Vence(o); d != nil {
				if d.Before(hoje) {
					r.Atrasadas++
				} else if d.Before(hoje.AddDate(0, 0, 7)) {
					r.ProximosDias++
				}
			}
		}
	}
	for _, t := range por {
		r.PorStatus = append(r.PorStatus, *t)
	}
	sort.Slice(r.PorStatus, func(i, j int) bool { return r.PorStatus[i].Chave < r.PorStatus[j].Chave })
	return r, nil
}

// Prazo é a data alvo, ou o vencimento.
// Vence é o vencimento (ou a data alvo, se não houver): atrasada é só depois dele.
func Vence(o banco.Ocorrencia) *time.Time {
	if o.Vencimento != nil {
		return o.Vencimento
	}
	return o.DataAlvo
}

func Prazo(o banco.Ocorrencia) *time.Time {
	if o.DataAlvo != nil {
		return o.DataAlvo
	}
	return o.Vencimento
}

// RegrasDeExtrato lista as contas que têm regras de importação (regras/<conta>.rules).
func (a *App) RegrasDeExtrato() ([]string, error) {
	l, err := filepath.Glob(filepath.Join(a.Dados, "regras", "*.rules"))
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, f := range l {
		out = append(out, strings.TrimSuffix(filepath.Base(f), ".rules"))
	}
	sort.Strings(out)
	return out, nil
}

func mediana(vs []int64) int64 {
	c := append([]int64(nil), vs...)
	sort.Slice(c, func(i, j int) bool { return c[i] < c[j] })
	if n := len(c); n%2 == 1 {
		return c[n/2]
	} else {
		return (c[n/2-1] + c[n/2]) / 2
	}
}

// Hoje é a data de hoje no fuso local (o dia do calendário de quem usa), à meia-noite UTC,
// como as datas do banco. time.Now().UTC() erraria o dia depois das 21h no Brasil.
func (a *App) Hoje() time.Time {
	n := a.Agora()
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

// fotoArquivos lê os arquivos que a importação de extrato pode mudar: o journal de
// extratos e a pasta da conta (cópias e os .latest do hledger import).
func (a *App) fotoArquivos(conta string) Foto {
	f := Foto{}
	ler := func(rel string) {
		if b, err := os.ReadFile(filepath.Join(a.Dados, rel)); err == nil {
			f["arquivo:"+rel] = string(b)
		}
	}
	ler(filepath.Join("journals", "extratos.journal"))
	if l, err := os.ReadDir(filepath.Join(a.Dados, "extratos", conta)); err == nil {
		for _, e := range l {
			if !e.IsDir() {
				ler(filepath.Join("extratos", conta, e.Name()))
			}
		}
	}
	return f
}

// diferencaArquivos fica só com os arquivos criados, mudados ou apagados.
func (a *App) diferencaArquivos(antes, depois Foto) (Foto, Foto) {
	fa, fd := Foto{}, Foto{}
	for k, v := range antes {
		if d, ok := depois[k]; !ok || d != v {
			fa[k], fd[k] = v, depois[k]
		}
	}
	for k, v := range depois {
		if _, ok := antes[k]; !ok {
			fa[k], fd[k] = nil, v
		}
	}
	return fa, fd
}
