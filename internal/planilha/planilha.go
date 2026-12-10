// Package planilha importa uma planilha-calendário de contas a pagar exportada
// em CSV: uma linha por conta e, lado a lado, um bloco de colunas por mês
// ("Março 2025" na primeira linha; Vencimento, Data alvo, Valor e Situação na
// segunda). A tradução de cada situação escrita à mão para um status do bux
// vem da configuração, que é de quem usa.
package planilha

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/rpagliuca/bux/internal/banco"
)

// Situacao traduz um texto da coluna Situação.
type Situacao struct {
	Status        string `json:"status"`
	Pagador       string `json:"pagador,omitempty"`
	Contrapartida string `json:"contrapartida,omitempty"` // conta do hledger que pagou; vazio = a padrão
}

// ContaConfig ajusta uma conta pelo nome da linha.
type ContaConfig struct {
	Hledger string `json:"hledger"`
	Tags    string `json:"tags,omitempty"` // tags do hledger, como "imovel:centro"
}

// Ajuste corrige uma ocorrência específica depois da leitura.
type Ajuste struct {
	Conta         string `json:"conta"`
	Competencia   string `json:"competencia"`
	Status        string `json:"status,omitempty"`
	Pagador       string `json:"pagador,omitempty"`
	Contrapartida string `json:"contrapartida,omitempty"`
	Observacao    string `json:"observacao,omitempty"`
}

// Config descreve a planilha e a tradução para o bux.
type Config struct {
	Origem              string                 `json:"origem"`
	ContaHledgerPadrao  string                 `json:"conta_hledger_padrao"`
	ContrapartidaPadrao string                 `json:"contrapartida_padrao"`
	Situacoes           map[string]Situacao    `json:"situacoes"`
	Contas              map[string]ContaConfig `json:"contas"`
	// CorrigirMeses força a competência (AAAA-MM) de um bloco, pela letra da
	// primeira coluna dele ("HO"), quando o cabeçalho está errado.
	CorrigirMeses map[string]string `json:"corrigir_meses"`
	IgnorarLinhas []string          `json:"ignorar_linhas"`
	Ajustes       []Ajuste          `json:"ajustes"`
}

// LerConfig lê a configuração em JSON.
func LerConfig(caminho string) (Config, error) {
	var c Config
	b, err := os.ReadFile(caminho)
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, fmt.Errorf("%s: %w", caminho, err)
	}
	if c.Origem == "" {
		c.Origem = "planilha"
	}
	if c.ContaHledgerPadrao == "" {
		c.ContaHledgerPadrao = "despesas:a classificar"
	}
	if c.ContrapartidaPadrao == "" {
		c.ContrapartidaPadrao = "ativos:a conciliar"
	}
	return c, nil
}

// Bloco é o conjunto de colunas de um mês.
type Bloco struct {
	Coluna      int    // índice da primeira coluna
	Letra       string // letra da primeira coluna, como na planilha
	Cabecalho   string
	Competencia string // AAAA-MM
	vcto, alvo  int    // índices; -1 se o bloco não tem a coluna
	valor, sit  int
}

// Linha é uma conta com as ocorrências lidas.
type Linha struct {
	Nome        string
	Ordem       int
	Ocorrencias []banco.Ocorrencia
}

// Resultado é a planilha interpretada, antes de gravar.
type Resultado struct {
	Blocos  []Bloco
	Linhas  []Linha
	Avisos  []string
	Contas  map[string]banco.Conta
	Ignorar map[string]bool
}

var meses = map[string]int{"janeiro": 1, "fevereiro": 2, "março": 3, "marco": 3, "abril": 4, "maio": 5, "junho": 6,
	"julho": 7, "agosto": 8, "setembro": 9, "outubro": 10, "novembro": 11, "dezembro": 12}

var reCabecalho = regexp.MustCompile(`^\s*(\p{L}+)\s+(\d{4})\s*$`)

// Ler interpreta o CSV com a configuração.
func Ler(r io.Reader, cfg Config) (*Resultado, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	linhas, err := cr.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(linhas) < 3 {
		return nil, fmt.Errorf("planilha sem dados")
	}
	res := &Resultado{Contas: map[string]banco.Conta{}, Ignorar: map[string]bool{}}
	for _, n := range cfg.IgnorarLinhas {
		res.Ignorar[n] = true
	}
	res.Blocos, res.Avisos = lerBlocos(linhas[0], linhas[1], cfg.CorrigirMeses)

	situacoes := map[string]Situacao{}
	for k, v := range cfg.Situacoes {
		situacoes[normalizar(k)] = v
	}
	desconhecidas := map[string]int{}

	for i, l := range linhas[2:] {
		nome := strings.TrimSpace(celula(l, 0))
		if nome == "" || res.Ignorar[nome] {
			continue
		}
		linha := Linha{Nome: nome, Ordem: i}
		for _, b := range res.Blocos {
			sitTexto := strings.TrimSpace(celula(l, b.sit))
			valorTexto := strings.TrimSpace(celula(l, b.valor))
			vctoTexto := strings.TrimSpace(celula(l, b.vcto))
			alvoTexto := strings.TrimSpace(celula(l, b.alvo))
			if sitTexto == "" && valorTexto == "" && vctoTexto == "" && alvoTexto == "" {
				continue
			}
			o := banco.Ocorrencia{
				Competencia:      b.Competencia,
				SituacaoOriginal: sitTexto,
				Origem:           cfg.Origem,
				Vencimento:       lerDia(vctoTexto, b.Competencia),
				DataAlvo:         lerDia(alvoTexto, b.Competencia),
				ValorCentavos:    lerValor(valorTexto),
			}
			s, ok := situacoes[normalizar(sitTexto)]
			switch {
			case ok:
				o.Status, o.Pagador, o.Contrapartida = s.Status, s.Pagador, s.Contrapartida
			case sitTexto == "" && o.ValorCentavos == nil:
				continue // só datas copiadas de um mês para outro, sem conteúdo
			default:
				o.Status = banco.StatusDesconhecido
				desconhecidas[sitTexto]++
			}
			if o.Status == banco.StatusPago && o.Contrapartida == "" {
				o.Contrapartida = cfg.ContrapartidaPadrao
			}
			linha.Ocorrencias = append(linha.Ocorrencias, o)
		}
		res.Linhas = append(res.Linhas, linha)
		res.Contas[nome] = contaDaLinha(linha, cfg)
	}
	res.Avisos = append(res.Avisos, aplicarAjustes(res, cfg)...)
	for s, n := range desconhecidas {
		res.Avisos = append(res.Avisos, fmt.Sprintf("situação sem tradução na configuração (vira %q): %q em %d meses", banco.StatusDesconhecido, s, n))
	}
	return res, nil
}

func aplicarAjustes(res *Resultado, cfg Config) []string {
	var avisos []string
	for _, a := range cfg.Ajustes {
		achou := false
		for li := range res.Linhas {
			if res.Linhas[li].Nome != a.Conta {
				continue
			}
			for oi := range res.Linhas[li].Ocorrencias {
				o := &res.Linhas[li].Ocorrencias[oi]
				if o.Competencia != a.Competencia {
					continue
				}
				achou = true
				if a.Status != "" {
					o.Status = a.Status
				}
				if a.Pagador != "" {
					o.Pagador = a.Pagador
				}
				if a.Contrapartida != "" {
					o.Contrapartida = a.Contrapartida
				}
				if a.Observacao != "" {
					o.Observacao = a.Observacao
				}
				if o.Status == banco.StatusPago && o.Contrapartida == "" {
					o.Contrapartida = cfg.ContrapartidaPadrao
				}
			}
		}
		if !achou {
			avisos = append(avisos, fmt.Sprintf("ajuste sem ocorrência: %q em %s", a.Conta, a.Competencia))
		}
	}
	return avisos
}

// contaDaLinha deriva a conta: dias da ocorrência mais recente com dia
// numérico; ativa se a mais recente não está cancelada.
func contaDaLinha(l Linha, cfg Config) banco.Conta {
	c := banco.Conta{Nome: l.Nome, Ordem: l.Ordem, Ativa: true, ContaHledger: cfg.ContaHledgerPadrao + ":" + l.Nome}
	if cc, ok := cfg.Contas[l.Nome]; ok && cc.Hledger != "" {
		c.ContaHledger = cc.Hledger
	}
	c.Tags = cfg.Contas[l.Nome].Tags
	maisRecente := ""
	for _, o := range l.Ocorrencias {
		if o.Competencia > maisRecente {
			maisRecente = o.Competencia
			c.Ativa = o.Status != banco.StatusCancelado
			if o.Vencimento != nil {
				d := o.Vencimento.Day()
				c.DiaVencimento = &d
			}
			if o.DataAlvo != nil {
				d := o.DataAlvo.Day()
				c.DiaAlvo = &d
			}
		}
	}
	return c
}

func lerBlocos(cab, sub []string, corrigir map[string]string) ([]Bloco, []string) {
	var blocos []Bloco
	var avisos []string
	for c := 0; c < len(cab); c++ {
		t := strings.TrimSpace(cab[c])
		if t == "" || (c > 0 && strings.TrimSpace(cab[c-1]) == t) {
			continue
		}
		m := reCabecalho.FindStringSubmatch(t)
		if m == nil {
			continue
		}
		mes, ok := meses[strings.ToLower(m[1])]
		if !ok {
			continue
		}
		b := Bloco{Coluna: c, Letra: letra(c), Cabecalho: t, Competencia: fmt.Sprintf("%s-%02d", m[2], mes), vcto: -1, alvo: -1, valor: -1, sit: -1}
		// O bloco vai até a primeira coluna sem subtítulo ou com outro cabeçalho
		// (no CSV exportado, a célula mesclada só tem texto na primeira coluna).
		for j := c; j < len(sub) && strings.TrimSpace(sub[j]) != "" &&
			(j == c || strings.TrimSpace(celula(cab, j)) == "" || strings.TrimSpace(cab[j]) == t); j++ {
			switch normalizar(sub[j]) {
			case "vcto", "vencimento":
				b.vcto = j
			case "data alvo":
				b.alvo = j
			case "valor":
				b.valor = j
			case "situacao":
				b.sit = j
			}
		}
		blocos = append(blocos, b)
	}
	// Cabecalho incoerente com os vizinhos (que distam 2 meses entre si): é o mês do meio.
	for i := 1; i+1 < len(blocos); i++ {
		ant, prox := blocos[i-1].Competencia, blocos[i+1].Competencia
		meio, ok := mesDoMeio(ant, prox)
		if ok && blocos[i].Competencia != meio {
			avisos = append(avisos, fmt.Sprintf("bloco %s com cabeçalho %q entre %s e %s: tratado como %s", blocos[i].Letra, blocos[i].Cabecalho, ant, prox, meio))
			blocos[i].Competencia = meio
		}
	}
	for i := range blocos {
		if v, ok := corrigir[blocos[i].Letra]; ok {
			avisos = append(avisos, fmt.Sprintf("bloco %s forçado para %s pela configuração", blocos[i].Letra, v))
			blocos[i].Competencia = v
		}
	}
	vistos := map[string]string{}
	for _, b := range blocos {
		if l, ok := vistos[b.Competencia]; ok {
			avisos = append(avisos, fmt.Sprintf("competência %s repetida nos blocos %s e %s", b.Competencia, l, b.Letra))
		}
		vistos[b.Competencia] = b.Letra
	}
	return blocos, avisos
}

func mesDoMeio(a, b string) (string, bool) {
	ta, err1 := time.Parse("2006-01", a)
	tb, err2 := time.Parse("2006-01", b)
	if err1 != nil || err2 != nil {
		return "", false
	}
	lo, hi := ta, tb
	if lo.After(hi) {
		lo, hi = hi, lo
	}
	if lo.AddDate(0, 2, 0).Equal(hi) {
		return lo.AddDate(0, 1, 0).Format("2006-01"), true
	}
	return "", false
}

var reData = regexp.MustCompile(`^(\d{1,2})/(\d{1,2})/(\d{4})$`)

// lerDia aceita "5" (dia na competência, limitado ao fim do mês) ou "05/03/2022".
func lerDia(s, competencia string) *time.Time {
	if m := reData.FindStringSubmatch(s); m != nil {
		d, _ := strconv.Atoi(m[1])
		mm, _ := strconv.Atoi(m[2])
		a, _ := strconv.Atoi(m[3])
		t := time.Date(a, time.Month(mm), d, 0, 0, 0, 0, time.UTC)
		if t.Day() != d {
			return nil
		}
		return &t
	}
	d, err := strconv.Atoi(s)
	if err != nil || d < 1 || d > 31 {
		return nil
	}
	ini, err := time.Parse("2006-01", competencia)
	if err != nil {
		return nil
	}
	ultimo := ini.AddDate(0, 1, -1).Day()
	if d > ultimo {
		d = ultimo
	}
	t := time.Date(ini.Year(), ini.Month(), d, 0, 0, 0, 0, time.UTC)
	return &t
}

var reValor = regexp.MustCompile(`^-?[\d.]*\d(,\d{1,2})?$`)

// lerValor lê "1.040,63", "634,3" ou "275" em centavos; o resto é nulo.
func lerValor(s string) *int64 {
	s = strings.TrimSpace(strings.TrimPrefix(s, "R$"))
	s = strings.TrimSpace(s)
	if !reValor.MatchString(s) {
		return nil
	}
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	s = strings.ReplaceAll(s, ".", "")
	inteiro, frac, _ := strings.Cut(s, ",")
	for len(frac) < 2 {
		frac += "0"
	}
	v, err := strconv.ParseInt(inteiro+frac, 10, 64)
	if err != nil {
		return nil
	}
	if neg {
		v = -v
	}
	return &v
}

func celula(l []string, i int) string {
	if i < 0 || i >= len(l) {
		return ""
	}
	return l[i]
}

func letra(c int) string {
	s := ""
	for c++; c > 0; c = (c - 1) / 26 {
		s = string(rune('A'+(c-1)%26)) + s
	}
	return s
}

// normalizar tira acentos, espaços extras e caixa, para casar situações.
func normalizar(s string) string {
	r := strings.NewReplacer("á", "a", "à", "a", "â", "a", "ã", "a", "é", "e", "ê", "e", "í", "i", "ó", "o", "ô", "o", "õ", "o", "ú", "u", "ç", "c")
	s = r.Replace(strings.ToLower(strings.TrimSpace(s)))
	return strings.Join(strings.FieldsFunc(s, unicode.IsSpace), " ")
}

// Gravar grava contas e ocorrências, apagando antes as da mesma origem.
// As ocorrências que já existem mantêm o id (o histórico continua apontando para elas);
// as da mesma origem que sumiram da planilha são apagadas.
func Gravar(b *banco.Banco, res *Resultado, origem string) (contas, ocorrencias int, err error) {
	var ids []int64
	defer func() {
		if err == nil {
			_, err = b.ApagarOrigemExceto(origem, ids)
		}
	}()
	for _, l := range res.Linhas {
		id, e := b.SalvarConta(res.Contas[l.Nome])
		if e != nil {
			return contas, ocorrencias, fmt.Errorf("conta %q: %w", l.Nome, e)
		}
		contas++
		for _, o := range l.Ocorrencias {
			o.ContaID = id
			oid, e := b.SalvarOcorrencia(o)
			if e != nil {
				return contas, ocorrencias, fmt.Errorf("%q %s: %w", l.Nome, o.Competencia, e)
			}
			ids = append(ids, oid)
			ocorrencias++
		}
	}
	return
}
