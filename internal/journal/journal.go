// Package journal escreve no formato do hledger as transações das ocorrências
// pagas. Os arquivos gerados são regeráveis: cada um diz de qual origem veio e
// é sobrescrito inteiro a cada geração.
package journal

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/rpagliuca/bux/internal/banco"
)

// Moeda é o símbolo usado nos valores.
const Moeda = "R$"

// DataDaTransacao escolhe a data: pagamento, data alvo, vencimento ou o dia 1 da competência.
func DataDaTransacao(o banco.Ocorrencia) (time.Time, string) {
	switch {
	case o.PagoEm != nil:
		return *o.PagoEm, "pagamento"
	case o.DataAlvo != nil:
		return *o.DataAlvo, "data alvo"
	case o.Vencimento != nil:
		return *o.Vencimento, "vencimento"
	}
	t, _ := time.Parse("2006-01", o.Competencia)
	return t, "competência"
}

// FormatarValor escreve centavos como "R$ 1.234,56".
func FormatarValor(c int64) string {
	neg := c < 0
	if neg {
		c = -c
	}
	inteiro := fmt.Sprintf("%d", c/100)
	var partes []string
	for len(inteiro) > 3 {
		partes = append([]string{inteiro[len(inteiro)-3:]}, partes...)
		inteiro = inteiro[:len(inteiro)-3]
	}
	partes = append([]string{inteiro}, partes...)
	s := fmt.Sprintf("%s %s,%02d", Moeda, strings.Join(partes, "."), c%100)
	if neg {
		s = Moeda + " -" + s[len(Moeda)+1:]
	}
	return s
}

func limparTag(s string) string {
	// Vírgula separa tags no hledger; quebra de linha encerra o comentário.
	return strings.NewReplacer(",", ";", "\n", " ").Replace(s)
}

// Transacao escreve uma ocorrência paga como transação.
func Transacao(o banco.Ocorrencia) string {
	data, fonte := DataDaTransacao(o)
	var b strings.Builder
	fmt.Fprintf(&b, "%s * %s  ; bux:%d, competencia:%s, data:%s", data.Format("2006-01-02"), umaLinha(strings.ReplaceAll(o.ContaNome, ";", ",")), o.ID, o.Competencia, fonte)
	if t := umaLinha(o.ContaTags); t != "" {
		fmt.Fprintf(&b, ", %s", t)
	}
	if o.SituacaoOriginal != "" {
		fmt.Fprintf(&b, ", situacao:%s", limparTag(o.SituacaoOriginal))
	}
	b.WriteString("\n")
	var linhas []struct {
		Conta         string `json:"conta"`
		ValorCentavos *int64 `json:"valor_centavos"`
	}
	if o.Lancamentos != "" && json.Unmarshal([]byte(o.Lancamentos), &linhas) == nil && len(linhas) >= 2 {
		// O lançamento escolhido ao pagar (modelo da conta, ajustado).
		for _, l := range linhas {
			if l.ValorCentavos == nil {
				fmt.Fprintf(&b, "    %s\n", NomeDeConta(l.Conta))
				continue
			}
			fmt.Fprintf(&b, "    %-50s  %s\n", NomeDeConta(l.Conta), FormatarValor(*l.ValorCentavos))
		}
		b.WriteString("\n")
		return b.String()
	}
	fmt.Fprintf(&b, "    %-50s  %s\n", NomeDeConta(o.ContaHledger), FormatarValor(*o.ValorCentavos))
	fmt.Fprintf(&b, "    %s\n\n", NomeDeConta(o.Contrapartida))
	return b.String()
}

// GeraTransacao diz se a ocorrência vira transação: paga e com valor diferente de zero.
func GeraTransacao(o banco.Ocorrencia) bool {
	return o.Status == banco.StatusPago && o.ValorCentavos != nil && *o.ValorCentavos != 0
}

// Gerar escreve um arquivo por ano em dir (<origem>-AAAA.journal) e um
// <origem>.journal que inclui todos. Devolve os arquivos e quantas transações.
func Gerar(dir, origem string, ocorrencias []banco.Ocorrencia) ([]string, int, error) {
	porAno := map[int][]banco.Ocorrencia{}
	for _, o := range ocorrencias {
		if !GeraTransacao(o) {
			continue
		}
		d, _ := DataDaTransacao(o)
		porAno[d.Year()] = append(porAno[d.Year()], o)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, 0, err
	}
	var anos []int
	for a := range porAno {
		anos = append(anos, a)
	}
	sort.Ints(anos)
	cabecalho := fmt.Sprintf("; Gerado pelo bux a partir da origem %q. Não edite: é sobrescrito a cada geração.\n", origem)
	var arquivos []string
	total := 0
	var indice strings.Builder
	indice.WriteString(cabecalho + "\n")
	for _, a := range anos {
		lista := porAno[a]
		sort.SliceStable(lista, func(i, j int) bool {
			di, _ := DataDaTransacao(lista[i])
			dj, _ := DataDaTransacao(lista[j])
			if !di.Equal(dj) {
				return di.Before(dj)
			}
			return lista[i].ID < lista[j].ID
		})
		var b strings.Builder
		b.WriteString(cabecalho)
		b.WriteString("decimal-mark ,\n\n")
		for _, o := range lista {
			b.WriteString(Transacao(o))
			total++
		}
		nome := fmt.Sprintf("%s-%d.journal", origem, a)
		if err := escrever(filepath.Join(dir, nome), b.String()); err != nil {
			return nil, 0, err
		}
		arquivos = append(arquivos, nome)
		fmt.Fprintf(&indice, "include %s\n", nome)
	}
	if err := escrever(filepath.Join(dir, origem+".journal"), indice.String()); err != nil {
		return nil, 0, err
	}
	return append([]string{origem + ".journal"}, arquivos...), total, nil
}

func escrever(caminho, conteudo string) error {
	tmp := caminho + ".tmp"
	if err := os.WriteFile(tmp, []byte(conteudo), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, caminho)
}

// umaLinha impede que um texto quebre a linha do journal (e injete diretivas como include).
func umaLinha(s string) string {
	return strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ", "\t", " ").Replace(s))
}

// NomeDeConta deixa o nome de conta válido numa linha de lançamento: sem quebra de linha,
// sem ";" (comentário) e sem dois espaços seguidos (que separariam o valor).
func NomeDeConta(s string) string {
	s = strings.ReplaceAll(umaLinha(s), ";", ",")
	for strings.Contains(s, "  ") {
		s = strings.ReplaceAll(s, "  ", " ")
	}
	return s
}
