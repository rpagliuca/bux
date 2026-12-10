package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/rpagliuca/bux/internal/banco"
)

// NovaOcorrencia lança uma conta num mês: de uma conta recorrente existente
// (ContaID) ou de uma conta nova criada na hora (NovaConta, inativa por padrão:
// avulsa, não se repete nos meses seguintes).
type NovaOcorrencia struct {
	ContaID       int64  `json:"conta_id,omitempty"`
	NovaConta     string `json:"nova_conta,omitempty"`
	ContaHledger  string `json:"conta_hledger,omitempty"`
	Recorrente    bool   `json:"recorrente,omitempty"` // a conta nova se repete nos próximos meses
	Competencia   string `json:"competencia"`
	Vencimento    string `json:"vencimento,omitempty"`
	DataAlvo      string `json:"data_alvo,omitempty"`
	ValorCentavos *int64 `json:"valor_centavos,omitempty"`
	Status        string `json:"status,omitempty"`
	Pagador       string `json:"pagador,omitempty"`
	Observacao    string `json:"observacao,omitempty"`
}

// CriarOcorrencia lança a conta no mês e regrava os journals.
func (a *App) CriarOcorrencia(ctx context.Context, n NovaOcorrencia) (o banco.Ocorrencia, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	pedido, _ := json.Marshal(n)
	defer func() {
		alvo := strings.TrimSpace(o.ContaNome + " " + n.Competencia)
		a.Registrar(ctx, "criar_ocorrencia", alvo, fmt.Sprintf("ocorrencia:%d", o.ID), diferencas(banco.Ocorrencia{}, o), "pedido: "+string(pedido), err)
	}()
	if _, err := time.Parse("2006-01", n.Competencia); err != nil {
		return o, errors.New("competência: use AAAA-MM")
	}
	if n.Status == "" {
		n.Status = banco.StatusAPagar
	}
	if !banco.StatusValido(n.Status) {
		return o, fmt.Errorf("status inválido %q", n.Status)
	}
	o = banco.Ocorrencia{Competencia: n.Competencia, Status: n.Status, ValorCentavos: n.ValorCentavos, Pagador: n.Pagador, Observacao: n.Observacao, Origem: "manual"}
	if o.Vencimento, err = lerData("vencimento", n.Vencimento); err != nil {
		return o, err
	}
	if o.DataAlvo, err = lerData("data_alvo", n.DataAlvo); err != nil {
		return o, err
	}
	if o.Status == banco.StatusPago {
		return o, errors.New("lance como a pagar e use Pagar: o pagamento pede valor, data e contrapartida")
	}
	switch {
	case n.ContaID != 0:
		c, err := a.Banco.ObterConta(n.ContaID)
		if err != nil {
			return o, err
		}
		o.ContaID, o.ContaNome = c.ID, c.Nome
		if existe, err := a.Banco.ExisteOcorrencia(c.ID, n.Competencia); err != nil {
			return o, err
		} else if existe {
			return o, fmt.Errorf("%s já tem lançamento em %s: edite o que existe", c.Nome, n.Competencia)
		}
	case strings.TrimSpace(n.NovaConta) != "":
		hl := strings.TrimSpace(n.ContaHledger)
		if err := validarContaHledger("conta_hledger", hl); err != nil {
			return o, err
		}
		if err := validarLinha("nome", n.NovaConta); err != nil {
			return o, err
		}
		if hl == "" {
			return o, errors.New("conta nova: informe a conta do hledger (ex.: despesas:casa:sp:luz)")
		}
		c := banco.Conta{Nome: strings.TrimSpace(n.NovaConta), ContaHledger: hl, Ativa: n.Recorrente}
		if c.ID, err = a.Banco.CriarConta(c); err != nil {
			return o, err
		}
		o.ContaID, o.ContaNome = c.ID, c.Nome
		a.Registrar(ctx, "criar_conta", c.Nome, fmt.Sprintf("conta:%d", c.ID), Mudancas{"conta_hledger": {nil, hl}, "ativa": {nil, c.Ativa}}, "criada ao lançar em "+n.Competencia, nil)
	default:
		return o, errors.New("informe conta_id ou nova_conta")
	}
	id, err := a.Banco.SalvarOcorrencia(o)
	if err != nil {
		return o, err
	}
	if err := a.regravar(fmt.Sprintf("%s %s: lançada à mão", o.ContaNome, o.Competencia)); err != nil {
		return o, err
	}
	return a.Banco.Obter(id)
}

// ApagarOcorrencia remove o lançamento do mês (o estado anterior fica no histórico).
func (a *App) ApagarOcorrencia(ctx context.Context, id int64) (err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	o, err := a.Banco.Obter(id)
	defer func() {
		estado, _ := json.Marshal(o)
		a.Registrar(ctx, "apagar_ocorrencia", o.ContaNome+" "+o.Competencia, fmt.Sprintf("ocorrencia:%d", id), diferencas(o, banco.Ocorrencia{}), prefixoEstado+string(estado), err)
	}()
	if err != nil {
		return err
	}
	if err = a.Banco.ApagarOcorrencia(id); err != nil {
		return err
	}
	return a.regravar(fmt.Sprintf("%s %s: apagada", o.ContaNome, o.Competencia))
}

// AlteracaoConta muda campos de uma conta recorrente; nil não muda.
type AlteracaoConta struct {
	Nome          *string `json:"nome,omitempty"`
	ContaHledger  *string `json:"conta_hledger,omitempty"`
	DiaVencimento *int    `json:"dia_vencimento,omitempty"` // 0 limpa
	DiaAlvo       *int    `json:"dia_alvo,omitempty"`       // 0 limpa
	Ativa         *bool   `json:"ativa,omitempty"`
	Tags          *string `json:"tags,omitempty"`
	Observacoes   *string `json:"observacoes,omitempty"`
	TetoCentavos  *int64  `json:"teto_centavos,omitempty"` // 0 limpa
}

func contaMudancas(antes, depois banco.Conta) Mudancas {
	m := Mudancas{}
	cmp := func(campo string, x, y any) {
		if fmt.Sprint(x) != fmt.Sprint(y) {
			m[campo] = [2]any{x, y}
		}
	}
	dia := func(p *int) any {
		if p == nil {
			return nil
		}
		return *p
	}
	cmp("nome", antes.Nome, depois.Nome)
	cmp("conta_hledger", antes.ContaHledger, depois.ContaHledger)
	cmp("dia_vencimento", dia(antes.DiaVencimento), dia(depois.DiaVencimento))
	cmp("dia_alvo", dia(antes.DiaAlvo), dia(depois.DiaAlvo))
	cmp("ativa", antes.Ativa, depois.Ativa)
	cmp("tags", antes.Tags, depois.Tags)
	cmp("observacoes", antes.Observacoes, depois.Observacoes)
	teto := func(p *int64) any {
		if p == nil {
			return nil
		}
		return *p
	}
	cmp("teto_centavos", teto(antes.TetoCentavos), teto(depois.TetoCentavos))
	return m
}

func validarDia(campo string, d *int) (*int, error) {
	if d == nil || *d == 0 {
		return nil, nil
	}
	if *d < 1 || *d > 31 {
		return nil, fmt.Errorf("%s: entre 1 e 31", campo)
	}
	return d, nil
}

// CriarConta cria uma conta recorrente (ativa: entra na agenda a partir do mês atual).
func (a *App) CriarConta(ctx context.Context, alt AlteracaoConta) (c banco.Conta, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	defer func() {
		a.Registrar(ctx, "criar_conta", c.Nome, fmt.Sprintf("conta:%d", c.ID), contaMudancas(banco.Conta{}, c), "", err)
	}()
	c = banco.Conta{Ativa: true}
	if err = aplicarConta(&c, alt); err != nil {
		return c, err
	}
	if c.ID, err = a.Banco.CriarConta(c); err != nil {
		return c, err
	}
	return c, a.commit("conta criada: " + c.Nome)
}

// AlterarConta muda a conta. Os meses já lançados não mudam; os próximos usam os dias novos.
func (a *App) AlterarConta(ctx context.Context, id int64, alt AlteracaoConta) (c banco.Conta, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	antes, err := a.Banco.ObterConta(id)
	c = antes
	defer func() {
		a.Registrar(ctx, "alterar_conta", antes.Nome, fmt.Sprintf("conta:%d", id), contaMudancas(antes, c), "", err)
	}()
	if err != nil {
		return c, err
	}
	if err = aplicarConta(&c, alt); err != nil {
		return antes, err
	}
	if err = a.Banco.AtualizarConta(c); err != nil {
		return antes, err
	}
	// O nome e a conta do hledger aparecem nas transações já pagas.
	return c, a.regravar("conta alterada: " + c.Nome)
}

func aplicarConta(c *banco.Conta, alt AlteracaoConta) error {
	var err error
	if alt.Nome != nil {
		c.Nome = strings.TrimSpace(*alt.Nome)
	}
	if alt.ContaHledger != nil {
		c.ContaHledger = strings.TrimSpace(*alt.ContaHledger)
	}
	if alt.DiaVencimento != nil {
		if c.DiaVencimento, err = validarDia("dia_vencimento", alt.DiaVencimento); err != nil {
			return err
		}
	}
	if alt.DiaAlvo != nil {
		if c.DiaAlvo, err = validarDia("dia_alvo", alt.DiaAlvo); err != nil {
			return err
		}
	}
	if alt.Ativa != nil {
		c.Ativa = *alt.Ativa
	}
	if alt.Tags != nil {
		c.Tags = strings.TrimSpace(*alt.Tags)
	}
	if alt.Observacoes != nil {
		c.Observacoes = *alt.Observacoes
	}
	if alt.TetoCentavos != nil {
		if *alt.TetoCentavos < 0 {
			return errors.New("teto: valor positivo, ou 0 para tirar")
		}
		c.TetoCentavos = alt.TetoCentavos
		if *alt.TetoCentavos == 0 {
			c.TetoCentavos = nil
		}
	}
	if c.Nome == "" {
		return errors.New("informe o nome")
	}
	if err := validarLinha("nome", c.Nome); err != nil {
		return err
	}
	if err := validarLinha("tags", c.Tags); err != nil {
		return err
	}
	if err := validarContaHledger("conta_hledger", c.ContaHledger); err != nil {
		return err
	}
	if c.ContaHledger == "" {
		return errors.New("informe a conta do hledger (ex.: despesas:casa:sp:luz)")
	}
	return nil
}

// Desfazer volta uma alteração de ocorrência registrada no histórico aos valores de antes.
func (a *App) Desfazer(ctx context.Context, eventoID int64) (banco.Ocorrencia, error) {
	l, err := a.Banco.Historico(banco.FiltroHistorico{Antes: eventoID + 1, Limite: 1})
	if err != nil {
		return banco.Ocorrencia{}, err
	}
	if len(l) == 0 || l[0].ID != eventoID {
		return banco.Ocorrencia{}, banco.ErrNaoEncontrada
	}
	e := l[0]
	if e.Erro != "" {
		return banco.Ocorrencia{}, errors.New("essa operação falhou; não há o que desfazer")
	}
	refID := func(prefixo string) int64 {
		n, _ := strconv.ParseInt(strings.TrimPrefix(e.Ref, prefixo), 10, 64)
		return n
	}
	switch e.Operacao {
	case "alterar_ocorrencia":
	case "criar_ocorrencia":
		return banco.Ocorrencia{}, a.ApagarOcorrencia(ctx, refID("ocorrencia:"))
	case "apagar_ocorrencia":
		if !strings.HasPrefix(e.Detalhe, prefixoEstado) {
			return banco.Ocorrencia{}, errors.New("esse apagamento é de antes do bux guardar o estado; não dá para restaurar")
		}
		var o banco.Ocorrencia
		if err := json.Unmarshal([]byte(strings.TrimPrefix(e.Detalhe, prefixoEstado)), &o); err != nil {
			return o, err
		}
		return a.restaurarOcorrencia(ctx, o)
	case "alterar_conta":
		var m map[string][2]any
		if err := json.Unmarshal([]byte(e.Mudancas), &m); err != nil || len(m) == 0 {
			return banco.Ocorrencia{}, errors.New("nada a desfazer")
		}
		var alt AlteracaoConta
		for campo, par := range m {
			v := par[0]
			s := ""
			if v != nil {
				s = fmt.Sprint(v)
			}
			num := func() *int {
				n := 0
				if f, ok := v.(float64); ok {
					n = int(f)
				}
				return &n
			}
			switch campo {
			case "nome":
				alt.Nome = &s
			case "conta_hledger":
				alt.ContaHledger = &s
			case "tags":
				alt.Tags = &s
			case "observacoes":
				alt.Observacoes = &s
			case "dia_vencimento":
				alt.DiaVencimento = num()
			case "dia_alvo":
				alt.DiaAlvo = num()
			case "ativa":
				b, _ := v.(bool)
				alt.Ativa = &b
			case "teto_centavos":
				n := int64(*num())
				alt.TetoCentavos = &n
			}
		}
		_, err := a.AlterarConta(ctx, refID("conta:"), alt)
		return banco.Ocorrencia{}, err
	default:
		return banco.Ocorrencia{}, fmt.Errorf("não dá para desfazer %q pelo bux", e.Operacao)
	}
	if !strings.HasPrefix(e.Ref, "ocorrencia:") || e.Mudancas == "" {
		return banco.Ocorrencia{}, errors.New("nada a desfazer")
	}
	id := refID("ocorrencia:")
	var m map[string][2]any
	if err := json.Unmarshal([]byte(e.Mudancas), &m); err != nil {
		return banco.Ocorrencia{}, err
	}
	var alt Alteracao
	txt := func(v any) *string {
		s := ""
		if v != nil {
			s = fmt.Sprint(v)
		}
		return &s
	}
	for campo, par := range m {
		v := par[0]
		switch campo {
		case "status":
			alt.Status = txt(v)
		case "valor_centavos":
			if v == nil {
				return banco.Ocorrencia{}, errors.New("o valor antes era vazio: limpe à mão")
			}
			n := int64(v.(float64))
			alt.ValorCentavos = &n
		case "pago_em":
			alt.PagoEm = txt(v)
		case "pagador":
			alt.Pagador = txt(v)
		case "contrapartida":
			alt.Contrapartida = txt(v)
		case "observacao":
			alt.Observacao = txt(v)
		case "vencimento":
			alt.Vencimento = txt(v)
		case "data_alvo":
			alt.DataAlvo = txt(v)
		}
	}
	return a.AlterarOcorrencia(ctx, id, alt)
}

// validarContaHledger recusa nomes de conta que quebrariam o journal.
func validarContaHledger(campo, v string) error {
	if strings.ContainsAny(v, "\r\n\t;") || strings.Contains(v, "  ") {
		return fmt.Errorf("%s: nome de conta inválido %q (sem quebra de linha, tab, ponto e vírgula ou dois espaços)", campo, v)
	}
	return nil
}

func validarLinha(campo, v string) error {
	if strings.ContainsAny(v, "\r\n") {
		return fmt.Errorf("%s: sem quebra de linha", campo)
	}
	return nil
}

// prefixoEstado marca, no detalhe do histórico, o estado completo de uma ocorrência apagada.
const prefixoEstado = "estado: "

// restaurarOcorrencia recria uma ocorrência apagada (com id novo).
func (a *App) restaurarOcorrencia(ctx context.Context, o banco.Ocorrencia) (n banco.Ocorrencia, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	defer func() {
		a.Registrar(ctx, "restaurar_ocorrencia", o.ContaNome+" "+o.Competencia, fmt.Sprintf("ocorrencia:%d", n.ID), diferencas(banco.Ocorrencia{}, o), fmt.Sprintf("restaurada (era ocorrencia:%d)", o.ID), err)
	}()
	if _, err = a.Banco.ObterConta(o.ContaID); err != nil {
		return n, fmt.Errorf("a conta %q não existe mais", o.ContaNome)
	}
	if existe, err := a.Banco.ExisteOcorrencia(o.ContaID, o.Competencia); err != nil {
		return n, err
	} else if existe {
		return n, fmt.Errorf("%s já tem lançamento em %s", o.ContaNome, o.Competencia)
	}
	o.ID = 0
	id, err := a.Banco.SalvarOcorrencia(o)
	if err != nil {
		return n, err
	}
	if err = a.regravar(fmt.Sprintf("%s %s: restaurada", o.ContaNome, o.Competencia)); err != nil {
		return n, err
	}
	return a.Banco.Obter(id)
}
