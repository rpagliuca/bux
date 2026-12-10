package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/rpagliuca/bux/internal/journal"
)

// LinhaModelo é uma linha do modelo de lançamento de uma conta: em que conta do hledger e
// quanto do valor pago. Parte: "100%", "-40%", "R$ 10,00", "-R$ 10,00" ou "" (o que faltar
// para fechar em zero; no máximo uma linha).
type LinhaModelo struct {
	Conta string `json:"conta"`
	Parte string `json:"parte"`
}

var rePercentual = regexp.MustCompile(`^(-?)\s*(\d+(?:[.,]\d+)?)\s*%$`)
var reReais = regexp.MustCompile(`^(-?)\s*(?:R\$)?\s*([\d.]+(?:,\d{1,2})?)$`)

// parte devolve o valor da linha para o total, ou nil para a linha que fecha a conta.
func parte(p string, total int64) (*int64, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return nil, nil
	}
	if m := rePercentual.FindStringSubmatch(p); m != nil {
		f, _ := strconv.ParseFloat(strings.Replace(m[2], ",", ".", 1), 64)
		v := int64(math.Round(float64(total) * f / 100))
		if m[1] == "-" {
			v = -v
		}
		return &v, nil
	}
	if m := reReais.FindStringSubmatch(p); m != nil {
		s := strings.ReplaceAll(m[2], ".", "")
		inteiro, frac, _ := strings.Cut(s, ",")
		frac = (frac + "00")[:2]
		v, err := strconv.ParseInt(inteiro+frac, 10, 64)
		if err != nil {
			return nil, err
		}
		if m[1] == "-" {
			v = -v
		}
		return &v, nil
	}
	return nil, fmt.Errorf("parte %q: use 100%%, -40%%, R$ 10,00 ou vazio", p)
}

// lerModelo valida o JSON do modelo.
func lerModelo(s string) ([]LinhaModelo, error) {
	if strings.TrimSpace(s) == "" {
		return nil, nil
	}
	var l []LinhaModelo
	if err := json.Unmarshal([]byte(s), &l); err != nil {
		return nil, fmt.Errorf("modelo: %v", err)
	}
	vazias := 0
	var out []LinhaModelo
	for _, x := range l {
		x.Conta, x.Parte = strings.TrimSpace(x.Conta), strings.TrimSpace(x.Parte)
		if x.Conta == "" {
			continue
		}
		if err := validarContaHledger("modelo", x.Conta); err != nil {
			return nil, err
		}
		if _, err := parte(x.Parte, 100); err != nil {
			return nil, err
		}
		if x.Parte == "" {
			vazias++
		}
		out = append(out, x)
	}
	if len(out) < 2 {
		return nil, errors.New("modelo: pelo menos duas contas")
	}
	if vazias > 1 {
		return nil, errors.New("modelo: só uma linha pode ficar sem parte (a que fecha em zero)")
	}
	return out, nil
}

// normalizarLancamentos valida o lançamento escolhido ao pagar e completa a linha sem valor.
func normalizarLancamentos(s string) (string, error) {
	if strings.TrimSpace(s) == "" {
		return "", nil
	}
	var l []Posting
	if err := json.Unmarshal([]byte(s), &l); err != nil {
		return "", fmt.Errorf("lançamento: %v", err)
	}
	var out []Posting
	semValor := -1
	var soma int64
	for _, x := range l {
		x.Conta = strings.TrimSpace(x.Conta)
		if x.Conta == "" {
			continue
		}
		if err := validarContaHledger("lançamento", x.Conta); err != nil {
			return "", err
		}
		if x.ValorCentavos == nil {
			if semValor >= 0 {
				return "", errors.New("lançamento: só uma conta pode ficar sem valor")
			}
			semValor = len(out)
		} else {
			soma += *x.ValorCentavos
		}
		out = append(out, x)
	}
	if len(out) < 2 {
		return "", errors.New("lançamento: pelo menos duas contas")
	}
	if semValor >= 0 {
		v := -soma
		out[semValor].ValorCentavos = &v
	} else if soma != 0 {
		return "", fmt.Errorf("lançamento: a soma precisa dar zero (deu %s)", journal.FormatarValor(soma))
	}
	b, _ := json.Marshal(out)
	return string(b), nil
}

// lancamentosDoModelo aplica o modelo ao valor pago.
func lancamentosDoModelo(modelo string, total int64) (string, error) {
	l, err := lerModelo(modelo)
	if err != nil || l == nil {
		return "", err
	}
	ps := make([]Posting, 0, len(l))
	for _, x := range l {
		v, err := parte(x.Parte, total)
		if err != nil {
			return "", err
		}
		ps = append(ps, Posting{Conta: x.Conta, ValorCentavos: v})
	}
	b, _ := json.Marshal(ps)
	return normalizarLancamentos(string(b))
}
