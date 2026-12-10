// Package app reúne as operações do bux usadas pela API HTTP, pelo MCP e pela
// linha de comando: agenda, alterar ocorrência, gerar o mês, relatórios do
// hledger e importação de extratos. Toda alteração na agenda regrava os
// journals gerados e, se configurado, faz commit no diretório de dados.
package app

import (
	"context"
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
}

// ContrapartidaPadrao é de onde sai o pagamento quando ninguém disse.
const ContrapartidaPadrao = "ativos:a conciliar"

// AlterarOcorrencia aplica a alteração, regrava os journals e faz commit.
func (a *App) AlterarOcorrencia(id int64, alt Alteracao) (banco.Ocorrencia, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	o, err := a.Banco.Obter(id)
	if err != nil {
		return o, err
	}
	if alt.Status != nil {
		if !banco.StatusValido(*alt.Status) {
			return o, fmt.Errorf("status inválido %q; válidos: %s", *alt.Status, strings.Join(banco.StatusValidos, ", "))
		}
		o.Status = *alt.Status
	}
	if alt.ValorCentavos != nil {
		o.ValorCentavos = alt.ValorCentavos
	}
	if alt.PagoEm != nil {
		if *alt.PagoEm == "" {
			o.PagoEm = nil
		} else {
			t, err := time.Parse("2006-01-02", *alt.PagoEm)
			if err != nil {
				return o, fmt.Errorf("pago_em: use AAAA-MM-DD")
			}
			o.PagoEm = &t
		}
	}
	if alt.Pagador != nil {
		o.Pagador = *alt.Pagador
	}
	if alt.Contrapartida != nil {
		o.Contrapartida = *alt.Contrapartida
	}
	if alt.Observacao != nil {
		o.Observacao = *alt.Observacao
	}
	if o.Status == banco.StatusPago {
		if o.Contrapartida == "" {
			o.Contrapartida = ContrapartidaPadrao
		}
		if o.PagoEm == nil && alt.Status != nil {
			hoje := time.Now().UTC().Truncate(24 * time.Hour)
			o.PagoEm = &hoje
		}
		if o.ValorCentavos == nil {
			return o, errors.New("ocorrência paga precisa de valor")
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
func (a *App) GerarMesesAbertos() (int, error) {
	atual, proximo := a.MesesAbertos()
	n := 0
	for _, c := range []string{atual, proximo} {
		l, err := a.GerarMes(c)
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
func (a *App) GerarMes(competencia string) ([]banco.Ocorrencia, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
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
	anterior := map[int64]banco.Ocorrencia{}
	for _, o := range historico { // em ordem de competência: fica o mais recente
		if o.Competencia >= competencia {
			continue
		}
		anterior[o.ContaID] = o
		if o.ValorCentavos != nil && *o.ValorCentavos != 0 {
			ultimo[o.ContaID] = o.ValorCentavos
		}
	}
	var criadas []banco.Ocorrencia
	for _, c := range contas {
		if !c.Ativa || tem[c.ID] {
			continue
		}
		o := banco.Ocorrencia{ContaID: c.ID, Competencia: competencia, Status: banco.StatusAPagar, Origem: "bux",
			Vencimento: diaNoMes(ini, c.DiaVencimento), DataAlvo: diaNoMes(ini, c.DiaAlvo), ValorCentavos: ultimo[c.ID]}
		if o.ValorCentavos != nil {
			o.Observacao = "valor estimado pelo último mês"
		}
		// Situações que se repetem de um mês para o outro.
		if ant, ok := anterior[c.ID]; ok {
			switch ant.Status {
			case banco.StatusPagoPorTerceiro, banco.StatusPrevisao, banco.StatusEmCancelamento, banco.StatusEmContratacao:
				o.Status, o.Pagador = ant.Status, ant.Pagador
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
func (a *App) DesfazerGeracao(competencia string) (int64, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	n, err := a.Banco.ApagarGeradas(competencia)
	if err != nil || n == 0 {
		return n, err
	}
	return n, a.regravar(fmt.Sprintf("agenda gerada de %s desfeita (%d ocorrências)", competencia, n))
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
func (a *App) ImportarExtrato(ctx context.Context, conta, arquivo string, simular bool) (ResultadoExtrato, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	conta = strings.TrimSpace(conta)
	if conta == "" || strings.ContainsAny(conta, "/\\.") {
		return ResultadoExtrato{}, fmt.Errorf("conta inválida %q: use o nome das regras, como nubank", conta)
	}
	regras := filepath.Join(a.Dados, "regras", conta+".rules")
	if _, err := os.Stat(regras); err != nil {
		return ResultadoExtrato{}, fmt.Errorf("faltam as regras %s (veja exemplos/regras no bux)", regras)
	}
	destDir := filepath.Join(a.Dados, "extratos", conta)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return ResultadoExtrato{}, err
	}
	copia := filepath.Join(destDir, filepath.Base(arquivo))
	if abs, _ := filepath.Abs(arquivo); abs != copia {
		dados, err := os.ReadFile(arquivo)
		if err != nil {
			return ResultadoExtrato{}, err
		}
		if err := os.WriteFile(copia, dados, 0o644); err != nil {
			return ResultadoExtrato{}, err
		}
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
		if o.Status == banco.StatusAPagar {
			if d := Prazo(o); d != nil {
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
func Prazo(o banco.Ocorrencia) *time.Time {
	if o.DataAlvo != nil {
		return o.DataAlvo
	}
	return o.Vencimento
}
